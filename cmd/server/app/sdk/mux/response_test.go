package mux

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
)

type responseRoute struct {
	handler web.HandlerFunc
}

func (rr responseRoute) Add(app *web.App, _ Config) {
	app.HandlerFunc(http.MethodPost, "", "/", rr.handler)
}

type typedResponse struct {
	err error
}

func (r typedResponse) Encode() ([]byte, string, error) {
	return []byte(`{}`), "application/json", r.err
}

type failedWriter struct {
	http.ResponseWriter
}

func (failedWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func requestCounters(t *testing.T) map[string]float64 {
	t.Helper()
	families, err := metrics.Gatherer().Gather()
	if err != nil {
		t.Fatal(err)
	}
	values := make(map[string]float64)
	for _, family := range families {
		switch name := family.GetName(); name {
		case "requests", "errors", "panics":
			values[name] = family.Metric[0].GetCounter().GetValue()
		}
	}
	return values
}

func TestResponseOutcome(t *testing.T) {
	const event = "data: first\n\n"
	for _, tt := range []struct {
		name      string
		resp      web.Encoder
		failWrite bool
		wantCode  errs.ErrCode
		wantBody  string
	}{
		{"success", typedResponse{}, false, errs.None, "{}"},
		{"encode", typedResponse{io.ErrUnexpectedEOF}, false, errs.Internal, ""},
		{"write", typedResponse{}, true, errs.Internal, ""},
		{"handled and write", errs.New(errs.InvalidArgument, io.EOF), true, errs.Internal, ""},
		{"panic before", nil, false, errs.Internal, ""},
		{"panic header", nil, false, errs.InternalOnlyLog, ""},
		{"panic flush", nil, false, errs.InternalOnlyLog, ""},
		{"panic implicit", nil, false, errs.InternalOnlyLog, event},
		{"panic SSE", nil, false, errs.InternalOnlyLog, event},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var completed []logger.Record
			var output bytes.Buffer
			log := logger.NewWithEvents(&output, logger.LevelInfo, "TEST", nil, logger.Events{
				Info: func(_ context.Context, record logger.Record) {
					if record.Message == "request completed" {
						completed = append(completed, record)
					}
				},
			})
			route := responseRoute{handler: func(ctx context.Context, r *http.Request) web.Encoder {
				w := web.GetWriter(ctx)
				if _, ok := w.(http.Flusher); ok == tt.failWrite {
					t.Errorf("Flusher: got %v, want %v", ok, !tt.failWrite)
				}
				if tt.resp != nil {
					return tt.resp
				}
				w.Header().Set("Content-Type", "text/event-stream")
				switch tt.name {
				case "panic header":
					w.WriteHeader(http.StatusOK)
				case "panic implicit", "panic SSE":
					if _, err := io.WriteString(w, event); err != nil {
						t.Fatal(err)
					}
				}
				if tt.name == "panic flush" || tt.name == "panic SSE" {
					if err := http.NewResponseController(w).Flush(); err != nil {
						t.Fatal(err)
					}
				}
				panic("private panic")
			}}
			app := WebAPI(Config{Log: log}, route)
			rr := httptest.NewRecorder()
			var w http.ResponseWriter = rr
			if tt.failWrite {
				w = failedWriter{rr}
			}
			before := requestCounters(t)
			app.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", nil))
			after := requestCounters(t)
			want := map[string]float64{"requests": 1, "errors": 0, "panics": 0}
			if tt.wantCode != errs.None {
				want["errors"] = 1
			}
			if tt.resp == nil {
				want["panics"] = 1
			}
			for name, delta := range want {
				if got := after[name] - before[name]; got != delta {
					t.Errorf("%s: got delta %v, want %v", name, got, delta)
				}
			}
			if len(completed) != 1 || completed[0].Attributes["statuscode"] != tt.wantCode {
				t.Errorf("completion: got %v, want one %v", completed, tt.wantCode)
			}
			if tt.name == "panic before" {
				if rr.Code != http.StatusInternalServerError || !json.Valid(rr.Body.Bytes()) || strings.Contains(rr.Body.String(), "private panic") {
					t.Errorf("response: got %d %q, want masked JSON 500", rr.Code, rr.Body.String())
				}
				return
			}
			if got := rr.Body.String(); got != tt.wantBody {
				t.Errorf("body: got %q, want %q", got, tt.wantBody)
			}
		})
	}
}
