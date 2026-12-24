package kronk

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

func TestResponseHTTPStreamSelection(t *testing.T) {
	// A writer without Flush rejects SSE before admission. JSON instead
	// reaches request validation, so neither path requires a loaded model.
	w := struct{ http.ResponseWriter }{httptest.NewRecorder()}
	var krn Kronk
	for _, tt := range []struct {
		stream any
		json   bool
	}{{true, false}, {"true", false}, {false, true}, {"false", true}} {
		_, err := krn.ResponseStreamingHTTP(t.Context(), w, model.D{"stream": tt.stream})
		if err == nil || errors.Is(err, ErrResponseCommitted) || errors.Is(err, model.ErrMessagesMissing) != tt.json {
			t.Errorf("stream=%#v: got %v, want JSON validation=%t", tt.stream, err, tt.json)
		}
	}
}

func TestWriteResponseStreamTerminal(t *testing.T) {
	for _, tt := range []struct {
		name  string
		event ResponseStreamEvent
		want  error
		wire  string
	}{
		{"EOF", ResponseStreamEvent{}, io.ErrUnexpectedEOF, "event: response.created"},
		{"forwarding", ResponseStreamEvent{Type: "error", Message: "lost"}, ErrResponseCommitted, `"message":"lost"`},
		{"generation", ResponseStreamEvent{Type: "response.failed", Response: &ResponseResponse{Status: "failed", Error: &ResponseError{Message: "failed"}}}, nil, `"error":{"code":"","message":"failed"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ch := make(chan ResponseStreamEvent, 2)
			ch <- ResponseStreamEvent{Type: "response.created", Response: &ResponseResponse{Status: "in_progress"}}
			if tt.event.Type != "" {
				ch <- tt.event
			}
			close(ch)
			w := httptest.NewRecorder()
			resp, err := writeResponseStream(t.Context(), w, ch)
			if !errors.Is(err, tt.want) || (tt.want != nil && !errors.Is(err, ErrResponseCommitted)) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
			if tt.want == nil && (resp.Status != "failed" || resp.Error == nil) {
				t.Errorf("got %+v, want failed response", resp)
			}
			if w.Header().Get("Content-Type") != "text/event-stream" || !strings.Contains(w.Body.String(), tt.wire) {
				t.Errorf("got %v %s, want SSE containing %q", w.Header(), w.Body, tt.wire)
			}
		})
	}
}

type cancelTerminalWriter struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w cancelTerminalWriter) Flush() {
	w.ResponseRecorder.Flush()
	if w.Body.Len() != 0 {
		w.cancel()
	}
}

func TestWriteResponseStreamTerminalCancellation(t *testing.T) {
	for _, status := range []string{"completed", "incomplete", "failed"} {
		t.Run(status, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			krn := newStreamTestKronk()
			if _, err := krn.acquireAdmission(ctx); err != nil {
				t.Fatal(err)
			}
			ch := make(chan ResponseStreamEvent, 1)
			ch <- ResponseStreamEvent{Type: "response." + status, Response: &ResponseResponse{Status: status}}
			go func() {
				<-ctx.Done()
				krn.releaseAdmission()
				close(ch)
			}()
			w := cancelTerminalWriter{httptest.NewRecorder(), cancel}
			resp, err := writeResponseStream(ctx, w, ch)
			if err != nil || resp.Status != status || krn.ActiveStreams() != 0 {
				t.Errorf("got %q, %v, %d active, want %q, nil, 0 active", resp.Status, err, krn.ActiveStreams(), status)
			}
		})
	}
}

func TestWriteResponseStreamCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		krn := newStreamTestKronk()
		source := make(chan model.ChatResponse)
		var ss streamState
		ch, err := ss.stream(ctx, krn, func(*model.Model) (<-chan model.ChatResponse, error) { return source, nil })
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		done := make(chan error, 1)
		go func() {
			_, err := writeResponseStream(ctx, w, ch)
			done <- err
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if len(done) != 1 || krn.ActiveStreams() != 1 || !strings.Contains(w.Body.String(), "event: response.in_progress") {
			t.Error("HTTP must return after startup cancellation while admission remains held")
		}
		close(source)
		if err := <-done; !errors.Is(err, context.Canceled) || !errors.Is(err, ErrResponseCommitted) {
			t.Errorf("got %v, want committed cancellation", err)
		}
		for range ch {
		}
	})
}

func TestResponseSnapshotsAfterAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		krn := newStreamTestKronk()
		if _, err := krn.acquireAdmission(t.Context()); err != nil {
			t.Fatal(err)
		}
		metadata := model.D{"tag": "original"}
		ss := streamState{d: model.D{"metadata": metadata}}
		start := func(*model.Model) (<-chan model.ChatResponse, error) {
			metadata["tag"] = "changed at startup"
			source := make(chan model.ChatResponse, 1)
			source <- model.ChatResponse{Choices: []model.Choice{{FinishReasonPtr: new(model.FinishReasonStop)}}}
			close(source)
			return source, nil
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := ss.stream(ctx, krn, start)
			done <- err
		}()
		synctest.Wait()
		if krn.ActiveStreams() != 2 {
			t.Fatal("second stream did not wait for admission")
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want cancellation", err)
		}
		if ss.seq != 0 || ss.terminal.Metadata != nil || metadata["tag"] != "original" {
			t.Fatal("canceled waiter built snapshots or started the model")
		}
		krn.releaseAdmission()

		ch, err := ss.stream(t.Context(), krn, start)
		if err != nil {
			t.Fatal(err)
		}
		var count int
		for event := range ch {
			if event.Response == nil || event.Response.Metadata["tag"] != "original" {
				t.Fatalf("%s: missing or shared metadata", event.Type)
			}
			event.Response.Metadata["tag"] = "changed by reader"
			count++
		}
		if count != 3 || krn.ActiveStreams() != 0 {
			t.Errorf("got %d snapshots, %d active, want 3 snapshots, 0 active", count, krn.ActiveStreams())
		}
	})
}

func TestResponseCancellationSequence(t *testing.T) {
	for _, beforeStart := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			krn := newStreamTestKronk()
			source := make(chan model.ChatResponse, 1)
			var ss streamState
			ch, err := ss.stream(ctx, krn, func(*model.Model) (<-chan model.ChatResponse, error) {
				if beforeStart {
					cancel()
				}
				return source, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if !beforeStart {
				// One batch larger than the entire output buffer.
				source <- model.ChatResponse{Choices: []model.Choice{{Message: &model.ResponseMessage{ToolCalls: make([]model.ResponseToolCall, streamChBuffer)}}}}
				synctest.Wait()
				want = streamChBuffer
				cancel()
			}
			synctest.Wait()
			if len(ch) != want || krn.ActiveStreams() != 1 {
				t.Errorf("got %d events, %d active, want %d events, 1 active", len(ch), krn.ActiveStreams(), want)
			}
			close(source)
			n := 0
			var last ResponseStreamEvent
			for event := range ch {
				if event.SequenceNumber != n {
					t.Errorf("%s: got sequence %d, want %d", event.Type, event.SequenceNumber, n)
				}
				last = event
				n++
			}
			if n != want+1 || last.Type != "error" {
				t.Errorf("got %d events ending with %q, want %d ending with error", n, last.Type, want+1)
			}
			if _, err := krn.acquireAdmission(t.Context()); err != nil {
				t.Fatal(err)
			}
			krn.releaseAdmission()
		})
	}
}

func BenchmarkResponseStream(b *testing.B) {
	b.Run("history", func(b *testing.B) {
		messages := make([]model.D, 256)
		for i := range messages {
			messages[i] = model.D{"role": "user", "content": "hello"}
		}
		d := model.D{"messages": messages}
		for b.Loop() {
			if err := normalizeResponsesItems(d); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("snapshots", func(b *testing.B) {
		tools := make([]model.D, 16)
		for i := range tools {
			tools[i] = model.D{"type": "function", "name": "lookup", "parameters": model.D{"properties": model.D{"id": model.D{"type": "integer"}}}}
		}
		d := model.D{"tools": tools, "metadata": model.D{"tags": []any{"one"}}}
		for b.Loop() {
			ss := streamState{d: d}
			ss.start()
		}
	})
	for name, delta := range map[string]model.ResponseMessage{"text": {Content: "word"}, "reasoning": {Reasoning: "word"}} {
		b.Run(name, func(b *testing.B) {
			chunk := model.ChatResponse{Choices: []model.Choice{{Delta: &delta}}}
			var ss streamState
			ss.process(chunk)
			for b.Loop() {
				ss.process(chunk)
			}
		})
	}
}
