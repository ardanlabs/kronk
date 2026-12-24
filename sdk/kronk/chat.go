package kronk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

// ErrResponseCommitted indicates that an HTTP streaming response was already
// committed before the operation failed.
var ErrResponseCommitted = errors.New("response already committed")

// Chat returns a complete chat response. Text, image and audio inputs share
// one model. NSeqMax sets the number of parallel sequence slots without
// duplicating the model weights.
func (krn *Kronk) Chat(ctx context.Context, d model.D) (model.ChatResponse, error) {
	if err := model.ValidateChatRequest(d); err != nil {
		return model.ChatResponse{}, fmt.Errorf("chat: %w", err)
	}

	f := func(m *model.Model) (model.ChatResponse, error) {
		return m.Chat(ctx, d)
	}

	return nonStreaming(ctx, krn, f)
}

// ChatStreaming streams a chat response using the same NSeqMax sequence slots as Chat.
// When stream_options.include_usage is true, the terminal choice is followed
// by a usage response with an empty Choices slice.
// Drain the channel to close or cancel ctx if you stop reading early. To reuse
// the slot immediately, wait for the channel to close after cancellation;
// admission is released only after the model finishes cleanup.
func (krn *Kronk) ChatStreaming(ctx context.Context, d model.D) (<-chan model.ChatResponse, error) {
	if err := model.ValidateChatRequest(d); err != nil {
		return nil, fmt.Errorf("chat-streaming: %w", err)
	}

	f := func(m *model.Model) (<-chan model.ChatResponse, error) {
		return m.ChatStreaming(ctx, d)
	}

	ef := func(err error) model.ChatResponse {
		return model.ChatResponseErr("panic", model.ObjectChatUnknown, krn.ModelID(), 0, err, model.Usage{})
	}

	return streaming(ctx, krn, f, ef)
}

