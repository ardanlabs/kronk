package model

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"strings"
	"sync"

	"github.com/ardanlabs/malina/pkg/sd"
)

// ErrUpscalerBusy indicates that the upscaler or the native runtime is in use.
var ErrUpscalerBusy = errors.New("unload upscaler: Malina is busy; retry after native work completes")

// UpscalerConfig controls loading a standalone ESRGAN upscaler.
// Use UpscaleKandinsky for diffusion-based ImageSR weights instead.
type UpscalerConfig struct {
	ModelPath     string
	Direct        bool
	CPUThreads    int32
	TileSize      int32
	Backend       string
	ParamsBackend string
}

// UpscaledImage contains owned pixels and executed DGL source in GenerationInfo.
// Both remain valid after Unload.
// GenerationInfo is separate from the pixels and is not embedded when encoding
// the image as PNG or JPEG.
type UpscaledImage struct {
	Image          image.Image
	GenerationInfo string
}

// KandinskyParams selects an ImageSR 2.0 transformer and matching VAE. Set
// Flash only for the Flash bundle. Scale 1 enhances, 2 and 4 enlarge.
// Creativity ranges from 0 (faithful) to 8 (creative); nil selects 4.
type KandinskyParams struct {
	DiffusionModelPath string
	VAEPath            string
	Flash              bool
	Scale              int32
	Creativity         *int
}

// UpscaleKandinsky runs a single ImageSR workflow on an image up to 1024×1024.
// It releases the temporary context before returning the pixels and workflow.
func UpscaleKandinsky(ctx context.Context, input image.Image, params KandinskyParams) (result UpscaledImage, retErr error) {
	if err := ctx.Err(); err != nil {
		return UpscaledImage{}, err
	}
	if input == nil || params.DiffusionModelPath == "" || params.VAEPath == "" {
		return UpscaledImage{}, errors.Join(ErrInvalidRequest, errors.New("ImageSR requires an image, diffusion model and VAE"))
	}
	if params.Scale != 1 && params.Scale != 2 && params.Scale != 4 {
		return UpscaledImage{}, errors.Join(ErrInvalidRequest, errors.New("ImageSR scale must be 1, 2 or 4"))
	}
	if params.Creativity != nil && (*params.Creativity < 0 || *params.Creativity > 8) {
		return UpscaledImage{}, errors.Join(ErrInvalidRequest, errors.New("ImageSR creativity must be between 0 and 8"))
	}
	raw, err := imageToRGB(input)
	if err != nil {
		return UpscaledImage{}, err
	}

	// The workflow supplies its own paths. A generic model probe would load
	// unrelated generation components before running the workflow.
	var m Model
	if err := withNative(ctx, func() error {
		var err error
		m.ctx, err = sd.NewContext(sd.ContextParamsInit())
		return err
	}); err != nil {
		return UpscaledImage{}, fmt.Errorf("creating ImageSR context: %w", err)
	}
	m.stop, m.cancel = context.WithCancel(context.Background())
	defer func() {
		if err := m.Unload(); err != nil {
			retErr = errors.Join(retErr, err)
		}
	}()

	enhance := sd.UpscaleKandinskyImage
	if params.Flash {
		enhance = sd.UpscaleKandinskyFlashImage
	}
	var output sd.SDImage
	err = m.runGeneration(ctx, nil, func() error {
		var err error
		output, err = enhance(m.ctx, raw, sd.KandinskyImageSRParams{
			DiffusionModelPath: params.DiffusionModelPath, VAEPath: params.VAEPath,
			Scale: params.Scale, Creativity: params.Creativity,
		})
		return err
	})
	if err != nil {
		return UpscaledImage{}, fmt.Errorf("running ImageSR: %w", err)
	}
	pixels, err := decodeImage(output)
	if err != nil {
		return UpscaledImage{}, fmt.Errorf("decoding ImageSR output: %w", err)
	}
	return UpscaledImage{Image: pixels, GenerationInfo: output.GenerationInfo}, nil
}

// Upscaler owns one native ESRGAN context.
type Upscaler struct {
	mu       sync.Mutex
	config   UpscalerConfig
	ctx      sd.UpscalerContext
	factor   int32
	unloaded bool
}

