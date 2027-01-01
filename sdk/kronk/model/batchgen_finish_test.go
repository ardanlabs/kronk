package model

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestRetainLengthTerminatedToolOutput(t *testing.T) {
	toolCall := ResponseToolCall{
		ID:   "call_1",
		Type: "function",
		Function: ResponseToolCallFunction{
			Name:      "lookup",
			Arguments: ToolCallArguments{},
		},
	}
	tests := []struct {
		name         string
		finishReason string
		content      string
		wantContent  string
		wantDelta    string
		wantCalls    int
		wantRetained bool
	}{
		{name: "incomplete call", finishReason: FinishReasonLength, wantContent: lengthTerminatedToolMessage, wantDelta: lengthTerminatedToolMessage, wantRetained: true},
		{name: "complete call", finishReason: FinishReasonLength, wantContent: lengthTerminatedToolMessage, wantDelta: lengthTerminatedToolMessage, wantRetained: true},
		{name: "mixed calls", finishReason: FinishReasonLength, wantContent: lengthTerminatedToolMessage, wantDelta: lengthTerminatedToolMessage, wantRetained: true},
		{name: "existing answer", finishReason: FinishReasonLength, content: "answer: ", wantContent: "answer: " + lengthTerminatedToolMessage, wantDelta: lengthTerminatedToolMessage, wantRetained: true},
		{name: "natural stop", finishReason: FinishReasonStop, content: "answer", wantContent: "answer", wantCalls: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var content strings.Builder
			content.WriteString(tt.content)
			toolCalls := []ResponseToolCall{toolCall}

			gotDelta, gotRetained := retainLengthTerminatedToolOutput(tt.finishReason, &content, &toolCalls)

			if got := content.String(); got != tt.wantContent {
				t.Errorf("content: got %q, want %q", got, tt.wantContent)
			}
			if gotDelta != tt.wantDelta {
				t.Errorf("delta: got %q, want %q", gotDelta, tt.wantDelta)
			}
			if got := len(toolCalls); got != tt.wantCalls {
				t.Errorf("tool calls: got %d, want %d", got, tt.wantCalls)
			}
			if gotRetained != tt.wantRetained {
				t.Errorf("retained: got %t, want %t", gotRetained, tt.wantRetained)
			}
		})
	}
}

func TestRecoverInvalidToolCallOutput(t *testing.T) {
	badCall := ResponseToolCall{ID: "bad", Status: 2}
	goodCall := ResponseToolCall{ID: "good", Function: ResponseToolCallFunction{Name: "lookup"}}
	tests := []struct {
		name        string
		streaming   bool
		started     []ResponseToolCallDelta
		content     string
		toolCalls   []ResponseToolCall
		wantDelta   string
		wantContent string
		wantCalls   int
		want        bool
	}{
		{name: "non-streaming failure", toolCalls: []ResponseToolCall{badCall}, wantDelta: invalidToolCallMessage, wantContent: invalidToolCallMessage, want: true},
		{name: "unannounced streaming failure", streaming: true, toolCalls: []ResponseToolCall{badCall}, wantDelta: invalidToolCallMessage, wantContent: invalidToolCallMessage, want: true},
		{name: "existing content", content: "answer", toolCalls: []ResponseToolCall{badCall}, wantDelta: "\n\n" + invalidToolCallMessage, wantContent: "answer\n\n" + invalidToolCallMessage, want: true},
		{name: "valid sibling", toolCalls: []ResponseToolCall{badCall, goodCall}, wantCalls: 1, want: true},
		{name: "announced streaming failure", streaming: true, started: []ResponseToolCallDelta{{ID: "bad"}}, toolCalls: []ResponseToolCall{badCall}, wantCalls: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var content strings.Builder
			content.WriteString(tt.content)
			toolCalls := append([]ResponseToolCall(nil), tt.toolCalls...)

			gotDelta, got := recoverInvalidToolCallOutput(tt.streaming, tt.started, &content, &toolCalls)
			if got != tt.want {
				t.Errorf("recovered: got %t, want %t", got, tt.want)
			}
			if gotDelta != tt.wantDelta {
				t.Errorf("delta: got %q, want %q", gotDelta, tt.wantDelta)
			}
			if content.String() != tt.wantContent {
				t.Errorf("content: got %q, want %q", content.String(), tt.wantContent)
			}
			if len(toolCalls) != tt.wantCalls {
				t.Errorf("tool calls: got %d, want %d", len(toolCalls), tt.wantCalls)
			}
		})
	}
}

