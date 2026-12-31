// Package model configures and owns reusable stable-diffusion model contexts
// for the Malina SDK.
//
// Experimental: This package's public API is subject to change.
package model

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/ardanlabs/malina/pkg/sd"
	"golang.org/x/sync/semaphore"
)

var (
	// ErrInvalidRequest identifies invalid generation parameters.
	ErrInvalidRequest = errors.New("invalid generation request")

	// ErrNativeGeneration identifies a failure returned by stable-diffusion.
	ErrNativeGeneration = errors.New("native generation failed")
)

const (
	defaultConcurrency           = 1
	defaultQueueDepth            = 0
	defaultAdmissionTimeout      = 3 * time.Minute
	defaultConditioningCacheSize = 4
	maxImageDimension            = 1024
	maxImagePixels               = maxImageDimension * maxImageDimension
)

// Config controls model loading and request admission. Concurrency controls
// the number of independently loaded contexts and simultaneous generations.
// QueueDepth controls how many calls are admitted to wait after every context
// is busy.
// ModelPath loads an all-in-one checkpoint. DiffusionModelPath and its
// companion paths configure a component model. At least one of ModelPath or
// DiffusionModelPath is required. TokenizerPath loads an external tokenizer
// JSON file. FlashAttention, DiffusionFlashAttention, and SageAttention enable
// native attention optimizations for supported models and backends.
// ConditioningCacheSize limits cached conditioning entries per context;
// NewConfig defaults it to four, while zero disables it.
// BatchedCFG requests batched conditional/unconditional branches; NewConfig
// defaults it to true, including on Metal. AttentionType overrides the legacy
// Flash and Sage flags when set. PreloadModels warms generic generation
// components during construction. Bundled workflows load their own weights.
// FlashAttentionMode and ConvDirectMode select native on/off/auto policies,
// optionally per module (for example, "auto,te=off"). Empty selects automatic
// behavior while honoring legacy true attention flags; use "off" to disable.
// Segmented execution is automatic. Contexts generate media, not dry-run
// memory estimates.
type Config struct {
	ModelPath                   string
	ClipLPath                   string
	ClipGPath                   string
	ClipVisionPath              string
	T5XXLPath                   string
	LLMPath                     string
	LLMVisionPath               string
	TokenizerPath               string
	DiffusionModelPath          string
	HighNoiseDiffusionModelPath string
	EmbeddingsConnectorsPath    string
	VAEPath                     string
	AudioVAEPath                string
	AudioEncoderPath            string
	Wan21T2V                    bool
	TAESDPath                   string
	ControlNetPath              string
	MotionModulePath            string
	ADetailerPath               string
	MOSSImageEditLoraPath       string
	TensorTypeRules             string
	Concurrency                 int
	QueueDepth                  int
	AdmissionTimeout            time.Duration
	CPUThreads                  int32
	LinearScale                 float32
	AttnScale                   float32
	FlashAttention              bool
	DiffusionFlashAttention     bool
	SageAttention               bool
	ConditioningCacheSize       int32
	BatchedCFG                  bool
	AttentionType               string
	PreloadModels               bool
	FlashAttentionMode          string
	ConvDirectMode              string
}

// Option modifies Config.
type Option func(*Config)

// WithConfig replaces the model configuration.
func WithConfig(config Config) Option {
	return func(cfg *Config) {
		*cfg = config
	}
}

// WithModelPath sets an all-in-one model checkpoint path.
func WithModelPath(path string) Option {
	return func(cfg *Config) {
		cfg.ModelPath = path
	}
}

// WithDiffusionModelPath sets a component diffusion model path.
func WithDiffusionModelPath(path string) Option {
	return func(cfg *Config) {
		cfg.DiffusionModelPath = path
	}
}

// WithVAEPath sets a component VAE path.
func WithVAEPath(path string) Option {
	return func(cfg *Config) {
		cfg.VAEPath = path
	}
}

// WithT5XXLPath sets the T5 encoder path. For MiniT2I B/16 use FLAN-T5
// Large here and leave VAEPath empty.
func WithT5XXLPath(path string) Option {
	return func(cfg *Config) {
		cfg.T5XXLPath = path
	}
}

// WithWan21T2V selects Wan 2.1 text-to-video with a diffusion model, T5 and VAE.
func WithWan21T2V() Option {
	return func(cfg *Config) {
		cfg.Wan21T2V = true
	}
}

// WithAudioEncoderPath sets an audio encoder path for audio-conditioned video.
func WithAudioEncoderPath(path string) Option {
	return func(cfg *Config) {
		cfg.AudioEncoderPath = path
	}
}

// WithLLMPath sets a component LLM text encoder path.
func WithLLMPath(path string) Option {
	return func(cfg *Config) {
		cfg.LLMPath = path
	}
}

// WithTokenizerPath sets an external tokenizer JSON path.
func WithTokenizerPath(path string) Option {
	return func(cfg *Config) {
		cfg.TokenizerPath = path
	}
}

// WithEmbeddingsConnectorsPath sets an embeddings-connectors model path.
func WithEmbeddingsConnectorsPath(path string) Option {
	return func(cfg *Config) {
		cfg.EmbeddingsConnectorsPath = path
	}
}

// WithControlNetPath sets a ControlNet model path.
func WithControlNetPath(path string) Option {
	return func(cfg *Config) {
		cfg.ControlNetPath = path
	}
}

// WithMotionModulePath sets an AnimateDiff motion-module path.
func WithMotionModulePath(path string) Option {
	return func(cfg *Config) {
		cfg.MotionModulePath = path
	}
}

// WithADetailerPath sets an ADetailer detector model path.
func WithADetailerPath(path string) Option {
	return func(cfg *Config) {
		cfg.ADetailerPath = path
	}
}

