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
				log.Info(ctx, "request completed", "method", r.Method, "path", path, "remoteaddr", r.RemoteAddr,
					"statuscode", completionCode(resp, deliveryErr), "since", time.Since(now).String())
			})

			return resp
		}

		return h
	}

	return m
}

func completionCode(resp web.Encoder, deliveryErr error) errs.ErrCode {
	// Only the direct suppression signal preserves the application outcome.
	// Errors wrapped by Respond during encoding or writing are failures.
	switch deliveryErr {
	case nil, web.ErrResponseSuppressed:
		err := checkIsError(resp)
		if appErr, ok := errors.AsType[*errs.Error](err); ok {
			return appErr.Code
		}
		if err != nil {
			return errs.Internal
		}
		if deliveryErr != nil {
			return errs.Canceled
		}
		return errs.None
	case web.StatusError(http.StatusBadRequest):
		return errs.InvalidArgument
	case web.StatusError(http.StatusUnauthorized):
		return errs.Unauthenticated
	case web.StatusError(http.StatusForbidden):
		return errs.PermissionDenied
	case web.StatusError(http.StatusNotFound):
		return errs.NotFound
	case web.StatusError(http.StatusPreconditionFailed):
		return errs.FailedPrecondition
	case web.StatusError(http.StatusRequestedRangeNotSatisfiable):
		return errs.OutOfRange
	case web.StatusError(http.StatusTooManyRequests):
		return errs.TooManyRequests
	case web.StatusError(http.StatusServiceUnavailable):
		return errs.Unavailable
	default:
		return errs.Internal
	}
}