type recoveryParser struct {
	fakeParser
	calls []ResponseToolCall
}

func (p recoveryParser) ToolCall(context.Context, applog.Logger, string) []ResponseToolCall {
	return p.calls
}

func TestToolRecoveryReleasesRejectedCalls(t *testing.T) {
	for _, source := range []string{"request-stop", "vocab-eog"} {
		for _, keep := range []int{0, 2} {
			calls := []ResponseToolCall{{ID: "a"}, {ID: "b"}, {
				Status: 2, Raw: strings.Repeat("x", 64<<10),
				Function: ResponseToolCallFunction{Arguments: ToolCallArguments{"rejected": true}},
			}}
			calls = calls[2-keep:]
			e := batchEngine{model: &Model{parser: recoveryParser{calls: calls}, log: noopLog}}
			s := slot{job: &chatJob{ctx: t.Context()}, stopSource: source}
			s.finalTooling.WriteString("calls")
			if _, err := e.finishSlotTools(&s); err != nil {
				t.Fatal(err)
			}
			if keep == 0 && s.respToolCalls != nil {
				t.Errorf("%s: empty result retained backing storage", source)
			}
			if keep == 2 && (len(s.respToolCalls) != 2 || s.respToolCalls[0].ID != "a" || s.respToolCalls[1].ID != "b") {
				t.Errorf("%s: expected calls a and b in order", source)
			}
			if tail := calls[keep]; tail.Raw != "" || tail.Function.Arguments != nil || tail.Status != 0 {
				t.Errorf("%s: rejected call retained %d raw bytes", source, len(tail.Raw))
			}
		}
	}
}

func TestLengthTerminatedToolOutputResponse(t *testing.T) {
	const answer = "I will update the file. "
	const tooling = `<tool_call>{"name":"write_file","arguments":{"path":"main.go","content":"package main</tool_ca`

	var content strings.Builder
	content.WriteString(answer)
	toolCalls := []ResponseToolCall{{ID: "call_1", Type: "function"}}
	deltaContent, retained := retainLengthTerminatedToolOutput(FinishReasonLength, &content, &toolCalls)
	if !retained {
		t.Fatal("retained: got false, want true")
	}
	if got := len(toolCalls); got != 0 {
		t.Fatalf("tool calls: got %d, want 0", got)
	}

	ctx := t.Context()
	ch := make(chan ChatResponse, 3)
	m := Model{log: applog.DiscardLogger}
	job := &chatJob{ctx: ctx, ch: ch, id: "id", object: ObjectChatText}
	if err := m.sendDeltaResponse(job, answer, ChannelAnswer, 0, 1, nil); err != nil {
		t.Fatalf("send answer delta: %v", err)
	}
	if err := m.sendDeltaResponse(job, deltaContent, ChannelAnswer, 0, 256, nil); err != nil {
		t.Fatalf("send retained tool delta: %v", err)
	}
	if err := m.sendFinalResponse(job, &content, &strings.Builder{}, toolCalls, nil, nil, FinishReasonLength, "max-tokens", ChannelAnswer, len(tooling), true, false, Usage{CompletionTokens: 256}); err != nil {
		t.Fatalf("sendFinalResponse() error = %v, want nil", err)
	}

	answerDelta := <-ch
	toolDelta := <-ch
	terminal := <-ch
	if got := len(ch); got != 0 {
		t.Fatalf("responses after terminal: got %d, want 0", got)
	}
	if got, want := answerDelta.Choices[0].Delta.Content+toolDelta.Choices[0].Delta.Content, content.String(); got != want {
		t.Errorf("reconstructed content: got %q, want %q", got, want)
	}
	if got, want := toolDelta.Choices[0].Delta.Role, RoleAssistant; got != want {
		t.Errorf("tool delta role: got %q, want %q", got, want)
	}
	if got := toolDelta.Choices[0].Delta.Content; got != lengthTerminatedToolMessage {
		t.Errorf("tool delta content: got %q, want %q", got, lengthTerminatedToolMessage)
	}

	choice := terminal.Choices[0]
	if got := choice.FinishReason(); got != FinishReasonLength {
		t.Errorf("finish reason: got %q, want %q", got, FinishReasonLength)
	}
	if got := choice.Message.Content; got != content.String() {
		t.Errorf("content: got %q, want %q", got, content.String())
	}
	if got := len(choice.Message.ToolCalls); got != 0 {
		t.Errorf("tool calls: got %d, want 0", got)
	}
	if strings.Contains(choice.Message.Content, "<tool_call>") || strings.Contains(choice.Message.Content, "</tool_ca") {
		t.Errorf("content: got tool markers in %q", choice.Message.Content)
	}
	if got := choice.Delta.Content; got != "" {
		t.Errorf("terminal delta content: got %q, want empty", got)
	}
}

