// Package embedapp provides the embedding api endpoints.
package embedapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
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

func (a *app) embeddings(ctx context.Context, r *http.Request) web.Encoder {
	var req model.D
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errs.New(errs.InvalidArgument, err)
	}

	modelIDReq, exists := req["model"]
	if !exists {
		return errs.Errorf(errs.InvalidArgument, "missing model field")
	}

	modelID, ok := modelIDReq.(string)
	if !ok {
		return errs.Errorf(errs.InvalidArgument, "model name must be a string")
	}

	krn, err := a.pool.Kronk.AquireModel(ctx, modelID)
	if err != nil {
		return errs.FromSDK(err)
	}

	if !krn.ModelInfo().IsEmbedModel {
		return errs.Errorf(errs.InvalidArgument, "model doesn't support embedding")
	}

	a.log.Info(ctx, "embedding", "REQUEST-INPUT", req.String())

	d := model.MapToModelD(req)

	if _, err := krn.EmbeddingsHTTP(ctx, a.log.Info, web.GetWriter(ctx), d); err != nil {
		if errors.Is(err, kronk.ErrResponseCommitted) {
			return web.NewNoResponseError(errs.FromSDK(err))
		}
		return errs.FromSDK(err)
	}

	return web.NewNoResponse()
}
