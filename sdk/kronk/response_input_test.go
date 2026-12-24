package kronk

import (
	"encoding/json"
	"errors"
	"strconv"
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
					ss := streamState{d: request}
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

func TestResponseEffectiveControls(t *testing.T) {
	var krn Kronk
	krn.cfg.DefaultParams.Grammar = `root ::= "custom"`
	for _, tt := range []struct {
		name   string
		fields model.D
		format string
		limit  int
	}{
		{"inherited", model.D{"max_output_tokens": 2}, "text", 2},
		{"explicit", model.D{"grammar": krn.cfg.DefaultParams.Grammar}, "text", 80},
		{"cleared", model.D{"grammar": ""}, "json_object", 80},
		{"schema", model.D{"json_schema": model.D{"type": "integer"}}, "json_schema", 80},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := tt.fields.ShallowClone()
			d["input"] = "hello"
			d["text"] = model.D{"format": model.D{"type": "json_object"}}
			d["max_tokens"], d["max_completion_tokens"] = 7, 80
			original := d.Clone()
			for _, stream := range []bool{false, true} {
				got, err := prepareResponseRequest(d, stream)
				if err != nil {
					t.Fatal(err)
				}
				if _, preferred := d["max_output_tokens"]; preferred {
					if _, competing := got["max_completion_tokens"]; competing || got["max_tokens"] != tt.limit {
						t.Errorf("stream=%t: got %v, want only max_tokens=%d for Chat", stream, got, tt.limit)
					}
				} else if got["max_completion_tokens"] != tt.limit || got["max_tokens"] != 7 {
					t.Errorf("stream=%t: got %v, want unchanged Chat aliases", stream, got)
				}
			}
			echo := krn.responseEcho(d)
			complete := toChatResponseToResponses(model.ChatResponse{}, echo)
			ss := streamState{d: echo}
			start := ss.start()
			for _, resp := range []*ResponseResponse{&complete, start[0].Response, start[1].Response, &ss.terminal} {
				if resp.Text.Format.Type != tt.format || resp.MaxOutputTokens == nil || *resp.MaxOutputTokens != tt.limit {
					t.Errorf("got %+v, want format %q and limit %d", resp, tt.format, tt.limit)
				}
			}
			if diff := cmp.Diff(original, d); diff != "" {
				t.Errorf("caller changed (-want +got):\n%s", diff)
			}
		})
	}
}

func TestResponseExactTokenLimit(t *testing.T) {
	for _, tt := range []struct {
		name string
		d    model.D
		want int64
	}{
		{"output", model.D{"max_output_tokens": json.Number("9007199254740993"), "max_completion_tokens": 5}, 9007199254740993},
		{"completion", model.D{"max_completion_tokens": uint32(32), "max_tokens": 7}, 32},
		{"legacy", model.D{"max_tokens": "9.007199254740993e15"}, 9007199254740993},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if strconv.IntSize == 32 && tt.want > 1<<31-1 {
				t.Skip("limit exceeds a 32-bit int")
			}
			complete := toChatResponseToResponses(model.ChatResponse{}, tt.d)
			ss := streamState{d: tt.d}
			start := ss.start()
			ss.process(model.ChatResponse{Choices: []model.Choice{{FinishReasonPtr: new(model.FinishReasonStop)}}})
			for _, r := range []*ResponseResponse{&complete, start[0].Response, start[1].Response, ss.complete()[0].Response} {
				if r.MaxOutputTokens == nil {
					t.Errorf("%s: missing max_output_tokens, want %d", r.Status, tt.want)
				} else if got := *r.MaxOutputTokens; int64(got) != tt.want {
					t.Errorf("%s: got %d, want %d", r.Status, got, tt.want)
				}
			}
		})
	}
}

func TestResponseFormatPrecedence(t *testing.T) {
	schema := model.D{"name": "answer", "schema": model.D{"type": "integer"}}
	for _, tt := range []struct {
		format model.D
		chat   model.D
	}{
		{model.D{"type": "json_object"}, model.D{"type": "json_object"}},
		{model.D{"type": "json_schema", "name": "answer", "schema": schema["schema"]}, model.D{"type": "json_schema", "json_schema": schema}},
	} {
		for _, d := range []model.D{{}, {"response_format": nil}, {"response_format": model.D{"type": "text"}}} {
			d["input"] = "hello"
			d["text"] = model.D{"format": tt.format}
			want := tt.chat
			if legacy, ok := d["response_format"].(model.D); ok {
				want = legacy
			}
			chat, err := prepareResponseRequest(d, true)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(want, chat["response_format"]); diff != "" {
				t.Errorf("%#v: Chat format (-want +got):\n%s", d, diff)
			}
			complete := toChatResponseToResponses(model.ChatResponse{}, d)
			ss := streamState{d: d}
			start := ss.start()
			for _, resp := range []*ResponseResponse{&complete, start[0].Response, start[1].Response, &ss.terminal} {
				if resp.Text.Format.Type != want["type"] {
					t.Errorf("%#v: got %q, want %q", d, resp.Text.Format.Type, want["type"])
				}
			}
		}
	}
}

