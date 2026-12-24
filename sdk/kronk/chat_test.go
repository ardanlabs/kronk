package kronk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestStreamIncludeUsage(t *testing.T) {
	tests := []struct {
		name       string
		d          model.D
		defaultVal bool
		want       bool
	}{
		{name: "omitted defaults false", d: model.D{}, want: false},
		{name: "omitted uses configured default", d: model.D{}, defaultVal: true, want: true},
		{name: "empty options defaults false", d: model.D{"stream_options": model.D{}}, want: false},
		{name: "empty options uses configured default", d: model.D{"stream_options": model.D{}}, defaultVal: true, want: true},
		{name: "D true", d: model.D{"stream_options": model.D{"include_usage": true}}, want: true},
		{name: "D false overrides configured default", d: model.D{"stream_options": model.D{"include_usage": false}}, defaultVal: true, want: false},
		{name: "map true", d: model.D{"stream_options": map[string]any{"include_usage": true}}, want: true},
		{name: "map false overrides configured default", d: model.D{"stream_options": map[string]any{"include_usage": false}}, defaultVal: true, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := streamIncludeUsage(tt.d, tt.defaultVal); got != tt.want {
				t.Errorf("streamIncludeUsage: got %t, want %t", got, tt.want)
			}
		})
	}
}

func TestChatStreamBooleans(t *testing.T) {
	usage := model.Usage{PromptTokens: 11, CompletionTokens: 7, TotalTokens: 18}
	for _, tt := range []struct {
		value any
		want  bool
	}{
		{true, true}, {"true", true}, {"1", true}, {"T", true}, {"", true},
		{false, false}, {"false", false}, {"0", false}, {"F", false},
	} {
		d := model.D{"stream": tt.value, "stream_options": model.D{"include_usage": tt.value}}
		if got := streamRequested(d); got != tt.want {
			t.Errorf("stream %v: got %t, want %t", tt.value, got, tt.want)
		}
		for _, fallback := range []bool{false, true} {
			ch := make(chan model.ChatResponse, 2)
			ch <- model.ChatResponse{Choices: []model.Choice{{FinishReasonPtr: new(model.FinishReasonStop)}}}
			if tt.want {
				ch <- model.ChatResponse{Choices: []model.Choice{}, Usage: &usage}
			}
			close(ch)
			w := httptest.NewRecorder()
			var krn Kronk
			if _, err := krn.writeChatStream(t.Context(), w, ch, streamIncludeUsage(d, fallback)); err != nil {
				t.Fatalf("include_usage %v, default %t: %v", tt.value, fallback, err)
			}
			if got := w.Header().Get("Content-Type"); got != "text/event-stream" {
				t.Errorf("Content-Type: got %q, want text/event-stream", got)
			}
			frames := strings.Split(w.Body.String(), "\n\n")
			if frames[len(frames)-2] != "data: [DONE]" || strings.Contains(frames[0], `"usage":null`) != tt.want {
				t.Fatalf("include_usage %v, default %t: unexpected frames %q", tt.value, fallback, frames)
			}
			if tt.want {
				var trailer model.ChatResponse
				if err := json.Unmarshal([]byte(strings.TrimPrefix(frames[1], "data: ")), &trailer); err != nil {
					t.Fatal(err)
				}
				if trailer.Usage == nil || *trailer.Usage != usage || len(trailer.Choices) != 0 {
					t.Errorf("trailer: got %+v, want empty choices and %+v", trailer, usage)
				}
			}
		}
	}
}

