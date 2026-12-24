package imageapp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/mid"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/malina"
	"github.com/ardanlabs/kronk/sdk/malina/model"
)

func TestGenerateImageFailure(t *testing.T) {
	countErrors := func() float64 {
		families, err := metrics.Gatherer().Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range families {
			if f.GetName() == "errors" {
				return f.GetMetric()[0].GetCounter().GetValue()
			}
		}
		t.Fatal("missing errors metric")
		return 0
	}
	for _, tt := range []struct {
		name     string
		progress bool
		cause    error
	}{
		{"admission", false, malina.ErrAdmissionTimeout},
		{"committed", true, errors.New("private backend details")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			generate := func(_ context.Context, p model.GenerateParams) (model.GeneratedImage, error) {
				if tt.progress {
					p.Progress(model.GenerationProgress{Completed: 1, Total: 2})
				}
				return model.GeneratedImage{}, tt.cause
			}
			log := logger.New(io.Discard, logger.LevelError, "TEST", nil)
			handler := mid.Metrics()(mid.Errors(log)(func(ctx context.Context, _ *http.Request) web.Encoder {
				return generateImage(ctx, w, model.NewGenerateParams(), true, generate)
			}))
			before := countErrors()
			resp := handler(t.Context(), httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil))
			body := w.Body.String()
			if err := web.Respond(t.Context(), w, resp); err != nil {
				t.Fatal(err)
			}
			if got := countErrors() - before; got != 1 {
				t.Errorf("error count: got %v, want 1", got)
			}
			if !tt.progress {
				if body != "" || w.Code != http.StatusTooManyRequests || w.Header().Get("Content-Type") != "application/json" {
					t.Errorf("admission: got %d %v %q, want HTTP 429 JSON without events", w.Code, w.Header(), w.Body)
				}
				return
			}
			if nr, ok := resp.(web.NoResponse); !ok || !errors.Is(nr.ResponseError(), tt.cause) {
				t.Errorf("response: got %v, want committed error with original cause", resp)
			}
			if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/event-stream" || body != w.Body.String() {
				t.Errorf("got %d %v %q, want HTTP 200 SSE with no appended response", w.Code, w.Header(), w.Body)
			}
			frames := strings.Split(body, "\n\n")
			if len(frames) != 3 || !strings.HasPrefix(frames[0], "event: progress\n") || !strings.HasPrefix(frames[1], "event: error\n") || frames[2] != "" {
				t.Errorf("got %q, want progress then one error only", body)
			}
			if !strings.Contains(body, "Internal Server Error") || strings.Contains(body, tt.cause.Error()) {
				t.Errorf("got %q, want masked internal error", body)
			}
		})
	}
}

type imageEventWriter struct {
	*httptest.ResponseRecorder
	writes, shortAt, flushes int
}

func (w *imageEventWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == w.shortAt {
		return len(p) - 1, nil
	}
	return w.ResponseRecorder.Write(p)
}

func (w *imageEventWriter) Flush() {
	w.flushes++
}

func TestImageEvent(t *testing.T) {
	result := generationResponse{Created: 1, Data: []generationImageData{{B64JSON: "AQI=", Seed: -1, Width: 128, Height: 64}}}
	const want = "event: result\ndata: " + `{"created":1,"data":[{"b64_json":"AQI=","seed":-1,"width":128,"height":64}]}` + "\n\n"
	w := imageEventWriter{ResponseRecorder: httptest.NewRecorder()}
	if err := writeImageEvent(&w, "result", result); err != nil || w.Body.String() != want || w.flushes != 1 {
		t.Errorf("got %q, %d flushes, %v; want %q, 1 flush, nil", w.Body, w.flushes, err, want)
	}
	for i := range 3 {
		w := imageEventWriter{ResponseRecorder: httptest.NewRecorder(), shortAt: i + 1}
		if err := writeImageEvent(&w, "result", result); !errors.Is(err, io.ErrShortWrite) || w.writes != w.shortAt || w.flushes != 0 {
			t.Errorf("part %d: got %v, %d writes, %d flushes, want stop at short write", i, err, w.writes, w.flushes)
		}
	}
}

func BenchmarkImageResult(b *testing.B) {
	w := httptest.NewRecorder()
	w.Body = nil
	result := generationResponse{Data: []generationImageData{{B64JSON: strings.Repeat("A", 4<<20)}}}
	b.ReportAllocs()
	for b.Loop() {
		if err := writeImageEvent(w, "result", result); err != nil {
			b.Fatal(err)
		}
	}
}
