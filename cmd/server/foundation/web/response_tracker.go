package web

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"

	"github.com/felixge/httpsnoop"
)

type responseState struct {
	committed   bool
	readTimeout bool
	complete    []func(error)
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

// OnComplete runs f with the delivery error after Respond, or immediately
// without a delivery error when middleware is called outside the app.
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
	w = httpsnoop.Wrap(w, httpsnoop.Hooks{
		WriteHeader: func(next httpsnoop.WriteHeaderFunc) httpsnoop.WriteHeaderFunc {
			return func(code int) {
				next(code)
				if code >= 200 || code == http.StatusSwitchingProtocols {
					s.committed = true
				}
			}
		},
		Write: func(next httpsnoop.WriteFunc) httpsnoop.WriteFunc {
			return func(p []byte) (int, error) {
				s.committed = true
				return next(p)
			}
		},
		ReadFrom: func(next httpsnoop.ReadFromFunc) httpsnoop.ReadFromFunc {
			return func(r io.Reader) (int64, error) {
				n, err := next(r)
				if n > 0 {
					s.committed = true
				}
				return n, err
			}
		},
		Flush: func(next httpsnoop.FlushFunc) httpsnoop.FlushFunc {
			return func() {
				s.committed = true
				next()
			}
		},
		FlushError: func(next httpsnoop.FlushErrorFunc) httpsnoop.FlushErrorFunc {
			return func() error {
				s.committed = true
				return next()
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
	return setWriter(context.WithValue(ctx, responseKey, s), w), s
}
