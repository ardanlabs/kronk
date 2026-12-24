package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func BenchmarkChatRequestPreparation(b *testing.B) {
	m := Model{cfg: NewConfig(), log: noopLog, batch: &batchEngine{}}
	messages := make([]D, 256)
	for i := range messages {
		messages[i] = D{"role": "user", "content": []D{{"type": "text", "text": "hello"}, {"type": "text", "text": "world"}}}
	}
	d := D{
		"messages": messages, "stop": []string{"end"}, "tool_choice": "required",
		"tools":       []D{{"type": "function", "function": D{"name": "lookup"}}},
		"temperature": "invalid", // Stop after document preparation, before native inference.
	}
	for b.Loop() {
		if err := ValidateChatRequest(d); err != nil {
			b.Fatal(err)
		}
		if _, err := m.Chat(b.Context(), d); !errors.Is(err, ErrInvalidRequest) {
			b.Fatalf("Chat: got %v, want invalid request", err)
		}
	}
}

func TestChatChannelsLogToolSnapshot(t *testing.T) {
	var logs strings.Builder
	m := Model{cfg: NewConfig(WithInsecureLogging(true)), log: func(_ context.Context, msg string, args ...any) {
		fmt.Fprintln(&logs, msg, args)
	}}
	out, producer := m.chatChannels(t.Context(), true)
	calls := []ResponseToolCall{{Function: ResponseToolCallFunction{Name: "lookup", Arguments: ToolCallArguments{"filter": D{"value": "original"}}}}}
	producer <- chatResponseFinal("id", ObjectChatText, "model", 0, "", "", calls, nil, FinishReasonTool, false, Usage{})
	resp := <-out
	resp.Choices[0].Message.ToolCalls[0].Function.Arguments["filter"].(D)["value"] = "edited"
	close(producer)
	if _, ok := <-out; ok {
		t.Fatal("expected EOF after terminal response")
	}
	if !strings.Contains(logs.String(), `args={"filter":{"value":"original"}}`) {
		t.Errorf("log: got %s, want original nested arguments", logs.String())
	}
}

func TestCollectChatResponseCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	delta := chatResponseDelta("id", ObjectChatText, "model", 0, "partial", false, nil)
	final := chatResponseFinal("id", ObjectChatText, "model", 0, "complete", "", nil, nil, FinishReasonStop, true, Usage{})

	for _, tc := range []struct {
		name     string
		messages []ChatResponse
	}{
		{"before first token", nil},
		{"after delta", []ChatResponse{delta}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := make(chan ChatResponse, len(tc.messages))
			for _, msg := range tc.messages {
				ch <- msg
			}
			close(ch)
			if _, err := collectChatResponse(ctx, ch); !errors.Is(err, context.Canceled) {
				t.Fatalf("collect: got %v, want context cancellation", err)
			}
		})
	}

	ch := make(chan ChatResponse, 1)
	ch <- final
	close(ch)
	got, err := collectChatResponse(ctx, ch)
	if err != nil || len(got.Choices) != 1 || got.Choices[0].Message.Content != "complete" {
		t.Fatalf("completed response: got %+v, %v, want success despite late cancellation", got, err)
	}
	if _, err := collectChatResponse(t.Context(), ch); err == nil {
		t.Fatal("unexpected close without cancellation: got success, want error")
	}
}

