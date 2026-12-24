package kronk

import (
	"sync"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/google/go-cmp/cmp"
)

func TestResponseSharedTypedInput(t *testing.T) {
	input := []model.D{{"role": "user", "content": []model.D{
		{"type": "input_text", "text": "describe"},
		{"type": "input_image", "image_url": "https://example.com/image.png"},
	}}}
	want := input[0].Clone()
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, stream := range []bool{false, true} {
		wg.Go(func() {
			<-start
			d, err := prepareResponseRequest(model.D{"input": input}, stream)
			if err != nil {
				t.Error(err)
				return
			}
			parts := d["messages"].([]model.D)[0]["content"].([]model.D)
			if parts[0]["type"] != "text" || parts[1]["type"] != "image_url" {
				t.Errorf("stream=%t: got %#v, want text and image_url", stream, parts)
			}
		})
	}
	close(start)
	wg.Wait()
	if diff := cmp.Diff(want, input[0]); diff != "" {
		t.Errorf("caller input changed (-want +got):\n%s", diff)
	}
}

func TestResponseEventOwnership(t *testing.T) {
	d := model.D{
		"input": "hello", "user": "client", "instructions": "answer", "max_output_tokens": 10,
		"metadata":    model.D{"tags": []any{"one"}},
		"reasoning":   model.D{"effort": "low", "summary": "auto"},
		"text":        model.D{"format": model.D{"type": "json_schema", "strict": true, "schema": model.D{"enum": []string{"yes"}}}},
		"tool_choice": model.D{"type": "function", "name": "lookup"},
		"tools": []model.D{
			{"type": "function", "name": "lookup", "parameters": model.D{"properties": model.D{"id": model.D{"type": "integer"}}}},
			{"type": "function", "function": model.D{"name": "list", "parameters": model.D{"required": []string{"id"}}}},
		},
	}
	want := d.Clone()
	ss := streamState{d: d}
	start := ss.start()
	if ss.d != nil {
		t.Error("stream retained request snapshot after start")
	}
	d["metadata"].(model.D)["tags"].([]any)[0] = "updated"
	for _, r := range []*ResponseResponse{start[0].Response, start[1].Response, &ss.terminal} {
		if got := r.Metadata["tags"].([]any)[0]; got != "one" {
			t.Errorf("metadata tag after caller mutation: got %v, want one", got)
		}
	}
	d["metadata"].(model.D)["tags"].([]any)[0] = "one"
	mutate := func(r *ResponseResponse) {
		*r.User, *r.Instructions, *r.MaxOutputTokens = "other", "ignore", 0
		*r.Reasoning.Effort, *r.Reasoning.Summary = "high", "none"
		r.Metadata["tags"].([]any)[0] = "two"
		*r.Text.Format.Strict = false
		(*r.Text.Format.Schema)["enum"].([]string)[0] = "no"
		r.ToolChoice.(model.D)["name"] = "changed"
		tool := r.Tools[0].(model.D)
		tool["name"] = "changed"
		tool["parameters"].(model.D)["properties"].(model.D)["id"].(model.D)["type"] = "string"
		r.Tools[1].(model.D)["parameters"].(model.D)["required"].([]string)[0] = "other"
		r.Tools[0] = nil
	}
	mutate(start[0].Response)
	ss.process(model.ChatResponse{Choices: []model.Choice{{FinishReasonPtr: new(model.FinishReasonStop)}}})
	final := ss.complete()[0].Response
	check := func(name string, r *ResponseResponse) {
		expected := streamState{d: want}
		got := *r
		got.ID, got.Status, got.CompletedAt = "", "in_progress", nil
		got.Output = []ResponseOutputItem{}
		if diff := cmp.Diff(expected.buildInProgressResponse(), got); diff != "" {
			t.Errorf("%s (-want +got):\n%s", name, diff)
		}
	}
	check("in progress", start[1].Response)
	check("completed", final)
	mutate(final)
	check("after completion", start[1].Response)
	reused := toChatResponseToResponses(model.ChatResponse{}, d)
	check("reused", &reused)
	mutate(&reused)
	if diff := cmp.Diff(want, d); diff != "" {
		t.Errorf("request changed (-want +got):\n%s", diff)
	}
}

func TestResponseOutputEventOwnership(t *testing.T) {
	var ss streamState
	events := ss.handleTextDelta(nil, "answer")
	events = append(events, ss.handleToolCalls([]model.ResponseToolCall{{ID: "call"}})...)
	ss.process(model.ChatResponse{Choices: []model.Choice{{FinishReasonPtr: new(model.FinishReasonStop)}}})
	events = append(events, ss.complete()...)
	for _, event := range events {
		if event.OutputIndex != nil {
			if *event.OutputIndex < 0 {
				t.Errorf("%s shares output index", event.Type)
			}
			*event.OutputIndex = -1
		}
		if event.ContentIndex != nil {
			if *event.ContentIndex < 0 {
				t.Errorf("%s shares content index", event.Type)
			}
			*event.ContentIndex = -1
		}
		if event.Type == "response.output_item.done" {
			switch event.Item.Type {
			case "message":
				event.Item.Content[0].Text = "changed"
			case "function_call":
				*event.Item.Arguments = "changed"
			}
		}
	}
	output := events[len(events)-1].Response.Output
	if output[0].Content[0].Text != "answer" || *output[1].Arguments == "changed" {
		t.Errorf("final output changed: %#v", output)
	}
}
