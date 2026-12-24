package kronk

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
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

// Response returns a complete Responses API result using the same NSeqMax
// sequence slots as Chat.
func (krn *Kronk) Response(ctx context.Context, d model.D) (ResponseResponse, error) {
	request := responseRequest(d)
	d, err := prepareResponseRequest(request, false)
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

	return toChatResponseToResponses(chatResp, krn.responseEcho(request)), nil
}

// ResponseStreaming streams Responses API events using the same NSeqMax
// sequence slots as Chat. Drain the channel to close or cancel ctx if you
// stop reading early. For immediate slot reuse, wait for the channel to close
// after cancellation; admission is held until model cleanup finishes.
//
// A response ends with response.completed, response.incomplete, or
// response.failed (generation failed or no finish reason; see Response.Error).
// Forwarding failures may instead emit an error event with a top-level Message.
// Closure without a terminal event means the stream was interrupted.
func (krn *Kronk) ResponseStreaming(ctx context.Context, d model.D) (<-chan ResponseStreamEvent, error) {
	request := responseRequest(d)
	d, err := prepareResponseRequest(request, true)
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
		d:          krn.responseEcho(request),
	}

	return ss.stream(ctx, krn, f)
}

// ResponseStreamingHTTP writes a Responses API result as JSON or server-sent
// events. It shares the model's NSeqMax sequence slots with Chat.
// A response.failed event carries a generation failure in response.error and
// is a valid result, not an HTTP error. A forwarding failure may send an error
// event with a top-level message. That event or EOF before a terminal event
// returns an error wrapping ErrResponseCommitted; the stream was interrupted.
func (krn *Kronk) ResponseStreamingHTTP(ctx context.Context, w http.ResponseWriter, d model.D) (ResponseResponse, error) {
	if !streamRequested(d) {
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

	return writeResponseStream(ctx, w, ch)
}

func writeResponseStream(ctx context.Context, w http.ResponseWriter, ch <-chan ResponseStreamEvent) (ResponseResponse, error) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Transfer-Encoding", "chunked")
	w.WriteHeader(http.StatusOK)
	if err := http.NewResponseController(w).Flush(); err != nil {
		return ResponseResponse{}, fmt.Errorf("responses-streaming-http: %w: flush headers: %w", ErrResponseCommitted, err)
	}

	var lr ResponseResponse
	var frame sseFrame

	for {
		var event ResponseStreamEvent
		var ok bool
		select {
		case <-ctx.Done():
		case event, ok = <-ch:
		}
		if err := ctx.Err(); err != nil {
			return lr, fmt.Errorf("responses-streaming-http: %w: %w", ErrResponseCommitted, err)
		}
		if !ok {
			return lr, fmt.Errorf("responses-streaming-http: %w: missing terminal event: %w", ErrResponseCommitted, io.ErrUnexpectedEOF)
		}

		data, err := json.Marshal(event)
		if err != nil {
			return lr, fmt.Errorf("responses-streaming-http: %w: marshal: %w", ErrResponseCommitted, err)
		}

		if err := frame.write(w, event.Type, data); err != nil {
			return lr, fmt.Errorf("responses-streaming-http: %w: write event: %w", ErrResponseCommitted, err)
		}

		if event.Response != nil {
			lr = *event.Response
		}
		switch event.Type {
		case "response.completed", "response.incomplete", "response.failed":
			if event.Response != nil {
				// The forwarder emits the terminal last, after model EOF. Wait
				// for permit release without undoing a successful delivery.
				for range ch {
				}
				return lr, nil
			}
		case "error":
			return lr, fmt.Errorf("responses-streaming-http: %w: forwarding: %s", ErrResponseCommitted, event.Message)
		}
	}
}

// =============================================================================

