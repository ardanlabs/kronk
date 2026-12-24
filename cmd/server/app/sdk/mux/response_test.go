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
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/domain/downapp"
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

func completionLogger(completed *[]logger.Record) *logger.Logger {
	return logger.NewWithEvents(new(bytes.Buffer), logger.LevelInfo, "TEST", nil, logger.Events{
		Info: func(_ context.Context, record logger.Record) {
			if record.Message == "request completed" {
				*completed = append(*completed, record)
			}
		},
	})
}

func checkCompletion(t *testing.T, before map[string]float64, completed []logger.Record, wantCode errs.ErrCode, wantPanic bool) {
	t.Helper()
	after := requestCounters(t)
	want := map[string]float64{"requests": 1, "errors": 0, "panics": 0}
	if wantCode != errs.None {
		want["errors"] = 1
	}
	if wantPanic {
		want["panics"] = 1
	}
	for name, delta := range want {
		if got := after[name] - before[name]; got != delta {
			t.Errorf("%s: got delta %v, want %v", name, got, delta)
		}
	}
	if len(completed) != 1 || completed[0].Attributes["statuscode"] != wantCode {
		t.Errorf("completion: got %v, want one %v", completed, wantCode)
	}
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
		{"encode canceled", typedResponse{context.Canceled}, false, errs.Internal, ""},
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
			log := completionLogger(&completed)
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
			checkCompletion(t, before, completed, tt.wantCode, tt.resp == nil)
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

type completionRoutes struct {
	cancel context.CancelFunc
}

func (cr completionRoutes) Add(app *web.App, cfg Config) {
	downapp.Routes(app, downapp.Config{Log: cfg.Log})
	app.HandlerFunc(http.MethodGet, "", "/canceled", func(ctx context.Context, r *http.Request) web.Encoder {
		cr.cancel()
		return errs.FromSDK(ctx.Err())
	})
	app.HandlerFunc(http.MethodGet, "", "/write", func(context.Context, *http.Request) web.Encoder {
		return errs.FromSDK(context.Canceled)
	})
	app.RawHandlerFunc(http.MethodGet, "", "/file", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "file.txt", time.Time{}, strings.NewReader("data"))
	})
	app.HandlerFunc(http.MethodGet, "", "/committed", func(ctx context.Context, r *http.Request) web.Encoder {
		http.Error(web.GetWriter(ctx), "partial", http.StatusBadRequest)
		return web.NewNoResponseError(errs.FromSDK(context.Canceled))
	})
}

func TestDownloadPreconditions(t *testing.T) {
	for _, tt := range []struct {
		header, value string
		status        int
		code          errs.ErrCode
	}{
		{"Range", "bytes=10-", http.StatusRequestedRangeNotSatisfiable, errs.OutOfRange},
		{"If-Match", `"old"`, http.StatusPreconditionFailed, errs.FailedPrecondition},
	} {
		t.Run(tt.header, func(t *testing.T) {
			var completed []logger.Record
			app := WebAPI(Config{Log: completionLogger(&completed)}, completionRoutes{})
			r := httptest.NewRequest(http.MethodGet, "/file", nil)
			r.Header.Set(tt.header, tt.value)
			rr := httptest.NewRecorder()
			before := requestCounters(t)
			app.ServeHTTP(rr, r)
			checkCompletion(t, before, completed, tt.code, false)
			if rr.Code != tt.status {
				t.Errorf("status: got %d, want %d", rr.Code, tt.status)
			}
		})
	}
}

func TestResponseCompletion(t *testing.T) {
	for _, tt := range []struct {
		path       string
		failWrite  bool
		wantStatus int
		wantBody   string
		wantCode   errs.ErrCode
	}{
		{"/canceled", false, 0, "", errs.Canceled},
		{"/write", true, http.StatusGatewayTimeout, "", errs.Internal},
		{"/download/bad", false, http.StatusBadRequest, "invalid path\n", errs.InvalidArgument},
		{"/download/models", false, http.StatusServiceUnavailable, "models not configured\n", errs.Unavailable},
		{"/missing", false, http.StatusNotFound, "Not Found\n", errs.NotFound},
		{"/admin/api/session", true, http.StatusOK, "", errs.Internal},
		{"/admin", false, http.StatusPermanentRedirect, "<a href=\"/admin/\">Permanent Redirect</a>.\n\n", errs.None},
		{"/committed", false, http.StatusBadRequest, "partial\n", errs.Canceled},
		{"/committed", true, http.StatusBadRequest, "", errs.Canceled},
	} {
		t.Run(strings.TrimPrefix(tt.path, "/"), func(t *testing.T) {
			var completed []logger.Record
			log := completionLogger(&completed)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			app := WebAPI(Config{Log: log, WebAdminEnabled: true}, completionRoutes{cancel})
			rr := httptest.NewRecorder()
			rr.Code = 0 // Distinguish suppressed delivery from an explicit 200.
			var w http.ResponseWriter = rr
			if tt.failWrite {
				w = failedWriter{rr}
			}
			before := requestCounters(t)
			app.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet, tt.path, nil))
			checkCompletion(t, before, completed, tt.wantCode, false)
			if rr.Code != tt.wantStatus || rr.Body.String() != tt.wantBody {
				t.Errorf("response: got %d %q, want %d %q", rr.Code, rr.Body.String(), tt.wantStatus, tt.wantBody)
			}
		})
	}
}
