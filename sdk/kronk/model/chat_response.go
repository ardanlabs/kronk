package model

import (
	"encoding/json"
	"time"
)

type ResponseToolCallFunction struct {
	Name      string            `json:"name"`
	Arguments ToolCallArguments `json:"arguments"`
}

type ResponseToolCall struct {
	ID       string                   `json:"id"`
	Index    int                      `json:"-"`
	Type     string                   `json:"type"`
	Function ResponseToolCallFunction `json:"function"`
	Status   int                      `json:"status,omitempty"`
	Raw      string                   `json:"raw,omitempty"`
	Error    string                   `json:"error,omitempty"`
}

// ResponseToolCallDeltaFunction represents an incremental function-call delta.
type ResponseToolCallDeltaFunction struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments"`
}

// ResponseToolCallDelta represents an incremental OpenAI tool-call delta.
type ResponseToolCallDelta struct {
	ID       string                        `json:"id,omitempty"`
	Index    int                           `json:"index"`
	Type     string                        `json:"type,omitempty"`
	Function ResponseToolCallDeltaFunction `json:"function"`
}

// ResponseMessage represents a single message in a response.
type ResponseMessage struct {
	Role           string                  `json:"role,omitempty"`
	Content        string                  `json:"content"`
	Reasoning      string                  `json:"reasoning_content,omitempty"`
	ToolCalls      []ResponseToolCall      `json:"tool_calls,omitempty"`
	ToolCallDeltas []ResponseToolCallDelta `json:"-"`
}

// MarshalJSON emits incremental and completed tool calls through the same
// OpenAI-compatible tool_calls wire field.
func (m ResponseMessage) MarshalJSON() ([]byte, error) {
	type responseMessage struct {
		Role      string `json:"role,omitempty"`
		Content   string `json:"content"`
		Reasoning string `json:"reasoning_content,omitempty"`
		ToolCalls any    `json:"tool_calls,omitempty"`
	}

	var toolCalls any
	switch {
	case len(m.ToolCallDeltas) > 0:
		toolCalls = m.ToolCallDeltas
	case len(m.ToolCalls) > 0:
		toolCalls = m.ToolCalls
	}

	return json.Marshal(responseMessage{
		Role:      m.Role,
		Content:   m.Content,
		Reasoning: m.Reasoning,
		ToolCalls: toolCalls,
	})
}

// Choice represents a single choice in a response.
type Choice struct {
	Index           int              `json:"index"`
	Message         *ResponseMessage `json:"message,omitempty"`
	Delta           *ResponseMessage `json:"delta,omitempty"`
	Logprobs        *Logprobs        `json:"logprobs,omitempty"`
	FinishReasonPtr *string          `json:"finish_reason"`
}

// FinishReason return the finish reason as an empty
// string if it is nil.
func (c Choice) FinishReason() string {
	if c.FinishReasonPtr == nil {
		return ""
	}
	return *c.FinishReasonPtr
}

// Usage provides token usage information for a chat completion request.
//
// CompletionTokens includes all generated tokens, including reasoning tokens.
// CompletionTokensDetails provides the reasoning-token subset.
// TotalTokens is the sum of PromptTokens and CompletionTokens.
//
// DraftAcceptanceRate is the ratio of accepted drafts to total drafts
// across the spec rounds that actually ran. It is "quality per round"
// and says nothing about how much of the request used speculation.
// DraftCoverage is the complementary "how much" metric: the fraction
// of emitted output positions produced through speculation. Together
// they distinguish "MTP ran the whole request at 94%" from "MTP ran
// for 4 rounds at 94% then was disabled and the rest was target-only"
// — the second case shows high DraftAcceptanceRate but low
// DraftCoverage. DraftDisableReason explains the latter case
// ("imc-hit", "mirror-error", or empty if MTP was never disabled).
type Usage struct {
	PromptTokens            int                     `json:"prompt_tokens"`
	PromptTokensDetails     PromptTokensDetails     `json:"prompt_tokens_details"`
	CompletionTokens        int                     `json:"completion_tokens"`
	CompletionTokensDetails CompletionTokensDetails `json:"completion_tokens_details"`
	TotalTokens             int                     `json:"total_tokens"`
	TokensPerSecond         float64                 `json:"tokens_per_second"`
	TimeToFirstTokenMS      float64                 `json:"time_to_first_token_ms"`
	DraftTokens             int                     `json:"draft_tokens,omitempty"`
	DraftAcceptedTokens     int                     `json:"draft_accepted_tokens,omitempty"`
	DraftAcceptanceRate     float64                 `json:"draft_acceptance_rate,omitempty"`
	DraftCoverage           float64                 `json:"draft_coverage,omitempty"`
	DraftDisableReason      string                  `json:"draft_disable_reason,omitempty"`
}

// PromptTokensDetails provides a breakdown of prompt tokens.
type PromptTokensDetails struct {
	CachedTokens int `json:"cached_tokens"`
}

// CompletionTokensDetails provides a breakdown of completion tokens.
type CompletionTokensDetails struct {
	ReasoningTokens int `json:"reasoning_tokens"`
}

