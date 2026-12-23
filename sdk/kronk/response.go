package kronk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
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

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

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