func TestPrepareTextBudget(t *testing.T) {
	contextWindow := 4
	m := Model{
		cfg: Config{PtrContextWindow: &contextWindow},
		log: noopLog,
	}

	tests := []struct {
		name          string
		prepared      preparedChat
		wantMaxTokens int
		wantTokens    int
		wantErr       bool
	}{
		{
			name: "zero-token text prompt rejected before submission",
			prepared: preparedChat{
				object: ObjectChatText,
				params: Params{MaxTokens: 1},
				cache:  cacheResult{imcTokenPlan: true},
			},
			wantMaxTokens: 1,
			wantErr:       true,
		},
		{
			name: "text budget clamped before submission",
			prepared: preparedChat{
				object: ObjectChatText,
				params: Params{MaxTokens: 2},
				cache: cacheResult{
					imcTokenPlan:           true,
					imcSamplerPromptTokens: []llama.Token{1, 2, 3},
				},
			},
			wantMaxTokens: 1,
			wantTokens:    3,
		},
		{
			name: "text overflow rejected before submission",
			prepared: preparedChat{
				object: ObjectChatText,
				params: Params{MaxTokens: 2},
				cache: cacheResult{
					imcTokenPlan:           true,
					imcSamplerPromptTokens: []llama.Token{1, 2, 3, 4},
				},
			},
			wantMaxTokens: 2,
			wantTokens:    4,
			wantErr:       true,
		},
		{
			name: "media remains deferred to slot preparation",
			prepared: preparedChat{
				object: ObjectChatMedia,
				params: Params{MaxTokens: 2},
				cache: cacheResult{
					imcTokenPlan:           true,
					imcSamplerPromptTokens: []llama.Token{1, 2, 3, 4},
				},
			},
			wantMaxTokens: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := m.prepareTextBudget(t.Context(), &tt.prepared)
			if (err != nil) != tt.wantErr {
				t.Fatalf("prepareTextBudget() error = %v, wantErr %t", err, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, ErrInvalidRequest) {
				t.Errorf("prepareTextBudget() error = %v, want %v", err, ErrInvalidRequest)
			}
			if got := tt.prepared.params.MaxTokens; got != tt.wantMaxTokens {
				t.Errorf("MaxTokens: got %d, want %d", got, tt.wantMaxTokens)
			}
			if got := len(tt.prepared.textTokens); got != tt.wantTokens {
				t.Errorf("text tokens: got %d, want %d", got, tt.wantTokens)
			}
		})
	}
}

func TestChatValidationPrecedence(t *testing.T) {
	d := D{
		"messages":    []D{{"role": "user", "content": []D{{"type": "input_file"}}}},
		"tool_choice": "required",
	}
	var unavailable Model
	if _, err := unavailable.Chat(t.Context(), d); !errors.Is(err, ErrFileInputsUnsupported) {
		t.Errorf("Chat: got %v, want file input error before availability and tool checks", err)
	}
	m := Model{log: noopLog, batch: &batchEngine{}}
	if ch, err := m.ChatStreaming(t.Context(), d); ch != nil || !errors.Is(err, ErrFileInputsUnsupported) {
		t.Errorf("ChatStreaming: got %v, %v, want nil channel and file input error", ch, err)
	}
}

func TestChatPreservesValidationError(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value any
	}{
		{name: "invalid seed", field: "seed", value: -1},
		{name: "unsupported response format", field: "response_format", value: D{"type": "banana"}},
		{name: "missing response schema", field: "response_format", value: D{"type": "json_schema"}},
		{name: "invalid float parameter", field: "temperature", value: D{"invalid": true}},
		{name: "invalid integer parameter", field: "max_tokens", value: D{"invalid": true}},
		{name: "invalid boolean parameter", field: "logprobs", value: "invalid"},
		{name: "numeric boolean parameter", field: "stream", value: 0},
		{name: "invalid reasoning parameter type", field: "reasoning_effort", value: 1},
		{name: "unsupported choice count", field: "n", value: 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{log: noopLog, batch: &batchEngine{}}
			d := D{
				"messages": []D{{"role": "user", "content": "hello"}},
				tt.field:   tt.value,
			}

			if _, err := m.Chat(t.Context(), d); !errors.Is(err, ErrInvalidRequest) {
				t.Errorf("Chat: got %v, want ErrInvalidRequest", err)
			}
		})
	}
}

func TestChatStreamingStartupPanic(t *testing.T) {
	want := errors.New("startup panic")
	m := Model{batch: &batchEngine{}, log: func(context.Context, string, ...any) { panic(want) }}
	defer func() {
		if got := recover(); got != want {
			t.Errorf("panic: got %v, want %v", got, want)
		}
		if n := m.activeStreams.Load(); n != 0 {
			t.Errorf("active streams: got %d, want 0", n)
		}
	}()
	if _, err := m.ChatStreaming(t.Context(), D{}); err != nil {
		t.Fatal(err)
	}
}

func TestChatStreamingReturnsValidationError(t *testing.T) {
	m := Model{log: noopLog, batch: &batchEngine{}}
	d := D{
		"messages": []D{{"role": "user", "content": "hello"}},
		"seed":     -1,
		"chat_template_kwargs": D{
			"enable_thinking": false,
		},
	}

	ch, err := m.ChatStreaming(t.Context(), d)
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("ChatStreaming: got %v, want ErrInvalidRequest", err)
	}
	if ch != nil {
		t.Error("ChatStreaming: got non-nil channel, want nil")
	}
	if active := m.activeStreams.Load(); active != 0 {
		t.Errorf("active streams: got %d, want 0", active)
	}
	if _, exists := d["enable_thinking"]; exists {
		t.Error("ChatStreaming modified caller-owned request")
	}
}

func TestSendFinalResponseReturnsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	m := Model{log: applog.DiscardLogger}
	ch := make(chan ChatResponse)
	job := &chatJob{ctx: ctx, ch: ch, id: "id", object: ObjectChatText}
	err := m.sendFinalResponse(job, &strings.Builder{}, &strings.Builder{}, nil, nil, nil, FinishReasonStop, "request-cancel", ChannelAnswer, 0, false, false, Usage{})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("sendFinalResponse() error = %v, want %v", err, context.Canceled)
	}
}

func TestChatChannelDelivery(t *testing.T) {
	for _, logging := range []bool{false, true} {
		m := Model{cfg: NewConfig(WithInsecureLogging(logging)), log: applog.DiscardLogger}
		cause := errors.New("inference failed")
		result, sender := m.chatChannels(t.Context(), false)
		sender <- ChatResponseErr("id", ObjectChatText, "model", 0, cause, Usage{})
		close(sender)
		if _, err := collectChatResponse(t.Context(), result); !errors.Is(err, cause) {
			t.Errorf("logging=%t: got %v, want original error", logging, err)
		}

		for _, streaming := range []bool{false, true} {
			out, producer := m.chatChannels(t.Context(), streaming)
			job := chatJob{ctx: t.Context(), ch: producer, id: "id", object: ObjectChatText}
			usage := Usage{TotalTokens: 12}
			var content strings.Builder
			content.WriteString("answer")
			err := m.sendFinalResponse(&job, &content, &strings.Builder{}, nil, nil, nil, FinishReasonStop, "", ChannelAnswer, 0, streaming, true, usage)
			close(producer)
			if err != nil || len(job.pending) != 0 {
				t.Fatalf("logging=%t streaming=%t: err=%v, pending=%d", logging, streaming, err, len(job.pending))
			}
			if !streaming {
				resp, err := collectChatResponse(t.Context(), out)
				if err != nil || resp.Usage == nil || *resp.Usage != usage || resp.Choices[0].Message == nil || resp.Choices[0].Message.Content != "answer" {
					t.Fatalf("logging=%t: got %+v, %v, want answer with usage", logging, resp, err)
				}
				continue
			}
			final, trailer := <-out, <-out
			if len(final.Choices) != 1 || final.Choices[0].FinishReason() != FinishReasonStop || final.Usage != nil {
				t.Fatalf("logging=%t: want terminal choice without usage, got %+v", logging, final)
			}
			if _, ok := <-out; ok || len(trailer.Choices) != 0 || trailer.Usage == nil || *trailer.Usage != usage {
				t.Fatalf("logging=%t: want usage followed by EOF, got %+v", logging, trailer)
			}
		}
	}
}

func TestLoggingWrapperDrainsAndPreservesTerminalResponseAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	insecureLogging := true
	m := Model{
		cfg: Config{PtrInsecureLogging: &insecureLogging},
		log: applog.DiscardLogger,
	}
	returnCh, producerCh := m.chatChannels(ctx, true)
	producerCh <- chatResponseDelta("id", ObjectChatText, "model", 0, "ignored", false, nil)
	terminal := chatResponseFinal("id", ObjectChatText, "model", 0, "done", "", nil, nil, FinishReasonStop, false, Usage{})
	producerCh <- terminal
	close(producerCh)

	var gotTerminal bool
	for resp := range returnCh {
		if len(resp.Choices) > 0 && resp.Choices[0].FinishReason() == FinishReasonStop {
			gotTerminal = true
		}
	}
	if !gotTerminal {
		t.Fatal("terminal response was dropped after cancellation")
	}
}

func TestStreamingResponseLoggerStringReportsTotalBytes(t *testing.T) {
	l := StreamingResponseLogger{
		finishReason: FinishReasonStop,
		content:      "answer",
		reasoning:    strings.Repeat("r", 500),
	}

	got := l.String()
	for _, want := range []string{
		"Content (6 bytes total, first 400 characters shown): answer",
		"Reasoning (500 bytes total, first 400 characters shown): " + strings.Repeat("r", 400),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("String: got %q, want substring %q", got, want)
		}
	}
}