func TestReconcileStartedToolCalls(t *testing.T) {
	toolCalls := []ResponseToolCall{
		{
			ID:   "final-id",
			Type: "function",
			Function: ResponseToolCallFunction{
				Name:      "get_weather",
				Arguments: ToolCallArguments{"location": "London"},
			},
		},
	}
	started := []ResponseToolCallDelta{
		{
			ID:    "stream-id",
			Index: 1,
			Type:  "function",
			Function: ResponseToolCallDeltaFunction{
				Name: "get_weather",
			},
		},
	}

	terminal := reconcileStartedToolCalls(toolCalls, started)
	if len(terminal) != 1 {
		t.Fatalf("terminal deltas: got %d, want 1", len(terminal))
	}
	if got, want := toolCalls[0].ID, "stream-id"; got != want {
		t.Errorf("ID: got %q, want %q", got, want)
	}
	if got, want := toolCalls[0].Index, 1; got != want {
		t.Errorf("Index: got %d, want %d", got, want)
	}

	toolCalls[0].ID = "final-id"
	terminal = reconcileStartedToolCalls(toolCalls, nil)
	if len(terminal) != 1 {
		t.Fatalf("terminal deltas without started calls: got %d, want 1", len(terminal))
	}
	if got, want := toolCalls[0].ID, "final-id"; got != want {
		t.Errorf("ID without started calls: got %q, want %q", got, want)
	}
	if got, want := terminal[0].Function.Arguments, `{"location":"London"}`; got != want {
		t.Errorf("arguments without started calls: got %q, want %q", got, want)
	}
}

func TestReconcileStartedToolCallWithoutArguments(t *testing.T) {
	toolCalls := []ResponseToolCall{{
		ID:   "final-id",
		Type: "function",
		Function: ResponseToolCallFunction{
			Name: "list_projects",
		},
	}}
	started := []ResponseToolCallDelta{{
		ID:    "stream-id",
		Index: 0,
		Type:  "function",
		Function: ResponseToolCallDeltaFunction{
			Name: "list_projects",
		},
	}}

	terminal := reconcileStartedToolCalls(toolCalls, started)
	if len(terminal) != 1 {
		t.Fatalf("terminal deltas: got %d, want 1", len(terminal))
	}
	if got, want := terminal[0].Function.Arguments, `{}`; got != want {
		t.Errorf("arguments: got %q, want %q", got, want)
	}
}

func TestReconcileStartedToolCallsIndependently(t *testing.T) {
	toolCalls := []ResponseToolCall{
		{
			ID:     "bad-final-id",
			Type:   "function",
			Status: 2,
			Function: ResponseToolCallFunction{
				Name: "broken",
			},
		},
		{
			ID:   "good-final-id",
			Type: "function",
			Function: ResponseToolCallFunction{
				Name:      "working",
				Arguments: ToolCallArguments{"value": "ok"},
			},
		},
	}
	started := []ResponseToolCallDelta{
		{ID: "bad-start-id", Index: 0, Type: "function", Function: ResponseToolCallDeltaFunction{Name: "broken"}},
		{ID: "good-start-id", Index: 1, Type: "function", Function: ResponseToolCallDeltaFunction{Name: "working"}},
	}

	terminal := reconcileStartedToolCalls(toolCalls, started)
	if len(terminal) != 2 {
		t.Fatalf("terminal deltas: got %d, want 2", len(terminal))
	}
	if got, want := toolCalls[0].ID, "bad-final-id"; got != want {
		t.Errorf("malformed call ID: got %q, want %q", got, want)
	}
	if got := terminal[0].Function.Name; got != "" {
		t.Errorf("malformed terminal name: got %q, want empty", got)
	}
	if got, want := toolCalls[1].ID, "good-start-id"; got != want {
		t.Errorf("valid call ID: got %q, want %q", got, want)
	}
	if got := terminal[1].Function.Name; got != "" {
		t.Errorf("valid terminal name: got %q, want empty", got)
	}
}

