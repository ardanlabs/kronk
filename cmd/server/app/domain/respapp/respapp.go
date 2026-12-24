// Package respapp provides the responses api endpoints.
package respapp

import (
	"context"
	"errors"
	"net/http"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/inference"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/pool"
)

type app struct {
	log  *logger.Logger
	pool *pool.Pool
}

func newApp(cfg Config) *app {
	return &app{
		log:  cfg.Log,
		pool: cfg.Pool,
	}
}

func (a *app) responses(ctx context.Context, r *http.Request) web.Encoder {
	req, modelID, err := inference.Document(r, inference.MediaLimit)
	if err != nil {
		return errs.New(errs.InvalidArgument, err)
	}

	krn, err := a.pool.Kronk.AquireModel(ctx, modelID)
	if err != nil {
		return errs.FromSDK(err)
	}

	a.log.Info(ctx, "response", "REQUEST-INPUT", req.String())

	d := model.MapToModelD(req)

	resp, err := krn.ResponseStreamingHTTP(ctx, web.GetWriter(ctx), d)
	if err != nil {
		if errors.Is(err, kronk.ErrResponseCommitted) {
			return web.NewNoResponseError(errs.FromSDK(err))
		}
		return errs.FromSDK(err)
	}
	if resp.Status == "failed" {
		return web.NewNoResponseError(errs.Errorf(errs.InternalOnlyLog, "response generation failed"))
	}

	return web.NewNoResponse()
}
