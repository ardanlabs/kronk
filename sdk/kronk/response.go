package kronk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"uuid"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

// =============================================================================
// OpenAI Responses API types

// ResponseResponse represents the OpenAI Responses API response format.
type ResponseResponse struct {
	ID               string               `json:"id"`
	Object           string               `json:"object"`
	CreatedAt        int64                `json:"created_at"`
	Status           string               `json:"status"`
	CompletedAt      *int64               `json:"completed_at"`
	Error            *ResponseError       `json:"error"`
	IncompleteDetail *IncompleteDetail    `json:"incomplete_details"`
	Instructions     *string              `json:"instructions"`
	MaxOutputTokens  *int                 `json:"max_output_tokens"`
	Model            string               `json:"model"`
	Output           []ResponseOutputItem `json:"output"`
	ParallelToolCall bool                 `json:"parallel_tool_calls"`
	PrevResponseID   *string              `json:"previous_response_id"`
	Reasoning        ResponseReasoning    `json:"reasoning"`
	Store            bool                 `json:"store"`
	Temperature      float64              `json:"temperature"`
	Text             ResponseTextFormat   `json:"text"`
	ToolChoice       any                  `json:"tool_choice"`
	Tools            []any                `json:"tools"`
	TopP             float64              `json:"top_p"`
	Truncation       string               `json:"truncation"`
	Usage            ResponseUsage        `json:"usage"`
	User             *string              `json:"user"`
	Metadata         map[string]any       `json:"metadata"`
}

// ResponseError represents an error in the response.
type ResponseError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// IncompleteDetail provides details about why a response is incomplete.
type IncompleteDetail struct {
	Reason string `json:"reason"`
}

// ResponseOutputItem represents an item in the output array.
// For type="message": ID, Status, Role, Content are used.
// For type="function_call": ID, Status, CallID, Name, Arguments are used.
// For type="reasoning": ID, Status, Summary are used.
// Arguments uses *string so function_call items always emit the field (even
// when empty) while message items omit it entirely.
type ResponseOutputItem struct {
	Type      string                `json:"type"`
	ID        string                `json:"id"`
	Status    string                `json:"status,omitempty"`
	Role      string                `json:"role,omitempty"`
	Content   []ResponseContentItem `json:"content,omitempty"`
	CallID    string                `json:"call_id,omitempty"`
	Name      string                `json:"name,omitempty"`
	Arguments *string               `json:"arguments,omitempty"`
	Summary   []ResponseSummaryPart `json:"summary,omitempty"`
}

// ResponseSummaryPart contains model-generated reasoning text.
type ResponseSummaryPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ResponseContentItem represents a content item within an output message.
type ResponseContentItem struct {
	Type        string   `json:"type"`
	Text        string   `json:"text"`
	Annotations []string `json:"annotations"`
}

// ResponseReasoning contains reasoning configuration, not generated text.
type ResponseReasoning struct {
	Effort  *string `json:"effort"`
	Summary *string `json:"summary"`
}

// ResponseTextFormat specifies the text format configuration.
type ResponseTextFormat struct {
	Format ResponseFormatType `json:"format"`
}