func TestReconcileStartedToolCallsWithCardinalityMismatch(t *testing.T) {
	toolCalls := []ResponseToolCall{
		{ID: "first-final", Type: "function", Function: ResponseToolCallFunction{Name: "first", Arguments: ToolCallArguments{}}},
		{ID: "second-final", Type: "function", Function: ResponseToolCallFunction{Name: "second", Arguments: ToolCallArguments{}}},
	}
	started := []ResponseToolCallDelta{
		{ID: "first-start", Index: 0, Type: "function", Function: ResponseToolCallDeltaFunction{Name: "first"}},
	}

	terminal := reconcileStartedToolCalls(toolCalls, started)
	if len(terminal) != 2 {
		t.Fatalf("terminal deltas: got %d, want 2", len(terminal))
	}
	if got, want := toolCalls[0].ID, "first-start"; got != want {
		t.Errorf("announced call ID: got %q, want %q", got, want)
	}
	if got := terminal[0].Function.Name; got != "" {
		t.Errorf("announced terminal name: got %q, want empty", got)
	}
	if got, want := terminal[1].Function.Name, "second"; got != want {
		t.Errorf("unannounced terminal name: got %q, want %q", got, want)
	}
}

func TestReconcileStartedToolCallsAfterUnannouncedMalformedCall(t *testing.T) {
	toolCalls := []ResponseToolCall{
		{ID: "bad-final", Type: "function", Status: 2, Function: ResponseToolCallFunction{}},
		{ID: "good-final", Type: "function", Function: ResponseToolCallFunction{Name: "working", Arguments: ToolCallArguments{"value": "ok"}}},
	}
	started := []ResponseToolCallDelta{
		{ID: "good-start", Index: 0, Type: "function", Function: ResponseToolCallDeltaFunction{Name: "working"}},
	}

	terminal := reconcileStartedToolCalls(toolCalls, started)
	if got, want := toolCalls[0].Index, 1; got != want {
		t.Errorf("unannounced malformed index: got %d, want %d", got, want)
	}
	if got, want := terminal[0].ID, "bad-final"; got != want {
		t.Errorf("unannounced malformed terminal ID: got %q, want %q", got, want)
	}
	if got, want := toolCalls[1].ID, "good-start"; got != want {
		t.Errorf("announced valid ID: got %q, want %q", got, want)
	}
	if got := terminal[1].Function.Name; got != "" {
		t.Errorf("announced valid terminal name: got %q, want empty", got)
	}
}

func TestFlushStateMachine(t *testing.T) {
	tests := []struct {
		name              string
		result            Result
		wantContent       string
		wantReasoning     string
		wantTooling       string
		wantToolFlag      int
		wantReasonFlag    int
		wantAnswerFlag    int
		initialReasonFlag int
		wantDelta         bool
		suppressTools     bool
	}{
		{name: "answer", result: Result{Channel: ChannelAnswer, Content: "answer"}, wantContent: "answer", wantAnswerFlag: 1, wantDelta: true},
		{name: "answer transition CRLF", result: Result{Channel: ChannelAnswer, Content: "\n\n"}, wantAnswerFlag: 1},
		{name: "reasoning", result: Result{Channel: ChannelReasoning, Content: "thought"}, wantReasoning: "thought", wantReasonFlag: 1, wantDelta: true},
		{name: "reasoning transition CRLF", result: Result{Channel: ChannelReasoning, Content: "\n"}, wantReasonFlag: 1},
		{name: "tool", result: Result{Channel: ChannelTool, Content: `{"name":"lookup","arguments":{}}`}, wantTooling: `{"name":"lookup","arguments":{}}`, wantToolFlag: 1},
		{name: "tool clears reasoning", result: Result{Channel: ChannelTool, Content: `{"name":"lookup","arguments":{}}`}, initialReasonFlag: 3, wantTooling: `{"name":"lookup","arguments":{}}`, wantToolFlag: 1},
		{name: "tool suppressed", result: Result{Channel: ChannelTool, Content: `{"name":"lookup","arguments":{}}`}, suppressTools: true, wantContent: `{"name":"lookup","arguments":{}}`, wantAnswerFlag: 1, wantDelta: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ch := make(chan ChatResponse, 1)
			stateMachine := &flushStateMachine{result: tt.result}
			s := slot{
				stateMachine:     stateMachine,
				job:              &chatJob{ctx: context.Background(), ch: ch, id: "id", object: ObjectChatText},
				reasonFlag:       tt.initialReasonFlag,
				suppressTools:    tt.suppressTools,
				reasonTokens:     2,
				completionTokens: 3,
				finishReason:     FinishReasonLength,
			}
			s.job.params.Stream = true
			e := batchEngine{model: &Model{}}

			e.flushStateMachine(&s, stateMachine.Flush())

			if got := s.finalContent.String(); got != tt.wantContent {
				t.Errorf("finalContent: got %q, want %q", got, tt.wantContent)
			}
			if got := s.finalReasoning.String(); got != tt.wantReasoning {
				t.Errorf("finalReasoning: got %q, want %q", got, tt.wantReasoning)
			}
			if got := s.finalTooling.String(); got != tt.wantTooling {
				t.Errorf("finalTooling: got %q, want %q", got, tt.wantTooling)
			}
			if s.toolFlag != tt.wantToolFlag {
				t.Errorf("toolFlag: got %d, want %d", s.toolFlag, tt.wantToolFlag)
			}
			if s.reasonFlag != tt.wantReasonFlag {
				t.Errorf("reasonFlag: got %d, want %d", s.reasonFlag, tt.wantReasonFlag)
			}
			if s.completionFlag != tt.wantAnswerFlag {
				t.Errorf("completionFlag: got %d, want %d", s.completionFlag, tt.wantAnswerFlag)
			}
			if s.finishReason != FinishReasonLength {
				t.Errorf("finishReason: got %q, want %q", s.finishReason, FinishReasonLength)
			}
			if s.reasonTokens != 2 || s.completionTokens != 3 {
				t.Errorf("token counts: got reasoning=%d completion=%d, want reasoning=2 completion=3", s.reasonTokens, s.completionTokens)
			}

			if tt.wantDelta {
				resp := <-ch
				if resp.Choices[0].Delta == nil {
					t.Fatal("delta: got nil, want flushed content")
				}
				if got := resp.Choices[0].Delta.Content; got != tt.wantContent {
					t.Errorf("delta content: got %q, want %q", got, tt.wantContent)
				}
				if got := resp.Choices[0].Delta.Reasoning; got != tt.wantReasoning {
					t.Errorf("delta reasoning: got %q, want %q", got, tt.wantReasoning)
				}
			} else if len(ch) != 0 {
				t.Errorf("tool flush sent %d raw deltas, want 0", len(ch))
			}
		})
	}
}

