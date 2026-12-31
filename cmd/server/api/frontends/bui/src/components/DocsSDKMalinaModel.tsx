import { useEffect } from 'react';
import { useLocation } from 'react-router-dom';

export default function DocsSDKMalinaModel() {
  const location = useLocation();

  useEffect(() => {
    const container = document.querySelector('.main-content');
    if (!container) return;
    if (!location.hash) {
      container.scrollTo({ top: 0 });
      return;
    }
    const id = location.hash.slice(1);
    requestAnimationFrame(() => {
      const element = document.getElementById(id);
      if (!element) return;
      const containerRect = container.getBoundingClientRect();
      const elementRect = element.getBoundingClientRect();
      const offset = elementRect.top - containerRect.top + container.scrollTop;
      container.scrollTo({ top: offset - 20, behavior: 'smooth' });
    });
  }, [location.key, location.hash]);

  return (
    <div>
      <div className="page-header">
        <h2>MalinaModel Package</h2>
        <p>Package model configures and owns reusable stable-diffusion model contexts for the Malina SDK.</p>
        <p>Experimental: This package's public API is subject to change.</p>
      </div>

      <div className="doc-layout">
        <div className="doc-content">
          <div className="card">
            <h3>Import</h3>
            <pre className="code-block">
              <code>import "github.com/ardanlabs/kronk/sdk/malina/model"</code>
            </pre>
          </div>

          <div className="card" id="functions">
            <h3>Functions</h3>

            <div className="doc-section" id="func-saveavi">
              <h4>SaveAVI</h4>
              <pre className="code-block">
                <code>func SaveAVI(filename string, frames []image.Image, fps int, quality int) (err error)</code>
              </pre>
              <p className="doc-description">SaveAVI writes standard Go images as a Motion-JPEG AVI file.</p>
            </div>

            <div className="doc-section" id="func-newconfig">
              <h4>NewConfig</h4>
              <pre className="code-block">
                <code>func NewConfig(opts ...Option) (Config, error)</code>
              </pre>
              <p className="doc-description">NewConfig constructs and validates Config. Use WithAttentionType("auto") for native attention selection and WithPreloadModels(true) to load generic components before the first request. WithWan21T2V selects text-to-video with WithDiffusionModelPath, WithT5XXLPath and WithVAEPath.</p>
            </div>

            <div className="doc-section" id="func-parsecontroltype">
              <h4>ParseControlType</h4>
              <pre className="code-block">
                <code>func ParseControlType(value string) (ControlType, error)</code>
              </pre>
              <p className="doc-description">ParseControlType parses a task name, alias, or the unset value.</p>
            </div>

            <div className="doc-section" id="func-newmodel">
              <h4>NewModel</h4>
              <pre className="code-block">
                <code>func NewModel(ctx context.Context, cfg Config) (*Model, error)</code>
              </pre>
              <p className="doc-description">NewModel creates one reusable native model context. Generic model support is checked during construction. Bundled DGL workflows defer weight loading and model validation until execution.</p>
            </div>

            <div className="doc-section" id="func-newupscaler">
              <h4>NewUpscaler</h4>
              <pre className="code-block">
                <code>func NewUpscaler(ctx context.Context, cfg UpscalerConfig) (*Upscaler, error)</code>
              </pre>
              <p className="doc-description">NewUpscaler loads a reusable ESRGAN model context.</p>
            </div>
          </div>

          <div className="card" id="types">
            <h3>Types</h3>

            <div className="doc-section" id="type-audio">
              <h4>Audio</h4>
              <pre className="code-block">
                <code>{`type Audio struct {
	SampleRate uint32
	Channels   uint32
	Data       []float32
}`}</code>
              </pre>
              <p className="doc-description">Audio contains generated interleaved floating-point samples.</p>
            </div>

            <div className="doc-section" id="type-cannyparams">
              <h4>CannyParams</h4>
              <pre className="code-block">
                <code>{`type CannyParams struct {
	HighThreshold float32
	LowThreshold  float32
	Weak          float32
	Strong        float32
	Inverse       bool
}`}</code>
              </pre>
              <p className="doc-description">CannyParams controls edge detection applied to a ControlNet image.</p>
            </div>

            <div className="doc-section" id="type-config">
              <h4>Config</h4>
              <pre className="code-block">
                <code>{`type Config struct {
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
}`}</code>
              </pre>
              <p className="doc-description">Config controls model loading and request admission. Concurrency controls the number of independently loaded contexts and simultaneous generations. QueueDepth controls how many calls are admitted to wait after every context is busy. ModelPath loads an all-in-one checkpoint. DiffusionModelPath and its companion paths configure a component model. At least one of ModelPath or DiffusionModelPath is required. TokenizerPath loads an external tokenizer JSON file. FlashAttention, DiffusionFlashAttention, and SageAttention enable native attention optimizations for supported models and backends. ConditioningCacheSize limits cached conditioning entries per context; NewConfig defaults it to four, while zero disables it. BatchedCFG requests batched conditional/unconditional branches; NewConfig defaults it to true, including on Metal. AttentionType overrides the legacy Flash and Sage flags when set. PreloadModels warms generic generation components during construction. Bundled workflows load their own weights. FlashAttentionMode and ConvDirectMode select native on/off/auto policies, optionally per module (for example, "auto,te=off"). Empty selects automatic behavior while honoring legacy true attention flags; use "off" to disable. Segmented execution is automatic. Contexts generate media, not dry-run memory estimates.</p>
            </div>

            <div className="doc-section" id="type-controltype">
              <h4>ControlType</h4>
              <pre className="code-block">
                <code>{`type ControlType struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">ControlType selects how a ControlNet Union model interprets its control image. Its zero value leaves task selection unset.</p>
            </div>

            <div className="doc-section" id="type-detailparams">
              <h4>DetailParams</h4>
              <pre className="code-block">
                <code>{`type DetailParams struct {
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
}`}</code>
              </pre>
              <p className="doc-description">DetailParams controls one ADetailer face-refinement pass.</p>
            </div>

            <div className="doc-section" id="type-generateparams">
              <h4>GenerateParams</h4>
              <pre className="code-block">
                <code>{`type GenerateParams struct {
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
}`}</code>
              </pre>
              <p className="doc-description">GenerateParams controls one image generation. A zero Canny value disables edge preprocessing; use NewCannyParams to enable it for a control image. RefImages supplies reference conditioning for instruction-based editing, distinct from InitImage's img2img starting latent and Strength. Strength selects a fraction of the sampling schedule for InitImage. For Mage-Flow Edit Turbo set Config.LLMVisionPath, supply at least one reference, and use dimensions divisible by 16, 4 steps and CFG scale 1. For distilled FLUX.2 Klein 4B use 4 steps and CFG scale 1; supply RefImages for editing. The undistilled Base model uses 20 steps and CFG scale 4.</p>
            </div>

            <div className="doc-section" id="type-generatedimage">
              <h4>GeneratedImage</h4>
              <pre className="code-block">
                <code>{`type GeneratedImage struct {
	PNG            []byte
	Width          int
	Height         int
	Seed           int64
	GenerationInfo string
}`}</code>
              </pre>
              <p className="doc-description">GeneratedImage contains an owned PNG and executed DGL source in GenerationInfo, separate from the PNG. Seed retains the requested seed. Copying the struct shares the PNG slice; it does not copy its storage.</p>
            </div>

            <div className="doc-section" id="type-generatedvideo">
              <h4>GeneratedVideo</h4>
              <pre className="code-block">
                <code>{`type GeneratedVideo struct {
	Frames         []image.Image
	Audio          Audio
	FPS            int
	Seed           int64
	GenerationInfo string
}`}</code>
              </pre>
              <p className="doc-description">GeneratedVideo contains owned frames, optional generated audio, and the effective frame rate reported by stable-diffusion.cpp. GenerationInfo contains executed DGL source, not JSON. Seed retains the requested seed. A zero Audio value (empty Data) means no generated audio.</p>
            </div>

            <div className="doc-section" id="type-generationprogress">
              <h4>GenerationProgress</h4>
              <pre className="code-block">
                <code>{`type GenerationProgress struct {
	Stage      string
	Detail     string
	Unit       string
	SamplePass int32
	Completed  int64
	Total      int64
}`}</code>
              </pre>
              <p className="doc-description">GenerationProgress reports context-local work. Total == 0 means unknown. Callbacks run synchronously and may run concurrently. They must not panic, reenter the model or wait for native work, even on a separate handle. Upscaler.Unload returns ErrUpscalerBusy during generation. Retry after generation returns, never inside the callback.</p>
            </div>

            <div className="doc-section" id="type-kandinskyparams">
              <h4>KandinskyParams</h4>
              <pre className="code-block">
                <code>{`type KandinskyParams struct {
	DiffusionModelPath string
	VAEPath            string
	Flash              bool
	Scale              int32
	Creativity         *int
}`}</code>
              </pre>
              <p className="doc-description">KandinskyParams selects an ImageSR 2.0 transformer and matching VAE. Set Flash only for the Flash bundle. Scale 1 enhances, 2 and 4 enlarge. Creativity ranges from 0 (faithful) to 8 (creative); nil selects 4.</p>
            </div>

            <div className="doc-section" id="type-model">
              <h4>Model</h4>
              <pre className="code-block">
                <code>{`type Model struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">Model owns exactly one native stable-diffusion context.</p>
            </div>

            <div className="doc-section" id="type-modelinfo">
              <h4>ModelInfo</h4>
              <pre className="code-block">
                <code>{`type ModelInfo struct {
	ModelPath          string
	DiffusionModelPath string
	MotionModulePath   string
	ADetailerPath      string
	ModelVersion       string
	CPUThreads         int32
}`}</code>
              </pre>
              <p className="doc-description">ModelInfo describes a model context. ModelVersion is empty for bundled DGL workflows, whose weights are selected and loaded during execution.</p>
            </div>

            <div className="doc-section" id="type-option">
              <h4>Option</h4>
              <pre className="code-block">
                <code>{`type Option func(*Config)`}</code>
              </pre>
              <p className="doc-description">Option modifies Config.</p>
            </div>

            <div className="doc-section" id="type-upscaledimage">
              <h4>UpscaledImage</h4>
              <pre className="code-block">
                <code>{`type UpscaledImage struct {
	Image          image.Image
	GenerationInfo string
}`}</code>
              </pre>
              <p className="doc-description">UpscaledImage contains owned pixels and executed DGL source in GenerationInfo. Both remain valid after Unload. GenerationInfo is separate from the pixels and is not embedded when encoding the image as PNG or JPEG.</p>
            </div>

            <div className="doc-section" id="type-upscaler">
              <h4>Upscaler</h4>
              <pre className="code-block">
                <code>{`type Upscaler struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">Upscaler owns one native ESRGAN context.</p>
            </div>

            <div className="doc-section" id="type-upscalerconfig">
              <h4>UpscalerConfig</h4>
              <pre className="code-block">
                <code>{`type UpscalerConfig struct {
	ModelPath     string
	Direct        bool
	CPUThreads    int32
	TileSize      int32
	Backend       string
	ParamsBackend string
}`}</code>
              </pre>
              <p className="doc-description">UpscalerConfig controls loading a standalone ESRGAN upscaler. Use UpscaleKandinsky for diffusion-based ImageSR weights instead.</p>
            </div>

            <div className="doc-section" id="type-videoparams">
              <h4>VideoParams</h4>
              <pre className="code-block">
                <code>{`type VideoParams struct {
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
}`}</code>
              </pre>
              <p className="doc-description">VideoParams controls one video generation. AnimateDiff requires dimensions divisible by 64 and does not support InitImage or RefAudios. Wan 2.1 text-to-video takes a prompt without image or audio inputs. Use multiples of 16, 4n+1 frames and 20 steps. It uses Euler, CFG 6 and shift 3.</p>
            </div>
          </div>

          <div className="card" id="methods">
            <h3>Methods</h3>

            <div className="doc-section" id="method-controltype-equal">
              <h4>ControlType.Equal</h4>
              <pre className="code-block">
                <code>func (ct ControlType) Equal(other ControlType) bool</code>
              </pre>
              <p className="doc-description">Equal reports whether the values match.</p>
            </div>

            <div className="doc-section" id="method-controltype-iszero">
              <h4>ControlType.IsZero</h4>
              <pre className="code-block">
                <code>func (ct ControlType) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether task selection is unset.</p>
            </div>

            <div className="doc-section" id="method-controltype-marshaltext">
              <h4>ControlType.MarshalText</h4>
              <pre className="code-block">
                <code>func (ct ControlType) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText implements encoding.TextMarshaler.</p>
            </div>

            <div className="doc-section" id="method-controltype-string">
              <h4>ControlType.String</h4>
              <pre className="code-block">
                <code>func (ct ControlType) String() string</code>
              </pre>
              <p className="doc-description">String returns the canonical task name.</p>
            </div>

            <div className="doc-section" id="method-controltype-unmarshaltext">
              <h4>ControlType.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (ct *ControlType) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText implements encoding.TextUnmarshaler.</p>
            </div>

            <div className="doc-section" id="method-detailparams-validate">
              <h4>DetailParams.Validate</h4>
              <pre className="code-block">
                <code>func (p DetailParams) Validate() error</code>
              </pre>
              <p className="doc-description">Validate checks whether parameters describe a supported ADetailer request.</p>
            </div>

            <div className="doc-section" id="method-generateparams-validate">
              <h4>GenerateParams.Validate</h4>
              <pre className="code-block">
                <code>func (p GenerateParams) Validate() error</code>
              </pre>
              <p className="doc-description">Validate checks whether parameters describe a supported image-generation request.</p>
            </div>

            <div className="doc-section" id="method-model-config">
              <h4>Model.Config</h4>
              <pre className="code-block">
                <code>func (m *Model) Config() Config</code>
              </pre>
              <p className="doc-description">Config returns immutable model configuration.</p>
            </div>

            <div className="doc-section" id="method-model-detail">
              <h4>Model.Detail</h4>
              <pre className="code-block">
                <code>func (m *Model) Detail(ctx context.Context, params DetailParams) (GeneratedImage, error)</code>
              </pre>
              <p className="doc-description">Detail detects faces and returns the final refined image. Canceling ctx requests cooperative native cancellation and waits for execution to stop.</p>
            </div>

            <div className="doc-section" id="method-model-generate">
              <h4>Model.Generate</h4>
              <pre className="code-block">
                <code>func (m *Model) Generate(ctx context.Context, params GenerateParams) (GeneratedImage, error)</code>
              </pre>
              <p className="doc-description">Generate runs synchronous text-to-image generation. Calls on this Model are serialized, while independent Model contexts may generate concurrently. Canceling ctx requests cooperative native cancellation and waits for execution to stop before returning the context for reuse.</p>
            </div>

            <div className="doc-section" id="method-model-generatevideo">
              <h4>Model.GenerateVideo</h4>
              <pre className="code-block">
                <code>func (m *Model) GenerateVideo(ctx context.Context, params VideoParams) (GeneratedVideo, error)</code>
              </pre>
              <p className="doc-description">GenerateVideo runs synchronous video generation.</p>
            </div>

            <div className="doc-section" id="method-model-info">
              <h4>Model.Info</h4>
              <pre className="code-block">
                <code>func (m *Model) Info() ModelInfo</code>
              </pre>
              <p className="doc-description">Info returns descriptive model information.</p>
            </div>

            <div className="doc-section" id="method-model-stop">
              <h4>Model.Stop</h4>
              <pre className="code-block">
                <code>func (m *Model) Stop()</code>
              </pre>
              <p className="doc-description">Stop prevents generation calls that have not started from entering stable-diffusion.cpp and requests cancellation of an active generation.</p>
            </div>

            <div className="doc-section" id="method-model-unload">
              <h4>Model.Unload</h4>
              <pre className="code-block">
                <code>func (m *Model) Unload() error</code>
              </pre>
              <p className="doc-description">Unload releases the native context exactly once.</p>
            </div>

            <div className="doc-section" id="method-upscaler-config">
              <h4>Upscaler.Config</h4>
              <pre className="code-block">
                <code>func (u *Upscaler) Config() UpscalerConfig</code>
              </pre>
              <p className="doc-description">Config returns immutable upscaler configuration.</p>
            </div>

            <div className="doc-section" id="method-upscaler-factor">
              <h4>Upscaler.Factor</h4>
              <pre className="code-block">
                <code>func (u *Upscaler) Factor(ctx context.Context) (int, error)</code>
              </pre>
              <p className="doc-description">Factor returns the native scale read from the model's metadata during construction.</p>
            </div>

            <div className="doc-section" id="method-upscaler-unload">
              <h4>Upscaler.Unload</h4>
              <pre className="code-block">
                <code>func (u *Upscaler) Unload() error</code>
              </pre>
              <p className="doc-description">Unload releases the native upscaler context exactly once. If the upscaler or another Malina operation is busy, Unload returns ErrUpscalerBusy without releasing the context. Retry after that work ends.</p>
            </div>

            <div className="doc-section" id="method-upscaler-upscale">
              <h4>Upscaler.Upscale</h4>
              <pre className="code-block">
                <code>func (u *Upscaler) Upscale(ctx context.Context, input image.Image) ([]image.Image, error)</code>
              </pre>
              <p className="doc-description">Upscale enlarges an image using the model's native scale factor and returns only its pixels. Use UpscaleWithInfo to retain native generation metadata. Cancellation cannot interrupt an ESRGAN call that has already entered native code.</p>
            </div>

            <div className="doc-section" id="method-upscaler-upscalewithinfo">
              <h4>Upscaler.UpscaleWithInfo</h4>
              <pre className="code-block">
                <code>func (u *Upscaler) UpscaleWithInfo(ctx context.Context, input image.Image) ([]UpscaledImage, error)</code>
              </pre>
              <p className="doc-description">UpscaleWithInfo enlarges an image using the model's native scale factor and returns owned pixels and native generation metadata for every result. Cancellation cannot interrupt an ESRGAN call that has already entered native code; completed results are discarded if ctx is canceled.</p>
            </div>

            <div className="doc-section" id="method-videoparams-validate">
              <h4>VideoParams.Validate</h4>
              <pre className="code-block">
                <code>func (p VideoParams) Validate() error</code>
              </pre>
              <p className="doc-description">Validate checks whether parameters describe a supported video-generation request.</p>
            </div>
          </div>

          <div className="card" id="variables">
            <h3>Variables</h3>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// ControlTypeNone selects no Union task. ControlTypeNone = newControlType("none") // ControlTypeOpenPose selects pose-skeleton guidance. ControlTypeOpenPose = newControlType("openpose") // ControlTypeDepth selects depth-map guidance. ControlTypeDepth = newControlType("depth") // ControlTypeScribble selects scribble or soft-edge guidance. ControlTypeScribble = newControlType("scribble", "hed", "softedge", "pidi", "ted") // ControlTypeCanny selects edge-map guidance. ControlTypeCanny = newControlType("canny", "lineart", "anime_lineart", "mlsd") // ControlTypeNormal selects surface-normal guidance. ControlTypeNormal = newControlType("normal") // ControlTypeSegment selects segmentation-map guidance. ControlTypeSegment = newControlType("segment", "seg") // ControlTypeTile selects tile guidance for checkpoints that support it. ControlTypeTile = newControlType("tile") // ControlTypeRepaint selects repaint guidance for checkpoints that support it. ControlTypeRepaint = newControlType("repaint", "inpaint", "outpaint")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// ErrInvalidRequest identifies invalid generation parameters. ErrInvalidRequest = errors.New("invalid generation request")</p>
              <p className="doc-description">// ErrNativeGeneration identifies a failure returned by stable-diffusion. ErrNativeGeneration = errors.New("native generation failed")</p>
            </div>

            <div className="doc-section" id="var-errupscalerbusy">
              <h4>ErrUpscalerBusy</h4>
              <pre className="code-block">
                <code>{`var ErrUpscalerBusy = errors.New("unload upscaler: Malina is busy; retry after native work completes")`}</code>
              </pre>
              <p className="doc-description">ErrUpscalerBusy indicates that the upscaler or the native runtime is in use.</p>
            </div>
          </div>
        </div>

        <nav className="doc-sidebar">
          <div className="doc-sidebar-content">
            <div className="doc-index-section">
              <a href="#functions" className="doc-index-header">Functions</a>
              <ul>
                <li><a href="#func-saveavi">SaveAVI</a></li>
                <li><a href="#func-newconfig">NewConfig</a></li>
                <li><a href="#func-parsecontroltype">ParseControlType</a></li>
                <li><a href="#func-newmodel">NewModel</a></li>
                <li><a href="#func-newupscaler">NewUpscaler</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#types" className="doc-index-header">Types</a>
              <ul>
                <li><a href="#type-audio">Audio</a></li>
                <li><a href="#type-cannyparams">CannyParams</a></li>
                <li><a href="#type-config">Config</a></li>
                <li><a href="#type-controltype">ControlType</a></li>
                <li><a href="#type-detailparams">DetailParams</a></li>
                <li><a href="#type-generateparams">GenerateParams</a></li>
                <li><a href="#type-generatedimage">GeneratedImage</a></li>
                <li><a href="#type-generatedvideo">GeneratedVideo</a></li>
                <li><a href="#type-generationprogress">GenerationProgress</a></li>
                <li><a href="#type-kandinskyparams">KandinskyParams</a></li>
                <li><a href="#type-model">Model</a></li>
                <li><a href="#type-modelinfo">ModelInfo</a></li>
                <li><a href="#type-option">Option</a></li>
                <li><a href="#type-upscaledimage">UpscaledImage</a></li>
                <li><a href="#type-upscaler">Upscaler</a></li>
                <li><a href="#type-upscalerconfig">UpscalerConfig</a></li>
                <li><a href="#type-videoparams">VideoParams</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#methods" className="doc-index-header">Methods</a>
              <ul>
                <li><a href="#method-controltype-equal">ControlType.Equal</a></li>
                <li><a href="#method-controltype-iszero">ControlType.IsZero</a></li>
                <li><a href="#method-controltype-marshaltext">ControlType.MarshalText</a></li>
                <li><a href="#method-controltype-string">ControlType.String</a></li>
                <li><a href="#method-controltype-unmarshaltext">ControlType.UnmarshalText</a></li>
                <li><a href="#method-detailparams-validate">DetailParams.Validate</a></li>
                <li><a href="#method-generateparams-validate">GenerateParams.Validate</a></li>
                <li><a href="#method-model-config">Model.Config</a></li>
                <li><a href="#method-model-detail">Model.Detail</a></li>
                <li><a href="#method-model-generate">Model.Generate</a></li>
                <li><a href="#method-model-generatevideo">Model.GenerateVideo</a></li>
                <li><a href="#method-model-info">Model.Info</a></li>
                <li><a href="#method-model-stop">Model.Stop</a></li>
                <li><a href="#method-model-unload">Model.Unload</a></li>
                <li><a href="#method-upscaler-config">Upscaler.Config</a></li>
                <li><a href="#method-upscaler-factor">Upscaler.Factor</a></li>
                <li><a href="#method-upscaler-unload">Upscaler.Unload</a></li>
                <li><a href="#method-upscaler-upscale">Upscaler.Upscale</a></li>
                <li><a href="#method-upscaler-upscalewithinfo">Upscaler.UpscaleWithInfo</a></li>
                <li><a href="#method-videoparams-validate">VideoParams.Validate</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#variables" className="doc-index-header">Variables</a>
              <ul>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-errupscalerbusy">ErrUpscalerBusy</a></li>
              </ul>
            </div>
          </div>
        </nav>
      </div>
    </div>
  );
}
