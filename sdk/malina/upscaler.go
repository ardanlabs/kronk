package malina

import (
	"context"
	"errors"
	"image"

	"github.com/ardanlabs/kronk/sdk/malina/model"
)

// ErrUpscalerBusy indicates that the upscaler or the native runtime is in use.
var ErrUpscalerBusy = model.ErrUpscalerBusy

// UpscaleKandinsky enhances or enlarges an image with Kandinsky ImageSR 2.0.
// The returned pixels and generation metadata outlive the temporary context.
func UpscaleKandinsky(ctx context.Context, input image.Image, params model.KandinskyParams) (model.UpscaledImage, error) {
	if !Initialized() {
		return model.UpscaledImage{}, errors.New("upscale-kandinsky: the Init() function has not been called")
	}
	return model.UpscaleKandinsky(ctx, input, params)
}

// UpscalerConfig controls loading a standalone ESRGAN upscaler.
type UpscalerConfig = model.UpscalerConfig

// Upscaler provides a concurrency-safe standalone ESRGAN upscaler.
type Upscaler = model.Upscaler

// NewUpscaler loads a standalone ESRGAN upscaler using ctx.
func NewUpscaler(ctx context.Context, cfg UpscalerConfig) (*Upscaler, error) {
	if !Initialized() {
		return nil, errors.New("new-upscaler: the Init() function has not been called")
	}
	return model.NewUpscaler(ctx, cfg)
}
