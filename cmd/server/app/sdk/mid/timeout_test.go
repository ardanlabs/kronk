package mid

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
)

func TestTimeout(t *testing.T) {
	parent := t.Context()

	request := httptest.NewRequest("GET", "/", nil)
	var explicitCtx context.Context
	var requestCtx context.Context

	handler := Timeout(time.Hour)(func(ctx context.Context, r *http.Request) web.Encoder {
		explicitCtx = ctx
		requestCtx = r.Context()
		return web.NewNoResponse()
	})

	handler(parent, request)

	if explicitCtx != requestCtx {
		t.Fatal("handler contexts differ")
	}
	if _, ok := explicitCtx.Deadline(); !ok {
		t.Fatal("explicit context has no deadline")
	}
	select {
	case <-explicitCtx.Done():
	default:
		t.Fatal("explicit context was not cancelled after handler returned")
	}
	select {
	case <-requestCtx.Done():
	default:
		t.Fatal("request context was not cancelled after handler returned")
	}
}

func TestTimeoutExpires(t *testing.T) {
	request := httptest.NewRequest("GET", "/", nil)
	var explicitErr error
	var requestErr error

	handler := Timeout(time.Millisecond)(func(ctx context.Context, r *http.Request) web.Encoder {
		<-ctx.Done()
		explicitErr = ctx.Err()
		requestErr = r.Context().Err()
		return web.NewNoResponse()
	})

	handler(t.Context(), request)

	if !errors.Is(explicitErr, context.DeadlineExceeded) {
		t.Fatalf("explicit context error: got %v, want %v", explicitErr, context.DeadlineExceeded)
	}
	if !errors.Is(requestErr, context.DeadlineExceeded) {
		t.Fatalf("request context error: got %v, want %v", requestErr, context.DeadlineExceeded)
	}
}

func TestTimeoutParentDeadlineWins(t *testing.T) {
	parentDeadline := time.Now().Add(time.Minute)
	parent, cancel := context.WithDeadline(context.Background(), parentDeadline)
	defer cancel()

	request := httptest.NewRequest("GET", "/", nil)
	var gotDeadline time.Time
	handler := Timeout(time.Hour)(func(ctx context.Context, r *http.Request) web.Encoder {
		var ok bool
		gotDeadline, ok = ctx.Deadline()
		if !ok {
			t.Fatal("explicit context has no deadline")
		}
		requestDeadline, ok := r.Context().Deadline()
		if !ok {
			t.Fatal("request context has no deadline")
		}
		if !requestDeadline.Equal(gotDeadline) {
			t.Fatalf("request deadline: got %v, want %v", requestDeadline, gotDeadline)
		}
		return web.NewNoResponse()
	})

	handler(parent, request)

	if !gotDeadline.Equal(parentDeadline) {
		t.Fatalf("deadline: got %v, want %v", gotDeadline, parentDeadline)
	}
}

func TestTimeoutFinalResponse(t *testing.T) {
	app := web.NewApp(func(context.Context, string, ...any) {})
	app.HandlerFunc(http.MethodGet, "", "/", func(ctx context.Context, r *http.Request) web.Encoder {
		<-ctx.Done()
		return errs.FromSDK(ctx.Err())
	}, Timeout(10*time.Millisecond))

	srv := httptest.NewUnstartedServer(app)
	srv.Start()
	defer srv.Close()
	client := srv.Client()
	client.Timeout = time.Second
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusGatewayTimeout {
		t.Errorf("status: got %d, want 504", resp.StatusCode)
	}
}

func TestTimeoutStalledTransport(t *testing.T) {
	const short = 100 * time.Millisecond
	for _, tt := range []struct {
		name              string
		upload            bool
		inference, server time.Duration
	}{
		{"upload", true, short, 0},
		{"progress", false, short, 0},
		{"shorter server read", true, time.Minute, short},
		{"shorter server write", false, time.Minute, short},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := web.NewApp(func(context.Context, string, ...any) {})
			done := make(chan error, 1)
			app.HandlerFunc(http.MethodPost, "", "/", func(ctx context.Context, r *http.Request) web.Encoder {
				if tt.upload {
					_, err := io.Copy(io.Discard, r.Body)
					done <- err
					return web.NewNoResponse()
				}

				w := web.GetWriter(ctx)
				rc := http.NewResponseController(w)
				chunk := make([]byte, 32<<10)
				for {
					_, err := w.Write(chunk)
					if err == nil {
						err = rc.Flush()
					}
					if err != nil {
						done <- err
						return web.NewNoResponseError(err)
					}
				}
			}, Timeout(tt.inference))
			app.HandlerFunc(http.MethodGet, "", "/", func(context.Context, *http.Request) web.Encoder { return nil }, Timeout(tt.inference))

			srv := httptest.NewUnstartedServer(app)
			srv.Config.ReadTimeout = tt.server
			srv.Config.WriteTimeout = tt.server
			srv.Start()
			defer srv.Close()

			conn, err := net.DialTimeout("tcp", srv.Listener.Addr().String(), time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			length := 0
			if tt.upload {
				length = 10
			}
			if _, err := fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: test\r\nContent-Length: %d\r\n\r\n", length); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if ne, ok := errors.AsType[net.Error](err); !ok || !ne.Timeout() {
					t.Fatalf("transport: got %v, want timeout", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("stalled transport did not return")
			}

			client := srv.Client()
			client.Timeout = time.Second
			resp, err := client.Get(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusNoContent {
				t.Errorf("subsequent status: got %d, want 204", resp.StatusCode)
			}
		})
	}
}