func TestChatStreamIncomplete(t *testing.T) {
	for _, tt := range []struct {
		name   string
		finish bool
		cause  error
	}{
		{"after text", false, nil},
		{"before usage", true, nil},
		{"deadline after text", false, context.DeadlineExceeded},
		{"deadline before usage", true, context.DeadlineExceeded},
		{"disconnect", false, context.Canceled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				ch := make(chan model.ChatResponse)
				w := httptest.NewRecorder()
				done := make(chan error, 1)
				go func() {
					var krn Kronk
					_, err := krn.writeChatStream(ctx, w, ch, tt.finish)
					done <- err
				}()
				ch <- model.ChatResponse{Choices: []model.Choice{{Delta: &model.ResponseMessage{Content: "partial"}}}}
				if tt.finish {
					ch <- model.ChatResponse{Choices: []model.Choice{{FinishReasonPtr: new(model.FinishReasonLength)}}}
				}
				synctest.Wait()
				switch tt.cause {
				case context.DeadlineExceeded:
					synctest.Sleep(time.Second)
				case context.Canceled:
					cancel()
				}
				close(ch)
				err := <-done
				if !errors.Is(err, ErrResponseCommitted) || (tt.cause != nil && !errors.Is(err, tt.cause)) {
					t.Fatalf("got %v, want committed failure with cause %v", err, tt.cause)
				}
				body := w.Body.String()
				if errors.Is(tt.cause, context.Canceled) {
					if strings.Contains(body, "[DONE]") || strings.Contains(body, `"error"`) {
						t.Errorf("unexpected write after disconnect: %q", body)
					}
					return
				}
				if !strings.Contains(body, `data: {"error":`) || !strings.HasSuffix(body, "data: [DONE]\n\n") {
					t.Errorf("got %q, want error followed by [DONE]", body)
				}
			})
		})
	}
}

func TestMarshalChatStreamError(t *testing.T) {
	u := model.Usage{PromptTokens: 11, CompletionTokens: 7, TotalTokens: 18}
	resp := model.ChatResponseErr(
		"id",
		model.ObjectChatText,
		"model",
		0,
		errors.New("inference failed"),
		u,
	)

	data, err := marshalChatStreamError(resp)
	if err != nil {
		t.Fatalf("marshalChatStreamError: %v", err)
	}

	var wire map[string]json.RawMessage
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got, want := len(wire), 2; got != want {
		t.Fatalf("top-level fields: got %d, want %d", got, want)
	}

	var apiErr struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	}
	if err := json.Unmarshal(wire["error"], &apiErr); err != nil {
		t.Fatalf("Unmarshal error: %v", err)
	}
	if got, want := apiErr.Message, "inference failed"; got != want {
		t.Errorf("Message: got %q, want %q", got, want)
	}
	if got, want := apiErr.Type, "server_error"; got != want {
		t.Errorf("Type: got %q, want %q", got, want)
	}
	if got, want := apiErr.Code, "server_error"; got != want {
		t.Errorf("Code: got %q, want %q", got, want)
	}

	var gotUsage model.Usage
	if err := json.Unmarshal(wire["usage"], &gotUsage); err != nil {
		t.Fatalf("Unmarshal usage: %v", err)
	}
	if gotUsage != u {
		t.Errorf("Usage: got %+v, want %+v", gotUsage, u)
	}
}

func TestSSEFrameReuse(t *testing.T) {
	var w streamResponseWriter
	var frame sseFrame
	for _, event := range []struct{ name, data string }{
		{"response.output_text.delta", `{"delta":"hello"}`},
		{"response.completed", `{"id":1}`},
		{"", `{"choices":[]}`},
	} {
		if err := frame.write(&w, event.name, []byte(event.data)); err != nil {
			t.Fatal(err)
		}
	}
	const want = "event: response.output_text.delta\ndata: {\"delta\":\"hello\"}\n\n" +
		"event: response.completed\ndata: {\"id\":1}\n\n" +
		"data: {\"choices\":[]}\n\n"
	if got := w.data.String(); got != want || w.writes != 3 || w.flushes != 3 {
		t.Errorf("got %q (%d writes, %d flushes), want %q with one write and flush per event", got, w.writes, w.flushes, want)
	}
}

func TestWriteChatStreamErrorTerminatesStream(t *testing.T) {
	resp := model.ChatResponseErr(
		"id",
		model.ObjectChatText,
		"model",
		0,
		errors.New("inference failed"),
		model.Usage{PromptTokens: 11, CompletionTokens: 7, TotalTokens: 18},
	)
	w := streamResponseWriter{header: make(http.Header)}

	var frame sseFrame
	if err := frame.writeChatStreamError(&w, resp); err != nil {
		t.Fatalf("writeChatStreamError: %v", err)
	}

	frames := strings.Split(w.data.String(), "\n\n")
	if got, want := len(frames), 3; got != want {
		t.Fatalf("frame count including trailing separator: got %d, want %d", got, want)
	}
	if !strings.HasPrefix(frames[0], "data: {\"error\":") {
		t.Errorf("error frame: got %q, want error event", frames[0])
	}
	if got, want := frames[1], "data: [DONE]"; got != want {
		t.Errorf("terminal frame: got %q, want %q", got, want)
	}
	if got, want := w.flushes, 2; got != want {
		t.Errorf("flushes: got %d, want %d", got, want)
	}
}

