package model

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/ardanlabs/kronk/sdk/applog"
	"go.opentelemetry.io/otel/trace"
)

// Run decoded output through the real slot's delta and terminal paths.
func collectToolOutput(t *testing.T, p Parser, d D, stream bool, reason, source string, pieces ...string) ([]ResponseToolCallDelta, ChatResponse) {
	t.Helper()
	ch := make(chan ChatResponse, 32)
	e := batchEngine{model: &Model{parser: p, log: noopLog}}
	s := slot{stateMachine: p.NewStateMachine(), span: trace.SpanFromContext(t.Context()), finishReason: reason, stopSource: source,
		job: &chatJob{ctx: t.Context(), ch: ch, d: d, object: ObjectChatText, params: Params{Stream: stream}}}
	s.configureTools()
	var err error
	for _, piece := range pieces {
		out := e.processDecodedPiece(&s, stopPiece{content: piece}, -1, false)
		err = out.err
		if err != nil || out.parserEOG {
			break
		}
	}
	_, err = e.finishSlotOutput(&s, Usage{}, err)
	close(ch)
	var deltas []ResponseToolCallDelta
	var final ChatResponse
	for resp := range ch {
		choice := resp.Choices[0]
		if choice.FinishReason() != "" {
			final = resp
			continue
		}
		data, marshalErr := json.Marshal(choice.Delta)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		var wire struct {
			Calls []ResponseToolCallDelta `json:"tool_calls"`
		}
		if err := json.Unmarshal(data, &wire); err != nil {
			t.Fatal(err)
		}
		deltas = append(deltas, wire.Calls...)
	}
	if len(final.Choices) != 1 || (err != nil) != (final.Choices[0].FinishReason() == FinishReasonError) {
		t.Fatalf("got %+v, %v, want matching terminal result", final, err)
	}
	return deltas, final
}

func TestToolChoiceResult(t *testing.T) {
	p := selectDefaultParser(Fingerprint{Architecture: "qwen3"})
	named := D{"type": "function", "function": D{"name": "lookup"}}
	const lookup = `<tool_call>{"name":"lookup","arguments":{}}</tool_call>`
	const write = `<tool_call>{"name":"write","arguments":{}}</tool_call>`
	for _, tc := range []struct {
		name                         string
		choice                       any
		output, reason, source, want string
	}{
		{"selected", named, lookup, "", "", FinishReasonTool},
		{"wrong", named, write, "", "", FinishReasonError},
		{"missing", named, "answer", "", "", FinishReasonError},
		{"required", "required", "answer", "", "", FinishReasonError},
		{"declared", "required", write, "", "", FinishReasonTool},
		{"undeclared", "required", `<tool_call>{"name":"other","arguments":{}}</tool_call>`, "", "", FinishReasonError},
		{"truncated", named, "answer", FinishReasonLength, "max-tokens", FinishReasonLength},
		{"stopped", "required", "answer", FinishReasonStop, "request-stop", FinishReasonStop},
		{"optional", "auto", "answer", "", "", FinishReasonStop},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, stream := range []bool{false, true} {
				d := D{"tool_choice": tc.choice, "tools": []D{{"type": "function", "function": D{"name": "lookup"}}, {"type": "function", "function": D{"name": "write"}}}}
				applyToolChoice(d)
				deltas, final := collectToolOutput(t, p, d, stream, tc.reason, tc.source, tc.output)
				choice := final.Choices[0]
				if choice.FinishReason() != tc.want || tc.want != FinishReasonTool && len(deltas) != 0 {
					t.Errorf("stream=%t: got %q, %+v, want %q without unselected starts", stream, choice.FinishReason(), deltas, tc.want)
				}
			}
		})
	}
}

func TestToolStreamOrdinals(t *testing.T) {
	for _, last := range []string{"b", "c"} {
		for _, tc := range []struct{ arch, first, second string }{
			{"qwen3", `<tool_call>{"name":"a","arguments":{"x":1}}{"name":"b","arguments":{"x":2}}</tool_call>`, `<tool_call>{"name":"` + last + `","arguments":{"x":3}}</tool_call>`},
			{"lfm2", `<|tool_call_start|>[a(x=1), b(x=2)]<|tool_call_end|>`, `<|tool_call_start|>[` + last + `(x=3)]<|tool_call_end|>`},
		} {
			p := selectDefaultParser(Fingerprint{Architecture: tc.arch})
			deltas, final := collectToolOutput(t, p, nil, true, "", "", tc.first, tc.second)
			var calls [3]ResponseToolCallDeltaFunction
			var ids [3]string
			for _, d := range deltas {
				if d.Index < 0 || d.Index >= len(calls) {
					t.Fatalf("%s: unexpected call index %d in %+v", tc.arch, d.Index, deltas)
				}
				calls[d.Index].Name += d.Function.Name
				calls[d.Index].Arguments += d.Function.Arguments
				ids[d.Index] += d.ID
			}
			choice := final.Choices[0]
			if choice.FinishReason() != FinishReasonTool || len(choice.Message.ToolCalls) != 3 {
				t.Fatalf("%s: got %+v, want three completed calls", tc.arch, choice)
			}
			for i, name := range []string{"a", "b", last} {
				call := choice.Message.ToolCalls[i]
				if calls[i].Name != name || calls[i].Arguments != fmt.Sprintf(`{"x":%d}`, i+1) || ids[i] == "" || ids[i] != call.ID || call.Index != i || call.Function.Name != name {
					t.Errorf("%s: index %d: got %+v, final %+v, want %s(%d) with same identity", tc.arch, i, deltas, call, name, i+1)
				}
			}
		}
	}
}

type customIDParser struct{ id string }

func (p customIDParser) Name() string { return "custom" }
func (p customIDParser) NewStateMachine() StateMachine {
	return &flushStateMachine{classifyResult: Result{Channel: ChannelTool, Content: "calls"}}
}
func (p customIDParser) ToolCall(context.Context, applog.Logger, string) []ResponseToolCall {
	return []ResponseToolCall{
		{ID: p.id, Type: "function", Function: ResponseToolCallFunction{Name: "lookup", Arguments: ToolCallArguments{"id": 1}}},
		{ID: p.id, Type: "function", Function: ResponseToolCallFunction{Name: "delete", Arguments: ToolCallArguments{"id": 2}}},
	}
}

func TestCustomToolIDs(t *testing.T) {
	for _, id := range []string{"", "shared"} {
		for _, stream := range []bool{false, true} {
			deltas, final := collectToolOutput(t, customIDParser{id}, nil, stream, "", "", "calls")
			calls := final.Choices[0].Message.ToolCalls
			if len(calls) != 2 || calls[0].ID == "" || calls[1].ID == "" || calls[0].ID == calls[1].ID {
				t.Errorf("stream=%t: got %+v, want distinct nonempty IDs", stream, calls)
			}
			if stream && (len(deltas) != 2 || deltas[0].ID != calls[0].ID || deltas[1].ID != calls[1].ID) {
				t.Errorf("deltas %+v do not match calls %+v", deltas, calls)
			}
		}
	}
}

func TestCompletedChannelOrder(t *testing.T) {
	for _, prefix := range []string{"", "intro"} {
		_, final := collectToolOutput(t, selectDefaultParser(Fingerprint{}), nil, false, "", "", prefix+"<think>plan</think>answer")
		if final.AnswerBeforeReasoning() != (prefix != "") {
			t.Errorf("prefix %q: unexpected channel order", prefix)
		}
	}
}
