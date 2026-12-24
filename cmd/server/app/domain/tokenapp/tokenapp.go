// Package tokenapp provides the tokenize api endpoint.
package tokenapp

import (
	"context"
	"errors"
	"net/http"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/inference"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
	"github.com/ardanlabs/kronk/sdk/kronk"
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

func (a *app) tokenize(ctx context.Context, r *http.Request) web.Encoder {
	req, modelID, err := inference.Document(r, inference.TextLimit)
	if err != nil {
		return errs.New(errs.InvalidArgument, err)
	}

	krn, err := a.pool.Kronk.AquireModel(ctx, modelID)
	if err != nil {
		return errs.FromSDK(err)
	}

	a.log.Info(ctx, "tokenize", "REQUEST-INPUT", req.String())

	if _, err := krn.TokenizeHTTP(ctx, a.log.Info, web.GetWriter(ctx), req); err != nil {
		if errors.Is(err, kronk.ErrResponseCommitted) {
			return web.NewNoResponseError(errs.FromSDK(err))
		}
		return errs.FromSDK(err)
	}

	return web.NewNoResponse()
}
