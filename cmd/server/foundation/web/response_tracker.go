package web

import (
	"bufio"
	"cmp"
	"context"
	"io"
	"net"
	"net/http"

	"github.com/felixge/httpsnoop"
)

type responseState struct {
	committed   bool
	readTimeout bool
	status      int
	writeErr    error
	complete    []func(error)
}

func (s *responseState) commit(status int) {
	if !s.committed {
		s.committed = true
		s.status = status
	}
}

// Committed reports whether the handler can no longer send an error response.
func Committed(ctx context.Context) bool {
	s, ok := ctx.Value(responseKey).(*responseState)
	return ok && s.committed
}

// MarkReadTimeout allows one timeout response on a stalled HTTP/1 upload.
// The unread request bytes make the connection unsafe to reuse.
func MarkReadTimeout(ctx context.Context) {
	s, ok := ctx.Value(responseKey).(*responseState)
	if !ok || s.committed {
		return
	}
	s.readTimeout = true
	GetWriter(ctx).Header().Set("Connection", "close")
}

// StatusError reports a direct HTTP error response without an application error.
type StatusError int

// Error returns the HTTP status text.
func (e StatusError) Error() string {
	return http.StatusText(int(e))
}

// OnComplete runs f after Respond with the delivery error or, for an otherwise
// clean direct response, a StatusError for HTTP failures. Outside the app it
// calls f immediately with nil.
func OnComplete(ctx context.Context, f func(error)) {
	s, ok := ctx.Value(responseKey).(*responseState)
	if !ok {
		f(nil)
		return
	}
	s.complete = append(s.complete, f)
}

// Intercept implicit commits without changing which optional interfaces the
// transport supports. Informational headers leave the final status open.
func trackResponse(ctx context.Context, w http.ResponseWriter) (context.Context, *responseState) {
	s := new(responseState)
	wrapped := httpsnoop.Wrap(w, httpsnoop.Hooks{
		WriteHeader: func(next httpsnoop.WriteHeaderFunc) httpsnoop.WriteHeaderFunc {
			return func(code int) {
				next(code)
				if code >= http.StatusOK || code == http.StatusSwitchingProtocols {
					s.commit(code)
				}
			}
		},
		Write: func(next httpsnoop.WriteFunc) httpsnoop.WriteFunc {
			return func(p []byte) (int, error) {
				s.commit(http.StatusOK)
				n, err := next(p)
				s.writeErr = cmp.Or(s.writeErr, err)
				if s.writeErr == nil && n != len(p) {
					s.writeErr = io.ErrShortWrite
				}
				return n, err
			}
		},
		ReadFrom: func(next httpsnoop.ReadFromFunc) httpsnoop.ReadFromFunc {
			return func(r io.Reader) (int64, error) {
				n, err := next(r)
				s.writeErr = cmp.Or(s.writeErr, err)
				if n > 0 {
					s.commit(http.StatusOK)
				}
				return n, err
			}
		},
		Flush: func(httpsnoop.FlushFunc) httpsnoop.FlushFunc {
			return func() {
				s.commit(http.StatusOK)
				// A plain Flusher caller cannot see delivery failures. Ask
				// the underlying writer for FlushError when it supports it.
				err := http.NewResponseController(w).Flush()
				s.writeErr = cmp.Or(s.writeErr, err)
			}
		},
		FlushError: func(next httpsnoop.FlushErrorFunc) httpsnoop.FlushErrorFunc {
			return func() error {
				s.commit(http.StatusOK)
				err := next()
				s.writeErr = cmp.Or(s.writeErr, err)
				return err
			}
		},
		Hijack: func(next httpsnoop.HijackFunc) httpsnoop.HijackFunc {
			return func() (net.Conn, *bufio.ReadWriter, error) {
				conn, rw, err := next()
				if err == nil {
					s.committed = true
				}
				return conn, rw, err
			}
		},
	})
	return setWriter(context.WithValue(ctx, responseKey, s), wrapped), s
}
