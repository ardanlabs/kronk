// Package chatapp provides the chat api endpoints.
package chatapp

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

func (a *app) chatCompletions(ctx context.Context, r *http.Request) web.Encoder {
	req, modelID, err := inference.Document(r, inference.MediaLimit)
	if err != nil {
		return errs.New(errs.InvalidArgument, err)
	}

	krn, err := a.pool.Kronk.AquireModel(ctx, modelID)
	if err != nil {
		return errs.FromSDK(err)
	}

	a.log.Info(ctx, "chat-completions", "REQUEST-PARAMS", req.String())

	d := model.MapToModelD(req)

	resp, err := krn.ChatStreamingHTTP(ctx, web.GetWriter(ctx), d)
	if err != nil {
		if errors.Is(err, kronk.ErrResponseCommitted) {
			return web.NewNoResponseError(errs.FromSDK(err))
		}
		return errs.FromSDK(err)
	}
	if len(resp.Choices) > 0 && resp.Choices[0].FinishReason() == model.FinishReasonError {
		return web.NewNoResponseError(errs.Errorf(errs.InternalOnlyLog, "chat generation failed"))
	}

	return web.NewNoResponse()
}
