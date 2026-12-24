package mid

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
)

func TestTimeoutUnsupportedWriter(t *testing.T) {
	app := web.NewApp(func(context.Context, string, ...any) {})
	app.HandlerFunc(http.MethodPost, "", "/", func(ctx context.Context, r *http.Request) web.Encoder {
		if _, ok := ctx.Deadline(); !ok || ctx != r.Context() {
			t.Error("missing shared timeout context")
		}
		if _, err := io.WriteString(web.GetWriter(ctx), "committed"); err != nil {
			t.Fatal(err)
		}
		_, err := io.Copy(io.Discard, r.Body)
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("read: got %v, want deadline exceeded", err)
		}
		return errs.New(errs.InvalidArgument, err)
	}, Timeout(time.Second))

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", iotest.ErrReader(os.ErrDeadlineExceeded))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Body.String() != "committed" {
		t.Errorf("response: got %d %q, want only committed response", w.Code, w.Body.String())
	}
}

// Use net/http's real request loop with a virtual clock and one persistent
// connection. Inspect socket deadlines before EOF starts a background read.
func TestTimeoutAbsoluteDeadlines(t *testing.T) {
	const inference = 8 * time.Second
	const grace = 250 * time.Millisecond
	for _, tt := range []struct {
		name                        string
		read, write, headers, outer time.Duration
		wantRead, wantWrite         time.Duration
	}{
		{"slow headers", 10 * time.Second, 12 * time.Second, 6 * time.Second, 0, 4 * time.Second, inference + grace},
		{"slow middleware", 10 * time.Second, 12 * time.Second, 0, 5 * time.Second, 5 * time.Second, 7 * time.Second},
		{"disabled", 0, 0, 0, 0, inference, inference + grace},
		{"short read", 3 * time.Second, 0, 0, 0, 3 * time.Second, inference + grace},
		{"clipped grace", 0, inference + time.Millisecond, 0, 0, inference, inference + time.Millisecond},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				server, client := net.Pipe()
				defer client.Close()
				conn := &recordingConn{Conn: server}
				listener := make(pipeListener, 1)
				listener <- conn

				outer := func(next web.HandlerFunc) web.HandlerFunc {
					return func(ctx context.Context, r *http.Request) web.Encoder {
						synctest.Sleep(tt.outer)
						return next(ctx, r)
					}
				}
				app := web.NewApp(func(context.Context, string, ...any) {}, outer)
				app.HandlerFunc(http.MethodPost, "", "/", func(ctx context.Context, r *http.Request) web.Encoder {
					if got := time.Until(conn.read); got != tt.wantRead {
						t.Errorf("read deadline: got %v, want %v remaining", got, tt.wantRead)
					}
					if got := time.Until(conn.write); got != tt.wantWrite {
						t.Errorf("write deadline: got %v, want %v remaining", got, tt.wantWrite)
					}
					if _, err := io.Copy(io.Discard, r.Body); err != nil {
						t.Error(err)
					}
					return nil
				}, Timeout(inference))

				srv := &http.Server{Handler: app, ReadTimeout: tt.read, WriteTimeout: tt.write, IdleTimeout: time.Minute}
				ln := web.TrackDeadlines(srv, listener)
				go func() {
					if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
						t.Errorf("Serve: %v", err)
					}
				}()
				defer srv.Close()
				reader := bufio.NewReader(client)
				for range 2 {
					if _, err := io.WriteString(client, "POST / HTTP/1.1\r\nHost: test\r\n"); err != nil {
						t.Fatal(err)
					}
					synctest.Sleep(tt.headers)
					if _, err := io.WriteString(client, "Content-Length: 1\r\n\r\nx"); err != nil {
						t.Fatal(err)
					}
					resp, err := http.ReadResponse(reader, nil)
					if err != nil {
						t.Fatal(err)
					}
					resp.Body.Close()
					if resp.StatusCode != http.StatusNoContent {
						t.Fatalf("status: got %d, want 204", resp.StatusCode)
					}
					synctest.Sleep(15 * time.Second)
				}
			})
		})
	}
}

type pipeListener chan net.Conn

func (l pipeListener) Accept() (net.Conn, error) {
	c, ok := <-l
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}

func (l pipeListener) Close() error {
	close(l)
	return nil
}

func (l pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

type recordingConn struct {
	net.Conn
	read, write time.Time
}

func (c *recordingConn) SetReadDeadline(t time.Time) error {
	c.read = t
	return c.Conn.SetReadDeadline(t)
}

func (c *recordingConn) SetWriteDeadline(t time.Time) error {
	c.write = t
	return c.Conn.SetWriteDeadline(t)
}
