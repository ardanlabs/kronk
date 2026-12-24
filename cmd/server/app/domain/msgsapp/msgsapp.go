// Package msgsapp provides the Anthropic Messages API endpoints.
package msgsapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/inference"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/pool"
)

type app struct {
	log  *logger.Logger
	pool *pool.Pool
}

func newApp(cfg Config) *app {
	return &app{
		log:  cfg.Log,
		pool: cfg.Pool,
	}
}

func (a *app) messages(ctx context.Context, r *http.Request) web.Encoder {
	var req MessagesRequest
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, inference.MediaLimit))
	if err := inference.Decode(dec, &req); err != nil {
		return errs.New(errs.InvalidArgument, err)
	}

	if err := req.Validate(); err != nil {
		return errs.New(errs.InvalidArgument, err)
	}

	krn, err := a.pool.Kronk.AquireModel(ctx, req.Model)
	if err != nil {
		return errs.FromSDK(err)
	}

	a.log.Info(ctx, "messages", "model", req.Model)

	d := toOpenAI(req)

	if req.Stream {
		return streamResponse(a.handleStreaming(ctx, krn, d))
	}

	resp, err := krn.Chat(ctx, d)
	if err != nil {
		return errs.FromSDK(err)
	}

	// Retain the legacy alias alongside the standard Anthropic header.
	w := web.GetWriter(ctx)
	if w != nil {
		w.Header().Set("request-id", resp.ID)
		w.Header().Set("anthropic-request-id", resp.ID)
	}

	return toMessagesResponse(resp)
}

func streamResponse(committed bool, err error) web.Encoder {
	switch {
	case err == nil:
		return web.NewNoResponse()
	case committed:
		return web.NewNoResponseError(errs.FromSDK(err))
	default:
		return errs.FromSDK(err)
	}
}

func (a *app) handleStreaming(ctx context.Context, krn *kronk.Kronk, d model.D) (bool, error) {
	w := web.GetWriter(ctx)

	if !supportsResponseFlush(w) {
		return false, fmt.Errorf("streaming not supported")
	}
	d["stream_options"] = model.D{"include_usage": true}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch, err := krn.ChatStreaming(ctx, d)
	if err != nil {
		return false, fmt.Errorf("chat streaming: %w", err)
	}

	return writeStream(ctx, w, ch)
}

func writeStream(ctx context.Context, w http.ResponseWriter, ch <-chan model.ChatResponse) (bool, error) {
	state := streamState{w: w}
	committed := false

	for {
		var resp model.ChatResponse
		var ok bool
		select {
		case <-ctx.Done():
		case resp, ok = <-ch:
		}
		if !ok || ctx.Err() != nil {
			return committed, state.finish(ctx)
		}

		// Set request IDs before committing the first response.
		if !committed {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			if resp.ID != "" {
				w.Header().Set("request-id", resp.ID)
				w.Header().Set("anthropic-request-id", resp.ID)
			}
			w.WriteHeader(http.StatusOK)
			committed = true
			if err := http.NewResponseController(w).Flush(); err != nil {
				return committed, fmt.Errorf("flush streaming headers: %w", err)
			}
		}

		if err := state.processChunk(resp); err != nil {
			return committed, err
		}
	}
}

// =============================================================================

type streamState struct {
	w            http.ResponseWriter
	started      bool
	hasUsage     bool
	blockStarted bool
	blockIndex   int
	inputTokens  int
	outputTokens int
	finishReason string
}

func (s *streamState) processChunk(resp model.ChatResponse) error {
	if len(resp.Choices) > 0 && resp.Choices[0].FinishReason() == model.FinishReasonError {
		return errors.Join(errors.New("messages generation failed"), s.sendError())
	}

	if !s.started {
		if err := s.sendMessageStart(resp); err != nil {
			return err
		}

		s.started = true
	}

	if resp.Usage != nil && s.finishReason != "" && len(resp.Choices) == 0 {
		s.hasUsage = true
		s.inputTokens = resp.Usage.PromptTokens
		s.outputTokens = resp.Usage.CompletionTokens
	}

	if len(resp.Choices) == 0 {
		return nil
	}

	choice := resp.Choices[0]

	if choice.Delta != nil && choice.Delta.Content != "" {
		if !s.blockStarted {
			if err := s.sendContentBlockStart("text", "", ""); err != nil {
				return err
			}
			s.blockStarted = true
		}

		if err := s.sendTextDelta(choice.Delta.Content); err != nil {
			return err
		}
	}

	// SDK tool deltas announce identities and later reconcile complete JSON;
	// they are not append-only argument fragments. Emit authoritative completed
	// calls from the terminal message instead, once per call, in model order.
	if choice.FinishReason() != "" && choice.Message != nil {
		for _, tc := range choice.Message.ToolCalls {
			if s.blockStarted {
				if err := s.sendContentBlockStop(); err != nil {
					return err
				}

				s.blockIndex++
				s.blockStarted = false
			}

			if err := s.sendContentBlockStart("tool_use", tc.ID, tc.Function.Name); err != nil {
				return err
			}

			s.blockStarted = true

			args := []byte("{}")
			var err error
			if tc.Function.Arguments != nil {
				args, err = json.Marshal(map[string]any(tc.Function.Arguments))
			}

			if err != nil {
				return err
			}

			if err := s.sendInputJSONDelta(string(args)); err != nil {
				return err
			}
		}
	}

	// Capture the model's finish reason from the final chunk so finish() can
	// emit the correct Anthropic stop_reason instead of hard-coding "end_turn"
	// for every request (which masked tool_use completions).
	if fr := choice.FinishReason(); fr != "" {
		s.finishReason = fr
	}

	return nil
}

