package mux

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/domain/respapp"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/security/auth"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
)

type uploadRoutes struct{}

func (uploadRoutes) Add(app *web.App, cfg Config) {
	respapp.Routes(app, respapp.Config{Log: cfg.Log, AuthorizationMode: auth.Open, InferenceTimeout: cfg.InferenceTimeout})
}

func TestStalledJSONUpload(t *testing.T) {
	const short = 100 * time.Millisecond
	const chunk = "10\r\n" + `{"model":"test"}` + "\r\n0\r\n"
	for _, tt := range []struct {
		name, prefix    string
		chunked         bool
		inference, read time.Duration
	}{
		{"inference inside JSON", `{"model":"test`, false, short, 0},
		{"inference after JSON", `{"model":"test"}`, false, short, 0},
		{"inference chunk trailer", chunk, true, short, 0},
		{"server inside JSON", `{"model":"test`, false, time.Minute, short},
		{"server after JSON", `{"model":"test"}`, false, time.Minute, short},
		{"server chunk trailer", chunk, true, time.Minute, short},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{Log: logger.New(io.Discard, logger.LevelInfo, "TEST", nil), InferenceTimeout: tt.inference}
			srv := httptest.NewUnstartedServer(WebAPI(cfg, uploadRoutes{}))
			srv.Config.ReadTimeout = tt.read
			srv.Listener = web.TrackDeadlines(srv.Config, srv.Listener)
			srv.Start()
			defer srv.Close()

			before := requestCounters(t)
			conn, err := net.DialTimeout("tcp", srv.Listener.Addr().String(), time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}

			// Withhold the final byte or trailer terminator, but keep reading.
			framing := fmt.Sprintf("Content-Length: %d", len(tt.prefix)+1)
			if tt.chunked {
				framing = "Transfer-Encoding: chunked"
			}
			if _, err := fmt.Fprintf(conn, "POST /v1/responses HTTP/1.1\r\nHost: test\r\n%s\r\n\r\n%s", framing, tt.prefix); err != nil {
				t.Fatal(err)
			}
			resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			var appErr errs.Error
			if resp.StatusCode != http.StatusGatewayTimeout || json.Unmarshal(body, &appErr) != nil || appErr.Code != errs.DeadlineExceeded || appErr.Message != "request body read timeout" {
				t.Errorf("response: got %s %q, want sanitized 504 deadline_exceeded", resp.Status, body)
			}
			if !resp.Close {
				t.Error("incomplete upload: got reusable connection, want close")
			}
			after := requestCounters(t)
			for name, want := range map[string]float64{"requests": 1, "errors": 1, "panics": 0} {
				if got := after[name] - before[name]; got != want {
					t.Errorf("%s: got delta %v, want %v", name, got, want)
				}
			}
		})
	}
}