func TestMarshalChatStreamResponseUsage(t *testing.T) {
	u := model.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}
	resp := model.ChatResponse{
		ID:                "chatcmpl-id",
		Object:            model.ObjectChatText,
		Created:           123,
		Model:             "model",
		SystemFingerprint: "fp_kronk",
		Choices:           []model.Choice{{Index: 0}},
		Usage:             &u,
	}

	tests := []struct {
		name             string
		resp             model.ChatResponse
		includeUsage     bool
		wantUsageJSON    string
		wantUsagePresent bool
		wantChoices      int
	}{
		{name: "omitted", resp: resp, wantChoices: 1},
		{name: "ordinary chunk null", resp: func() model.ChatResponse {
			resp := resp
			resp.Usage = nil
			return resp
		}(), includeUsage: true, wantUsageJSON: "null", wantChoices: 1},
		{name: "usage chunk", resp: func() model.ChatResponse {
			resp := resp
			resp.Choices = []model.Choice{}
			return resp
		}(), includeUsage: true, wantUsagePresent: true, wantChoices: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := marshalChatStreamResponse(tt.resp, tt.includeUsage)
			if err != nil {
				t.Fatalf("marshalChatStreamResponse: %v", err)
			}

			var wire struct {
				Choices []model.Choice  `json:"choices"`
				Usage   json.RawMessage `json:"usage"`
			}
			if err := json.Unmarshal(data, &wire); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if got := len(wire.Choices); got != tt.wantChoices {
				t.Errorf("choices: got %d, want %d", got, tt.wantChoices)
			}
			gotUsage := string(wire.Usage)
			if !tt.wantUsagePresent && gotUsage != tt.wantUsageJSON {
				t.Errorf("usage: got %s, want %s", gotUsage, tt.wantUsageJSON)
			}
			if tt.wantUsagePresent {
				var got model.Usage
				if err := json.Unmarshal(wire.Usage, &got); err != nil {
					t.Fatalf("Unmarshal usage: %v", err)
				}
				if got.TotalTokens != u.TotalTokens {
					t.Errorf("TotalTokens: got %d, want %d", got.TotalTokens, u.TotalTokens)
				}
			}
		})
	}
}

