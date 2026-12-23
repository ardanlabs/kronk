package kronk

import (
	"encoding/json"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/google/go-cmp/cmp"
)

func TestResponsesOutputParity(t *testing.T) {
	for _, tt := range []struct {
		name      string
		finish    string
		intro     string
		reasoning string
		answer    string
	}{
		{"empty stop", model.FinishReasonStop, "", "", ""},
		{"empty length", model.FinishReasonLength, "", "", ""},
		{"reasoning only", model.FinishReasonStop, "", "plan", ""},
		{"early reasoning", model.FinishReasonStop, "", "plan", "answer"},
		{"late reasoning", model.FinishReasonStop, "intro", "plan", "answer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			msg := model.ResponseMessage{Content: tt.intro + tt.answer, Reasoning: tt.reasoning}
			terminal := model.ChatResponse{
				Choices: []model.Choice{{Message: &msg, FinishReasonPtr: &tt.finish}},
				Usage:   &model.Usage{PromptTokens: 3, CompletionTokens: 2, TotalTokens: 5},
			}
			var ss streamState
			var events []ResponseStreamEvent
			for _, delta := range []model.ResponseMessage{{Content: tt.intro}, {Reasoning: tt.reasoning}, {Content: tt.answer}} {
				events = append(events, ss.process(model.ChatResponse{Choices: []model.Choice{{Delta: &delta}}})...)
			}
			ss.process(terminal)
			events = append(events, ss.complete()...)
			stream := events[len(events)-1].Response
			for _, event := range events {
				if event.Item != nil && stream.Output[*event.OutputIndex].ID != event.Item.ID {
					t.Errorf("%s: item %q changed index", event.Type, event.Item.ID)
				}
			}
			sync := toChatResponseToResponses(terminal, nil)
			if sync.Status != stream.Status || sync.Usage != stream.Usage {
				t.Errorf("status/usage: got %s %+v, want %s %+v", sync.Status, sync.Usage, stream.Status, stream.Usage)
			}
			// Only generation can set ChatResponse's private ordering bit.
			// Exercise the ordered builder directly for synthetic late reasoning.
			items := sync.Output
			if tt.intro != "" {
				items = buildOutputItems(msg.Content, msg.Reasoning, true, nil, sync.Status)
			}
			wire := func(items []ResponseOutputItem) string {
				for i := range items {
					items[i].ID = ""
				}
				data, err := json.Marshal(items)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			if diff := cmp.Diff(wire(stream.Output), wire(items)); diff != "" {
				t.Errorf("output (-stream +sync):\n%s", diff)
			}
		})
	}
}

func TestResponsesTerminalCalls(t *testing.T) {
	for _, id := range []string{"", "duplicate"} {
		calls := []model.ResponseToolCall{
			{ID: id, Function: model.ResponseToolCallFunction{Name: "lookup", Arguments: model.ToolCallArguments{"id": 1}}},
			{ID: id, Function: model.ResponseToolCallFunction{Name: "delete", Arguments: model.ToolCallArguments{"id": 2}}},
			{ID: "nil", Function: model.ResponseToolCallFunction{Name: "ping"}},
			{ID: "empty", Function: model.ResponseToolCallFunction{Name: "pong", Arguments: model.ToolCallArguments{}}},
		}
		terminal := model.ChatResponse{Choices: []model.Choice{{Message: &model.ResponseMessage{ToolCalls: calls}, FinishReasonPtr: new(model.FinishReasonTool)}}}
		var ss streamState
		events := ss.process(terminal)
		events = append(events, ss.complete()...)
		stream := events[len(events)-1].Response
		sync := toChatResponseToResponses(terminal, nil)
		want := []string{`{"id":1}`, `{"id":2}`, `{}`, `{}`}
		for _, resp := range []ResponseResponse{sync, *stream} {
			if len(resp.Output) != len(calls) {
				t.Errorf("id %q: got %d calls, want %d", id, len(resp.Output), len(calls))
				continue
			}
			for i, item := range resp.Output {
				if item.Arguments == nil {
					t.Fatalf("call %d: missing arguments", i)
				}
				if item.Name != calls[i].Function.Name || item.CallID != calls[i].ID || *item.Arguments != want[i] {
					t.Errorf("call %d: got %s(%s), want %s(%s)", i, item.Name, *item.Arguments, calls[i].Function.Name, want[i])
				}
				if i >= 2 {
					var obj map[string]any
					if err := json.Unmarshal([]byte(*item.Arguments), &obj); err != nil || obj == nil || len(obj) != 0 {
						t.Errorf("call %d: got %q, want an empty object after one decode", i, *item.Arguments)
					}
				}
			}
		}
		var deltas, done []string
		for _, event := range events {
			switch event.Type {
			case "response.function_call_arguments.delta":
				deltas = append(deltas, event.Delta)
			case "response.function_call_arguments.done":
				done = append(done, event.Arguments)
			}
		}
		if diff := cmp.Diff([][]string{want, want}, [][]string{deltas, done}); diff != "" {
			t.Errorf("argument deltas/done (-want +got):\n%s", diff)
		}
	}
}
