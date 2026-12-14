package index

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIndexDeadline(t *testing.T) {
	for _, tt := range []struct {
		name    string
		timeout time.Duration
		want    error
	}{
		{"complete", 2 * time.Minute, nil},
		{"timeout", 50 * time.Millisecond, context.DeadlineExceeded},
		{"interrupt", 2 * time.Minute, context.Canceled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					t.Error(err)
				}
				if tt.want == nil {
					<-time.After(10 * time.Millisecond)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if errors.Is(tt.want, context.Canceled) {
					cancel()
				}
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
					t.Error("request was not canceled")
				}
			}))
			defer srv.Close()
			t.Setenv("KRONK_WEB_API_HOST", srv.URL)
			err := runWeb(ctx, tt.timeout)
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "--timeout") {
				t.Errorf("missing timeout guidance: %v", err)
			}
		})
	}
}