func (s *streamState) finish(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		if s.started && errors.Is(err, context.DeadlineExceeded) {
			return errors.Join(err, s.sendError())
		}
		return err
	}
	if !s.started {
		return errors.New("messages stream ended before message_start")
	}
	if s.finishReason == "" || !s.hasUsage {
		return errors.Join(errors.New("messages stream ended without finish reason or usage"), s.sendError())
	}

	if s.blockStarted {
		if err := s.sendContentBlockStop(); err != nil {
			return err
		}
	}

	if err := s.sendMessageDelta(toAnthropicStopReason(s.finishReason)); err != nil {
		return err
	}

	return s.sendMessageStop()
}

// toAnthropicStopReason maps a model.FinishReason* value to the Anthropic
// stop_reason string. Mirrors the mapping used by toMessagesResponse for the
// non-streaming path so streaming and non-streaming agree.
func toAnthropicStopReason(finishReason string) string {
	switch finishReason {
	case model.FinishReasonTool:
		return "tool_use"
	case model.FinishReasonLength:
		return "max_tokens"
	case model.FinishReasonStop:
		return "end_turn"
	case "":
		// Only non-streaming responses can reach this fallback.
		return "end_turn"
	default:
		return finishReason
	}
}

func (s *streamState) sendEvent(eventType string, data any) error {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return err
	}

	// fmt.Println("================= EVENT ===================")
	// fmt.Printf(`[DEBUG]: {"debug_request": %q}`+"\n", string(jsonData))
	// fmt.Println("================= EVENT ===================")

	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", eventType, jsonData); err != nil {
		return fmt.Errorf("write %s event: %w", eventType, err)
	}
	if err := http.NewResponseController(s.w).Flush(); err != nil {
		return fmt.Errorf("flush %s event: %w", eventType, err)
	}

	return nil
}

func (s *streamState) sendError() error {
	return s.sendEvent("error", ErrorResponse{
		Type: "error",
		Error: ErrorDetail{
			Type:    "api_error",
			Message: "Internal Server Error",
		},
	})
}

func supportsResponseFlush(w http.ResponseWriter) bool {
	for w != nil {
		switch v := w.(type) {
		case interface{ FlushError() error }:
			return true
		case http.Flusher:
			return true
		case interface{ Unwrap() http.ResponseWriter }:
			w = v.Unwrap()
		default:
			return false
		}
	}

	return false
}

func (s *streamState) sendMessageStart(resp model.ChatResponse) error {
	// resp here is the first chunk produced by chatResponseDelta, which does
	// not populate Usage — PromptTokens is only known after the model layer
	// runs startSlot* and is currently only emitted on the final chunk via
	// chatResponseFinal. As a result message_start.usage.input_tokens is
	// reported as 0. The real cache-inclusive count is surfaced later in the
	// closing message_delta event (see sendMessageDelta + processChunk).
	//
	// Clients that read input_tokens from message_delta (the cumulative
	// usage) will see the correct value; clients that read only from
	// message_start will see 0. Fully fixing message_start.input_tokens
	// requires the SDK to populate Usage{PromptTokens: nPrompt} on the
	// first streamed delta, since nPrompt is known in startSlot before
	// generation begins.
	var inputTokens int
	if resp.Usage != nil {
		inputTokens = resp.Usage.PromptTokens
	}

	event := MessageStartEvent{
		Type: "message_start",
		Message: MessageStartMetadata{
			ID:           resp.ID,
			Type:         "message",
			Role:         "assistant",
			Content:      []ResponseContentBlock{},
			Model:        resp.Model,
			StopReason:   nil,
			StopSequence: nil,
			Usage: Usage{
				InputTokens:  inputTokens,
				OutputTokens: 0,
			},
		},
	}

	return s.sendEvent("message_start", event)
}

func (s *streamState) sendContentBlockStart(blockType, toolID, toolName string) error {
	event := ContentBlockStartEvent{
		Type:  "content_block_start",
		Index: s.blockIndex,
		ContentBlock: ContentBlockMetadata{
			Type: blockType,
		},
	}

	switch blockType {
	case "text":
		event.ContentBlock.Text = ""

	case "tool_use":
		event.ContentBlock.ID = toolID
		event.ContentBlock.Name = toolName
		event.ContentBlock.Input = map[string]any{}
	}

	return s.sendEvent("content_block_start", event)
}

func (s *streamState) sendTextDelta(text string) error {
	event := ContentBlockDeltaEvent{
		Type:  "content_block_delta",
		Index: s.blockIndex,
		Delta: ContentDelta{
			Type: "text_delta",
			Text: text,
		},
	}

	return s.sendEvent("content_block_delta", event)
}

func (s *streamState) sendInputJSONDelta(partialJSON string) error {
	event := ContentBlockDeltaEvent{
		Type:  "content_block_delta",
		Index: s.blockIndex,
		Delta: ContentDelta{
			Type:        "input_json_delta",
			PartialJSON: partialJSON,
		},
	}

	return s.sendEvent("content_block_delta", event)
}

func (s *streamState) sendContentBlockStop() error {
	event := ContentBlockStopEvent{
		Type:  "content_block_stop",
		Index: s.blockIndex,
	}

	return s.sendEvent("content_block_stop", event)
}

func (s *streamState) sendMessageDelta(stopReason string) error {
	event := MessageDeltaEvent{
		Type: "message_delta",
		Delta: MessageDelta{
			StopReason: stopReason,
		},
		Usage: DeltaUsage{
			InputTokens:  s.inputTokens,
			OutputTokens: s.outputTokens,
		},
	}

	return s.sendEvent("message_delta", event)
}

func (s *streamState) sendMessageStop() error {
	event := MessageStopEvent{
		Type: "message_stop",
	}

	return s.sendEvent("message_stop", event)
}