func TestChatValidatesRequestBeforeAdmission(t *testing.T) {
	tests := []struct {
		name string
		d    model.D
		want error
	}{
		{name: "missing", d: model.D{}, want: model.ErrMessagesMissing},
		{name: "invalid", d: model.D{"messages": "invalid"}, want: model.ErrMessagesInvalid},
		{
			name: "required without tools",
			d: model.D{
				"messages":    []model.D{{"role": "user", "content": "hello"}},
				"tool_choice": "required",
			},
			want: model.ErrInvalidRequest,
		},
		{
			name: "chat template kwargs non-object",
			d: model.D{
				"messages":             []model.D{{"role": "user", "content": "hello"}},
				"chat_template_kwargs": false,
			},
			want: model.ErrInvalidRequest,
		},
		{
			name: "chat template kwargs self-reference",
			d: model.D{
				"messages": []model.D{{"role": "user", "content": "hello"}},
				"chat_template_kwargs": model.D{
					"chat_template_kwargs": model.D{},
				},
			},
			want: model.ErrInvalidRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var krn Kronk

			if _, err := krn.Chat(t.Context(), tt.d); !errors.Is(err, tt.want) {
				t.Errorf("Chat: got %v, want %v", err, tt.want)
			}
			if _, err := krn.ChatStreaming(t.Context(), tt.d); !errors.Is(err, tt.want) {
				t.Errorf("ChatStreaming: got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestHTTPStreamFlushFailureReleasesAdmission(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 {
		t.Skip("Qwen3-0.6B model not downloaded")
	}
	if err := Init(); err != nil {
		t.Fatal(err)
	}

	for _, api := range []string{"chat", "responses"} {
		t.Run(api, func(t *testing.T) {
			krn, err := New(model.WithModelFiles(path.ModelFiles), model.WithContextWindow(2048),
				model.WithNSeqMax(1), model.WithQueueDepth(1))
			if err != nil {
				t.Fatal(err)
			}
			// Keep the caller alive through unload. An abandoned stream longer
			// than the output buffer would otherwise block the only permit.
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cause := errors.New("connection lost")
			w := streamResponseWriter{header: make(http.Header), flushErr: cause}
			const prompt = "Count to 1000, one number per line, without skipping numbers."
			if api == "chat" {
				_, err = krn.ChatStreamingHTTP(ctx, &w, model.D{
					"messages": model.Messages(model.TextMessage(model.RoleUser, prompt)),
					"stream":   true, "max_tokens": 512,
				})
			} else {
				_, err = krn.ResponseStreamingHTTP(ctx, &w, model.D{"input": prompt, "stream": true, "max_output_tokens": 512})
			}
			if !errors.Is(err, cause) || !errors.Is(err, ErrResponseCommitted) {
				t.Errorf("got %v, want committed response and flush error", err)
			}
			if err := krn.Unload(ctx); err != nil {
				t.Errorf("unload after failed flush: %v", err)
				cancel()
				if err := krn.Unload(t.Context()); err != nil {
					t.Errorf("cleanup: %v", err)
				}
			}
		})
	}
}

func TestWriteAndFlush(t *testing.T) {
	errWrite := errors.New("write failed")
	errFlush := errors.New("flush failed")

	tests := []struct {
		name      string
		writeErr  error
		flushErr  error
		wantErr   error
		wantFlush int
	}{
		{name: "success", wantFlush: 1},
		{name: "write failure", writeErr: errWrite, wantErr: errWrite},
		{name: "flush failure", flushErr: errFlush, wantErr: errFlush, wantFlush: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := streamResponseWriter{
				header:   make(http.Header),
				writeErr: tt.writeErr,
				flushErr: tt.flushErr,
			}

			err := writeAndFlush(&w, []byte("event"))
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("writeAndFlush error: got %v, want %v", err, tt.wantErr)
			}
			if got := w.flushes; got != tt.wantFlush {
				t.Errorf("flushes: got %d, want %d", got, tt.wantFlush)
			}
		})
	}
}

func TestSupportsResponseFlush(t *testing.T) {
	w := flushErrorResponseWriter{header: make(http.Header)}
	if !supportsResponseFlush(&w) {
		t.Fatal("FlushError writer reported unsupported")
	}

	wrapped := unwrapResponseWriter{
		ResponseWriter: &w,
		header:         make(http.Header),
	}
	if !supportsResponseFlush(&wrapped) {
		t.Fatal("wrapped FlushError writer reported unsupported")
	}
}

type streamResponseWriter struct {
	header   http.Header
	writeErr error
	flushErr error
	writes   int
	flushes  int
	data     bytes.Buffer
}

func (w *streamResponseWriter) Header() http.Header {
	return w.header
}

func (w *streamResponseWriter) Write(data []byte) (int, error) {
	w.writes++
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	return w.data.Write(data)
}

func (w *streamResponseWriter) WriteHeader(int) {}

func (w *streamResponseWriter) Flush() {
	w.flushes++
}

func (w *streamResponseWriter) FlushError() error {
	w.flushes++
	return w.flushErr
}

type flushErrorResponseWriter struct {
	header http.Header
}

func (w *flushErrorResponseWriter) Header() http.Header {
	return w.header
}

func (w *flushErrorResponseWriter) Write(data []byte) (int, error) {
	return len(data), nil
}

func (w *flushErrorResponseWriter) WriteHeader(int) {}

func (w *flushErrorResponseWriter) FlushError() error {
	return nil
}

type unwrapResponseWriter struct {
	http.ResponseWriter
	header http.Header
}

func (w *unwrapResponseWriter) Header() http.Header {
	return w.header
}

func (w *unwrapResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