// ResponseFormatType specifies the format type.
type ResponseFormatType struct {
	Type        string   `json:"type"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Schema      *model.D `json:"schema,omitempty"`
	Strict      *bool    `json:"strict,omitempty"`
}

// ResponseUsage contains token usage information.
type ResponseUsage struct {
	InputTokens        int                 `json:"input_tokens"`
	InputTokensDetails InputTokensDetails  `json:"input_tokens_details"`
	OutputTokens       int                 `json:"output_tokens"`
	OutputTokenDetail  OutputTokensDetails `json:"output_tokens_details"`
	TotalTokens        int                 `json:"total_tokens"`
}

// InputTokensDetails provides breakdown of input tokens.
type InputTokensDetails struct {
	CachedTokens int `json:"cached_tokens"`
}

// OutputTokensDetails provides breakdown of output tokens.
type OutputTokensDetails struct {
	ReasoningTokens int `json:"reasoning_tokens"`
}

// =============================================================================
// Streaming event types

// ResponseStreamEvent represents a streaming event for the Responses API.
type ResponseStreamEvent struct {
	Type           string               `json:"type"`
	SequenceNumber int                  `json:"sequence_number"`
	Code           *string              `json:"code,omitempty"`
	Message        string               `json:"message,omitempty"`
	Param          *string              `json:"param,omitempty"`
	Response       *ResponseResponse    `json:"response,omitempty"`
	OutputIndex    *int                 `json:"output_index,omitempty"`
	ContentIndex   *int                 `json:"content_index,omitempty"`
	SummaryIndex   *int                 `json:"summary_index,omitempty"`
	ItemID         string               `json:"item_id,omitempty"`
	Item           *ResponseOutputItem  `json:"item,omitempty"`
	Part           *ResponseContentItem `json:"part,omitempty"`
	Delta          string               `json:"delta,omitempty"`
	Text           string               `json:"text,omitempty"`
	Arguments      string               `json:"arguments,omitempty"`
	Name           string               `json:"name,omitempty"`
}

// =============================================================================

// Response provides support to interact with an inference model.
// For text models, NSeqMax controls parallel sequence processing within a single
// model instance. For vision/audio models, NSeqMax creates multiple model
// instances in a pool for concurrent request handling.
func (krn *Kronk) Response(ctx context.Context, d model.D) (ResponseResponse, error) {
	request := d.ShallowClone()
	d, err := prepareResponseRequest(d, false)
	if err != nil {
		return ResponseResponse{}, fmt.Errorf("response: %w", err)
	}

	f := func(m *model.Model) (model.ChatResponse, error) {
		return m.Chat(ctx, d)
	}

	chatResp, err := nonStreaming(ctx, krn, f)
	if err != nil {
		return ResponseResponse{}, err
	}

	return toChatResponseToResponses(chatResp, request), nil
}

// ResponseStreaming provides streaming support for the Responses API.
// For text models, NSeqMax controls parallel sequence processing within a single
// model instance. For vision/audio models, NSeqMax creates multiple model
// instances in a pool for concurrent request handling.
func (krn *Kronk) ResponseStreaming(ctx context.Context, d model.D) (<-chan ResponseStreamEvent, error) {
	request := d.ShallowClone()
	d, err := prepareResponseRequest(d, true)
	if err != nil {
		return nil, fmt.Errorf("responses-streaming: %w", err)
	}

	f := func(m *model.Model) (<-chan model.ChatResponse, error) {
		return m.ChatStreaming(ctx, d)
	}

	ss := &streamState{
		responseID: "resp_" + uuid.New().String(),
		createdAt:  time.Now().Unix(),
		modelID:    krn.ModelID(),
		tools:      extractTools(request),
		params:     extractInputParams(request),
		d:          request,
	}

	p := streamProcessor[model.ChatResponse, ResponseStreamEvent]{
		Start:    ss.start,
		Process:  ss.process,
		Complete: ss.complete,
	}

	return streamingWith(ctx, krn, f, p, ss.errorEvent)
}

// ResponseStreamingHTTP provides http handler support for a responses call.
// For text models, NSeqMax controls parallel sequence processing within a single
// model instance. For vision/audio models, NSeqMax creates multiple model
// instances in a pool for concurrent request handling.
func (krn *Kronk) ResponseStreamingHTTP(ctx context.Context, w http.ResponseWriter, d model.D) (ResponseResponse, error) {
	var stream bool
	if streamReq, ok := d["stream"].(bool); ok {
		stream = streamReq
	}

	// -------------------------------------------------------------------------

	if !stream {
		resp, err := krn.Response(ctx, d)
		if err != nil {
			return ResponseResponse{}, fmt.Errorf("responses-streaming-http: response: %w", err)
		}

		data, err := json.Marshal(resp)
		if err != nil {
			return resp, fmt.Errorf("responses-streaming-http: marshal: %w", err)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write(data); err != nil {
			return resp, fmt.Errorf("responses-streaming-http: %w: write response: %w", ErrResponseCommitted, err)
		}

		return resp, nil
	}

	// -------------------------------------------------------------------------

	if !supportsResponseFlush(w) {
		return ResponseResponse{}, fmt.Errorf("responses-streaming-http: streaming not supported")
	}

	ch, err := krn.ResponseStreaming(ctx, d)
	if err != nil {
		return ResponseResponse{}, fmt.Errorf("responses-streaming-http: stream-response: %w", err)
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Transfer-Encoding", "chunked")
	w.WriteHeader(http.StatusOK)
	if err := http.NewResponseController(w).Flush(); err != nil {
		return ResponseResponse{}, fmt.Errorf("responses-streaming-http: %w: flush headers: %w", ErrResponseCommitted, err)
	}

	var lr ResponseResponse

	for event := range ch {
		if err := ctx.Err(); err != nil {
			return lr, fmt.Errorf("responses-streaming-http: %w: %w", ErrResponseCommitted, err)
		}

		data, err := json.Marshal(event)
		if err != nil {
			return lr, fmt.Errorf("responses-streaming-http: %w: marshal: %w", ErrResponseCommitted, err)
		}

		if err := writeAndFlush(w, fmt.Appendf(nil, "event: %s\ndata: %s\n\n", event.Type, data)); err != nil {
			return lr, fmt.Errorf("responses-streaming-http: %w: write event: %w", ErrResponseCommitted, err)
		}

		if event.Response != nil {
			lr = *event.Response
		}
	}

	return lr, nil
}

// =============================================================================

type streamState struct {
	responseID      string
	createdAt       int64
	modelID         string
	tools           []any
	params          inputParams
	d               model.D
	seq             int
	nextOutputIndex int
	msgOutputIndex  int
	msgID           string
	msgItemEmitted  bool
	fullText        strings.Builder
	fullReasoning   strings.Builder
	reasoningID     string
	reasoningIndex  int
	fcItems         []ResponseOutputItem
	fcIDs           []string
	fcOutputIndexes []int
	fcArgsAccum     []string
	toolCallsSeenID map[string]int
	lastChatResp    model.ChatResponse
	usage           *model.Usage
}

func (ss *streamState) errorEvent(err error) ResponseStreamEvent {
	event := ResponseStreamEvent{
		Type:           "error",
		SequenceNumber: ss.seq,
		Message:        err.Error(),
	}
	ss.seq++

	return event
}

func (ss *streamState) start() []ResponseStreamEvent {
	resp := ss.buildInProgressResponse()

	events := []ResponseStreamEvent{
		{
			Type:           "response.created",
			SequenceNumber: ss.seq,
			Response:       &resp,
		},
	}
	ss.seq++

	resp2 := ss.buildInProgressResponse()
	events = append(events, ResponseStreamEvent{
		Type:           "response.in_progress",
		SequenceNumber: ss.seq,
		Response:       &resp2,
	})
	ss.seq++

	return events
}

func (ss *streamState) process(chatResp model.ChatResponse) []ResponseStreamEvent {
	if len(chatResp.Choices) == 0 {
		ss.usage = chatResp.Usage
		return nil
	}
	ss.lastChatResp = chatResp

	choice := chatResp.Choices[0]

	var events []ResponseStreamEvent

	// When FinishReason is set, the text/reasoning content is duplicated from
	// previous chunks, so skip processing it. However, tool calls may only
	// arrive with the final response, so we must still process those.
	if choice.FinishReasonPtr == nil {
		if delta := choice.Delta.Reasoning; delta != "" {
			events = append(events, ss.handleReasoningDelta(delta)...)
		}

		if delta := choice.Delta.Content; delta != "" {
			events = append(events, ss.handleTextDelta(delta)...)
		}
	}

	if choice.Message != nil && len(choice.Message.ToolCalls) > 0 {
		events = append(events, ss.handleToolCalls(choice.Message.ToolCalls)...)
	}

	return events
}

func (ss *streamState) complete(lastResp model.ChatResponse) []ResponseStreamEvent {
	var events []ResponseStreamEvent
	if len(lastResp.Choices) > 0 {
		ss.lastChatResp = lastResp
	}
	if lastResp.Usage != nil {
		ss.usage = lastResp.Usage
	}
	ss.lastChatResp.Usage = ss.usage

	finalResp := toChatResponseToResponses(ss.lastChatResp, ss.d)
	finalResp.ID = ss.responseID
	finalResp.CreatedAt = ss.createdAt

	if ss.reasoningID != "" {
		events = append(events, ss.finalizeReasoningItem(finalResp.Status)...)
	}
	if ss.msgItemEmitted {
		events = append(events, ss.finalizeMessageItem(finalResp.Status)...)
	}
	events = append(events, ss.finalizeToolCalls(finalResp.Status)...)

	// Rebuild output items from streaming state so IDs and arguments
	// match what was already streamed to the client.
	output := make([]ResponseOutputItem, ss.nextOutputIndex)
	if ss.reasoningID != "" {
		output[ss.reasoningIndex] = ResponseOutputItem{
			Type: "reasoning", ID: ss.reasoningID, Status: finalResp.Status,
			Summary: []ResponseSummaryPart{{Type: "summary_text", Text: ss.fullReasoning.String()}},
		}
	}
	if ss.msgItemEmitted {
		output[ss.msgOutputIndex] = ResponseOutputItem{
			Type:   "message",
			ID:     ss.msgID,
			Status: finalResp.Status,
			Role:   model.RoleAssistant,
			Content: []ResponseContentItem{
				{Type: "output_text", Text: ss.fullText.String(), Annotations: []string{}},
			},
		}
	}
	for i, fcItem := range ss.fcItems {
		fcItem.Status = finalResp.Status
		a := ss.fcArgsAccum[i]
		fcItem.Arguments = &a
		output[ss.fcOutputIndexes[i]] = fcItem
	}
	finalResp.Output = output

	events = append(events, ResponseStreamEvent{
		Type:           "response." + finalResp.Status,
		SequenceNumber: ss.seq,
		Response:       &finalResp,
	})

	return events
}

func (ss *streamState) buildInProgressResponse() ResponseResponse {
	return ResponseResponse{
		ID:               ss.responseID,
		Object:           "response",
		CreatedAt:        ss.createdAt,
		Status:           "in_progress",
		Model:            ss.modelID,
		Output:           []ResponseOutputItem{},
		Instructions:     ss.params.Instructions,
		MaxOutputTokens:  ss.params.MaxOutputTokens,
		ParallelToolCall: ss.params.ParallelToolCalls,
		Reasoning:        ss.params.Reasoning,
		Store:            ss.params.Store,
		Temperature:      ss.params.Temperature,
		Text:             ss.params.Text,
		ToolChoice:       ss.params.ToolChoice,
		Tools:            ss.tools,
		TopP:             ss.params.TopP,
		Truncation:       ss.params.Truncation,
		Usage:            ResponseUsage{},
		User:             ss.params.User,
		Metadata:         ss.params.Metadata,
	}
}

func (ss *streamState) handleReasoningDelta(delta string) []ResponseStreamEvent {
	var events []ResponseStreamEvent
	if ss.reasoningID == "" {
		ss.reasoningID = "rs_" + uuid.New().String()
		ss.reasoningIndex = ss.nextOutputIndex
		ss.nextOutputIndex++
		events = append(events, ResponseStreamEvent{
			Type: "response.output_item.added", SequenceNumber: ss.seq,
			OutputIndex: new(ss.reasoningIndex),
			Item: &ResponseOutputItem{
				Type: "reasoning", ID: ss.reasoningID, Status: "in_progress",
				Summary: []ResponseSummaryPart{{Type: "summary_text", Text: ""}},
			},
		})
		ss.seq++
		events = append(events, ResponseStreamEvent{
			Type: "response.reasoning_summary_part.added", SequenceNumber: ss.seq,
			ItemID: ss.reasoningID, OutputIndex: new(ss.reasoningIndex), SummaryIndex: new(0),
			Part: &ResponseContentItem{Type: "summary_text", Text: ""},
		})
		ss.seq++
	}
	ss.fullReasoning.WriteString(delta)
	events = append(events, ResponseStreamEvent{
		Type:           "response.reasoning_summary_text.delta",
		SequenceNumber: ss.seq,
		ItemID:         ss.reasoningID,
		OutputIndex:    new(ss.reasoningIndex),
		SummaryIndex:   new(0),
		Delta:          delta,
	})
	ss.seq++
	return events
}

func (ss *streamState) finalizeReasoningItem(status string) []ResponseStreamEvent {
	events := []ResponseStreamEvent{
		{
			Type: "response.reasoning_summary_text.done", SequenceNumber: ss.seq,
			ItemID: ss.reasoningID, OutputIndex: new(ss.reasoningIndex), SummaryIndex: new(0),
			Text: ss.fullReasoning.String(),
		},
		{
			Type: "response.reasoning_summary_part.done", SequenceNumber: ss.seq + 1,
			ItemID: ss.reasoningID, OutputIndex: new(ss.reasoningIndex), SummaryIndex: new(0),
			Part: &ResponseContentItem{Type: "summary_text", Text: ss.fullReasoning.String()},
		},
		{
			Type: "response.output_item.done", SequenceNumber: ss.seq + 2,
			OutputIndex: new(ss.reasoningIndex),
			Item: &ResponseOutputItem{
				Type: "reasoning", ID: ss.reasoningID, Status: status,
				Summary: []ResponseSummaryPart{{Type: "summary_text", Text: ss.fullReasoning.String()}},
			},
		},
	}
	ss.seq += len(events)
	return events
}

func (ss *streamState) handleTextDelta(delta string) []ResponseStreamEvent {
	var events []ResponseStreamEvent

	if !ss.msgItemEmitted {
		events = append(events, ss.emitMessageItemAdded()...)
	}

	ss.fullText.WriteString(delta)
	outputIndex := ss.msgOutputIndex
	contentIndex := 0
	events = append(events, ResponseStreamEvent{
		Type:           "response.output_text.delta",
		SequenceNumber: ss.seq,
		ItemID:         ss.msgID,
		OutputIndex:    &outputIndex,
		ContentIndex:   &contentIndex,
		Delta:          delta,
	})
	ss.seq++

	return events
}

func (ss *streamState) emitMessageItemAdded() []ResponseStreamEvent {
	ss.msgID = "msg_" + uuid.New().String()
	ss.msgItemEmitted = true
	ss.msgOutputIndex = ss.nextOutputIndex
	ss.nextOutputIndex++

	outputItem := ResponseOutputItem{
		Type:   "message",
		ID:     ss.msgID,
		Status: "in_progress",
		Role:   model.RoleAssistant,
		Content: []ResponseContentItem{
			{Type: "output_text", Text: "", Annotations: []string{}},
		},
	}
	outputIndex := ss.msgOutputIndex
	contentIndex := 0

	events := []ResponseStreamEvent{
		{
			Type:           "response.output_item.added",
			SequenceNumber: ss.seq,
			OutputIndex:    &outputIndex,
			Item:           &outputItem,
		},
	}
	ss.seq++

	contentPart := ResponseContentItem{Type: "output_text", Text: "", Annotations: []string{}}
	events = append(events, ResponseStreamEvent{
		Type:           "response.content_part.added",
		SequenceNumber: ss.seq,
		ItemID:         ss.msgID,
		OutputIndex:    &outputIndex,
		ContentIndex:   &contentIndex,
		Part:           &contentPart,
	})
	ss.seq++

	return events
}

func (ss *streamState) handleToolCalls(toolCalls []model.ResponseToolCall) []ResponseStreamEvent {
	if ss.toolCallsSeenID == nil {
		ss.toolCallsSeenID = make(map[string]int)
	}

	var events []ResponseStreamEvent

	for _, tc := range toolCalls {
		idx, seen := ss.toolCallsSeenID[tc.ID]
		if !seen {
			idx = len(ss.fcItems)
			ss.toolCallsSeenID[tc.ID] = idx

			fcID := fmt.Sprintf("call_%s", uuid.New().String())
			ss.fcIDs = append(ss.fcIDs, fcID)
			ss.fcArgsAccum = append(ss.fcArgsAccum, "")
			ss.fcOutputIndexes = append(ss.fcOutputIndexes, ss.nextOutputIndex)
			ss.nextOutputIndex++

			emptyArgs := ""
			fcItem := ResponseOutputItem{
				Type:      "function_call",
				ID:        fcID,
				CallID:    tc.ID,
				Name:      tc.Function.Name,
				Status:    "in_progress",
				Arguments: &emptyArgs,
			}
			ss.fcItems = append(ss.fcItems, fcItem)

			outIdx := ss.fcOutputIndexes[idx]
			events = append(events, ResponseStreamEvent{
				Type:           "response.output_item.added",
				SequenceNumber: ss.seq,
				OutputIndex:    &outIdx,
				Item:           &fcItem,
			})
			ss.seq++
		}

		args, _ := json.Marshal(map[string]any(tc.Function.Arguments))
		argsDelta := string(args)

		ss.fcArgsAccum[idx] = argsDelta

		outIdx := ss.fcOutputIndexes[idx]
		events = append(events, ResponseStreamEvent{
			Type:           "response.function_call_arguments.delta",
			SequenceNumber: ss.seq,
			ItemID:         ss.fcIDs[idx],
			OutputIndex:    &outIdx,
			Delta:          argsDelta,
		})
		ss.seq++
	}

	return events
}

func (ss *streamState) finalizeMessageItem(status string) []ResponseStreamEvent {
	outputIndex := ss.msgOutputIndex
	contentIndex := 0
	events := []ResponseStreamEvent{
		{
			Type:           "response.output_text.done",
			SequenceNumber: ss.seq,
			ItemID:         ss.msgID,
			OutputIndex:    &outputIndex,
			ContentIndex:   &contentIndex,
			Text:           ss.fullText.String(),
		},
	}
	ss.seq++

	contentPart := ResponseContentItem{Type: "output_text", Text: ss.fullText.String(), Annotations: []string{}}
	events = append(events, ResponseStreamEvent{
		Type:           "response.content_part.done",
		SequenceNumber: ss.seq,
		ItemID:         ss.msgID,
		OutputIndex:    &outputIndex,
		ContentIndex:   &contentIndex,
		Part:           &contentPart,
	})
	ss.seq++

	outputItem := ResponseOutputItem{
		Type:   "message",
		ID:     ss.msgID,
		Status: status,
		Role:   model.RoleAssistant,
		Content: []ResponseContentItem{
			{Type: "output_text", Text: ss.fullText.String(), Annotations: []string{}},
		},
	}
	events = append(events, ResponseStreamEvent{
		Type:           "response.output_item.done",
		SequenceNumber: ss.seq,
		OutputIndex:    &outputIndex,
		Item:           &outputItem,
	})
	ss.seq++

	return events
}

func (ss *streamState) finalizeToolCalls(status string) []ResponseStreamEvent {
	var events []ResponseStreamEvent

	for i, fcItem := range ss.fcItems {
		outIdx := ss.fcOutputIndexes[i]

		events = append(events, ResponseStreamEvent{
			Type:           "response.function_call_arguments.done",
			SequenceNumber: ss.seq,
			ItemID:         ss.fcIDs[i],
			OutputIndex:    &outIdx,
			Name:           fcItem.Name,
			Arguments:      ss.fcArgsAccum[i],
		})
		ss.seq++

		fcItem.Status = status
		a := ss.fcArgsAccum[i]
		fcItem.Arguments = &a
		events = append(events, ResponseStreamEvent{
			Type:           "response.output_item.done",
			SequenceNumber: ss.seq,
			OutputIndex:    &outIdx,
			Item:           &fcItem,
		})
		ss.seq++
	}

	return events
}

// =============================================================================

func toChatResponseToResponses(chatResp model.ChatResponse, d model.D) ResponseResponse {
	now := time.Now().Unix()

	var outputText string
	var finishReason string
	var toolCalls []model.ResponseToolCall
	var reasoning string

	if len(chatResp.Choices) > 0 {
		choice := chatResp.Choices[0]
		msg := choice.Message
		if msg == nil && choice.Delta != nil {
			msg = choice.Delta
		}
		if msg != nil {
			outputText = msg.Content
			toolCalls = msg.ToolCalls
			reasoning = msg.Reasoning
		}
		if choice.FinishReasonPtr != nil {
			finishReason = *choice.FinishReasonPtr
		}
	}

	status := "completed"
	var respError *ResponseError
	var incompleteDetail *IncompleteDetail
	switch finishReason {
	case model.FinishReasonLength:
		status = "incomplete"
		incompleteDetail = &IncompleteDetail{Reason: "max_output_tokens"}

	case model.FinishReasonError:
		status = "failed"
		respError = &ResponseError{
			Code:    "error",
			Message: outputText,
		}
		outputText = ""
	}

	var completedAt *int64
	if status == "completed" {
		completedAt = &now
	}

	outputItems := buildOutputItems(outputText, toolCalls, status)

	if reasoning != "" {
		outputItems = append([]ResponseOutputItem{{
			Type: "reasoning", ID: "rs_" + uuid.New().String(), Status: status,
			Summary: []ResponseSummaryPart{{Type: "summary_text", Text: reasoning}},
		}}, outputItems...)
	}

	tools := extractTools(d)
	inputParams := extractInputParams(d)
	chatUsage := model.Usage{}
	if chatResp.Usage != nil {
		chatUsage = *chatResp.Usage
	}

	return ResponseResponse{
		ID:               "resp_" + chatResp.ID,
		Object:           "response",
		CreatedAt:        chatResp.Created,
		Status:           status,
		CompletedAt:      completedAt,
		Error:            respError,
		IncompleteDetail: incompleteDetail,
		Instructions:     inputParams.Instructions,
		MaxOutputTokens:  inputParams.MaxOutputTokens,
		Model:            chatResp.Model,
		Output:           outputItems,
		ParallelToolCall: inputParams.ParallelToolCalls,
		PrevResponseID:   nil,
		Reasoning:        inputParams.Reasoning,
		Store:            inputParams.Store,
		Temperature:      inputParams.Temperature,
		Text:             inputParams.Text,
		ToolChoice:       inputParams.ToolChoice,
		Tools:            tools,
		TopP:             inputParams.TopP,
		Truncation:       inputParams.Truncation,
		Usage: ResponseUsage{
			InputTokens: chatUsage.PromptTokens,
			InputTokensDetails: InputTokensDetails{
				CachedTokens: chatUsage.PromptTokensDetails.CachedTokens,
			},
			OutputTokens: chatUsage.CompletionTokens,
			OutputTokenDetail: OutputTokensDetails{
				ReasoningTokens: chatUsage.CompletionTokensDetails.ReasoningTokens,
			},
			TotalTokens: chatUsage.TotalTokens,
		},
		User:     inputParams.User,
		Metadata: inputParams.Metadata,
	}
}

func buildOutputItems(outputText string, toolCalls []model.ResponseToolCall, status string) []ResponseOutputItem {
	var outputItems []ResponseOutputItem

	// Keep any assistant text alongside tool calls, matching the
	// streaming path which emits both the message and function_call items.
	if outputText != "" || (status == "completed" && len(toolCalls) == 0) {
		outputItems = append(outputItems, ResponseOutputItem{
			Type:   "message",
			ID:     "msg_" + uuid.New().String(),
			Status: status,
			Role:   model.RoleAssistant,
			Content: []ResponseContentItem{
				{
					Type:        "output_text",
					Text:        outputText,
					Annotations: []string{},
				},
			},
		})
	}

	for _, tc := range toolCalls {
		// Marshal the underlying map directly to avoid the custom
		// MarshalJSON on ToolCallArguments which double-encodes
		// (wraps in an extra JSON string layer for Chat Completions).
		args, _ := json.Marshal(map[string]any(tc.Function.Arguments))

		argsStr := string(args)
		outputItems = append(outputItems, ResponseOutputItem{
			Type:      "function_call",
			ID:        fmt.Sprintf("call_%s", uuid.New().String()),
			CallID:    tc.ID,
			Name:      tc.Function.Name,
			Arguments: &argsStr,
			Status:    status,
		})
	}

	return outputItems
}

// =============================================================================

type inputParams struct {
	Temperature       float64
	TopP              float64
	ToolChoice        any
	Truncation        string
	MaxOutputTokens   *int
	ParallelToolCalls bool
	Store             bool
	Instructions      *string
	Text              ResponseTextFormat
	Reasoning         ResponseReasoning
	User              *string
	Metadata          map[string]any
}

func extractInputParams(d model.D) inputParams {
	params := inputParams{
		Temperature:       1.0,
		TopP:              1.0,
		ToolChoice:        "auto",
		Truncation:        "disabled",
		ParallelToolCalls: true,
		Store:             true,
		Text:              responseTextFormat(d),
		Metadata:          map[string]any{},
	}

	if v, ok := responseNumber(d["temperature"]); ok {
		params.Temperature = v
	}

	if v, ok := responseNumber(d["top_p"]); ok {
		params.TopP = v
	}

	if value, ok := d["tool_choice"]; ok {
		params.ToolChoice = responsesToolChoice(value)
	}

	if v, ok := d["truncation"].(string); ok {
		params.Truncation = v
	}

	maxTokens := d["max_output_tokens"]
	if maxTokens == nil {
		maxTokens = d["max_tokens"]
	}
	if v, ok := responseNumber(maxTokens); ok {
		params.MaxOutputTokens = new(int(v))
	}

	if v, ok := d["parallel_tool_calls"].(bool); ok {
		params.ParallelToolCalls = v
	}

	if v, ok := d["store"].(bool); ok {
		params.Store = v
	}

	if v, ok := d["instructions"].(string); ok {
		params.Instructions = &v
	}
	if v, ok := d["user"].(string); ok {
		params.User = &v
	}
	if metadata, ok := responseObject(d["metadata"]); ok {
		params.Metadata = metadata
	}
	reasoning, _ := responseObject(d["reasoning"])
	effort := reasoning["effort"]
	if legacy, exists := d["reasoning_effort"]; exists {
		effort = legacy
	}
	if v, ok := effort.(string); ok {
		params.Reasoning.Effort = &v
	}
	if v, ok := reasoning["summary"].(string); ok {
		params.Reasoning.Summary = &v
	}

	return params
}

func responseNumber(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		n, err := v.Float64()
		return n, err == nil
	case string:
		n, err := strconv.ParseFloat(v, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func responseObject(value any) (model.D, bool) {
	switch v := value.(type) {
	case model.D:
		return v, v != nil
	case map[string]any:
		return model.D(v), v != nil
	default:
		return nil, false
	}
}

func responseTextFormat(d model.D) ResponseTextFormat {
	format := ResponseFormatType{Type: "text"}
	grammar, _ := d["grammar"].(string)
	var schema model.D
	var config model.D
	switch {
	case d["json_schema"] != nil:
		schema, _ = responseObject(d["json_schema"])
		config = model.D{"type": "json_schema"}
	case grammar != "":
		return ResponseTextFormat{Format: format}
	case d["response_format"] != nil:
		config, _ = responseObject(d["response_format"])
		if config["type"] == "json_schema" {
			wrapper, exists := config["json_schema"]
			if !exists {
				wrapper = model.D{"schema": config["schema"]}
			}
			config, _ = responseObject(wrapper)
			schema, _ = responseObject(config["schema"])
			if schema == nil {
				schema = config
			}
			config = config.ShallowClone()
			config["type"] = "json_schema"
		}
	default:
		text, _ := responseObject(d["text"])
		config, _ = responseObject(text["format"])
		schema, _ = responseObject(config["schema"])
	}
	if typ, ok := config["type"].(string); ok && typ != "" {
		format.Type = typ
	}
	if format.Type == "json_schema" {
		format.Name, _ = config["name"].(string)
		if format.Name == "" {
			format.Name = "response"
		}
		format.Description, _ = config["description"].(string)
		format.Schema = &schema
		if strict, ok := config["strict"].(bool); ok {
			format.Strict = &strict
		}
	}
	return ResponseTextFormat{Format: format}
}

func responsesToolChoice(value any) any {
	choice, ok := responseObject(value)
	if !ok || choice["type"] != "function" {
		return value
	}
	function, ok := responseObject(choice["function"])
	if !ok {
		return value
	}
	name, _ := function["name"].(string)
	if name == "" {
		return value
	}
	return model.D{"type": "function", "name": name}
}

func extractTools(d model.D) []any {
	toolsVal, exists := d["tools"]
	if !exists {
		return []any{}
	}

	tools, ok := toolsVal.([]model.D)
	if !ok {
		return []any{}
	}

	result := make([]any, len(tools))
	for i, t := range tools {
		result[i] = t
		if function, ok := responseObject(t["function"]); ok && t["type"] == "function" {
			flat := function.ShallowClone()
			flat["type"] = "function"
			result[i] = flat
		}
	}

	return result
}

func prepareResponseRequest(d model.D, stream bool) (model.D, error) {
	d, err := convertInputToMessages(d.ShallowClone())
	if err != nil {
		return nil, err
	}

	if err := model.ValidateChatRequest(d); err != nil {
		return nil, err
	}

	// Responses always reports usage, but the model only emits a usage
	// chunk for streams that request it.
	if stream {
		d["stream_options"] = model.D{"include_usage": true}
	}

	return d, nil
}

func convertInputToMessages(d model.D) (model.D, error) {
	if containsUnsupportedFileInput(d["input"]) || containsUnsupportedFileInput(d["messages"]) {
		return nil, fmt.Errorf("convert-input-to-messages: %w", model.ErrFileInputsUnsupported)
	}
	if err := normalizeResponsesControls(d); err != nil {
		return nil, fmt.Errorf("convert-input-to-messages: %w", err)
	}

	if maxTokens, exists := d["max_output_tokens"]; exists {
		d["max_tokens"] = maxTokens
	}

	if _, hasMessages := d["messages"]; !hasMessages {
		input, hasInput := d["input"]
		if !hasInput {
			return d, nil
		}

		messages, err := inputToMessages(input)
		if err != nil {
			return nil, fmt.Errorf("convert-input-to-messages: %w", err)
		}

		d["messages"] = messages
		delete(d, "input")
	}

	if err := normalizeResponsesItems(d); err != nil {
		return nil, fmt.Errorf("convert-input-to-messages: %w", err)
	}
	normalizeResponsesContent(d)
	normalizeTools(d)
	if err := normalizeResponsesToolChoice(d); err != nil {
		return nil, fmt.Errorf("convert-input-to-messages: %w", err)
	}
	injectInstructions(d)

	return d, nil
}

func normalizeResponsesControls(d model.D) error {
	if value, exists := d["text"]; exists {
		text, ok := responseObject(value)
		if !ok {
			return fmt.Errorf("%w: text must be an object", model.ErrInvalidRequest)
		}
		if value, exists := text["format"]; exists {
			format, ok := responseObject(value)
			if !ok {
				return fmt.Errorf("%w: text.format must be an object", model.ErrInvalidRequest)
			}
			typ, _ := format["type"].(string)
			switch typ {
			case "text", "json_object":
			case "json_schema":
				name, _ := format["name"].(string)
				if name == "" {
					return fmt.Errorf("%w: text.format.name is required", model.ErrInvalidRequest)
				}
				if description, exists := format["description"]; exists {
					if _, ok := description.(string); !ok {
						return fmt.Errorf("%w: text.format.description must be a string", model.ErrInvalidRequest)
					}
				}
				if _, ok := responseObject(format["schema"]); !ok {
					return fmt.Errorf("%w: text.format.schema must be an object", model.ErrInvalidRequest)
				}
				if strict, exists := format["strict"]; exists && strict != nil {
					if _, ok := strict.(bool); !ok {
						return fmt.Errorf("%w: text.format.strict must be a boolean", model.ErrInvalidRequest)
					}
				}
			default:
				return fmt.Errorf("%w: unsupported text.format.type %q", model.ErrInvalidRequest, typ)
			}
			if _, exists := d["response_format"]; !exists {
				rf := format.ShallowClone()
				if typ == "json_schema" {
					delete(rf, "type")
					rf = model.D{"type": typ, "json_schema": rf}
				}
				d["response_format"] = rf
			}
		}
	}
	if value, exists := d["reasoning"]; exists && value != nil {
		reasoning, ok := responseObject(value)
		if !ok {
			return fmt.Errorf("%w: reasoning must be an object", model.ErrInvalidRequest)
		}
		if effort, exists := reasoning["effort"]; exists && effort != nil {
			if _, ok := effort.(string); !ok {
				return fmt.Errorf("%w: reasoning.effort must be a string", model.ErrInvalidRequest)
			}
			if _, exists := d["reasoning_effort"]; !exists {
				d["reasoning_effort"] = effort
			}
		}
		if summary, exists := reasoning["summary"]; exists && summary != nil {
			switch summary {
			case "auto", "concise", "detailed":
			default:
				return fmt.Errorf("%w: unsupported reasoning.summary", model.ErrInvalidRequest)
			}
		}
	}
	return nil
}

func containsUnsupportedFileInput(v any) bool {
	switch value := v.(type) {
	case model.D:
		switch value["type"] {
		case "file", "input_file":
			return true
		}
		return containsUnsupportedFileInput(value["content"]) || containsUnsupportedFileInput(value["output"])

	case map[string]any:
		switch value["type"] {
		case "file", "input_file":
			return true
		}
		return containsUnsupportedFileInput(value["content"]) || containsUnsupportedFileInput(value["output"])

	case []model.D:
		for _, item := range value {
			if containsUnsupportedFileInput(item) {
				return true
			}
		}

	case []map[string]any:
		for _, item := range value {
			if containsUnsupportedFileInput(item) {
				return true
			}
		}

	case []any:
		if slices.ContainsFunc(value, containsUnsupportedFileInput) {
			return true
		}
	}

	return false
}

// normalizeResponsesItems converts Open Responses item types (function_call,
// function_call_output) in the messages array to Chat Completions messages.
// Consecutive function_call items are grouped into a single assistant message
// with multiple tool_calls.
func normalizeResponsesItems(d model.D) error {
	messages, ok := d["messages"].([]model.D)
	if !ok {
		return nil
	}

	var result []model.D
	var modified bool

	for i := 0; i < len(messages); i++ {
		msg := messages[i]
		typ, _ := msg["type"].(string)

		switch typ {
		case "reasoning":
			// Generated reasoning is output metadata, not a chat message.
			modified = true
			continue

		case "function_call":
			modified = true

			// Group consecutive function_call items into one assistant
			// message with multiple tool_calls.
			var toolCalls []model.D
			for i < len(messages) {
				fc := messages[i]
				ft, _ := fc["type"].(string)
				if ft != "function_call" {
					break
				}

				callID, _ := fc["call_id"].(string)
				name, _ := fc["name"].(string)
				args, _ := fc["arguments"].(string)

				toolCalls = append(toolCalls, model.D{
					"id":   callID,
					"type": "function",
					"function": model.D{
						"name":      name,
						"arguments": args,
					},
				})
				i++
			}
			i-- // outer loop will increment

			result = append(result, model.D{
				"role":       "assistant",
				"tool_calls": toolCalls,
			})

		case "function_call_output":
			modified = true

			callID, _ := msg["call_id"].(string)
			output, err := functionCallOutput(msg["output"])
			if err != nil {
				return fmt.Errorf("function_call_output[%d]: %w", i, err)
			}

			result = append(result, model.D{
				"role":         "tool",
				"tool_call_id": callID,
				"content":      output,
			})

		default:
			result = append(result, msg)
		}
	}

	if modified {
		d["messages"] = result
	}

	return nil
}

// functionCallOutput puts native Go content lists in the same form as
// decoded JSON before normalizeResponsesContent converts the parts.
func functionCallOutput(output any) (any, error) {
	switch v := output.(type) {
	case string, []model.D:
		return v, nil
	case []map[string]any:
		parts := make([]model.D, len(v))
		for i, part := range v {
			parts[i] = part
		}
		return parts, nil
	case []any:
		parts := make([]model.D, len(v))
		for i, part := range v {
			obj, ok := responseObject(part)
			if !ok {
				return nil, fmt.Errorf("%w: output[%d] must be an object", model.ErrInvalidRequest, i)
			}
			parts[i] = obj
		}
		return parts, nil
	default:
		return nil, fmt.Errorf("%w: output must be a string or a list of content parts", model.ErrInvalidRequest)
	}
}

// normalizeResponsesContent converts Responses API content types to Chat
// Completions format within existing messages. This handles clients that send
// "messages" with Responses API content parts (e.g. "input_text" instead of
// "text", or "output_text" from previous assistant turns).
func normalizeResponsesContent(d model.D) {
	messages, ok := d["messages"].([]model.D)
	if !ok {
		return
	}

	for i, msg := range messages {
		content, ok := msg["content"].([]model.D)
		if !ok {
			continue
		}

		var modified bool
		for j, part := range content {
			typ, _ := part["type"].(string)

			switch typ {
			case "input_text", "output_text":
				if !modified {
					newContent := make([]model.D, len(content))
					copy(newContent, content)
					content = newContent
					modified = true
				}
				content[j] = model.D{
					"type": "text",
					"text": part["text"],
				}

			case "input_image":
				if !modified {
					newContent := make([]model.D, len(content))
					copy(newContent, content)
					content = newContent
					modified = true
				}
				content[j] = model.D{
					"type": "image_url",
					"image_url": model.D{
						"url": part["image_url"],
					},
				}
			}
		}

		if modified {
			newMsg := msg.ShallowClone()
			newMsg["content"] = content
			messages[i] = newMsg
		}
	}
}

// normalizeTools converts Open Responses tool definitions to Chat Completions
// format. Open Responses uses a flat structure with name/description/parameters
// at the top level, while Chat Completions nests them under a "function" key.
func normalizeTools(d model.D) {
	tools, ok := d["tools"].([]model.D)
	if !ok {
		return
	}

	var modified bool
	for i, tool := range tools {
		if tool["type"] != "function" {
			continue
		}

		// Already in Chat Completions format.
		if _, hasFunc := tool["function"]; hasFunc {
			continue
		}

		// Flat Open Responses format: wrap name/description/parameters
		// into a "function" sub-object.
		name, _ := tool["name"].(string)
		if name == "" {
			continue
		}

		if !modified {
			newTools := make([]model.D, len(tools))
			copy(newTools, tools)
			tools = newTools
			modified = true
		}

		fn := model.D{
			"name": name,
		}

		if desc, ok := tool["description"].(string); ok {
			fn["description"] = desc
		}

		if params, ok := tool["parameters"]; ok {
			fn["parameters"] = params
		}

		if strict, ok := tool["strict"]; ok {
			fn["strict"] = strict
		}

		tools[i] = model.D{
			"type":     "function",
			"function": fn,
		}
	}

	if modified {
		d["tools"] = tools
	}
}

// normalizeResponsesToolChoice converts the Responses forced-function shape
// to the Chat Completions shape used internally by model validation and prompt
// rendering. String modes have the same representation on both APIs.
func normalizeResponsesToolChoice(d model.D) error {
	value, exists := d["tool_choice"]
	if !exists {
		return nil
	}

	if _, ok := value.(string); ok {
		return nil
	}

	var choice model.D
	switch value := value.(type) {
	case model.D:
		choice = value
	case map[string]any:
		choice = model.D(value)
	default:
		return fmt.Errorf("%w: tool_choice must be a string or function object", model.ErrInvalidRequest)
	}

	if choice["type"] != "function" {
		return fmt.Errorf("%w: tool_choice type must be %q", model.ErrInvalidRequest, "function")
	}
	name, _ := choice["name"].(string)
	if name == "" {
		return fmt.Errorf("%w: tool_choice function name is required", model.ErrInvalidRequest)
	}
	if _, exists := choice["function"]; exists {
		return fmt.Errorf("%w: Responses tool_choice must use a top-level function name", model.ErrInvalidRequest)
	}

	d["tool_choice"] = model.D{
		"type":     "function",
		"function": model.D{"name": name},
	}
	return nil
}

// injectInstructions converts the Responses API "instructions" field into a
// system message prepended to the messages slice.
func injectInstructions(d model.D) {
	instructions, ok := d["instructions"].(string)
	if !ok || instructions == "" {
		return
	}

	messages, ok := d["messages"].([]model.D)
	if !ok {
		return
	}

	systemMsg := model.D{
		"role":    "system",
		"content": instructions,
	}

	d["messages"] = append([]model.D{systemMsg}, messages...)
	delete(d, "instructions")
}

func inputToMessages(input any) ([]model.D, error) {
	inputItems, ok := input.([]any)
	if !ok {
		if str, ok := input.(string); ok {
			return []model.D{
				{"role": "user", "content": str},
			}, nil
		}
		if docs, ok := input.([]model.D); ok {
			return docs, nil
		}
		return nil, model.ErrMessagesInvalid
	}

	if len(inputItems) == 0 {
		return nil, nil
	}

	firstItem, ok := inputItems[0].(map[string]any)
	if !ok {
		firstDoc, ok := inputItems[0].(model.D)
		switch ok {
		case true:
			firstItem = firstDoc
		case false:
			return nil, model.ErrMessagesInvalid
		}
	}

	_, hasRole := firstItem["role"]
	typ, _ := firstItem["type"].(string)
	if hasRole || typ == "message" || typ == "reasoning" || typ == "function_call" || typ == "function_call_output" {
		var messages []model.D
		for _, item := range inputItems {
			switch v := item.(type) {
			case map[string]any:
				messages = append(messages, model.MapToModelD(v))
			case model.D:
				messages = append(messages, model.MapToModelD(v))
			default:
				return nil, model.ErrMessagesInvalid
			}
		}
		return messages, nil
	}

	var content []model.D
	for _, item := range inputItems {
		var itemMap map[string]any

		switch v := item.(type) {
		case map[string]any:
			itemMap = v
		case model.D:
			itemMap = v
		default:
			continue
		}

		switch itemMap["type"] {
		case "input_text":
			content = append(content, model.D{
				"type": "text",
				"text": itemMap["text"],
			})
		case "input_image":
			content = append(content, model.D{
				"type": "image_url",
				"image_url": model.D{
					"url": itemMap["image_url"],
				},
			})
		}
	}

	return []model.D{
		{"role": "user", "content": content},
	}, nil
}