func TestFlushAllStateMachine(t *testing.T) {
	sm := &flushStateMachine{results: []Result{
		{Channel: ChannelTool, Content: "first"},
		{Channel: ChannelTool, Content: "second"},
		{Channel: ChannelTool, Content: "malformed"},
	}}
	s := slot{
		job:          &chatJob{ctx: context.Background(), ch: make(chan ChatResponse, 1), id: "id", object: ObjectChatText},
		finishReason: FinishReasonStop,
	}
	e := batchEngine{model: &Model{}}

	e.flushAllStateMachine(&s, sm)

	if got := s.finalTooling.String(); got != "firstsecondmalformed" {
		t.Fatalf("finalTooling: got %q, want all queued results", got)
	}
	if got := sm.Flush(); got != (Result{}) {
		t.Fatalf("Flush after drain: got %+v, want zero result", got)
	}
}

func TestProcessDecodedPieceRetainsResultOnParserEOG(t *testing.T) {
	sm := &flushStateMachine{classifyResult: Result{Channel: ChannelTool, Content: "tooling"}, classifyEOG: true}
	s := slot{
		stateMachine: sm,
		job:          &chatJob{ctx: context.Background(), ch: make(chan ChatResponse, 1), id: "id", object: ObjectChatText},
		toolFlag:     1,
	}
	e := batchEngine{model: &Model{}}

	outcome := e.processDecodedPiece(&s, stopPiece{content: "terminal"}, -1, false)

	if !outcome.parserEOG || outcome.err != nil {
		t.Fatalf("outcome: got %+v, want parser EOG without error", outcome)
	}
	if got := s.finalTooling.String(); got != "tooling" {
		t.Fatalf("finalTooling: got %q, want retained EOG result", got)
	}
	if got := s.completionTokens; got != 1 {
		t.Fatalf("completionTokens: got %d, want parser-EOG piece counted", got)
	}
}