// NewUpscaler loads a reusable ESRGAN model context.
func NewUpscaler(ctx context.Context, cfg UpscalerConfig) (*Upscaler, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.ModelPath) == "" {
		return nil, errors.New("new-upscaler: model path is required")
	}
	if cfg.CPUThreads < 0 {
		return nil, errors.New("new-upscaler: CPU threads cannot be negative")
	}
	if cfg.TileSize < 0 {
		return nil, errors.New("new-upscaler: tile size cannot be negative")
	}
	if cfg.CPUThreads == 0 {
		cfg.CPUThreads = sd.NumPhysicalCores()
	}

	var handle sd.UpscalerContext
	var factor int32
	err := withNative(ctx, func() error {
		var err error
		factor, err = sd.GetUpscalerModelScale(cfg.ModelPath)
		if err != nil {
			return fmt.Errorf("reading model scale: %w", err)
		}
		if factor < 1 {
			return errors.New("model is not a recognized RGB ESRGAN upscaler")
		}

		handle, err = sd.NewUpscalerContext(cfg.ModelPath, cfg.Direct, cfg.CPUThreads, cfg.TileSize, cfg.Backend, cfg.ParamsBackend)
		if err != nil {
			return fmt.Errorf("creating context: %w", err)
		}

		loadedFactor, err := sd.GetUpscaleFactor(handle)
		if err != nil {
			sd.FreeUpscalerContext(handle)
			handle = 0
			return fmt.Errorf("reading loaded context scale: %w", err)
		}
		if loadedFactor != factor {
			sd.FreeUpscalerContext(handle)
			handle = 0
			return fmt.Errorf("model metadata scale %d differs from loaded context scale %d", factor, loadedFactor)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("new-upscaler: %w", err)
	}

	u := Upscaler{config: cfg, ctx: handle, factor: factor}
	return &u, nil
}

// Config returns immutable upscaler configuration.
func (u *Upscaler) Config() UpscalerConfig {
	return u.config
}

// Factor returns the native scale read from the model's metadata during
// construction.
func (u *Upscaler) Factor(ctx context.Context) (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()

	if u.unloaded {
		return 0, errors.New("upscale factor: model is unloaded")
	}

	if err := ctx.Err(); err != nil {
		return 0, err
	}

	return int(u.factor), nil
}

// Upscale enlarges an image using the model's native scale factor and returns
// only its pixels. Use UpscaleWithInfo to retain native generation metadata.
// Cancellation cannot interrupt an ESRGAN call that has already entered native code.
func (u *Upscaler) Upscale(ctx context.Context, input image.Image) ([]image.Image, error) {
	results, err := u.UpscaleWithInfo(ctx, input)
	if err != nil {
		return nil, err
	}

	images := make([]image.Image, len(results))
	for i, result := range results {
		images[i] = result.Image
	}

	return images, nil
}

// UpscaleWithInfo enlarges an image using the model's native scale factor and
// returns owned pixels and native generation metadata for every result.
// Cancellation cannot interrupt an ESRGAN call that has already entered native
// code; completed results are discarded if ctx is canceled.
func (u *Upscaler) UpscaleWithInfo(ctx context.Context, input image.Image) ([]UpscaledImage, error) {
	if input == nil {
		return nil, errors.Join(ErrInvalidRequest, errors.New("upscale image is required"))
	}

	raw, err := imageToRGB(input)
	if err != nil {
		return nil, err
	}

	u.mu.Lock()
	defer u.mu.Unlock()

	if u.unloaded {
		return nil, errors.New("upscale: model is unloaded")
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var output []sd.SDImage
	err = withGeneration(ctx, context.Background(), func() error {
		output, err = sd.UpscaleImage(u.ctx, raw)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("upscale: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	images := make([]UpscaledImage, len(output))
	for i, result := range output {
		pixels, err := decodeImage(result)
		if err != nil {
			return nil, fmt.Errorf("upscale: decode image %d: %w", i, err)
		}
		images[i] = UpscaledImage{Image: pixels, GenerationInfo: result.GenerationInfo}
	}

	return images, nil
}

// Unload releases the native upscaler context exactly once.
// If the upscaler or another Malina operation is busy, Unload returns
// ErrUpscalerBusy without releasing the context. Retry after that work ends.
func (u *Upscaler) Unload() error {
	if !u.mu.TryLock() {
		return ErrUpscalerBusy
	}
	defer u.mu.Unlock()

	if u.unloaded {
		return nil
	}

	// A synchronous progress callback cannot wait for its own generation.
	if !nativeGate.TryAcquire(math.MaxInt64) {
		return ErrUpscalerBusy
	}
	defer nativeGate.Release(math.MaxInt64)

	sd.FreeUpscalerContext(u.ctx)
	u.ctx = 0
	u.factor = 0
	u.unloaded = true

	return nil
}