// WithMOSSImageEditLoraPath selects the MOSS-Image Edit HQ workflow and its LoRA.
func WithMOSSImageEditLoraPath(path string) Option {
	return func(cfg *Config) {
		cfg.MOSSImageEditLoraPath = path
	}
}

// WithConcurrency sets the number of independently loaded model contexts and
// simultaneous generations.
func WithConcurrency(concurrency int) Option {
	return func(cfg *Config) {
		cfg.Concurrency = concurrency
	}
}

// WithQueueDepth sets the number of generation calls admitted to wait after all
// model contexts are busy.
func WithQueueDepth(depth int) Option {
	return func(cfg *Config) {
		cfg.QueueDepth = depth
	}
}

// WithAdmissionTimeout sets the maximum admission wait.
func WithAdmissionTimeout(timeout time.Duration) Option {
	return func(cfg *Config) {
		cfg.AdmissionTimeout = timeout
	}
}

// WithCPUThreads sets the number of native CPU worker threads.
func WithCPUThreads(threads int32) Option {
	return func(cfg *Config) {
		cfg.CPUThreads = threads
	}
}

// WithLinearScale sets the linear-operation numerical scale override. Zero
// preserves the model default.
func WithLinearScale(scale float32) Option {
	return func(cfg *Config) {
		cfg.LinearScale = scale
	}
}

// WithAttnScale sets the attention numerical scale override used with flash
// attention. Zero preserves the model default.
func WithAttnScale(scale float32) Option {
	return func(cfg *Config) {
		cfg.AttnScale = scale
	}
}

// WithFlashAttention enables flash attention for all supported model components,
// including the diffusion model.
func WithFlashAttention(enabled bool) Option {
	return func(cfg *Config) {
		cfg.FlashAttention = enabled
	}
}

// WithDiffusionFlashAttention enables flash attention in the diffusion model.
func WithDiffusionFlashAttention(enabled bool) Option {
	return func(cfg *Config) {
		cfg.DiffusionFlashAttention = enabled
	}
}

// WithSageAttention enables SageAttention for supported diffusion models.
func WithSageAttention(enabled bool) Option {
	return func(cfg *Config) {
		cfg.SageAttention = enabled
	}
}

// WithConditioningCacheSize sets the maximum cached conditioning entries per
// model context. Zero disables the cache.
func WithConditioningCacheSize(size int32) Option {
	return func(cfg *Config) {
		cfg.ConditioningCacheSize = size
	}
}

// WithBatchedCFG requests batched conditional/unconditional branches.
func WithBatchedCFG(enabled bool) Option {
	return func(cfg *Config) {
		cfg.BatchedCFG = enabled
	}
}

// WithAttentionType selects native attention, for example "auto" or
// "auto,diffusion=sage2,vae=off". The runtime validates module assignments.
func WithAttentionType(mode string) Option {
	return func(cfg *Config) {
		cfg.AttentionType = mode
	}
}

// WithPreloadModels loads generic generation components without sampling
// during construction. It does not force weights onto the GPU.
func WithPreloadModels(enabled bool) Option {
	return func(cfg *Config) {
		cfg.PreloadModels = enabled
	}
}

// WithFlashAttentionMode selects the native on/off/auto attention policy,
// optionally per module. Use "off" to explicitly disable flash attention.
func WithFlashAttentionMode(mode string) Option {
	return func(cfg *Config) {
		cfg.FlashAttentionMode = mode
	}
}

// WithConvDirectMode selects the native on/off/auto direct-convolution policy,
// optionally per module. An empty string preserves automatic selection.
func WithConvDirectMode(mode string) Option {
	return func(cfg *Config) {
		cfg.ConvDirectMode = mode
	}
}

