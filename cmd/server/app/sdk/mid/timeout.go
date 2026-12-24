package mid

import (
	"context"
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
			timeoutCtx, cancel := context.WithTimeout(ctx, duration)
			defer cancel()
			r = r.WithContext(timeoutCtx)

			// Capture the transport error before JSON or multipart validation
			// translates it to an application error and loses its identity.
			deadline, _ := timeoutCtx.Deadline()
			var read time.Time
			var bodyTimedOut func() bool
			if r.Body != nil && r.Body != http.NoBody {
				read = deadline
				bodyTimedOut = web.TrackBodyTimeout(ctx, r)
			}
			if err := web.LimitDeadlines(ctx, read, deadline.Add(writeGrace)); err != nil {
				return errs.New(errs.Internal, err)
			}

			resp := next(timeoutCtx, r)
			if bodyTimedOut == nil || !bodyTimedOut() {
				return resp
			}

			err := errs.Errorf(errs.DeadlineExceeded, "request body read timeout")
			if web.Committed(ctx) {
				return web.NewNoResponseError(err)
			}
			if r.ProtoMajor == 1 {
				web.MarkReadTimeout(ctx)
			}
			return err
		}
	}
}