// ChatStreamingHTTP writes a chat completion as JSON or server-sent events.
// It shares the model's NSeqMax sequence slots with Chat.
func (krn *Kronk) ChatStreamingHTTP(ctx context.Context, w http.ResponseWriter, d model.D) (model.ChatResponse, error) {
	// [DEBUG]: Show raw input content.
	// fmt.Printf("[DEBUG]: {\"req\":%s}\n", debugChatRequest(d))

	if !streamRequested(d) {
		resp, err := krn.Chat(ctx, d)
		if err != nil {
			return model.ChatResponse{}, fmt.Errorf("chat-streaming-http: stream-response: %w", err)
		}

		data, err := json.Marshal(resp)
		if err != nil {
			return resp, fmt.Errorf("chat-streaming-http: marshal: %w", err)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write(data); err != nil {
			return resp, fmt.Errorf("chat-streaming-http: %w: write response: %w", ErrResponseCommitted, err)
		}

		return resp, nil
	}

	// -------------------------------------------------------------------------

	if !supportsResponseFlush(w) {
		return model.ChatResponse{}, fmt.Errorf("chat-streaming-http: streaming not supported")
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	includeUsage := streamIncludeUsage(d, krn.cfg.DefaultParams.IncludeUsage)
	ch, err := krn.ChatStreaming(ctx, d)
	if err != nil {
		return model.ChatResponse{}, fmt.Errorf("chat-streaming-http: stream-response: %w", err)
	}

	return krn.writeChatStream(ctx, w, ch, includeUsage)
}

func (krn *Kronk) writeChatStream(ctx context.Context, w http.ResponseWriter, ch <-chan model.ChatResponse, includeUsage bool) (model.ChatResponse, error) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Transfer-Encoding", "chunked")
	w.WriteHeader(http.StatusOK)
	if err := http.NewResponseController(w).Flush(); err != nil {
		return model.ChatResponse{}, fmt.Errorf("chat-streaming-http: %w: flush headers: %w", ErrResponseCommitted, err)
	}

	// Every 15 seconds we will send a SSE keep alive for responses
	// that are taking a long time to process. We won't reset this
	// in the processing loop to eliminate overhead.
	const keepAliveInterval = 15 * time.Second
	ticker := time.NewTicker(keepAliveInterval)
	defer ticker.Stop()

	var lr model.ChatResponse
	var frame sseFrame
	var finished, usageSent bool

	fail := func(cause error) (model.ChatResponse, error) {
		if !errors.Is(cause, context.Canceled) {
			resp := model.ChatResponseErr(lr.ID, lr.Object, lr.Model, 0, cause, model.Usage{})
			resp.Usage = lr.Usage
			cause = errors.Join(cause, frame.writeChatStreamError(w, resp))
		}
		return lr, fmt.Errorf("chat-streaming-http: %w: %w", ErrResponseCommitted, cause)
	}

	for {
		select {
		case <-ctx.Done():
			return fail(ctx.Err())

		case resp, ok := <-ch:
			if err := ctx.Err(); err != nil {
				return fail(err)
			}
			if !ok {
				if !finished || (includeUsage && !usageSent) {
					return fail(errors.New("chat stream closed before completion"))
				}
				if err := writeAndFlush(w, []byte("data: [DONE]\n\n")); err != nil {
					return lr, fmt.Errorf("chat-streaming-http: %w: write done event: %w", ErrResponseCommitted, err)
				}
				return lr, nil
			}

			if len(resp.Choices) == 0 {
				if !finished || resp.Usage == nil {
					return fail(errors.New("invalid chat usage trailer"))
				}
				d, err := marshalChatStreamResponse(resp, includeUsage)
				if err != nil {
					return lr, fmt.Errorf("chat-streaming-http: %w: marshal usage event: %w", ErrResponseCommitted, err)
				}
				if err := frame.write(w, "", d); err != nil {
					return lr, fmt.Errorf("chat-streaming-http: %w: write usage event: %w", ErrResponseCommitted, err)
				}
				usageSent = true
				continue
			}

			if resp.Choices[0].FinishReason() == model.FinishReasonError {
				if err := frame.writeChatStreamError(w, resp); err != nil {
					return resp, fmt.Errorf("chat-streaming-http: %w: %w", ErrResponseCommitted, err)
				}
				return resp, nil
			}

			// OpenAI does not expect the final chunk to have a message field.
			// The terminal delta is empty; tool-call arguments arrive in the
			// preceding nonterminal chunk.
			fr := resp.Choices[0].FinishReason()
			terminal := fr == model.FinishReasonStop || fr == model.FinishReasonLength || fr == model.FinishReasonTool
			if terminal {
				resp.Choices[0].Message = nil
				resp.Choices[0].Delta = &model.ResponseMessage{}
			}

			wireResp := resp
			wireResp.Usage = nil

			d, err := marshalChatStreamResponse(wireResp, includeUsage)
			if err != nil {
				return resp, fmt.Errorf("chat-streaming-http: %w: marshal: %w", ErrResponseCommitted, err)
			}

			// [DEBUG]: Show raw output content.
			// fmt.Printf("[DEBUG]: {\"resp\":%q}", string(d))

			if err := frame.write(w, "", d); err != nil {
				return resp, fmt.Errorf("chat-streaming-http: %w: write event: %w", ErrResponseCommitted, err)
			}

			finished = terminal
			lr = resp

		case <-ticker.C:
			if krn.cfg.Log != nil {
				krn.cfg.Log(ctx, "chat-streaming-http", "status", "keep-alive sent")
			}

			if err := writeAndFlush(w, []byte(": keep-alive\n\n")); err != nil {
				return lr, fmt.Errorf("chat-streaming-http: %w: write keep-alive: %w", ErrResponseCommitted, err)
			}
		}
	}
}

// Each HTTP stream reuses its frame after the synchronous write returns.
type sseFrame []byte

func (f *sseFrame) write(w http.ResponseWriter, event string, data []byte) error {
	buf := slices.Grow((*f)[:0], len("event: \ndata: \n\n")+len(event)+len(data))
	if event != "" {
		buf = append(buf, "event: "...)
		buf = append(buf, event...)
		buf = append(buf, '\n')
	}
	buf = append(buf, "data: "...)
	buf = append(buf, data...)
	*f = append(buf, '\n', '\n')
	return writeAndFlush(w, *f)
}

func writeAndFlush(w http.ResponseWriter, data []byte) error {
	if _, err := w.Write(data); err != nil {
		return err
	}

	return http.NewResponseController(w).Flush()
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

func (f *sseFrame) writeChatStreamError(w http.ResponseWriter, resp model.ChatResponse) error {
	d, err := marshalChatStreamError(resp)
	if err != nil {
		return fmt.Errorf("marshal error: %w", err)
	}

	if err := f.write(w, "", d); err != nil {
		return fmt.Errorf("write error event: %w", err)
	}

	if err := writeAndFlush(w, []byte("data: [DONE]\n\n")); err != nil {
		return fmt.Errorf("write done event: %w", err)
	}

	return nil
}

func marshalChatStreamError(resp model.ChatResponse) ([]byte, error) {
	choice := resp.Choices[0]

	var message string
	if choice.Delta != nil {
		message = choice.Delta.Content
	}
	if message == "" && choice.Message != nil {
		message = choice.Message.Content
	}

	wireResp := model.D{
		"error": model.D{
			"message": message,
			"type":    "server_error",
			"code":    "server_error",
		},
		"usage": resp.Usage,
	}

	return json.Marshal(wireResp)
}

func marshalChatStreamResponse(resp model.ChatResponse, includeUsage bool) ([]byte, error) {
	if !includeUsage {
		resp.Usage = nil
		return json.Marshal(resp)
	}

	wireResp := struct {
		ID                string         `json:"id"`
		Object            string         `json:"object"`
		Created           int64          `json:"created"`
		Model             string         `json:"model"`
		SystemFingerprint string         `json:"system_fingerprint"`
		Choices           []model.Choice `json:"choices"`
		Usage             *model.Usage   `json:"usage"`
	}{
		ID:                resp.ID,
		Object:            resp.Object,
		Created:           resp.Created,
		Model:             resp.Model,
		SystemFingerprint: resp.SystemFingerprint,
		Choices:           resp.Choices,
		Usage:             resp.Usage,
	}

	return json.Marshal(wireResp)
}

func streamRequested(d model.D) bool {
	return streamBool(d["stream"], false)
}

func streamIncludeUsage(d model.D, defaultValue bool) bool {
	var optsMap model.D
	switch opts := d["stream_options"].(type) {
	case model.D:
		optsMap = opts
	case map[string]any:
		optsMap = model.D(opts)
	}

	return streamBool(optsMap["include_usage"], defaultValue)
}

// Match model.parseBool for transport selection. The model still validates
// the original value and reports malformed parameters before commitment.
func streamBool(value any, fallback bool) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		if v == "" {
			return true
		}
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return fallback
}

// func debugChatRequest(d model.D) string {
// 	d = d.Clone()

// 	messages, _ := d["messages"].([]model.D)
// 	for _, message := range messages {
// 		content, _ := message["content"].([]model.D)
// 		for _, part := range content {
// 			imageURL, _ := part["image_url"].(model.D)
// 			url, _ := imageURL["url"].(string)
// 			if url != "" {
// 				imageURL["url"] = fmt.Sprintf("[omitted image data: %d bytes]", len(url))
// 			}
// 		}
// 	}

// 	b, err := json.Marshal(d)
// 	if err != nil {
// 		return fmt.Sprintf("[unable to marshal request: %v]", err)
// 	}

// 	return string(b)
// }