func TestToolFrameTermination(t *testing.T) {
	qwen := Fingerprint{Architecture: "qwen3"}
	gpt := Fingerprint{ChatTemplate: "<|channel|> <|message|>"}
	open := []stopPiece{{content: "<tool_call>"}}
	unfinished := []stopPiece{
		{content: "<|channel|>", special: true}, {content: "commentary to=functions.one"},
		{content: "<|message|>", special: true}, {content: `{}.two <|message|>{}`},
	}
	for _, tc := range []struct {
		name                 string
		fp                   Fingerprint
		pieces               []stopPiece
		reason, source, want string
	}{
		{"empty wrapper", qwen, []stopPiece{{content: "<tool_call>\n</tool_call>"}}, FinishReasonStop, "", invalidToolCallMessage},
		{"opener at limit", qwen, open, FinishReasonLength, "", lengthTerminatedToolMessage},
		{"unfinished Harmony", gpt, unfinished, FinishReasonStop, "", invalidToolCallMessage},
		{"request stop", gpt, unfinished, FinishReasonStop, "request-stop", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parser := selectDefaultParser(tc.fp)
			e := batchEngine{model: &Model{parser: parser, log: noopLog}}
			ch := make(chan ChatResponse, 1)
			_, span := noop.NewTracerProvider().Tracer("test").Start(t.Context(), "finish-slot")
			defer span.End()
			s := slot{span: span, stateMachine: parser.NewStateMachine(), finishReason: tc.reason, stopSource: tc.source,
				job: &chatJob{ctx: t.Context(), ch: ch, object: ObjectChatText}}
			for _, piece := range tc.pieces {
				if got := e.processDecodedPiece(&s, piece, -1, false); got.err != nil {
					t.Fatal(got.err)
				}
			}
			if _, err := e.finishSlotOutput(&s, Usage{}, nil); err != nil {
				t.Fatal(err)
			}
			choice := (<-ch).Choices[0]
			if choice.FinishReason() != tc.reason || choice.Message.Content != tc.want || len(choice.Message.ToolCalls) != 0 {
				t.Errorf("got %s %+v, want %s %q without calls", choice.FinishReason(), choice.Message, tc.reason, tc.want)
			}
		})
	}
}

func TestSuppressedToolOutput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fp     Fingerprint
		pieces []stopPiece
		want   string
	}{
		{"native quotes", Fingerprint{Architecture: "gemma4"}, []stopPiece{
			{content: "<|tool_call>", special: true}, {content: "call:echo{x:"}, {content: `<|"|>`, special: true},
			{content: "a<b"}, {content: `<|"|>`, special: true}, {content: "}"}, {content: "<tool_call|>", special: true},
		}, `call:echo{x:<|"|>a<b<|"|>}`},
		{"ordinary separator", Fingerprint{Architecture: "mistral3"}, []stopPiece{
			{content: "[TOOL_CALLS]", special: true}, {content: "echo[ARGS]{}"},
		}, "[TOOL_CALLS]echo[ARGS]{}"},
		{"missing closer", Fingerprint{ChatTemplate: `<tool_call>{"name":"echo","arguments":{}}</tool_call>`}, []stopPiece{
			{content: "<tool_call>", special: true}, {content: `{"name":"echo","arguments":{"s":"<empty-tool-call>"}}`},
		}, `{"name":"echo","arguments":{"s":"<empty-tool-call>"}}`},
		{"Muse flush", Fingerprint{Architecture: "muse-glimmer"}, []stopPiece{
			{content: " to=geo.lookup"},
		}, " to=geo.lookup"},
		{"Muse end of message", Fingerprint{Architecture: "muse-glimmer"}, []stopPiece{
			{content: "<|start|>", special: true}, {content: "assistant to=geo.lookup \n"}, {content: "<|eom|>", special: true},
		}, "assistant to=geo.lookup \n"},
		{"Muse vocabulary end", Fingerprint{Architecture: "muse-glimmer"}, []stopPiece{
			{content: " to=geo.lookup"}, {content: "<|eot|>", special: true},
		}, " to=geo.lookup"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parser := selectDefaultParser(tc.fp)
			sm := parser.NewStateMachine().(*builtinTokenStateMachine)
			if vocab, ok := sm.state.(parsers.TokenVocabularyStateMachine); ok {
				vocab.SetTokenVocabulary(func(string) bool { return true })
			}
			e := batchEngine{model: &Model{parser: parser, log: noopLog}}
			ch := make(chan ChatResponse, 16)
			s := slot{stateMachine: sm, job: &chatJob{ctx: t.Context(), ch: ch, d: D{"tool_choice": "none"}, params: Params{Stream: true}}}
			s.configureTools()
			for _, piece := range tc.pieces {
				if piece.special && piece.content == "<|eot|>" {
					sm.ConsumeVocabEOG(piece.content)
					continue
				}
				if got := e.processDecodedPiece(&s, piece, -1, false); got.err != nil {
					t.Fatal(got.err)
				}
			}
			e.flushAllStateMachine(&s, sm)
			close(ch)
			var streamed strings.Builder
			for resp := range ch {
				delta := resp.Choices[0].Delta
				if len(delta.ToolCallDeltas) != 0 {
					t.Fatalf("unexpected tool delta: %+v", delta)
				}
				streamed.WriteString(delta.Content)
			}
			if streamed.String() != tc.want || s.finalContent.String() != tc.want || s.finalTooling.Len() != 0 {
				t.Errorf("stream/final/tool: got %q/%q/%q, want %q for both answers and no tools", streamed.String(), s.finalContent.String(), s.finalTooling.String(), tc.want)
			}
		})
	}
}