func toChatResponseToResponses(chatResp model.ChatResponse, d model.D) ResponseResponse {
	var choice model.Choice
	if len(chatResp.Choices) > 0 {
		choice = chatResp.Choices[0]
	}

	msg := responseMessage(choice)
	resp := responseMetadata(d)
	resp.ID = "resp_" + chatResp.ID
	resp.CreatedAt = chatResp.Created
	resp.Model = chatResp.Model
	resp.Usage = responseUsage(chatResp.Usage)
	resp.finish(choice.FinishReason(), msg.Content)
	if resp.Error != nil {
		msg.Content = ""
	}
	resp.Output = buildOutputItems(msg.Content, msg.Reasoning, chatResp.AnswerBeforeReasoning(), msg.ToolCalls, resp.Status)
	return resp
}

func responseMessage(choice model.Choice) model.ResponseMessage {
	if choice.Message != nil {
		return *choice.Message
	}
	if choice.Delta != nil {
		return *choice.Delta
	}
	return model.ResponseMessage{}
}

func responseMetadata(d model.D) ResponseResponse {
	inputParams := extractInputParams(d)
	return ResponseResponse{
		Object:           "response",
		Instructions:     inputParams.Instructions,
		MaxOutputTokens:  inputParams.MaxOutputTokens,
		ParallelToolCall: inputParams.ParallelToolCalls,
		Reasoning:        inputParams.Reasoning,
		Store:            inputParams.Store,
		Temperature:      inputParams.Temperature,
		Text:             inputParams.Text,
		ToolChoice:       inputParams.ToolChoice,
		Tools:            extractTools(d),
		TopP:             inputParams.TopP,
		Truncation:       inputParams.Truncation,
		User:             inputParams.User,
		Metadata:         inputParams.Metadata,
	}
}

func responseUsage(usage *model.Usage) ResponseUsage {
	if usage == nil {
		return ResponseUsage{}
	}
	return ResponseUsage{
		InputTokens:        usage.PromptTokens,
		InputTokensDetails: InputTokensDetails{CachedTokens: usage.PromptTokensDetails.CachedTokens},
		OutputTokens:       usage.CompletionTokens,
		OutputTokenDetail:  OutputTokensDetails{ReasoningTokens: usage.CompletionTokensDetails.ReasoningTokens},
		TotalTokens:        usage.TotalTokens,
	}
}

func (r *ResponseResponse) finish(reason, text string) {
	switch reason {
	case model.FinishReasonLength:
		r.Status = "incomplete"
		r.IncompleteDetail = &IncompleteDetail{Reason: "max_output_tokens"}
	case model.FinishReasonError:
		r.Status = "failed"
		r.Error = &ResponseError{Code: "error", Message: text}
	default:
		r.Status = "completed"
		r.CompletedAt = new(time.Now().Unix())
	}
}

func buildOutputItems(outputText, reasoning string, answerFirst bool, toolCalls []model.ResponseToolCall, status string) []ResponseOutputItem {
	outputItems := []ResponseOutputItem{}
	if reasoning != "" {
		outputItems = append(outputItems, ResponseOutputItem{
			Type: "reasoning", ID: "rs_" + uuid.New().String(), Status: status,
			Summary: []ResponseSummaryPart{{Type: "summary_text", Text: reasoning}},
		})
	}

	// Keep any assistant text alongside tool calls, matching the
	// streaming path which emits both the message and function_call items.
	if outputText != "" {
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

	// Match the first output indexes published by streaming generation.
	if answerFirst && len(outputItems) == 2 {
		outputItems[0], outputItems[1] = outputItems[1], outputItems[0]
	}

	for _, tc := range toolCalls {
		outputItems = append(outputItems, responseFunctionCall(tc, status))
	}

	return outputItems
}

func responseFunctionCall(tc model.ResponseToolCall, status string) ResponseOutputItem {
	// Generation validates these maps before publication. Encode the object
	// directly, without Chat's extra JSON string layer.
	args := "{}"
	if tc.Function.Arguments != nil {
		data, _ := json.Marshal(map[string]any(tc.Function.Arguments))
		args = string(data)
	}

	return ResponseOutputItem{
		Type:      "function_call",
		ID:        "call_" + uuid.New().String(),
		CallID:    tc.ID,
		Name:      tc.Function.Name,
		Arguments: &args,
		Status:    status,
	}
}