// TopLogprob represents a single token with its log probability.
type TopLogprob struct {
	Token   string  `json:"token"`
	Logprob float32 `json:"logprob"`
	Bytes   []byte  `json:"bytes,omitempty"`
}

// ContentLogprob represents log probability information for a single token.
type ContentLogprob struct {
	Token       string       `json:"token"`
	Logprob     float32      `json:"logprob"`
	Bytes       []byte       `json:"bytes,omitempty"`
	TopLogprobs []TopLogprob `json:"top_logprobs,omitempty"`
}

// Logprobs contains log probability information for the response.
type Logprobs struct {
	Content []ContentLogprob `json:"content,omitempty"`
}

// ChatResponse represents output for inference models.
type ChatResponse struct {
	ID                string   `json:"id"`
	Object            string   `json:"object"`
	Created           int64    `json:"created"`
	Model             string   `json:"model"`
	SystemFingerprint string   `json:"system_fingerprint"`
	Choices           []Choice `json:"choices"`
	Usage             *Usage   `json:"usage,omitempty"`
	internal          internalChatResponse
}

type internalChatResponse struct {
	cause                 error
	answerBeforeReasoning bool
}

// AnswerBeforeReasoning reports whether answer text preceded the first
// reasoning text in this completed generation. Chat JSON groups both fields
// by channel and does not encode their order.
func (r ChatResponse) AnswerBeforeReasoning() bool {
	return r.internal.answerBeforeReasoning
}

func chatResponseDelta(id string, object string, model string, index int, content string, reasoning bool, logprob *ContentLogprob) ChatResponse {
	var logprobs *Logprobs
	if logprob != nil {
		logprobs = &Logprobs{Content: []ContentLogprob{*logprob}}
	}

	return ChatResponse{
		ID:                id,
		Object:            object,
		Created:           time.Now().Unix(),
		Model:             model,
		SystemFingerprint: "fp_kronk",
		Choices: []Choice{
			{
				Index: index,
				Delta: &ResponseMessage{
					Role:      RoleAssistant,
					Content:   forContent(content, reasoning),
					Reasoning: forReasoning(content, reasoning),
				},
				Logprobs:        logprobs,
				FinishReasonPtr: nil,
			},
		},
	}
}

func chatResponseToolCallDelta(id string, object string, model string, index int, delta ResponseToolCallDelta) ChatResponse {
	return ChatResponse{
		ID:                id,
		Object:            object,
		Created:           time.Now().Unix(),
		Model:             model,
		SystemFingerprint: "fp_kronk",
		Choices: []Choice{
			{
				Index: index,
				Delta: &ResponseMessage{
					Role:           RoleAssistant,
					ToolCallDeltas: []ResponseToolCallDelta{delta},
				},
			},
		},
	}
}

func forContent(content string, reasoning bool) string {
	if !reasoning {
		return content
	}

	return ""
}

func forReasoning(content string, reasoning bool) string {
	if reasoning {
		return content
	}

	return ""
}

func chatResponseFinal(id string, object string, model string, index int, content string, reasoning string, respToolCalls []ResponseToolCall, logprobsData []ContentLogprob, finishReason string, includeUsage bool, u Usage) ChatResponse {
	var logprobs *Logprobs
	if len(logprobsData) > 0 {
		logprobs = &Logprobs{Content: logprobsData}
	}
	var usage *Usage
	if includeUsage {
		usage = &u
	}

	msg := &ResponseMessage{
		Role:      RoleAssistant,
		Content:   content,
		Reasoning: reasoning,
		ToolCalls: respToolCalls,
	}

	// Streaming clients receive completed tool-call arguments in a preceding
	// nonterminal chunk. The terminal delta stays empty per the OpenAI protocol.
	delta := &ResponseMessage{}
	if finishReason == "" {
		finishReason = FinishReasonStop
		if len(respToolCalls) > 0 {
			finishReason = FinishReasonTool
		}
	}

	return ChatResponse{
		ID:                id,
		Object:            object,
		Created:           time.Now().Unix(),
		Model:             model,
		SystemFingerprint: "fp_kronk",
		Choices: []Choice{
			{
				Index:           index,
				Message:         msg,
				Delta:           delta,
				Logprobs:        logprobs,
				FinishReasonPtr: &finishReason,
			},
		},
		Usage: usage,
	}
}

func chatResponseUsage(resp ChatResponse, usage Usage) ChatResponse {
	resp.Choices = []Choice{}
	resp.Usage = &usage
	return resp
}

func ChatResponseErr(id string, object string, model string, index int, err error, u Usage) ChatResponse {
	finishReason := FinishReasonError
	return ChatResponse{
		ID:                id,
		Object:            object,
		Created:           time.Now().Unix(),
		Model:             model,
		SystemFingerprint: "fp_kronk",
		Choices: []Choice{
			{
				Index: index,
				Delta: &ResponseMessage{
					Role:    RoleAssistant,
					Content: err.Error(),
				},
				FinishReasonPtr: &finishReason,
			},
		},
		Usage: &u,
		internal: internalChatResponse{
			cause: err,
		},
	}
}