func TestFinishSlotToolLogging(t *testing.T) {
	for _, raw := range []string{
		`<tool_call>{"name":"lookup","arguments":{"privateKey":"privateValue`,
		`<tool_call>{"name":"lookup","arguments":{"privateKey":"privateValue","privateKey":"x"}}</tool_call>`,
	} {
		for _, stream := range []bool{false, true} {
			for _, insecure := range []bool{false, true} {
				var logs strings.Builder
				m := Model{cfg: NewConfig(WithInsecureLogging(insecure)), parser: selectDefaultParser(Fingerprint{Architecture: "qwen3"})}
				m.log = func(_ context.Context, msg string, args ...any) {
					fmt.Fprintln(&logs, msg, args)
				}
				e := batchEngine{model: &m}
				e.speculation = speculation.NewDisabled(&e)
				m.activeStreams.Add(1)
				_, span := noop.NewTracerProvider().Tracer("test").Start(t.Context(), "finish-slot")
				s := slot{active: true, span: span, stateMachine: m.parser.NewStateMachine(), finishReason: FinishReasonStop,
					job: &chatJob{ctx: t.Context(), ch: make(chan ChatResponse, 8), params: Params{Stream: stream}, object: ObjectChatText}}
				if got := e.processDecodedPiece(&s, stopPiece{content: raw}, -1, false); got.err != nil {
					t.Fatal(got.err)
				}
				if stream && len(s.stateMachine.(ToolCallDeltaStreamer).StartedToolCalls()) != 1 {
					t.Fatal("expected an announced tool call")
				}
				e.finishSlot(&s, nil)
				got := logs.String()
				if !strings.Contains(got, "parse-error") || strings.Contains(got, "privateKey") != insecure || strings.Contains(got, "privateValue") != insecure {
					t.Errorf("stream=%t insecure=%t: got %s, want parse diagnostics with sensitive fields only when enabled", stream, insecure, got)
				}
			}
		}
	}
}

func TestFinishSlotReportsReconciledStopGateUsage(t *testing.T) {
	ctx := t.Context()
	_, span := noop.NewTracerProvider().Tracer("test").Start(ctx, "finish-slot")
	responses := make(chan ChatResponse, 3)
	s := slot{
		active:       true,
		job:          &chatJob{ctx: ctx, ch: responses, id: "id", object: ObjectChatText},
		span:         span,
		reasonFlag:   1,
		stopGate:     newStopGate([]string{"Answer END"}),
		stateMachine: &flushStateMachine{classifyResult: Result{Channel: ChannelAnswer, Content: "Answer"}},
		finishReason: FinishReasonLength,
	}
	s.job.params.Stream = true
	s.job.params.IncludeUsage = true
	piece := stopPiece{content: "Answer", provisionalReason: true}
	accountStopPiece(&s, piece)
	if emitted, matched := s.stopGate.feed(piece); matched || len(emitted) != 0 {
		t.Fatalf("stop gate feed: got emitted=%v matched=%t, want pending", emitted, matched)
	}

	e := batchEngine{model: &Model{log: noopLog}}
	e.model.activeStreams.Add(1)
	e.speculation = speculation.NewDisabled(&e)
	e.finishSlot(&s, nil)

	var answer string
	var usage *Usage
	for resp := range responses {
		if len(resp.Choices) == 1 && resp.Choices[0].Delta != nil {
			answer += resp.Choices[0].Delta.Content
		}
		if resp.Usage != nil {
			usage = resp.Usage
		}
	}
	if answer != "Answer" {
		t.Errorf("streamed answer: got %q, want %q", answer, "Answer")
	}
	if usage == nil {
		t.Fatal("stream did not include final usage")
	}
	if reasoning := usage.CompletionTokensDetails.ReasoningTokens; reasoning != 0 || usage.CompletionTokens != 1 || usage.TotalTokens != 1 {
		t.Errorf("final usage: got reasoning=%d completion=%d total=%d, want 0/1/1", reasoning, usage.CompletionTokens, usage.TotalTokens)
	}
}