// NewConfig constructs and validates Config. Use WithAttentionType("auto")
// for native attention selection and WithPreloadModels(true) to load generic
// components before the first request. WithWan21T2V selects text-to-video
// with WithDiffusionModelPath, WithT5XXLPath and WithVAEPath.
func NewConfig(opts ...Option) (Config, error) {
	cfg := Config{
		Concurrency:           defaultConcurrency,
		QueueDepth:            defaultQueueDepth,
		AdmissionTimeout:      defaultAdmissionTimeout,
		ConditioningCacheSize: defaultConditioningCacheSize,
		BatchedCFG:            true,
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	if err := validateConfig(cfg); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func validateConfig(cfg Config) error {
	if cfg.Wan21T2V {
		if cfg.DiffusionModelPath == "" || cfg.T5XXLPath == "" || cfg.VAEPath == "" {
			return errors.New("missing diffusion, T5 or VAE path for Wan 2.1 text-to-video")
		}
		if cfg.ModelPath != "" || cfg.AudioEncoderPath != "" || cfg.MotionModulePath != "" || cfg.ADetailerPath != "" || cfg.MOSSImageEditLoraPath != "" {
			return errors.New("cannot combine Wan 2.1 text-to-video with another workflow")
		}
	}
	if strings.TrimSpace(cfg.ModelPath) == "" && strings.TrimSpace(cfg.DiffusionModelPath) == "" {
		return errors.New("model configuration requires a model or diffusion model path")
	}
	if cfg.Concurrency < 1 {
		return errors.New("concurrency must be positive")
	}
	if cfg.QueueDepth < 0 {
		return errors.New("queue depth cannot be negative")
	}
	if cfg.AdmissionTimeout <= 0 {
		return errors.New("admission timeout must be positive")
	}
	if cfg.CPUThreads < 0 {
		return errors.New("CPU threads cannot be negative")
	}
	if cfg.LinearScale < 0 || cfg.LinearScale != 0 && !finite(float64(cfg.LinearScale)) {
		return errors.New("linear scale must be zero or positive and finite")
	}
	if cfg.AttnScale < 0 || cfg.AttnScale != 0 && !finite(float64(cfg.AttnScale)) {
		return errors.New("attention scale must be zero or positive and finite")
	}
	if cfg.ConditioningCacheSize < 0 {
		return errors.New("conditioning cache size cannot be negative")
	}

	return nil
}

// GenerateParams controls one image generation. A zero Canny value disables
// edge preprocessing; use NewCannyParams to enable it for a control image.
// RefImages supplies reference conditioning for instruction-based editing,
// distinct from InitImage's img2img starting latent and Strength.
// Strength selects a fraction of the sampling schedule for InitImage.
// For Mage-Flow Edit Turbo set Config.LLMVisionPath, supply at least one
// reference, and use dimensions divisible by 16, 4 steps and CFG scale 1.
// For distilled FLUX.2 Klein 4B use 4 steps and CFG scale 1; supply RefImages
// for editing. The undistilled Base model uses 20 steps and CFG scale 4.
type GenerateParams struct {
	Prompt          string
	NegativePrompt  string
	Width           int
	Height          int
	Steps           int
	CFGScale        float32
	Seed            int64
	InitImage       image.Image
	RefImages       []image.Image
	Strength        float32
	ControlImage    image.Image
	ControlStrength float32
	ControlType     ControlType
	Canny           CannyParams
	Progress        func(GenerationProgress)
}

// GenerationProgress reports context-local work. Total == 0 means unknown.
// Callbacks run synchronously and may run concurrently. They must not panic,
// reenter the model or wait for native work, even on a separate handle.
// Upscaler.Unload returns ErrUpscalerBusy during generation. Retry after
// generation returns, never inside the callback.
type GenerationProgress struct {
	Stage      string
	Detail     string
	Unit       string
	SamplePass int32
	Completed  int64
	Total      int64
}

// CannyParams controls edge detection applied to a ControlNet image.
type CannyParams struct {
	HighThreshold float32
	LowThreshold  float32
	Weak          float32
	Strong        float32
	Inverse       bool
}

// NewCannyParams returns the defaults used by the curated Canny ControlNet.
func NewCannyParams() CannyParams {
	return CannyParams{HighThreshold: 0.08, LowThreshold: 0.08, Weak: 0.8, Strong: 1}
}

// NewGenerateParams returns Kronk's image-generation defaults: 512×512 pixels,
// 20 steps, CFG scale 7, a random seed, img2img strength 0.75, and ControlNet
// strength 1.
func NewGenerateParams() GenerateParams {
	return GenerateParams{
		Width:           512,
		Height:          512,
		Steps:           20,
		CFGScale:        7,
		Seed:            -1,
		Strength:        0.75,
		ControlStrength: 1,
	}
}

// Validate checks whether parameters describe a supported image-generation
// request.
func (p GenerateParams) Validate() error {
	if strings.TrimSpace(p.Prompt) == "" {
		return errors.Join(ErrInvalidRequest, errors.New("prompt is required"))
	}
	if strings.IndexByte(p.Prompt, 0) >= 0 || strings.IndexByte(p.NegativePrompt, 0) >= 0 {
		return errors.Join(ErrInvalidRequest, errors.New("prompts cannot contain NUL bytes"))
	}
	if p.Width < 64 || p.Width > maxImageDimension || p.Height < 64 || p.Height > maxImageDimension || p.Width%8 != 0 || p.Height%8 != 0 || p.Width*p.Height > maxImagePixels {
		return errors.Join(ErrInvalidRequest, fmt.Errorf("dimensions must be multiples of 8 between 64 and %d and at most %d pixels", maxImageDimension, maxImagePixels))
	}
	if p.Steps < 1 || p.Steps > 1000 {
		return errors.Join(ErrInvalidRequest, errors.New("steps must be between 1 and 1000"))
	}
	if p.CFGScale <= 0 || math.IsNaN(float64(p.CFGScale)) || math.IsInf(float64(p.CFGScale), 0) {
		return errors.Join(ErrInvalidRequest, errors.New("CFG scale must be positive and finite"))
	}
	if p.InitImage != nil {
		if err := validateInitImage(p.InitImage); err != nil {
			return err
		}
		if p.Strength <= 0 || p.Strength > 1 || math.IsNaN(float64(p.Strength)) || math.IsInf(float64(p.Strength), 0) {
			return errors.Join(ErrInvalidRequest, errors.New("img2img strength must be finite and in (0,1]"))
		}
	}
	if !p.ControlType.IsZero() && p.ControlImage == nil {
		return errors.Join(ErrInvalidRequest, errors.New("control type requires a control image"))
	}
	for _, ref := range p.RefImages {
		if ref == nil {
			return errors.Join(ErrInvalidRequest, errors.New("reference image cannot be nil"))
		}
		if err := validateInitImage(ref); err != nil {
			return err
		}
	}
	if p.Canny != (CannyParams{}) && p.ControlImage == nil {
		return errors.Join(ErrInvalidRequest, errors.New("canny preprocessing requires a control image"))
	}
	if p.ControlImage != nil {
		if err := validateInitImage(p.ControlImage); err != nil {
			return err
		}
		if p.ControlStrength <= 0 || !finite(float64(p.ControlStrength)) {
			return errors.Join(ErrInvalidRequest, errors.New("control strength must be positive and finite"))
		}
		if p.Canny != (CannyParams{}) {
			values := []float32{p.Canny.HighThreshold, p.Canny.LowThreshold, p.Canny.Weak, p.Canny.Strong}
			for _, value := range values {
				if value < 0 || value > 1 || !finite(float64(value)) {
					return errors.Join(ErrInvalidRequest, errors.New("canny values must be finite and between 0 and 1"))
				}
			}
		}
	}

	return nil
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

// DetailParams controls one ADetailer face-refinement pass.
type DetailParams struct {
	Image          image.Image
	Prompt         string
	NegativePrompt string
	InpaintWidth   int
	InpaintHeight  int
	Steps          int
	Strength       float32
	CFGScale       float32
	Seed           int64
	Confidence     float32
	InputSize      int
	TopK           int
	Padding        int
	MaskBlur       float32
	Progress       func(GenerationProgress)
}

// NewDetailParams returns ADetailer refinement defaults.
func NewDetailParams() DetailParams {
	return DetailParams{InpaintWidth: 64, InpaintHeight: 64, Steps: 20, Strength: 0.75, CFGScale: 7, Seed: -1, Confidence: 0.3, InputSize: 640, TopK: 4, Padding: 32, MaskBlur: 4}
}

// Validate checks whether parameters describe a supported ADetailer request.
func (p DetailParams) Validate() error {
	if p.Image == nil {
		return errors.Join(ErrInvalidRequest, errors.New("detail image is required"))
	}
	if p.InpaintWidth < 64 || p.InpaintWidth > maxImageDimension || p.InpaintHeight < 64 || p.InpaintHeight > maxImageDimension || p.InpaintWidth%64 != 0 || p.InpaintHeight%64 != 0 {
		return errors.Join(ErrInvalidRequest, errors.New("inpaint dimensions must be multiples of 64 between 64 and 1024"))
	}
	if !finite(float64(p.Strength)) || p.Strength <= 0 || p.Strength > 1 || !finite(float64(p.Confidence)) || p.Confidence < 0 || p.Confidence > 1 || p.InputSize <= 0 || p.InputSize > math.MaxInt32 || p.TopK <= 0 || p.TopK > math.MaxInt32 || p.Padding < 0 || p.Padding > math.MaxInt32 || !finite(float64(p.MaskBlur)) || p.MaskBlur < 0 {
		return errors.Join(ErrInvalidRequest, errors.New("invalid refinement strength or region settings"))
	}

	bounds := p.Image.Bounds()
	if bounds.Dx()%8 != 0 || bounds.Dy()%8 != 0 {
		return errors.Join(ErrInvalidRequest, errors.New("detail image dimensions must be multiples of 8"))
	}

	request := NewGenerateParams()
	request.Prompt = p.Prompt
	request.NegativePrompt = p.NegativePrompt
	request.Width = bounds.Dx()
	request.Height = bounds.Dy()
	request.Steps = p.Steps
	request.CFGScale = p.CFGScale
	request.Seed = p.Seed

	return request.Validate()
}

// VideoParams controls one video generation. AnimateDiff requires dimensions
// divisible by 64 and does not support InitImage or RefAudios.
// Wan 2.1 text-to-video takes a prompt without image or audio inputs. Use
// multiples of 16, 4n+1 frames and 20 steps. It uses Euler, CFG 6 and shift 3.
type VideoParams struct {
	Prompt         string
	NegativePrompt string
	Width          int
	Height         int
	Steps          int
	Seed           int64
	Frames         int
	FPS            int
	InitImage      image.Image
	RefAudios      []Audio
	Progress       func(GenerationProgress)
}

// NewVideoParams returns conservative AnimateDiff generation defaults.
func NewVideoParams() VideoParams {
	return VideoParams{Width: 128, Height: 128, Steps: 4, Seed: -1, Frames: 4, FPS: 1}
}

// Validate checks whether parameters describe a supported video-generation request.
func (p VideoParams) Validate() error {
	request := NewGenerateParams()
	request.Prompt = p.Prompt
	request.NegativePrompt = p.NegativePrompt
	request.Width = p.Width
	request.Height = p.Height
	request.Steps = p.Steps
	request.Seed = p.Seed

	if err := request.Validate(); err != nil {
		return err
	}

	if p.Frames < 1 || p.Frames > 1_000 {
		return errors.Join(ErrInvalidRequest, errors.New("video frames must be between 1 and 1000"))
	}

	if p.FPS < 1 || p.FPS > 1_000 {
		return errors.Join(ErrInvalidRequest, errors.New("video FPS must be between 1 and 1000"))
	}

	if p.InitImage != nil {
		if err := validateInitImage(p.InitImage); err != nil {
			return err
		}
	}

	if len(p.RefAudios) > 1 {
		return errors.Join(ErrInvalidRequest, errors.New("video generation accepts at most one reference audio track"))
	}

	if len(p.RefAudios) > 0 && p.InitImage == nil {
		return errors.Join(ErrInvalidRequest, errors.New("reference audio requires an init image"))
	}

	for _, audio := range p.RefAudios {
		if audio.SampleRate == 0 || audio.Channels == 0 || len(audio.Data) == 0 || len(audio.Data)%int(audio.Channels) != 0 {
			return errors.Join(ErrInvalidRequest, errors.New("reference audio requires a sample rate, channels, and complete sample frames"))
		}
	}

	return nil
}

// Audio contains generated interleaved floating-point samples.
type Audio struct {
	SampleRate uint32
	Channels   uint32
	Data       []float32
}

// GeneratedVideo contains owned frames, optional generated audio, and the
// effective frame rate reported by stable-diffusion.cpp. GenerationInfo contains
// executed DGL source, not JSON. Seed retains the requested seed. A zero Audio
// value (empty Data) means no generated audio.
type GeneratedVideo struct {
	Frames         []image.Image
	Audio          Audio
	FPS            int
	Seed           int64
	GenerationInfo string
}

// GeneratedImage contains an owned PNG and executed DGL source in GenerationInfo,
// separate from the PNG. Seed retains the requested seed. Copying the struct
// shares the PNG slice; it does not copy its storage.
type GeneratedImage struct {
	PNG            []byte
	Width          int
	Height         int
	Seed           int64
	GenerationInfo string
}

// ModelInfo describes a model context. ModelVersion is empty for bundled DGL
// workflows, whose weights are selected and loaded during execution.
type ModelInfo struct {
	ModelPath          string
	DiffusionModelPath string
	MotionModulePath   string
	ADetailerPath      string
	ModelVersion       string
	CPUThreads         int32
}

// Model owns exactly one native stable-diffusion context.
type Model struct {
	mu       sync.Mutex
	config   Config
	ctx      sd.Context
	version  string
	stop     context.Context
	cancel   context.CancelFunc
	unloaded bool
}

// Native stable-diffusion callbacks and diagnostics are process-global. The
// weighted gate gives generation shared access while keeping context
// construction and destruction exclusive from all other native operations.
// Each Model's mutex separately prevents concurrent use of one native context.
var nativeGate = semaphore.NewWeighted(math.MaxInt64)

func withNative(ctx context.Context, run func() error) error {
	if err := nativeGate.Acquire(ctx, math.MaxInt64); err != nil {
		return err
	}
	defer nativeGate.Release(math.MaxInt64)

	if err := ctx.Err(); err != nil {
		return err
	}

	return run()
}

func withGeneration(ctx context.Context, stop context.Context, run func() error) error {
	wait, cancel := context.WithCancel(ctx)
	defer cancel()

	stopWait := context.AfterFunc(stop, cancel)
	defer stopWait()

	if err := nativeGate.Acquire(wait, 1); err != nil {
		if err := ctx.Err(); err != nil {
			return err
		}

		if err := stop.Err(); err != nil {
			return err
		}

		return err
	}

	defer nativeGate.Release(1)

	if err := ctx.Err(); err != nil {
		return err
	}

	if err := stop.Err(); err != nil {
		return err
	}

	return run()
}

// NewModel creates one reusable native model context. Generic model support is
// checked during construction. Bundled DGL workflows defer weight loading and
// model validation until execution.
func NewModel(ctx context.Context, cfg Config) (*Model, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}

	var handle sd.Context
	var modelVersion string

	err := withNative(ctx, func() error {
		params := sd.ContextParamsInit()
		params.ModelPath = cfg.ModelPath
		params.ClipLPath = cfg.ClipLPath
		params.ClipGPath = cfg.ClipGPath
		params.ClipVisionPath = cfg.ClipVisionPath
		params.T5XXLPath = cfg.T5XXLPath
		params.LLMPath = cfg.LLMPath
		params.LLMVisionPath = cfg.LLMVisionPath
		params.Tokenizer = cfg.TokenizerPath
		params.DiffusionModelPath = cfg.DiffusionModelPath
		params.HighNoiseDiffusionModelPath = cfg.HighNoiseDiffusionModelPath
		params.EmbeddingsConnectorsPath = cfg.EmbeddingsConnectorsPath
		params.VAEPath = cfg.VAEPath
		params.AudioVAEPath = cfg.AudioVAEPath
		params.AudioEncoderPath = cfg.AudioEncoderPath
		params.TAESDPath = cfg.TAESDPath
		params.ControlNetPath = cfg.ControlNetPath
		params.TensorTypeRules = cfg.TensorTypeRules
		params.LinearScale = cfg.LinearScale
		params.AttnScale = cfg.AttnScale
		params.FlashAttn = cfg.FlashAttention
		params.DiffusionFlashAttn = cfg.DiffusionFlashAttention
		params.SageAttn = cfg.SageAttention
		params.ConditioningCacheSize = cfg.ConditioningCacheSize
		params.BatchedCFG = cfg.BatchedCFG
		params.AttnType = sd.AttnType(cfg.AttentionType)
		params.FlashAttnMode = cfg.FlashAttentionMode
		params.ConvDirectMode = cfg.ConvDirectMode
		if cfg.CPUThreads > 0 {
			params.NThreads = cfg.CPUThreads
		}

		cfg.CPUThreads = params.NThreads

		var err error
		handle, err = sd.NewContext(params)
		if err != nil {
			return fmt.Errorf("creating context: %w", err)
		}

		// DGL workflows supply their own model paths. Generic capability queries
		// would load unrelated generic-generation weights into the lazy context.
		if cfg.MotionModulePath != "" || cfg.ADetailerPath != "" || cfg.MOSSImageEditLoraPath != "" {
			if err := ctx.Err(); err != nil {
				sd.FreeContext(handle)
				return err
			}
			return nil
		}

		if cfg.PreloadModels {
			if err := sd.PreloadModels(handle); err != nil {
				sd.FreeContext(handle)
				return fmt.Errorf("preloading models: %w", err)
			}
		}

		videoModel := cfg.AudioEncoderPath != "" || cfg.Wan21T2V
		var supported bool
		if videoModel {
			supported, err = sd.ContextSupportsVideoGeneration(handle)
		} else {
			supported, err = sd.ContextSupportsImageGeneration(handle)
		}

		if err != nil {
			sd.FreeContext(handle)
			handle = 0
			return fmt.Errorf("checking generation support: %w", err)
		}
		if !supported {
			sd.FreeContext(handle)
			handle = 0
			return errors.New("loaded context does not support configured generation mode")
		}

		modelVersion, err = sd.ModelVersionName(handle)
		if err != nil && !errors.Is(err, sd.ErrUnsupportedAPI) {
			sd.FreeContext(handle)
			handle = 0
			return fmt.Errorf("reading model version: %w", err)
		}

		if err := ctx.Err(); err != nil {
			sd.FreeContext(handle)
			handle = 0
			return err
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("new-model: %w", err)
	}

	stop, cancel := context.WithCancel(context.Background())
	m := Model{
		config:  cfg,
		ctx:     handle,
		version: modelVersion,
		stop:    stop,
		cancel:  cancel,
	}

	return &m, nil
}

// Generate runs synchronous text-to-image generation. Calls on this Model are
// serialized, while independent Model contexts may generate concurrently.
// Canceling ctx requests cooperative native cancellation and waits for execution
// to stop before returning the context for reuse.
func (m *Model) Generate(ctx context.Context, params GenerateParams) (GeneratedImage, error) {
	if err := params.Validate(); err != nil {
		return GeneratedImage{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.unloaded {
		return GeneratedImage{}, errors.New("generate: model is unloaded")
	}

	if err := ctx.Err(); err != nil {
		return GeneratedImage{}, err
	}

	if err := m.stop.Err(); err != nil {
		return GeneratedImage{}, err
	}

	if m.config.Wan21T2V {
		return GeneratedImage{}, errors.Join(ErrInvalidRequest, errors.New("use GenerateVideo for Wan 2.1 text-to-video"))
	}

	if m.config.MOSSImageEditLoraPath != "" {
		if params.InitImage == nil || len(params.RefImages) != 0 || params.ControlImage != nil || params.Width%16 != 0 || params.Height%16 != 0 {
			return GeneratedImage{}, errors.Join(ErrInvalidRequest, errors.New("MOSS editing requires an init image and dimensions divisible by 16; ControlNet is unsupported"))
		}
		input, err := imageToRGB(params.InitImage)
		if err != nil {
			return GeneratedImage{}, err
		}
		p := sd.MOSSImageEditParamsInit()
		p.DiffusionModelPath = m.config.DiffusionModelPath
		p.LLMPath = m.config.LLMPath
		p.LLMVisionPath = m.config.LLMVisionPath
		p.TokenizerPath = m.config.TokenizerPath
		p.VAEPath = m.config.VAEPath
		p.LoraPath = m.config.MOSSImageEditLoraPath
		p.Prompt = params.Prompt
		p.NegativePrompt = params.NegativePrompt
		p.Width = int32(params.Width)
		p.Height = int32(params.Height)
		p.Steps = int32(params.Steps)
		p.CFGScale = params.CFGScale
		p.Seed = params.Seed
		var raw sd.SDImage
		err = m.runGeneration(ctx, params.Progress, func() error {
			var err error
			raw, err = sd.EditMOSSImage(m.ctx, input, p)
			return err
		})
		if err != nil {
			return GeneratedImage{}, err
		}
		return encodeImage(raw, params.Seed)
	}

	p := sd.ImgGenParamsInit()
	p.Prompt = params.Prompt
	p.NegativePrompt = params.NegativePrompt
	p.Width = int32(params.Width)
	p.Height = int32(params.Height)
	p.Steps = int32(params.Steps)
	p.CFGScale = params.CFGScale
	p.Seed = params.Seed
	p.BatchCount = 1
	p.Strength = params.Strength

	if params.InitImage != nil {
		var err error
		p.InitImage, err = imageToRGB(params.InitImage)
		if err != nil {
			return GeneratedImage{}, err
		}
	}
	for _, ref := range params.RefImages {
		raw, err := imageToRGB(ref)
		if err != nil {
			return GeneratedImage{}, err
		}
		p.RefImages = append(p.RefImages, raw)
	}

	if params.ControlImage != nil {
		if m.config.ControlNetPath == "" {
			return GeneratedImage{}, errors.Join(ErrInvalidRequest, errors.New("control image requires a ControlNet model"))
		}

		var err error
		p.ControlImage, err = imageToRGB(params.ControlImage)
		if err != nil {
			return GeneratedImage{}, err
		}

		p.ControlStrength = params.ControlStrength
		if !params.ControlType.IsZero() {
			controlType, err := sd.ParseControlType(params.ControlType.String())
			if err != nil {
				return GeneratedImage{}, fmt.Errorf("parse control type: %w", err)
			}
			if controlType == sd.ControlTypeCount {
				return GeneratedImage{}, errors.Join(ErrInvalidRequest, fmt.Errorf("unknown control type %q", params.ControlType.String()))
			}
			p.ControlType = controlType
		}
	}

	if err := ctx.Err(); err != nil {
		return GeneratedImage{}, err
	}
	if err := m.stop.Err(); err != nil {
		return GeneratedImage{}, err
	}

	var raw sd.SDImage
	err := m.runGeneration(ctx, params.Progress, func() error {
		if params.Canny != (CannyParams{}) {
			control, err := sd.PreprocessCanny(p.ControlImage, sd.CannyParams{
				HighThreshold: params.Canny.HighThreshold,
				LowThreshold:  params.Canny.LowThreshold,
				Weak:          params.Canny.Weak,
				Strong:        params.Canny.Strong,
				Inverse:       params.Canny.Inverse,
			})
			if err != nil {
				return fmt.Errorf("preprocessing Canny image: %w", err)
			}
			p.ControlImage = control
		}

		var err error
		raw, err = sd.GenerateImage(m.ctx, p)

		return err
	})
	if err != nil {
		return GeneratedImage{}, err
	}

	return encodeImage(raw, params.Seed)
}

func (m *Model) runGeneration(ctx context.Context, progress func(GenerationProgress), generate func() error) error {
	return withGeneration(ctx, m.stop, func() (retErr error) {
		var callbackMu sync.Mutex
		var callbackCancelErr error
		if err := sd.SetGenerationProgressCallback(m.ctx, func(event sd.GenerationProgress) {
			if progress != nil && ctx.Err() == nil && m.stop.Err() == nil {
				progress(GenerationProgress{
					Stage:      event.Stage,
					Detail:     event.Detail,
					Unit:       event.Unit,
					SamplePass: event.SamplePass,
					Completed:  event.Completed,
					Total:      event.Total,
				})
			}
			// An idle native context does not retain cancellation. Recheck on
			// entry to execution and after user callbacks so cancellation racing
			// with startup or requested from a callback is honored.
			if ctx.Err() != nil || m.stop.Err() != nil {
				callbackMu.Lock()
				callbackCancelErr = errors.Join(callbackCancelErr, sd.CancelGeneration(m.ctx, sd.CancelAll))
				callbackMu.Unlock()
			}
		}); err != nil {
			return fmt.Errorf("register generation progress: %w", err)
		}
		defer func() {
			if err := sd.SetGenerationProgressCallback(m.ctx, nil); err != nil {
				retErr = errors.Join(retErr, ErrNativeGeneration, fmt.Errorf("clear generation progress: %w", err))
			}
		}()

		type cancelResult struct {
			requested bool
			err       error
		}

		nativeDone := make(chan struct{})
		cancelDone := make(chan cancelResult, 1)
		go func() {
			select {
			case <-ctx.Done():
				cancelDone <- cancelResult{requested: true, err: sd.CancelGeneration(m.ctx, sd.CancelAll)}
			case <-m.stop.Done():
				cancelDone <- cancelResult{requested: true, err: sd.CancelGeneration(m.ctx, sd.CancelAll)}
			case <-nativeDone:
				cancelDone <- cancelResult{}
			}
		}()

		generateErr := generate()
		close(nativeDone)

		canceled := <-cancelDone
		callbackMu.Lock()
		cancelErr := callbackCancelErr
		callbackMu.Unlock()
		if canceled.requested {
			cancelErr = errors.Join(cancelErr, canceled.err, sd.CancelGeneration(m.ctx, sd.CancelReset))
		}

		if err := ctx.Err(); err != nil {
			return errors.Join(err, cancelErr)
		}

		if err := m.stop.Err(); err != nil {
			return errors.Join(err, cancelErr)
		}

		if cancelErr != nil {
			return fmt.Errorf("canceling generation: %w", cancelErr)
		}

		if generateErr != nil {
			return errors.Join(ErrNativeGeneration, generateErr)
		}

		return nil
	})
}

// Detail detects faces and returns the final refined image. Canceling ctx
// requests cooperative native cancellation and waits for execution to stop.
func (m *Model) Detail(ctx context.Context, params DetailParams) (GeneratedImage, error) {
	if err := params.Validate(); err != nil {
		return GeneratedImage{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.unloaded {
		return GeneratedImage{}, errors.New("detail: model is unloaded")
	}

	if m.config.ADetailerPath == "" || m.config.ModelPath == "" {
		return GeneratedImage{}, errors.Join(ErrInvalidRequest, errors.New("detail operation requires an SD 1.5 checkpoint and ADetailer detector"))
	}

	input, err := imageToRGB(params.Image)
	if err != nil {
		return GeneratedImage{}, err
	}

	var raw sd.SDImage
	err = m.runGeneration(ctx, params.Progress, func() error {
		var err error
		raw, err = sd.RefineFaces(m.ctx, input, sd.FaceRefinementParams{
			ModelPath:      m.config.ModelPath,
			DetectorPath:   m.config.ADetailerPath,
			Prompt:         params.Prompt,
			NegativePrompt: params.NegativePrompt,
			InpaintWidth:   int32(params.InpaintWidth),
			InpaintHeight:  int32(params.InpaintHeight),
			Steps:          int32(params.Steps),
			Strength:       params.Strength,
			CFGScale:       params.CFGScale,
			Seed:           params.Seed,
			Confidence:     params.Confidence,
			InputSize:      int32(params.InputSize),
			TopK:           int32(params.TopK),
			Padding:        int32(params.Padding),
			MaskBlur:       params.MaskBlur,
		})
		return err
	})
	if err != nil {
		return GeneratedImage{}, err
	}

	return encodeImage(raw, params.Seed)
}

// GenerateVideo runs synchronous video generation.
func (m *Model) GenerateVideo(ctx context.Context, params VideoParams) (GeneratedVideo, error) {
	if err := params.Validate(); err != nil {
		return GeneratedVideo{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.unloaded {
		return GeneratedVideo{}, errors.New("generate-video: model is unloaded")
	}

	if m.config.MotionModulePath == "" && m.config.AudioEncoderPath == "" && !m.config.Wan21T2V {
		return GeneratedVideo{}, errors.Join(ErrInvalidRequest, errors.New("video generation requires AnimateDiff, Wan 2.1 T2V or Wan S2V"))
	}
	if m.config.Wan21T2V && (params.InitImage != nil || len(params.RefAudios) != 0 || params.Width%16 != 0 || params.Height%16 != 0 || params.Frames%4 != 1) {
		return GeneratedVideo{}, errors.Join(ErrInvalidRequest, errors.New("for Wan 2.1 text-to-video use dimensions divisible by 16, 4n+1 frames and no image or audio inputs"))
	}
	if m.config.MotionModulePath != "" && (m.config.ModelPath == "" || params.InitImage != nil || len(params.RefAudios) != 0 || params.Width%64 != 0 || params.Height%64 != 0) {
		return GeneratedVideo{}, errors.Join(ErrInvalidRequest, errors.New("AnimateDiff requires an SD 1.5 checkpoint and dimensions divisible by 64; image and audio conditioning are unsupported"))
	}

	p, err := sd.VideoGenParamsInit()
	if err != nil {
		return GeneratedVideo{}, fmt.Errorf("initialize video parameters: %w", err)
	}

	p.Prompt = params.Prompt
	p.NegativePrompt = params.NegativePrompt
	p.Width = int32(params.Width)
	p.Height = int32(params.Height)
	p.Sample.Steps = int32(params.Steps)
	p.Seed = params.Seed
	p.VideoFrames = int32(params.Frames)
	p.FPS = int32(params.FPS)
	if m.config.Wan21T2V {
		p.Sample.Method = sd.SampleEuler
		p.Sample.Guidance.TextCFG = 6
		p.Sample.FlowShift = 3
	}

	if params.InitImage != nil {
		p.InitImage, err = imageToRGB(params.InitImage)
		if err != nil {
			return GeneratedVideo{}, err
		}
	}

	p.RefAudios = make([]sd.Audio, len(params.RefAudios))

	for i, audio := range params.RefAudios {
		p.RefAudios[i] = sd.Audio{
			SampleRate: audio.SampleRate,
			Channels:   audio.Channels,
			Data:       append([]float32(nil), audio.Data...),
		}
	}

	var raw sd.VideoGenerationResult

	err = m.runGeneration(ctx, params.Progress, func() error {
		if m.config.MotionModulePath != "" {
			var err error
			raw, err = sd.GenerateAnimateDiff(m.ctx, sd.AnimateDiffParams{
				ModelPath: m.config.ModelPath, MotionModulePath: m.config.MotionModulePath,
				Prompt: params.Prompt, NegativePrompt: params.NegativePrompt,
				Width: int32(params.Width), Height: int32(params.Height),
				Frames: int32(params.Frames), Steps: int32(params.Steps),
				Seed: params.Seed, CFGScale: 7, FPS: int32(params.FPS),
			})
			return err
		}
		var err error
		raw, err = sd.GenerateVideoWithInfo(m.ctx, p)
		return err
	})
	if err != nil {
		return GeneratedVideo{}, err
	}

	frames := make([]image.Image, len(raw.Frames))
	for i, frame := range raw.Frames {
		frames[i], err = decodeImage(frame)
		if err != nil {
			return GeneratedVideo{}, fmt.Errorf("decode frame %d: %w", i, err)
		}
	}

	result := GeneratedVideo{Frames: frames, FPS: int(raw.FPS), Seed: params.Seed, GenerationInfo: raw.GenerationInfo}
	result.Audio = Audio{
		SampleRate: raw.Audio.SampleRate,
		Channels:   raw.Audio.Channels,
		Data:       append([]float32(nil), raw.Audio.Data...),
	}

	return result, nil
}

// Stop prevents generation calls that have not started from entering
// stable-diffusion.cpp and requests cancellation of an active generation.
func (m *Model) Stop() {
	m.cancel()
}

// Unload releases the native context exactly once.
func (m *Model) Unload() error {
	m.Stop()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.unloaded {
		return nil
	}

	if err := withNative(context.Background(), func() error {
		sd.FreeContext(m.ctx)
		return nil
	}); err != nil {
		return fmt.Errorf("unload: freeing context: %w", err)
	}

	m.ctx = 0
	m.unloaded = true

	return nil
}

// Config returns immutable model configuration.
func (m *Model) Config() Config {
	return m.config
}

// Info returns descriptive model information.
func (m *Model) Info() ModelInfo {
	return ModelInfo{
		ModelPath:          m.config.ModelPath,
		DiffusionModelPath: m.config.DiffusionModelPath,
		MotionModulePath:   m.config.MotionModulePath,
		ADetailerPath:      m.config.ADetailerPath,
		ModelVersion:       m.version,
		CPUThreads:         m.config.CPUThreads,
	}
}

func validateInitImage(src image.Image) error {
	bounds := src.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	if width <= 0 || height <= 0 {
		return errors.Join(ErrInvalidRequest, errors.New("init image dimensions must be positive"))
	}
	if width > maxImageDimension || height > maxImageDimension || width > maxImagePixels/height {
		return errors.Join(ErrInvalidRequest, fmt.Errorf("init image dimensions must be at most %dx%d and %d pixels", maxImageDimension, maxImageDimension, maxImagePixels))
	}

	return nil
}

func imageToRGB(src image.Image) (sd.SDImage, error) {
	if err := validateInitImage(src); err != nil {
		return sd.SDImage{}, err
	}

	bounds := src.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	raw := sd.SDImage{
		Width:   uint32(width),
		Height:  uint32(height),
		Channel: 3,
		Data:    make([]byte, width*height*3),
	}

	for y := range height {
		for x := range width {
			r, g, b, _ := src.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			offset := (y*width + x) * 3
			raw.Data[offset] = byte(r >> 8)
			raw.Data[offset+1] = byte(g >> 8)
			raw.Data[offset+2] = byte(b >> 8)
		}
	}

	return raw, nil
}

func encodeImage(raw sd.SDImage, seed int64) (GeneratedImage, error) {
	rgba, err := decodeImage(raw)
	if err != nil {
		return GeneratedImage{}, fmt.Errorf("encoding PNG: %w", err)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		return GeneratedImage{}, fmt.Errorf("encoding PNG: %w", err)
	}

	image := GeneratedImage{
		PNG:            buf.Bytes(),
		Width:          int(raw.Width),
		Height:         int(raw.Height),
		Seed:           seed,
		GenerationInfo: raw.GenerationInfo,
	}

	return image, nil
}

func decodeImage(raw sd.SDImage) (*image.RGBA, error) {
	if raw.Channel != 3 || len(raw.Data) != int(raw.Width*raw.Height*3) {
		return nil, errors.New("invalid RGB image")
	}

	rgba := image.NewRGBA(image.Rect(0, 0, int(raw.Width), int(raw.Height)))
	for i, j := 0, 0; i < len(raw.Data); i, j = i+3, j+4 {
		copy(rgba.Pix[j:j+3], raw.Data[i:i+3])
		rgba.Pix[j+3] = 255
	}

	return rgba, nil
}
