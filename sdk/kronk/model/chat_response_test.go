package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestChatResponseErrPreservesErrorIdentity(t *testing.T) {
	wantErr := fmt.Errorf("context limit: %w", ErrInvalidRequest)
	resp := ChatResponseErr("id", ObjectChatText, "model", 0, wantErr, Usage{})

	if !errors.Is(resp.internal.cause, ErrInvalidRequest) {
		t.Errorf("response error: got %v, want %v", resp.internal.cause, ErrInvalidRequest)
	}
}

func TestChatResponseFinalFinishReason(t *testing.T) {
	toolCalls := []ResponseToolCall{{
		ID:   "call_1",
		Type: "function",
		Function: ResponseToolCallFunction{
			Name:      "get_weather",
			Arguments: ToolCallArguments{},
		},
	}}

	tests := []struct {
		name         string
		finishReason string
		toolCalls    []ResponseToolCall
		want         string
	}{
		{name: "natural stop", want: FinishReasonStop},
		{name: "complete tool call", toolCalls: toolCalls, want: FinishReasonTool},
		{name: "token limit", finishReason: FinishReasonLength, want: FinishReasonLength},
		{name: "truncated tool call", finishReason: FinishReasonLength, toolCalls: toolCalls, want: FinishReasonLength},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := chatResponseFinal("id", ObjectChatTextFinal, "model", 0, "", "", tt.toolCalls, nil, tt.finishReason, true, Usage{})
			if got := resp.Choices[0].FinishReason(); got != tt.want {
				t.Errorf("FinishReason: got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUsageCachedTokensJSON(t *testing.T) {
	tests := []struct {
		name string
		want int
	}{
		{name: "cache miss"},
		{name: "cache hit", want: 42},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			usage := Usage{
				PromptTokensDetails: PromptTokensDetails{CachedTokens: tt.want},
			}

			data, err := json.Marshal(usage)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}

			var wire struct {
				PromptTokensDetails PromptTokensDetails `json:"prompt_tokens_details"`
			}
			if err := json.Unmarshal(data, &wire); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if got := wire.PromptTokensDetails.CachedTokens; got != tt.want {
				t.Errorf("CachedTokens: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestUsageCompletionTokensJSON(t *testing.T) {
	usage := Usage{
		PromptTokens:     100,
		CompletionTokens: 25,
		CompletionTokensDetails: CompletionTokensDetails{
			ReasoningTokens: 20,
		},
		TotalTokens: 125,
	}

	data, err := json.Marshal(usage)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if got, want := int(wire["completion_tokens"].(float64)), 25; got != want {
		t.Errorf("completion_tokens: got %d, want %d", got, want)
	}
	if got, want := int(wire["total_tokens"].(float64)), 125; got != want {
		t.Errorf("total_tokens: got %d, want %d", got, want)
	}

	details := wire["completion_tokens_details"].(map[string]any)
	if got, want := int(details["reasoning_tokens"].(float64)), 20; got != want {
		t.Errorf("reasoning_tokens: got %d, want %d", got, want)
	}

	for _, field := range []string{"reasoning_tokens", "output_tokens"} {
		if _, exists := wire[field]; exists {
			t.Errorf("%s: got top-level field, want absent", field)
		}
	}
}

func TestChatResponseFinalUsage(t *testing.T) {
	u := Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}

	withUsage := chatResponseFinal("id", ObjectChatTextFinal, "model", 0, "answer", "", nil, nil, FinishReasonStop, true, u)
	if withUsage.Usage == nil {
		t.Fatal("Usage: got nil, want usage")
	}
	if got := withUsage.Usage.TotalTokens; got != u.TotalTokens {
		t.Errorf("TotalTokens: got %d, want %d", got, u.TotalTokens)
	}

	withoutUsage := chatResponseFinal("id", ObjectChatTextFinal, "model", 0, "answer", "", nil, nil, FinishReasonStop, false, u)
	if withoutUsage.Usage != nil {
		t.Errorf("Usage: got %+v, want nil", withoutUsage.Usage)
	}
}

func TestChatResponseUsage(t *testing.T) {
	u := Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}
	terminal := chatResponseFinal("id", ObjectChatText, "model", 0, "answer", "", nil, nil, FinishReasonStop, false, u)

	resp := chatResponseUsage(terminal, u)
	if resp.Choices == nil || len(resp.Choices) != 0 {
		t.Fatalf("Choices: got %v, want []", resp.Choices)
	}
	if resp.Usage == nil {
		t.Fatal("Usage: got nil, want usage")
	}
	if got := resp.Usage.TotalTokens; got != u.TotalTokens {
		t.Errorf("TotalTokens: got %d, want %d", got, u.TotalTokens)
	}
	if resp.ID != terminal.ID || resp.Object != terminal.Object || resp.Created != terminal.Created || resp.Model != terminal.Model || resp.SystemFingerprint != terminal.SystemFingerprint {
		t.Error("Metadata: got values that differ from terminal response")
	}
	if got := len(terminal.Choices); got != 1 {
		t.Errorf("terminal Choices: got %d, want 1", got)
	}
	if terminal.Usage != nil {
		t.Errorf("terminal Usage: got %+v, want nil", terminal.Usage)
	}
}

func TestChatResponseToolCallDeltaJSON(t *testing.T) {
	resp := chatResponseToolCallDelta("id", ObjectChatText, "model", 0, ResponseToolCallDelta{
		ID:    "call_1",
		Index: 0,
		Type:  "function",
		Function: ResponseToolCallDeltaFunction{
			Name: "get_weather",
		},
	})

	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	choices := wire["choices"].([]any)
	delta := choices[0].(map[string]any)["delta"].(map[string]any)
	if got, want := delta["role"], RoleAssistant; got != want {
		t.Errorf("role: got %v, want %v", got, want)
	}
	toolCalls := delta["tool_calls"].([]any)
	toolCall := toolCalls[0].(map[string]any)
	function := toolCall["function"].(map[string]any)

	if got, want := toolCall["id"], "call_1"; got != want {
		t.Errorf("tool call ID: got %v, want %v", got, want)
	}
	if got, want := toolCall["index"], float64(0); got != want {
		t.Errorf("tool call index: got %v, want %v", got, want)
	}
	if got, want := function["name"], "get_weather"; got != want {
		t.Errorf("function name: got %v, want %v", got, want)
	}
	if got, want := function["arguments"], ""; got != want {
		t.Errorf("function arguments: got %v, want %v", got, want)
	}
}

func TestResponseMessageCompletedToolCallsOmitIndex(t *testing.T) {
	msg := ResponseMessage{
		ToolCalls: []ResponseToolCall{
			{ID: "call_1", Index: 0, Type: "function", Function: ResponseToolCallFunction{Name: "first", Arguments: ToolCallArguments{}}},
			{ID: "call_2", Index: 1, Type: "function", Function: ResponseToolCallFunction{Name: "second", Arguments: ToolCallArguments{}}},
		},
	}

	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var wire struct {
		ToolCalls []map[string]any `json:"tool_calls"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	for i, toolCall := range wire.ToolCalls {
		if _, exists := toolCall["index"]; exists {
			t.Errorf("tool call %d: got index in %v, want omitted", i, toolCall)
		}
	}
}

func TestChatResponseFinalSeparatesCompletedToolCallsFromFinishReason(t *testing.T) {
	toolCalls := []ResponseToolCall{{
		ID:    "call_1",
		Index: 0,
		Type:  "function",
		Function: ResponseToolCallFunction{
			Name:      "get_weather",
			Arguments: ToolCallArguments{"location": "London"},
		},
	}}
	started := []ResponseToolCallDelta{{
		ID:    "call_1",
		Index: 0,
		Type:  "function",
		Function: ResponseToolCallDeltaFunction{
			Name: "get_weather",
		},
	}}
	terminal := reconcileStartedToolCalls(toolCalls, started)

	argumentResp := chatResponseToolCallDelta("id", ObjectChatText, "model", 0, terminal[0])
	if got := argumentResp.Choices[0].FinishReason(); got != "" {
		t.Fatalf("argument FinishReason: got %q, want empty", got)
	}
	if got, want := argumentResp.Choices[0].Delta.ToolCallDeltas[0].Function.Arguments, `{"location":"London"}`; got != want {
		t.Errorf("argument delta: got %q, want %q", got, want)
	}

	resp := chatResponseFinal("id", ObjectChatTextFinal, "model", 0, "answer", "thought", toolCalls, nil, "", true, Usage{})
	if resp.Choices[0].Delta == nil {
		t.Fatal("Delta: got nil, want empty terminal delta")
	}
	if got := resp.Choices[0].Delta.Content; got != "" {
		t.Errorf("Delta.Content: got %q, want empty terminal delta", got)
	}
	if got := resp.Choices[0].Delta.Reasoning; got != "" {
		t.Errorf("Delta.Reasoning: got %q, want empty terminal delta", got)
	}
	if got := resp.Choices[0].Delta.ToolCalls; len(got) != 0 {
		t.Fatalf("Delta.ToolCalls: got %d calls, want none in terminal chunk", len(got))
	}
	if got, want := resp.Choices[0].Message.Content, "answer"; got != want {
		t.Errorf("Message.Content: got %q, want %q", got, want)
	}
	if got, want := resp.Choices[0].Message.Reasoning, "thought"; got != want {
		t.Errorf("Message.Reasoning: got %q, want %q", got, want)
	}

	data, err := json.Marshal(argumentResp)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	choices := wire["choices"].([]any)
	delta := choices[0].(map[string]any)["delta"].(map[string]any)
	terminalCalls := delta["tool_calls"].([]any)
	terminalCall := terminalCalls[0].(map[string]any)
	if _, exists := terminalCall["id"]; exists {
		t.Errorf("terminal delta: got repeated id in %v", terminalCall)
	}
	function := terminalCall["function"].(map[string]any)
	if _, exists := function["name"]; exists {
		t.Errorf("terminal delta: got repeated function name in %v", function)
	}
	if got, want := function["arguments"], `{"location":"London"}`; got != want {
		t.Errorf("terminal arguments: got %v, want %v", got, want)
	}
}

func TestChatResponseTextDeltaOmitsToolCalls(t *testing.T) {
	resp := chatResponseDelta("id", ObjectChatText, "model", 0, "hello", false, nil)

	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if strings.Contains(string(data), `"tool_calls"`) {
		t.Errorf("JSON: got %s, want tool_calls omitted", data)
	}

	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	choices := wire["choices"].([]any)
	delta := choices[0].(map[string]any)["delta"].(map[string]any)
	if got, want := delta["role"], RoleAssistant; got != want {
		t.Errorf("role: got %v, want %v", got, want)
	}
}
