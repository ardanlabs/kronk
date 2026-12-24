package mid

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
)

// Logger writes information about the request to the logs.
func Logger(log *logger.Logger) web.MidFunc {
	m := func(next web.HandlerFunc) web.HandlerFunc {
		h := func(ctx context.Context, r *http.Request) web.Encoder {
			now := time.Now()

			path := r.URL.Path
			if r.URL.RawQuery != "" {
				path = fmt.Sprintf("%s?%s", path, r.URL.RawQuery)
			}

			log.Info(ctx, "request started", "method", r.Method, "path", path, "remoteaddr", r.RemoteAddr)

			resp := next(ctx, r)

			web.OnComplete(ctx, func(deliveryErr error) {
				statusCode := errs.None
				err := checkIsError(resp)
				appErr, ok := errors.AsType[*errs.Error](err)
				switch {
				case deliveryErr != nil:
					statusCode = errs.Internal
				case ok:
					statusCode = appErr.Code
				case err != nil:
					statusCode = errs.Internal
				}

				log.Info(ctx, "request completed", "method", r.Method, "path", path, "remoteaddr", r.RemoteAddr,
					"statuscode", statusCode, "since", time.Since(now).String())
			})

			return resp
		}

		return h
	}

	return m
}
