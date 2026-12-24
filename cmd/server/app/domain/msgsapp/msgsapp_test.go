package msgsapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/mid"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
)

func TestMessagesRejectRemoteImageBeforeStreaming(t *testing.T) {
	const image = `{"type":"image","source":{"type":"url","url":"https://example.org/image.png"}}`
	for _, tt := range []struct {
		name     string
		messages string
	}{
		{"user", `[{"role":"user","content":[` + image + `]}]`},
		{"tool result", `[{"role":"assistant","content":[{"type":"tool_use","id":"call","name":"lookup","input":{}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"call","content":[{"type":"text","text":"ok"},` + image + `]}]}]`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"model":"test","max_tokens":10,"stream":true,"messages":` + tt.messages + `}`
			if err := decodeMessagesRequest(t, body).Validate(); err == nil {
				t.Fatal("Validate accepted a remote image")
			}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/messages", strings.NewReader(body))
			var a app // Validation must finish before pool acquisition or SSE setup.
			resp := a.messages(r.Context(), r)
			if e, ok := resp.(*errs.Error); !ok || e.HTTPStatus() != http.StatusBadRequest {
				t.Errorf("messages: got %v, want HTTP 400", resp)
			}
		})
	}
}

func TestStreamStateSendEventReportsTransportErrors(t *testing.T) {
	errWrite := errors.New("write failed")
	errFlush := errors.New("flush failed")

	tests := []struct {
		name     string
		writeErr error
		flushErr error
		wantErr  error
	}{
		{name: "success"},
		{name: "write failure", writeErr: errWrite, wantErr: errWrite},
		{name: "flush failure", flushErr: errFlush, wantErr: errFlush},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := eventResponseWriter{
				header:   make(http.Header),
				writeErr: tt.writeErr,
				flushErr: tt.flushErr,
			}
			state := streamState{w: &w}

			err := state.sendEvent("message_stop", map[string]string{"type": "message_stop"})
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("sendEvent error: got %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestMessagesStreamOutcome(t *testing.T) {
	errorCount := func() float64 {
		t.Helper()
		families, err := metrics.Gatherer().Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, family := range families {
			if family.GetName() == "errors" {
				return family.Metric[0].GetCounter().GetValue()
			}
		}
		t.Fatal("missing errors counter")
		return 0
	}
	failure := model.ChatResponseErr("request-id", "chat.completion.chunk", "model", 0, errors.New("required tool missing: sensitive internal path"), model.Usage{})
	limit := model.ChatResponse{ID: "request-id", Choices: []model.Choice{{FinishReasonPtr: new(model.FinishReasonLength)}}}
	usage := model.ChatResponse{Usage: &model.Usage{}}
	for _, tt := range []struct {
		name       string
		chunks     []model.ChatResponse
		wantErrors int
	}{
		{"generation error", []model.ChatResponse{failure, failure}, 1},
		{"missing usage", []model.ChatResponse{limit}, 1},
		{"missing finish", []model.ChatResponse{usage}, 1},
		{"output limit", []model.ChatResponse{limit, usage}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			ch := make(chan model.ChatResponse, len(tt.chunks))
			for _, chunk := range tt.chunks {
				ch <- chunk
			}
			close(ch)
			h := mid.Metrics()(func(ctx context.Context, _ *http.Request) web.Encoder {
				return streamResponse(writeStream(ctx, rr, ch))
			})
			before := errorCount()
			resp, ok := h(t.Context(), nil).(web.NoResponse)
			if !ok || (resp.ResponseError() != nil) != (tt.wantErrors == 1) {
				t.Fatalf("unexpected committed response: %+v", resp)
			}
			if got := errorCount() - before; got != float64(tt.wantErrors) {
				t.Errorf("HTTP errors: got %v, want %d", got, tt.wantErrors)
			}
			body := rr.Body.String()
			if strings.Count(body, "event: error") != tt.wantErrors || strings.Count(body, "Internal Server Error") != tt.wantErrors || strings.Contains(body, "sensitive") || strings.Count(body, "event: message_stop") != 1-tt.wantErrors {
				t.Errorf("unexpected terminal events: %s", body)
			}
		})
	}
}

func TestMessagesIncompleteStream(t *testing.T) {
	for _, tt := range []struct {
		name       string
		finish     bool
		cause      error
		wantErrors int
	}{
		{"text EOF", false, nil, 1},
		{"deadline after text", false, context.DeadlineExceeded, 1},
		{"deadline before usage", true, context.DeadlineExceeded, 1},
		{"disconnect", false, context.Canceled, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				rr := httptest.NewRecorder()
				ch := make(chan model.ChatResponse)
				var committed bool
				var err error
				go func() { committed, err = writeStream(ctx, rr, ch) }()
				ch <- model.ChatResponse{ID: "id", Choices: []model.Choice{{Delta: &model.ResponseMessage{Content: "hi"}}}}
				if tt.finish {
					ch <- model.ChatResponse{Choices: []model.Choice{{FinishReasonPtr: new(model.FinishReasonStop)}}}
				}
				synctest.Wait()
				switch tt.cause {
				case context.DeadlineExceeded:
					synctest.Sleep(time.Second)
				case context.Canceled:
					cancel()
				}
				close(ch)
				synctest.Wait()
				if !committed || err == nil || (tt.cause != nil && !errors.Is(err, tt.cause)) {
					t.Fatalf("committed=%t error=%v, want true and failure %v", committed, err, tt.cause)
				}
				if got := rr.Body.String(); strings.Contains(got, "event: message_stop") || strings.Contains(got, "event: message_delta") || strings.Count(got, "event: error") != tt.wantErrors {
					t.Errorf("incomplete stream: %s", got)
				}
			})
		})
	}
	ch := make(chan model.ChatResponse)
	close(ch)
	if committed, err := writeStream(t.Context(), httptest.NewRecorder(), ch); committed || err == nil {
		t.Fatal("expected precommit failure for empty stream")
	}
}

type eventResponseWriter struct {
	header   http.Header
	writeErr error
	flushErr error
}

func (w *eventResponseWriter) Header() http.Header {
	return w.header
}

func (w *eventResponseWriter) Write(data []byte) (int, error) {
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	return len(data), nil
}

func (w *eventResponseWriter) WriteHeader(int) {}

func (w *eventResponseWriter) FlushError() error {
	return w.flushErr
}

func TestToOpenAIMaxTokens(t *testing.T) {
	d := toOpenAI(MessagesRequest{MaxTokens: 32})

	if got := d["max_tokens"]; got != 32 {
		t.Errorf("max_tokens: got %v, want 32", got)
	}
}

func TestToOpenAIForwardsTopK(t *testing.T) {
	topK := 17
	d := toOpenAI(MessagesRequest{TopK: &topK})

	if got := d["top_k"]; got != topK {
		t.Errorf("top_k: got %v, want %d", got, topK)
	}
}

func TestToMessagesResponseToolInputIsObject(t *testing.T) {
	resp := model.ChatResponse{
		Choices: []model.Choice{
			{
				Message: &model.ResponseMessage{
					ToolCalls: []model.ResponseToolCall{
						{
							ID: "call-1",
							Function: model.ResponseToolCallFunction{
								Name: "bash",
								Arguments: model.ToolCallArguments{
									"command": "echo hello",
								},
							},
						},
					},
				},
			},
		},
	}

	data, err := json.Marshal(toMessagesResponse(resp))
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}

	var got struct {
		Content []struct {
			Input map[string]any `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	if got, want := got.Content[0].Input["command"], "echo hello"; got != want {
		t.Errorf("input command: got %v, want %v", got, want)
	}
}

func TestToAnthropicStopReason(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "stop", input: model.FinishReasonStop, want: "end_turn"},
		{name: "tool call", input: model.FinishReasonTool, want: "tool_use"},
		{name: "token limit", input: model.FinishReasonLength, want: "max_tokens"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := toAnthropicStopReason(tt.input); got != tt.want {
				t.Errorf("toAnthropicStopReason(%q): got %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestMessagesSDKStreamWireProtocol(t *testing.T) {
	calls := []model.ResponseToolCall{
		{ID: "call-a", Function: model.ResponseToolCallFunction{Name: "lookup", Arguments: model.ToolCallArguments{"id": json.Number("9007199254740993")}}},
		{ID: "call-b", Function: model.ResponseToolCallFunction{Name: "lookup", Arguments: model.ToolCallArguments{}}},
	}
	for _, tt := range []struct {
		name        string
		text        string
		calls       []model.ResponseToolCall
		incremental bool
		reason      string
		wantStop    string
	}{
		{"text", "Hello world", nil, false, model.FinishReasonStop, "end_turn"},
		{"buffered tools", "", calls, false, model.FinishReasonTool, "tool_use"},
		{"incremental text and tools", "Checking now", calls, true, model.FinishReasonTool, "tool_use"},
		{"token limit", "Checking", calls[:1], true, model.FinishReasonLength, "max_tokens"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			ch := make(chan model.ChatResponse, 4+2*len(tt.calls))
			chunk := func(choice model.Choice) {
				ch <- model.ChatResponse{ID: "msg-id", Model: "test-model", Choices: []model.Choice{choice}}
			}
			if tt.text != "" {
				chunk(model.Choice{Delta: &model.ResponseMessage{Content: tt.text[:2]}})
				if len(tt.calls) < 2 {
					chunk(model.Choice{Delta: &model.ResponseMessage{Content: tt.text[2:]}})
				}
			}
			for i, call := range tt.calls {
				if i == 1 && tt.text != "" {
					chunk(model.Choice{Delta: &model.ResponseMessage{Content: tt.text[2:]}})
				}
				if tt.incremental {
					chunk(model.Choice{Delta: &model.ResponseMessage{ToolCallDeltas: []model.ResponseToolCallDelta{{ID: call.ID, Index: i, Function: model.ResponseToolCallDeltaFunction{Name: call.Function.Name}}}}})
				}
				args, err := json.Marshal(map[string]any(call.Function.Arguments))
				if err != nil {
					t.Fatal(err)
				}
				// Completion deltas contain full JSON, not append-only fragments.
				chunk(model.Choice{Delta: &model.ResponseMessage{ToolCallDeltas: []model.ResponseToolCallDelta{{Index: i, Function: model.ResponseToolCallDeltaFunction{Arguments: string(args)}}}}})
			}
			final := model.Choice{Delta: &model.ResponseMessage{}, Message: &model.ResponseMessage{Content: tt.text, ToolCalls: tt.calls}, FinishReasonPtr: &tt.reason}
			chunk(final)
			usage := &model.Usage{PromptTokens: 23, CompletionTokens: 7}
			ch <- model.ChatResponse{Usage: usage}
			close(ch)
			if committed, err := writeStream(t.Context(), rr, ch); !committed || err != nil {
				t.Fatalf("committed=%t, err=%v", committed, err)
			}
			want := toMessagesResponse(model.ChatResponse{ID: "msg-id", Model: "test-model", Choices: []model.Choice{final}, Usage: usage})
			header := rr.Result().Header
			if header.Get("request-id") != want.ID || header.Get("anthropic-request-id") != want.ID {
				t.Errorf("committed IDs: got %v, want %s", header, want.ID)
			}
			var got MessagesResponse
			var args string
			active, starts, stops, messageStops := -1, 0, 0, 0
			for record := range strings.SplitSeq(strings.TrimSpace(rr.Body.String()), "\n\n") {
				name, data, ok := strings.Cut(record, "\ndata: ")
				if !ok {
					t.Fatalf("malformed SSE: %q", record)
				}
				var event struct {
					Type         string               `json:"type"`
					Message      MessageStartMetadata `json:"message"`
					Index        int                  `json:"index"`
					ContentBlock struct {
						Type  string          `json:"type"`
						Text  *string         `json:"text"`
						ID    string          `json:"id"`
						Name  string          `json:"name"`
						Input json.RawMessage `json:"input"`
					} `json:"content_block"`
					Delta struct {
						Text        string `json:"text"`
						PartialJSON string `json:"partial_json"`
						StopReason  string `json:"stop_reason"`
					} `json:"delta"`
					Usage DeltaUsage `json:"usage"`
				}
				if err := json.Unmarshal([]byte(data), &event); err != nil {
					t.Fatal(err)
				}
				if name != "event: "+event.Type {
					t.Fatalf("event name mismatch: %q %s", name, data)
				}
				switch event.Type {
				case "message_start":
					got.ID, got.Model, got.Role, got.Type = event.Message.ID, event.Message.Model, event.Message.Role, event.Message.Type
				case "content_block_start":
					if active != -1 || event.Index != starts {
						t.Fatalf("block start: got index %d active %d, want %d inactive", event.Index, active, starts)
					}
					starts++
					active = event.Index
					if event.ContentBlock.Type == "text" {
						if event.ContentBlock.Text == nil || *event.ContentBlock.Text != "" {
							t.Fatalf("text block must include text:\"\": %s", data)
						}
					} else {
						if event.ContentBlock.Text != nil || string(event.ContentBlock.Input) != "{}" {
							t.Fatalf("tool start must include input:{} and no text: %s", data)
						}
					}
					args = ""
					got.Content = append(got.Content, ResponseContentBlock{Type: event.ContentBlock.Type, ID: event.ContentBlock.ID, Name: event.ContentBlock.Name})
				case "content_block_delta":
					if active != event.Index || active == -1 {
						t.Fatalf("delta outside block: %s", data)
					}
					got.Content[active].Text += event.Delta.Text
					args += event.Delta.PartialJSON
				case "content_block_stop":
					if active != event.Index || active == -1 {
						t.Fatalf("stop outside block: %s", data)
					}
					if got.Content[active].Type == "tool_use" {
						if !json.Valid([]byte(args)) {
							t.Fatalf("invalid arguments: %q", args)
						}
						dec := json.NewDecoder(strings.NewReader(args))
						dec.UseNumber()
						if err := dec.Decode(&got.Content[active].Input); err != nil {
							t.Fatal(err)
						}
					}
					active = -1
					stops++
				case "message_delta":
					got.StopReason = event.Delta.StopReason
					got.Usage = Usage(event.Usage)
					if event.Usage.InputTokens != 23 || event.Usage.OutputTokens != 7 {
						t.Errorf("final usage: got %+v, want 23/7", event.Usage)
					}
				case "message_stop":
					messageStops++
				}
			}
			if got.StopReason != tt.wantStop || starts != stops || messageStops != 1 || !reflect.DeepEqual(got, *want) {
				t.Fatalf("stream: got %+v, want %+v, starts/stops=%d/%d messageStops=%d", got, *want, starts, stops, messageStops)
			}
		})
	}
}
