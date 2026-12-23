package kronk

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/google/go-cmp/cmp"
)

func TestResponseDecodedTools(t *testing.T) {
	for _, choice := range []string{`"auto"`, `"required"`, `{"type":"function","name":"lookup"}`} {
		t.Run(choice, func(t *testing.T) {
			body := []byte(`{"input":"hello","tools":[{"type":"function","name":"lookup","parameters":{
				"type":"object","properties":{"key":{"anyOf":[{"type":"string"},{"type":"number"}]}},
				"required":["key"],"examples":[{"key":"a"},null]
			}}],"tool_choice":` + choice + `}`)
			var raw, original, http model.D
			for _, d := range []*model.D{&raw, &original, &http} {
				if err := json.Unmarshal(body, d); err != nil {
					t.Fatal(err)
				}
			}
			http = model.MapToModelD(http)
			for _, stream := range []bool{false, true} {
				want, err := prepareResponseRequest(http, stream)
				if err != nil {
					t.Fatal(err)
				}
				request := responseRequest(raw)
				got, err := prepareResponseRequest(request, stream)
				if err != nil {
					t.Errorf("stream=%t: %v", stream, err)
					continue
				}
				if diff := cmp.Diff(want, got); diff != "" {
					t.Errorf("stream=%t request (-want +got):\n%s", stream, diff)
				}
				var echo ResponseResponse
				if stream {
					ss := streamState{d: responseStreamRequest(request)}
					echo = ss.buildInProgressResponse()
				} else {
					echo = toChatResponseToResponses(model.ChatResponse{}, request)
				}
				if diff := cmp.Diff([]any{http["tools"].([]model.D)[0]}, echo.Tools); diff != "" {
					t.Errorf("stream=%t tools (-want +got):\n%s", stream, diff)
				}
			}
			if diff := cmp.Diff(original, raw); diff != "" {
				t.Errorf("caller changed (-want +got):\n%s", diff)
			}
		})
	}
}

func TestResponseToolHistory(t *testing.T) {
	first := model.D{"type": "function_call", "call_id": "a", "name": "lookup", "arguments": `{"n":9007199254740993}`}
	second := model.D{"type": "function_call", "call_id": "b", "name": "list", "arguments": "{}"}
	output := model.D{"type": "function_call_output", "call_id": "a", "output": "ok"}
	for _, tt := range []struct {
		item  model.D
		field string
		value any
	}{
		{second, "call_id", nil}, {second, "call_id", 123}, {second, "call_id", ""},
		{second, "name", nil}, {second, "name", 123}, {second, "name", "  "},
		{second, "arguments", nil}, {second, "arguments", model.D{}}, {second, "arguments", ""},
		{second, "arguments", "{"}, {second, "arguments", "[]"}, {second, "arguments", "{}{}"},
		{output, "call_id", nil}, {output, "call_id", 123}, {output, "call_id", ""},
	} {
		item := tt.item.ShallowClone()
		item[tt.field] = tt.value
		if tt.value == nil {
			delete(item, tt.field)
		}
		d := model.D{"input": []model.D{first, item}}
		for _, stream := range []bool{false, true} {
			var err error
			var krn Kronk
			if stream {
				_, err = krn.ResponseStreaming(t.Context(), d)
			} else {
				_, err = krn.Response(t.Context(), d)
			}
			if !errors.Is(err, model.ErrInvalidRequest) || !strings.Contains(err.Error(), "[1]") || !strings.Contains(err.Error(), tt.field) {
				t.Errorf("stream=%t %s %s=%#v: got %v, want indexed invalid request", stream, item["type"], tt.field, tt.value, err)
			}
		}
	}

	want := []model.D{
		{"role": "assistant", "tool_calls": []model.D{
			{"type": "function", "id": "a", "function": model.D{"name": "lookup", "arguments": first["arguments"]}},
			{"type": "function", "id": "b", "function": model.D{"name": "list", "arguments": "{}"}},
		}},
		{"role": "tool", "tool_call_id": "a", "content": "ok"},
	}
	for _, stream := range []bool{false, true} {
		got, err := prepareResponseRequest(model.D{"input": []model.D{first, second, output}}, stream)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(want, got["messages"]); diff != "" {
			t.Errorf("stream=%t messages (-want +got):\n%s", stream, diff)
		}
	}
}
