package mid

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
)

// Timeout bounds inference and transport I/O. Leave a small window for a
// timeout response; an expired write deadline cannot reliably be extended.
func Timeout(duration time.Duration) web.MidFunc {
	const writeGrace = 250 * time.Millisecond

	return func(next web.HandlerFunc) web.HandlerFunc {
		return func(ctx context.Context, r *http.Request) web.Encoder {
			start := time.Now()
			timeoutCtx, cancel := context.WithTimeout(ctx, duration)
			defer cancel()

			// Install deadlines synchronously so even a blocked progress flush
			// can return without a goroutine racing the writer or outliving it.
			// net/http owns resetting the deadlines between requests.
			if w := web.GetWriter(ctx); w != nil {
				rc := http.NewResponseController(w)
				srv, _ := ctx.Value(http.ServerContextKey).(*http.Server)
				deadline, _ := timeoutCtx.Deadline()
				if r.Body != http.NoBody && (srv == nil || srv.ReadTimeout <= 0 || srv.ReadTimeout > deadline.Sub(start)) {
					if err := rc.SetReadDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
						return errs.New(errs.Internal, err)
					}
				}

				writeDeadline := deadline.Add(writeGrace)
				if srv == nil || srv.WriteTimeout <= 0 || srv.WriteTimeout > writeDeadline.Sub(start) {
					if err := rc.SetWriteDeadline(writeDeadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
						return errs.New(errs.Internal, err)
					}
				}
			}

			r = r.WithContext(timeoutCtx)
			return next(timeoutCtx, r)
		}
	}
}