func TestReconcileParserEOGRemainder(t *testing.T) {
	released := stopPiece{content: "released", provisionalReason: true}
	pending := stopPiece{content: "pending", provisionalReason: true}
	discarded := stopPiece{content: "discarded", provisionalReason: true}
	s := slot{
		reasonTokens: 3,
		stopGate: &stopGate{
			pending:   []stopPiece{pending},
			discarded: []stopPiece{discarded},
		},
	}

	reconcileParserEOGRemainder(&s, []stopPiece{released})

	if s.reasonTokens != 0 || s.completionTokens != 3 {
		t.Fatalf("tokens: got reasoning=%d completion=%d, want 0/3", s.reasonTokens, s.completionTokens)
	}
	if len(s.stopGate.pending) != 0 || len(s.stopGate.discarded) != 0 {
		t.Fatalf("stop gate was not drained: %+v", s.stopGate)
	}
}

func TestRetainAndStreamResultUsesCleanedContentConsistently(t *testing.T) {
	tests := []struct {
		name           string
		nonStreaming   bool
		result         Result
		reasonFlag     int
		completionFlag int
		wantContent    string
		wantReasoning  string
		wantDelta      bool
		wantLogprobs   int
	}{
		{name: "answer transition CRLF", result: Result{Channel: ChannelAnswer, Content: "\n\n"}, completionFlag: 1},
		{name: "reasoning transition CRLF", result: Result{Channel: ChannelReasoning, Content: "\n"}, reasonFlag: 1},
		{name: "answer content", result: Result{Channel: ChannelAnswer, Content: "answer"}, completionFlag: 2, wantContent: "answer", wantDelta: true, wantLogprobs: 1},
		{name: "reasoning content", result: Result{Channel: ChannelReasoning, Content: "thought"}, reasonFlag: 2, wantReasoning: "thought", wantDelta: true, wantLogprobs: 1},
		{name: "non-streaming answer", nonStreaming: true, result: Result{Channel: ChannelAnswer, Content: "answer"}, completionFlag: 2, wantContent: "answer", wantLogprobs: 1},
		{name: "non-streaming reasoning", nonStreaming: true, result: Result{Channel: ChannelReasoning, Content: "thought"}, reasonFlag: 2, wantReasoning: "thought", wantLogprobs: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ch := make(chan ChatResponse, 1)
			logprob := ContentLogprob{}
			s := slot{
				job:            &chatJob{ctx: context.Background(), ch: ch, id: "id", object: ObjectChatText},
				reasonFlag:     tt.reasonFlag,
				completionFlag: tt.completionFlag,
				currentLogprob: &logprob,
				logprobsData:   []ContentLogprob{logprob},
			}
			s.job.params.Stream = !tt.nonStreaming
			e := batchEngine{model: &Model{}}

			if err := e.retainAndStreamResult(&s, tt.result, 1, &logprob, 0); err != nil {
				t.Fatalf("retainAndStreamResult: %v", err)
			}

			if got := s.finalContent.String(); got != tt.wantContent {
				t.Errorf("finalContent: got %q, want %q", got, tt.wantContent)
			}
			if got := s.finalReasoning.String(); got != tt.wantReasoning {
				t.Errorf("finalReasoning: got %q, want %q", got, tt.wantReasoning)
			}
			if got := len(s.logprobsData); got != tt.wantLogprobs {
				t.Errorf("logprobsData: got %d entries, want %d", got, tt.wantLogprobs)
			}
			if tt.wantDelta {
				resp := <-ch
				if got := resp.Choices[0].Delta.Content; got != tt.wantContent {
					t.Errorf("delta content: got %q, want %q", got, tt.wantContent)
				}
				if got := resp.Choices[0].Delta.Reasoning; got != tt.wantReasoning {
					t.Errorf("delta reasoning: got %q, want %q", got, tt.wantReasoning)
				}
			} else if len(ch) != 0 {
				t.Errorf("deltas: got %d, want 0", len(ch))
			}
		})
	}
}

type flushStateMachine struct {
	result         Result
	results        []Result
	classifyResult Result
	classifyEOG    bool
}

func (sm *flushStateMachine) Classify(string) (Result, bool) {
	return sm.classifyResult, sm.classifyEOG
}

func (sm *flushStateMachine) Reset() {}

func (sm *flushStateMachine) Flush() Result {
	if len(sm.results) > 0 {
		result := sm.results[0]
		sm.results = sm.results[1:]
		return result
	}
	result := sm.result
	sm.result = Result{}
	return result
}