func TestResponseFlatInput(t *testing.T) {
	text := model.D{"type": "input_text", "text": "describe"}
	image := model.D{"type": "input_image", "image_url": "https://example.com/image.png"}
	output := model.D{"type": "function_call_output", "output": "ok"}
	unknown := model.D{"type": "input_audio"}
	want := []model.D{{"role": "user", "content": []model.D{
		{"type": "text", "text": "describe"},
		{"type": "image_url", "image_url": model.D{"url": image["image_url"]}},
	}}}
	for _, stream := range []bool{false, true} {
		for _, input := range []any{[]model.D{text, image}, []any{map[string]any(text), map[string]any(image)}} {
			d := model.D{"input": input}
			original, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			got, err := prepareResponseRequest(d, stream)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(want, got["messages"]); diff != "" {
				t.Errorf("stream=%t %T messages (-want +got):\n%s", stream, input, diff)
			}
			after, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(string(original), string(after)); diff != "" {
				t.Errorf("caller changed (-want +got):\n%s", diff)
			}
		}
		for _, input := range []any{
			[]model.D{text, output}, []model.D{output, text}, []model.D{text, unknown},
			[]any{text, output}, []any{output, text}, []any{text, unknown}, []any{text, 42},
		} {
			_, err := prepareResponseRequest(model.D{"input": input}, stream)
			if !errors.Is(err, model.ErrInvalidRequest) || !strings.Contains(err.Error(), "input[1]") {
				t.Errorf("stream=%t %#v: got %v, want indexed invalid request", stream, input, err)
			}
		}
	}
}

func TestResponseHistoryContentParts(t *testing.T) {
	text := model.D{"type": "input_text", "text": "first"}
	image := model.ImageMessage("second", []byte{0xff, 0xd8, 0xff, 0xe1}, "jpeg")[0]
	for _, tt := range []struct {
		name   string
		part   map[string]any
		second model.D
	}{
		{"text", map[string]any{"type": "input_text", "text": " second"}, model.TextMessage("assistant", "ok")},
		{"images", map[string]any{"type": "input_image", "image_url": "data:image/jpeg;base64,/9j/4A=="}, image},
	} {
		for _, key := range []string{"input", "messages"} {
			t.Run(tt.name+"/"+key, func(t *testing.T) {
				for _, content := range []any{[]model.D{text, tt.part}, []any{text, tt.part}, []map[string]any{text, tt.part}} {
					d := model.D{key: []model.D{{"role": "user", "content": content}, tt.second}}
					body, err := json.Marshal(d)
					if err != nil {
						t.Fatal(err)
					}
					var wire model.D
					if err := json.Unmarshal(body, &wire); err != nil {
						t.Fatal(err)
					}
					for _, stream := range []bool{false, true} {
						want, err := prepareResponseRequest(model.MapToModelD(wire), stream)
						if err != nil {
							t.Fatal(err)
						}
						got, err := prepareResponseRequest(d, stream)
						if err != nil {
							t.Fatal(err)
						}
						if diff := cmp.Diff(want, got); diff != "" {
							t.Errorf("stream=%t %T request (-want +got):\n%s", stream, content, diff)
						}
					}
					after, err := json.Marshal(d)
					if err != nil {
						t.Fatal(err)
					}
					if diff := cmp.Diff(string(body), string(after)); diff != "" {
						t.Errorf("%T caller changed (-want +got):\n%s", content, diff)
					}
				}
			})
		}
	}

	parts := []any{"before", []byte{1, 2}, "after"}
	d := model.D{"input": []model.D{{"role": "user", "content": parts}}}
	got, err := prepareResponseRequest(d, false)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(d["input"], got["messages"]); diff != "" {
		t.Errorf("normalized parts changed (-want +got):\n%s", diff)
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

	question := model.D{"role": "user", "content": "lookup"}
	want := []model.D{
		question,
		{"role": "assistant", "tool_calls": []model.D{
			{"type": "function", "id": "a", "function": model.D{"name": "lookup", "arguments": first["arguments"]}},
			{"type": "function", "id": "b", "function": model.D{"name": "list", "arguments": "{}"}},
		}},
		{"role": "tool", "tool_call_id": "a", "content": "ok"},
	}
	for _, stream := range []bool{false, true} {
		for _, input := range []any{[]model.D{question, first, second, output}, []any{question, first, second, output}} {
			got, err := prepareResponseRequest(model.D{"input": input}, stream)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(want, got["messages"]); diff != "" {
				t.Errorf("stream=%t %T messages (-want +got):\n%s", stream, input, diff)
			}
		}
	}
}
