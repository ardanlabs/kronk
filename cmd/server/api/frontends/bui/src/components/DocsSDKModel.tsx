import { useEffect } from 'react';
import { useLocation } from 'react-router-dom';

export default function DocsSDKModel() {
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
        <h2>Model Package</h2>
        <p>Package model provides the low-level api for working with models. This is an internal package and should not be used directly. If you use this package directly you are on your own. The project reserves the right to break this API.</p>
      </div>

      <div className="doc-layout">
        <div className="doc-content">
          <div className="card">
            <h3>Import</h3>
            <pre className="code-block">
              <code>import "github.com/ardanlabs/kronk/sdk/kronk/model"</code>
            </pre>
          </div>

          <div className="card" id="functions">
            <h3>Functions</h3>

            <div className="doc-section" id="func-addparams">
              <h4>AddParams</h4>
              <pre className="code-block">
                <code>func AddParams(params Params, d D)</code>
              </pre>
              <p className="doc-description">AddParams adds the values from the Params struct into the provided D map. Only non-zero values are added.</p>
            </div>

            <div className="doc-section" id="func-companionmemory">
              <h4>CompanionMemory</h4>
              <pre className="code-block">
                <code>func CompanionMemory(cfg Config, target vram.Config) (vram.Result, error)</code>
              </pre>
              <p className="doc-description">CompanionMemory estimates independently shaped companion allocations in addition to target-context accounting. SpeculativeContextCount accounts for target-shaped MTP contexts. CompanionMemory covers independent contexts and feature storage for DFlash2 and DSpark. Disabled or unselected companions contribute nothing.</p>
            </div>

            <div className="doc-section" id="func-inityzmaworkarounds">
              <h4>InitYzmaWorkarounds</h4>
              <pre className="code-block">
                <code>func InitYzmaWorkarounds(path string) error</code>
              </pre>
              <p className="doc-description">InitYzmaWorkarounds initializes temporary bindings not yet available in yzma.</p>
            </div>

            <div className="doc-section" id="func-recurrentstatecopies">
              <h4>RecurrentStateCopies</h4>
              <pre className="code-block">
                <code>func RecurrentStateCopies(cfg Config, embeddedMTP bool) int64</code>
              </pre>
              <p className="doc-description">RecurrentStateCopies returns one plus the configured recurrent rollback depth. Snapshot architectures allocate that many state planes; replay architectures retain one state plus that many pending input columns. The same bound sizes speculative output rows independently of the recurrent allocation strategy. embeddedMTP selects the auto-detected MTP path; false selects an explicit separate drafter or companion MTP file.</p>
            </div>

            <div className="doc-section" id="func-registerparser">
              <h4>RegisterParser</h4>
              <pre className="code-block">
                <code>func RegisterParser(f ParserFactory)</code>
              </pre>
              <p className="doc-description">RegisterParser appends a custom parser factory to the registry. Call once per parser at application bootstrap, before any models are loaded. Custom parsers are tried in registration order, ahead of all built-in parsers. A custom catch-all prevents subsequent factories and built-ins from running.</p>
            </div>

            <div className="doc-section" id="func-speculativecontextcount">
              <h4>SpeculativeContextCount</h4>
              <pre className="code-block">
                <code>func SpeculativeContextCount(cfg Config) int64</code>
              </pre>
              <p className="doc-description">SpeculativeContextCount returns the native contexts known from configuration before the target GGUF metadata is inspected. A companion MTP model creates a second target-shaped context. A separate classic drafter is estimated from its own GGUF, while embedded MTP is detected from the target's NextN metadata.</p>
            </div>

            <div className="doc-section" id="func-validatechatrequest">
              <h4>ValidateChatRequest</h4>
              <pre className="code-block">
                <code>func ValidateChatRequest(d D) error</code>
              </pre>
              <p className="doc-description">ValidateChatRequest validates the fields in a chat request document.</p>
            </div>

            <div className="doc-section" id="func-validatemessages">
              <h4>ValidateMessages</h4>
              <pre className="code-block">
                <code>func ValidateMessages(d D) error</code>
              </pre>
              <p className="doc-description">ValidateMessages validates the messages field of a chat document.</p>
            </div>

            <div className="doc-section" id="func-newgrammarsampler">
              <h4>NewGrammarSampler</h4>
              <pre className="code-block">
                <code>func NewGrammarSampler(vocab llama.Vocab, grammar string) *grammarSampler</code>
              </pre>
              <p className="doc-description">NewGrammarSampler creates a grammar sampler that will be managed separately from the main sampler chain.</p>
            </div>

            <div className="doc-section" id="func-parseactivationtype">
              <h4>ParseActivationType</h4>
              <pre className="code-block">
                <code>func ParseActivationType(value string) (ActivationType, error)</code>
              </pre>
              <p className="doc-description">ParseActivationType validates an activation precision.</p>
            </div>

            <div className="doc-section" id="func-verifyartifact">
              <h4>VerifyArtifact</h4>
              <pre className="code-block">
                <code>func VerifyArtifact(modelFile string, digest ArtifactDigest, previous *ArtifactVerification, checkSHA bool) (ArtifactVerification, bool, error)</code>
              </pre>
              <p className="doc-description">VerifyArtifact checks modelFile against parsed integrity values. It reads the artifact itself but performs no sidecar I/O. The returned bool reports whether a new verification was produced and should be persisted by the caller.</p>
            </div>

            <div className="doc-section" id="func-verifyartifactwithlogger">
              <h4>VerifyArtifactWithLogger</h4>
              <pre className="code-block">
                <code>func VerifyArtifactWithLogger(ctx context.Context, log applog.Logger, modelFile string, digest ArtifactDigest, previous *ArtifactVerification, checkSHA bool) (ArtifactVerification, bool, error)</code>
              </pre>
              <p className="doc-description">VerifyArtifactWithLogger performs VerifyArtifact and logs the start and successful completion of full-file hashing. Cached and size-only checks produce no verification logs.</p>
            </div>

            <div className="doc-section" id="func-parsechannel">
              <h4>ParseChannel</h4>
              <pre className="code-block">
                <code>func ParseChannel(value string) (Channel, error)</code>
              </pre>
              <p className="doc-description">ParseChannel parses a registered channel name.</p>
            </div>

            <div className="doc-section" id="func-resolvecompanionconfig">
              <h4>ResolveCompanionConfig</h4>
              <pre className="code-block">
                <code>func ResolveCompanionConfig(ctx context.Context, log applog.Logger, cfg Config) (Config, error)</code>
              </pre>
              <p className="doc-description">ResolveCompanionConfig returns a copy with the companion selection used for memory planning. Pass the same configuration to the loader, which verifies the selection again before allocating native resources.</p>
            </div>

            <div className="doc-section" id="func-resolvespeechconfig">
              <h4>ResolveSpeechConfig</h4>
              <pre className="code-block">
                <code>func ResolveSpeechConfig(cfg Config) (Config, error)</code>
              </pre>
              <p className="doc-description">ResolveSpeechConfig resolves the supported speech resource limits for planning and loading a model already classified as speech. It does not select a runtime or apply chat defaults. Incompatible explicit settings return ErrInvalidRequest.</p>
            </div>

            <div className="doc-section" id="func-parsedecisionprotocol">
              <h4>ParseDecisionProtocol</h4>
              <pre className="code-block">
                <code>func ParseDecisionProtocol(value string) (DecisionProtocol, error)</code>
              </pre>
              <p className="doc-description">ParseDecisionProtocol parses value and returns the corresponding DecisionProtocol when it exists.</p>
            </div>

            <div className="doc-section" id="func-parsedecisionquestiontype">
              <h4>ParseDecisionQuestionType</h4>
              <pre className="code-block">
                <code>func ParseDecisionQuestionType(value string) (DecisionQuestionType, error)</code>
              </pre>
              <p className="doc-description">ParseDecisionQuestionType parses a known answer shape or an unset value.</p>
            </div>

            <div className="doc-section" id="func-parseflashattentiontype">
              <h4>ParseFlashAttentionType</h4>
              <pre className="code-block">
                <code>func ParseFlashAttentionType(value string) (FlashAttentionType, error)</code>
              </pre>
              <p className="doc-description">ParseFlashAttentionType parses a mode name or a supported boolean alias.</p>
            </div>

            <div className="doc-section" id="func-parseggmltype">
              <h4>ParseGGMLType</h4>
              <pre className="code-block">
                <code>func ParseGGMLType(value string) (GGMLType, error)</code>
              </pre>
              <p className="doc-description">ParseGGMLType parses a cache type name or a supported alias.</p>
            </div>

            <div className="doc-section" id="func-parseimcsessionstate">
              <h4>ParseIMCSessionState</h4>
              <pre className="code-block">
                <code>func ParseIMCSessionState(value string) (IMCSessionState, error)</code>
              </pre>
              <p className="doc-description">ParseIMCSessionState parses a known state or an unset value.</p>
            </div>

            <div className="doc-section" id="func-parsekvcachemode">
              <h4>ParseKVCacheMode</h4>
              <pre className="code-block">
                <code>func ParseKVCacheMode(value string) (KVCacheMode, error)</code>
              </pre>
              <p className="doc-description">ParseKVCacheMode validates a cache layout name. Names are case sensitive.</p>
            </div>

            <div className="doc-section" id="func-parselazymode">
              <h4>ParseLazyMode</h4>
              <pre className="code-block">
                <code>func ParseLazyMode(value string) (LazyMode, error)</code>
              </pre>
              <p className="doc-description">ParseLazyMode parses a lazy mode name.</p>
            </div>

            <div className="doc-section" id="func-parseloadmode">
              <h4>ParseLoadMode</h4>
              <pre className="code-block">
                <code>func ParseLoadMode(value string) (LoadMode, error)</code>
              </pre>
              <p className="doc-description">ParseLoadMode parses a load mode name or direct-I/O alias.</p>
            </div>

            <div className="doc-section" id="func-parsemediatype">
              <h4>ParseMediaType</h4>
              <pre className="code-block">
                <code>func ParseMediaType(value string) (MediaType, error)</code>
              </pre>
              <p className="doc-description">ParseMediaType parses a registered media name.</p>
            </div>

            <div className="doc-section" id="func-parsemoemode">
              <h4>ParseMoEMode</h4>
              <pre className="code-block">
                <code>func ParseMoEMode(value string) (MoEMode, error)</code>
              </pre>
              <p className="doc-description">ParseMoEMode parses value and returns the corresponding MoEMode when it exists.</p>
            </div>

            <div className="doc-section" id="func-parsenumastrategy">
              <h4>ParseNUMAStrategy</h4>
              <pre className="code-block">
                <code>func ParseNUMAStrategy(value string) (NUMAStrategy, error)</code>
              </pre>
              <p className="doc-description">ParseNUMAStrategy parses a registered strategy, including disabled empty.</p>
            </div>

            <div className="doc-section" id="func-parseropescalingtype">
              <h4>ParseRopeScalingType</h4>
              <pre className="code-block">
                <code>func ParseRopeScalingType(value string) (RopeScalingType, error)</code>
              </pre>
              <p className="doc-description">ParseRopeScalingType parses a scaling name or numeric alias.</p>
            </div>

            <div className="doc-section" id="func-parsespeculationmode">
              <h4>ParseSpeculationMode</h4>
              <pre className="code-block">
                <code>func ParseSpeculationMode(value string) (SpeculationMode, error)</code>
              </pre>
              <p className="doc-description">ParseSpeculationMode parses a known speculation mode or an unset value.</p>
            </div>

            <div className="doc-section" id="func-parsesplitmode">
              <h4>ParseSplitMode</h4>
              <pre className="code-block">
                <code>func ParseSplitMode(value string) (SplitMode, error)</code>
              </pre>
              <p className="doc-description">ParseSplitMode parses a split mode name or a supported alias.</p>
            </div>
          </div>

          <div className="card" id="types">
            <h3>Types</h3>

            <div className="doc-section" id="type-activationtype">
              <h4>ActivationType</h4>
              <pre className="code-block">
                <code>{`type ActivationType struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">ActivationType selects the requested precision of intermediate activations. Its zero value is unset.</p>
            </div>

            <div className="doc-section" id="type-adapterconfig">
              <h4>AdapterConfig</h4>
              <pre className="code-block">
                <code>{`type AdapterConfig struct {
	Path  string
	Scale float32
}`}</code>
              </pre>
              <p className="doc-description">AdapterConfig configures a local llama.cpp-compatible LoRA adapter GGUF. Scale is fixed for the lifetime of the loaded model.</p>
            </div>

            <div className="doc-section" id="type-artifactdigest">
              <h4>ArtifactDigest</h4>
              <pre className="code-block">
                <code>{`type ArtifactDigest struct {
	SHA256 string
	Size   int64
}`}</code>
              </pre>
              <p className="doc-description">ArtifactDigest provides the expected SHA256 and size for an artifact.</p>
            </div>

            <div className="doc-section" id="type-artifactintegrity">
              <h4>ArtifactIntegrity</h4>
              <pre className="code-block">
                <code>{`type ArtifactIntegrity struct {
	Digest       ArtifactDigest
	Verification *ArtifactVerification
}`}</code>
              </pre>
              <p className="doc-description">ArtifactIntegrity provides the parsed digest and optional prior verification for an artifact path.</p>
            </div>

            <div className="doc-section" id="type-artifactverification">
              <h4>ArtifactVerification</h4>
              <pre className="code-block">
                <code>{`type ArtifactVerification struct {
	SHA256       string
	Size         int64
	MTimeNS      int64
	VerifiedAt   int64
	KronkVersion string
}`}</code>
              </pre>
              <p className="doc-description">ArtifactVerification records a successful full-file verification of an artifact.</p>
            </div>

            <div className="doc-section" id="type-artifactverificationrecorder">
              <h4>ArtifactVerificationRecorder</h4>
              <pre className="code-block">
                <code>{`type ArtifactVerificationRecorder func(modelFile string, verification ArtifactVerification) error`}</code>
              </pre>
              <p className="doc-description">ArtifactVerificationRecorder persists a newly produced verification record. The model package does not prescribe where or how the record is stored.</p>
            </div>

            <div className="doc-section" id="type-batchcompletedrequest">
              <h4>BatchCompletedRequest</h4>
              <pre className="code-block">
                <code>{`type BatchCompletedRequest struct {
	SlotID          int
	RequestID       string
	CompletedAt     time.Time
	Duration        time.Duration
	UncachedTokens  int
	GeneratedTokens int
	BatchRequestPerformance
}`}</code>
              </pre>
              <p className="doc-description">BatchCompletedRequest describes a successfully delivered generation request.</p>
            </div>

            <div className="doc-section" id="type-batchenginesnapshot">
              <h4>BatchEngineSnapshot</h4>
              <pre className="code-block">
                <code>{`type BatchEngineSnapshot struct {
	Iteration               uint64
	PrefillBatchSize        int
	NBatch                  int
	NUBatch                 int
	MTP                     bool
	NDraft                  int
	QueuedRequests          int
	PendingRequests         int
	PrefillSelectorStart    int
	PrefillSelectorSelected int
	PrefillSelectorNext     int
	EligiblePrefillSlots    []int
	IMCSelectorStart        int
	IMCSelectorSelected     int
	IMCSelectorNext         int
	EligibleIMCSlots        []int
	GenerationRows          int
	PrefillRows             int
	TotalRows               int
	GenerationContributions []BatchGenerationContribution
	Slots                   []BatchSlotSnapshot
	RecentRequests          []BatchCompletedRequest // Last 10 successful requests, newest first.
	SpeculativeRollbacks    map[string]uint64
}`}</code>
              </pre>
              <p className="doc-description">BatchEngineSnapshot describes the latest immutable scheduler state published by a model's generation batch engine.</p>
            </div>

            <div className="doc-section" id="type-batchgenerationcontribution">
              <h4>BatchGenerationContribution</h4>
              <pre className="code-block">
                <code>{`type BatchGenerationContribution struct {
	SlotID int
	Rows   int
	Mode   string
}`}</code>
              </pre>
              <p className="doc-description">BatchGenerationContribution describes one slot's generation rows in the latest logical batch.</p>
            </div>

            <div className="doc-section" id="type-batchrequestperformance">
              <h4>BatchRequestPerformance</h4>
              <pre className="code-block">
                <code>{`type BatchRequestPerformance struct {
	TTFT       time.Duration
	PrefillTPS float64
	TPS        float64
}`}</code>
              </pre>
              <p className="doc-description">BatchRequestPerformance reports queue-inclusive first-token latency, uncached prompt tokens per second in the slot, and output tokens per second after the first token. Zero indicates a measurement is not yet available.</p>
            </div>

            <div className="doc-section" id="type-batchslotsnapshot">
              <h4>BatchSlotSnapshot</h4>
              <pre className="code-block">
                <code>{`type BatchSlotSnapshot struct {
	ID                      int
	Phase                   string
	RequestID               string
	RequestAge              time.Duration
	PrefillOwner            bool
	PromptTokens            int
	PrefilledTokens         int
	PrefillRemaining        int
	GeneratedTokens         int
	PastTokens              int
	GenerationMode          string
	GenerationRows          int
	IMCPreparedTokens       int
	IMCTotalTokens          int
	IMCPreparationRemaining int
	SpeculativeRollbacks    map[string]uint64
	BatchRequestPerformance
}`}</code>
              </pre>
              <p className="doc-description">BatchSlotSnapshot describes one generation slot at a batch-loop boundary.</p>
            </div>

            <div className="doc-section" id="type-channel">
              <h4>Channel</h4>
              <pre className="code-block">
                <code>{`type Channel struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">Channel labels emitted tokens. Its zero value is none.</p>
            </div>

            <div className="doc-section" id="type-chatresponse">
              <h4>ChatResponse</h4>
              <pre className="code-block">
                <code>{`type ChatResponse struct {
	ID                string   \`json:"id"\`
	Object            string   \`json:"object"\`
	Created           int64    \`json:"created"\`
	Model             string   \`json:"model"\`
	SystemFingerprint string   \`json:"system_fingerprint"\`
	Choices           []Choice \`json:"choices"\`
	Usage             *Usage   \`json:"usage,omitempty"\`
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">ChatResponse represents output for inference models.</p>
            </div>

            <div className="doc-section" id="type-choice">
              <h4>Choice</h4>
              <pre className="code-block">
                <code>{`type Choice struct {
	Index           int              \`json:"index"\`
	Message         *ResponseMessage \`json:"message,omitempty"\`
	Delta           *ResponseMessage \`json:"delta,omitempty"\`
	Logprobs        *Logprobs        \`json:"logprobs,omitempty"\`
	FinishReasonPtr *string          \`json:"finish_reason"\`
}`}</code>
              </pre>
              <p className="doc-description">Choice represents a single choice in a response.</p>
            </div>

            <div className="doc-section" id="type-completiontokensdetails">
              <h4>CompletionTokensDetails</h4>
              <pre className="code-block">
                <code>{`type CompletionTokensDetails struct {
	ReasoningTokens int \`json:"reasoning_tokens"\`
}`}</code>
              </pre>
              <p className="doc-description">CompletionTokensDetails provides a breakdown of completion tokens.</p>
            </div>

            <div className="doc-section" id="type-config">
              <h4>Config</h4>
              <pre className="code-block">
                <code>{`type Config struct {
	PtrActivationType                  *ActivationType
	Adapters                           []AdapterConfig
	ArtifactIntegrity                  map[string]ArtifactIntegrity
	Storage                            StorageConfig
	PtrAdmissionTimeout                *time.Duration
	AutoTune                           bool
	AutoTuned                          bool
	BasePath                           string
	PtrCacheMinTokens                  *int
	CacheTypeK                         GGMLType
	CacheTypeV                         GGMLType
	PtrContextWindow                   *int
	DefaultParams                      Params
	DecisionProtocol                   DecisionProtocol
	ChatTemplateKwargs                 D
	PtrDraftModel                      *DraftModelConfig
	Devices                            []string // Device names for model execution (e.g., ["CUDA0", "CUDA1"])
	PtrFlashAttention                  *FlashAttentionType
	PtrIMCRAMCopy                      *bool
	PtrIMCSessionCapacity              *int
	PtrImageBatchTokenCapacity         *int
	PtrImageTokenBudget                *int
	PtrIncrementalCache                *bool
	PtrInsecureLogging                 *bool
	JinjaFile                          string
	JinjaScript                        string
	PtrKVCacheMode                     *KVCacheMode
	PtrKVCacheOffload                  *KVCacheOffload
	LazyMode                           LazyMode
	LoadMode                           LoadMode
	Log                                applog.Logger
	PtrMainGPU                         *int
	PtrMoE                             *MoEConfig
	ModelFiles                         []string
	PtrNGpuLayers                      *int
	PtrNSeqMax                         *int
	PtrNThreads                        *int
	PtrNThreadsBatch                   *int
	PtrPrefillBatchSize                *int
	PtrPrefillBatchSizeWhileGenerating *int
	PtrPhysicalBatchSize               *int
	NUMA                               NUMAStrategy
	PtrOffloadKQV                      *bool
	PtrOpOffload                       *bool
	ProjFile                           string
	DrafterFile                        string
	PtrProjOnCPU                       *bool
	ProjDevice                         string
	PtrQueueDepth                      *int
	ResponseModelID                    string
	PtrRopeFreqBase                    *float32
	PtrRopeFreqScale                   *float32
	RecordArtifactVerification         ArtifactVerificationRecorder
	RopeScaling                        RopeScalingType
	Speculation                        SpeculationMode
	PtrSpeech                          *SpeechConfig
	PtrSplitMode                       *SplitMode
	PtrSWAFull                         *bool
	TensorBuftOverrides                []string
	TensorSplit                        []float32
	PtrYarnAttnFactor                  *float32
	PtrYarnBetaFast                    *float32
	PtrYarnBetaSlow                    *float32
	PtrYarnExtFactor                   *float32
	PtrYarnOrigCtx                     *int

	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">Config represents model level configuration. These values if configured incorrectly can cause the system to panic. The defaults are used when these values are set to 0.</p>
              <p className="doc-description">Adapters contains local llama.cpp-compatible LoRA adapter GGUF files to load with the model. Adapter scales are fixed for the lifetime of the model.</p>
              <p className="doc-description">ArtifactIntegrity contains expected artifact verification state keyed by model file path. It is used to avoid repeating completed verification work.</p>
              <p className="doc-description">Storage optionally persists IMC sessions without replacing their working RAM checkpoints. See StorageConfig for isolation, limits, and ownership.</p>
              <p className="doc-description">AdmissionTimeout limits how long a request waits for an admission permit. The timeout applies only to admission, not request processing after a permit is acquired. When unset or set to 0, the default is 3 minutes.</p>
              <p className="doc-description">AutoTune, when true, asks kronk.New to run a hardware-aware analysis of the model (architecture, size, and available devices) and seed unset settings (context window, KV cache type, slots, flash attention, split mode, etc.) before loading. It is off by default for backwards compatibility, and any option the caller sets explicitly always wins over the analysis. It has no effect when using the low-level model package directly (only kronk.New applies it).</p>
              <p className="doc-description">AutoTuned records that an upstream owner such as the Kronk Model Server has already applied AutoTune. When AutoTune and AutoTuned are both true, kronk.New preserves the enabled state for diagnostics without repeating the hardware analysis.</p>
              <p className="doc-description">BasePath sets the root for automatic chat-template discovery in &lt;BasePath&gt;/jinja and the default file-backed KV directory in &lt;BasePath&gt;/kv-cache-offload. When empty, KRONK_BASE_PATH is used, falling back to ~/.kronk. An explicit path takes precedence over the environment and does not search other roots. It does not change model-file paths or separately configured library managers.</p>
              <p className="doc-description">CacheMinTokens sets the minimum token count required before caching. Messages shorter than this threshold are not cached, as the overhead of cache management may outweigh the prefill savings. When set to 0, defaults to 100 tokens.</p>
              <p className="doc-description">ActivationType requests intermediate precision for target and draft contexts. The default is F32. WithActivationType(ActivationTypeBF16) requests BF16 where supported, with F32 fallback. Weights and KV cache types are unchanged.</p>
              <p className="doc-description">CacheTypeK is the data type for the K (key) cache. This controls the precision of the key vectors in the KV cache. Lower precision types (like Q8_0 or Q4_0) reduce memory usage but may slightly affect quality. When left as the zero value (GGMLTypeAuto), the default llama.cpp value is used.</p>
              <p className="doc-description">CacheTypeV is the data type for the V (value) cache. This controls the precision of the value vectors in the KV cache. When left as the zero value (GGMLTypeAuto), the default llama.cpp value is used.</p>
              <p className="doc-description">ContextWindow (often referred to as context length) is the maximum number of tokens that a large language model can process and consider at one time when generating a response. It defines the model's effective "memory" for a single conversation or text generation task. When set to 0, the default value is 4096.</p>
              <p className="doc-description">DefaultParams contains the default sampling parameters for requests.</p>
              <p className="doc-description">DecisionProtocol optionally overrides automatic decision-protocol detection. It is useful when a decision model has been renamed and its GGUF metadata does not identify the protocol.</p>
              <p className="doc-description">ChatTemplateKwargs contains model-level defaults passed only to the Jinja chat template. Request-level chat_template_kwargs override matching keys. Resolved first-class request parameters remain top-level template values.</p>
              <p className="doc-description">PtrDraftModel configures a separate speculative-decoding draft model or an nDraft override for an auto-detected MTP head.</p>
              <p className="doc-description">PtrSpeech optionally overrides speech generation limits. Nil uses speech defaults; providing it does not select or enable the speech runtime.</p>
              <p className="doc-description">Devices is a list of device names to use for model execution. When multiple devices are specified, the model is distributed across them according to the SplitMode and TensorSplit configuration. Device names can be obtained from the output of llama-bench --list-devices (e.g., "CUDA0", "CUDA1", "Metal"). When empty, the default device selection is used.</p>
              <p className="doc-description">PtrFlashAttention controls Flash Attention mode. Flash Attention reduces memory usage and speeds up attention computation, especially for large context windows. When nil, FlashAttentionAuto is used so llama.cpp can decide whether the active backend supports it. Set to FlashAttentionEnabled to force it on, or FlashAttentionDisabled to force it off.</p>
              <p className="doc-description">IMCRAMCopy keeps portable IMC checkpoints in host RAM by default. Disable it to reuse only compatible text sequences still held by idle slots.</p>
              <p className="doc-description">IMCSessionCapacity sets the number of reusable IMC session identities. When left unset or set to 0, generation models default to NSeqMax * QueueDepth. An explicit value must be at least that large so every admitted generation request can reserve a session.</p>
              <p className="doc-description">IncrementalCache enables Incremental Message Caching (IMC) for agentic workflows. It caches all messages except the last one (which triggers generation) and extends the cache incrementally on each turn. This is ideal for agents like Cline or OpenCode where conversations grow monotonically. The cache is rebuilt from scratch when the message prefix changes (new thread).</p>
              <p className="doc-description">InsecureLogging enables logging of potentially sensitive data such as message content. This should only be enabled for debugging purposes in non-production environments.</p>
              <p className="doc-description">JinjaFile is the path to the jinja file. This is not required and can be used if you want to override the templated provided by the model metadata.</p>
              <p className="doc-description">JinjaScript is an in-memory jinja template override. It takes precedence over JinjaFile and is intended for request-scoped model configurations.</p>
              <p className="doc-description">LazyMode controls on-demand reading of tensors marked eligible by llama.cpp. The default is LazyModeAuto. It applies to target and draft models. Effective lazy tables use a working-set allowance in the calculator's reservation. On Metal, mmap may bring an eligible table into RAM despite lazy reading; LoadModeNone can avoid that overlap.</p>
              <p className="doc-description">LoadMode controls how model weights are loaded. The default is LoadModeAuto, which uses mmap when every selected device supports it and otherwise uses ordinary loading. LoadModeNone disables mmap, which can improve tensor placement on multi-socket NUMA systems running MoE models with CPU experts. LoadModeMLock requests resident pages without forcing mmap, LoadModeMMapMLock combines mmap and mlock, and LoadModeDirectIO bypasses the page cache where the platform and filesystem support it.</p>
              <p className="doc-description">Log is the logger to use for model operations.</p>
              <p className="doc-description">MainGPU is the index of the GPU to use as the primary device when SplitMode is SplitModeNone. When nil, the default GPU (usually index 0) is used.</p>
              <p className="doc-description">PtrMoE controls expert-tensor placement for Mixture of Experts models.</p>
              <p className="doc-description">ModelFiles is the path to the model files. This is mandatory to provide.</p>
              <p className="doc-description">PrefillBatchSize limits the total text prompt tokens slots can contribute to a decode iteration. The default is 2048. Larger values can reduce the number of decode calls needed to reach generation, but each call takes longer before already-generating slots can run again and requires larger compute buffers. Kronk derives llama.cpp's logical and physical batch capacities from this value, the configured slot count, and the generation mode, with ImageBatchTokenCapacity providing an independent media floor.</p>
              <p className="doc-description">PrefillBatchSizeWhileGenerating limits ordinary text and text-only IMC preparation chunks while another slot is generating. When unset, it follows PrefillBatchSize. Explicit values must be positive and are capped by PrefillBatchSize when scheduling. It does not change native batch capacities, media chunk sizes, or IMC snapshot/restore work.</p>
              <p className="doc-description">PhysicalBatchSize requests the physical compute capacity independently of the prompt contribution. When unset, it follows the legacy prefill capacity unless AutoTune selects a value. Image floors can raise it, logical capacity caps it, and specialized evaluation retains its sizing policy. Explicit requests apply with or without MTP; MTP's generation reserve remains logical. EffectiveNUBatch reports the resolved capacity; the request is preserved.</p>
              <p className="doc-description">ImageBatchTokenCapacity provides an independent image-capacity floor for native batches without increasing the text prefill contribution or changing image preprocessing. The default is zero (no extra floor). Oversized non-causal image chunks return an error instead of being split.</p>
              <p className="doc-description">ImageTokenBudget explicitly sets the preprocessing token budget for supported projectors. Lower values can reduce image resolution and detail. When unset, the projector's default is preserved. Explicit values must be positive and also contribute to native batch capacity. Not all projectors honor the budget, and final chunk sizes are still checked before decoding.</p>
              <p className="doc-description">NGpuLayers is the number of model layers to offload to the GPU. When set to 0, all layers are offloaded (default). Set to -1 to keep all layers on CPU. Any positive value specifies the exact number of layers to offload.</p>
              <p className="doc-description">NSeqMax controls concurrency behavior based on model type. For text inference models (including vision/audio), it sets the maximum number of generation slots. For embedding and reranking, it limits admitted requests without a QueueDepth multiplier and the number of complete inputs or query-document pairs in a sequence batch on one shared context. Requests can span batches, and overlapping requests can share a batch. PrefillBatchSize independently limits combined batch tokens; each item must fit the context window and effective native batch limits. For decision models, it sets the maximum number of work items evaluated together on one context. When set to 0, a default of 1 is used.</p>
              <p className="doc-description">NThreads is the number of threads to use for generation. When unset or set to 0, it defaults to the greater of 4 and runtime.GOMAXPROCS(0).</p>
              <p className="doc-description">NThreadsBatch is the number of threads to use for batch processing. When unset or set to 0, it defaults to the greater of 4 and runtime.GOMAXPROCS(0).</p>
              <p className="doc-description">NUMA controls the NUMA (Non-Uniform Memory Access) strategy. This matters most when expert tensors are on CPU and the system has multiple NUMA nodes. Valid values: "" (disabled), "distribute", "isolate", "numactl", "mirror". "distribute" is recommended for multi-socket MoE setups; without it, cross-socket memory access can cause significant bandwidth collapse.</p>
              <p className="doc-description">OffloadKQV controls whether the KV cache is offloaded to the GPU. When nil or true, the KV cache is stored on the GPU (default behavior). Set to false to keep the KV cache on the CPU, which reduces VRAM usage but may slow inference.</p>
              <p className="doc-description">OpOffload controls whether host tensor operations are offloaded to the device (GPU). When nil or true, operations are offloaded (default behavior). Set to false to keep operations on the CPU.</p>
              <p className="doc-description">ProjFile is the path to the projection files. This is mandatory for media based models like vision and audio.</p>
              <p className="doc-description">DrafterFile is the path to the selected companion drafter GGUF. Its metadata identifies the drafting algorithm; Speculation can require MTP, DFlash2, or DSpark. Only one companion is selected, and disabled ignores it. Conventional separate-model drafting is configured through PtrDraftModel instead. DFlash2 and DSpark propose tokens for greedy or sampled text requests. Unsupported sampling, media, or unavailable cached prefixes use target-only generation.</p>
              <p className="doc-description">ProjOnCPU forces the multimodal projector (mmproj) to run on the CPU. When nil or false, the projector runs on whichever device llama.cpp picks by default (GPU when available). Set to true to keep the projector on the CPU — equivalent to llama-mtmd-cli's --no-mmproj-offload. The LLM itself is unaffected and still runs on whatever device WithNGpuLayers selects.</p>
              <p className="doc-description">ProjDevice names the backend device used by the multimodal projector (mmproj), such as "CUDA1" or "MTL0". When empty, llama.cpp selects the projector device automatically. It cannot be combined with ProjOnCPU=true. The LLM device selection is unaffected.</p>
              <p className="doc-description">QueueDepth sets the number of admitted request layers for generation and decision models. The admission capacity is NSeqMax * QueueDepth. A depth of 1 admits only the requests that can occupy execution slots; the default depth of 2 admits one additional waiting layer. QueueDepth also determines the default IMC session capacity for text inference models.</p>
              <p className="doc-description">RopeFreqBase overrides the RoPE base frequency. When nil, uses model default. Common values: 10000 (Llama), 1000000 (Qwen3).</p>
              <p className="doc-description">RopeFreqScale overrides the raw RoPE frequency multiplier. When nil, uses the value from model metadata. Kronk does not derive this value from ContextWindow; an N-times extension generally uses 1/N when the model's documentation requires explicit scaling.</p>
              <p className="doc-description">RecordArtifactVerification persists updated verification state after Kronk verifies a model artifact. When nil, verification state is not persisted.</p>
              <p className="doc-description">RopeScaling controls the RoPE scaling method for extended context support. Set to RopeScalingYaRN only when the model supports YaRN and configure the frequency scale required by that model.</p>
              <p className="doc-description">SplitMode controls how the model is split across multiple GPUs: - SplitModeNone (0): single GPU - SplitModeLayer (1): split layers and KV across GPUs - SplitModeRow (2): legacy row-split parallelism - SplitModeTensor (3): tensor parallelism</p>
              <p className="doc-description">When nil (not set), the default is SplitModeLayer, matching llama.cpp. Layer mode distributes a single GGUF across multiple GPUs without requiring the backend-specific support used by row and tensor modes.</p>
              <p className="doc-description">SWAFull controls whether models with sliding window attention (SWA) use a full-size KV cache for SWA layers instead of the memory-efficient small cache. When nil or false (default), SWA uses the compact cache, saving significant VRAM but limiting context caching and shifting. When true, SWA layers allocate their KV cache against the full context window.</p>
              <p className="doc-description">TensorBuftOverrides is a list of tensor buffer type override patterns that force matching tensors to execute on CPU instead of GPU. This is an expert-level configuration useful for MoE models where certain FFN expert tensors don't fit in VRAM. Supported values: - "all-ffn": offload all FFN expression tensors to CPU - "block:N": offload FFN tensors for block N to CPU (e.g., "block:12") - Any regex pattern matching tensor names (e.g., `blk\.12\.ffn_(up|down|gate)`)</p>
              <p className="doc-description">TensorSplit controls how model layers are proportionally distributed across multiple GPUs. Each element represents the fraction of the model assigned to the corresponding device. For example, [0.6, 0.4] splits 60%/40% across two GPUs. The length must match the number of devices. When empty, the split is determined automatically based on available VRAM.</p>
              <p className="doc-description">YarnAttnFactor sets the YaRN attention magnitude scaling factor. When nil, uses the model or llama.cpp default.</p>
              <p className="doc-description">YarnBetaFast sets the YaRN low correction dimension. When nil, uses the model or llama.cpp default.</p>
              <p className="doc-description">YarnBetaSlow sets the YaRN high correction dimension. When nil, uses the model or llama.cpp default.</p>
              <p className="doc-description">YarnExtFactor sets the YaRN extrapolation mix factor. When nil, uses the model or llama.cpp default. Set to 0 to disable extrapolation.</p>
              <p className="doc-description">YarnOrigCtx sets the original training context size for YaRN scaling. When nil or 0, uses the model's native training context length from metadata.</p>
            </div>

            <div className="doc-section" id="type-contentlogprob">
              <h4>ContentLogprob</h4>
              <pre className="code-block">
                <code>{`type ContentLogprob struct {
	Token       string       \`json:"token"\`
	Logprob     float32      \`json:"logprob"\`
	Bytes       []byte       \`json:"bytes,omitempty"\`
	TopLogprobs []TopLogprob \`json:"top_logprobs,omitempty"\`
}`}</code>
              </pre>
              <p className="doc-description">ContentLogprob represents log probability information for a single token.</p>
            </div>

            <div className="doc-section" id="type-d">
              <h4>D</h4>
              <pre className="code-block">
                <code>{`type D map[string]any`}</code>
              </pre>
              <p className="doc-description">D represents a generic docment of fields and values.</p>
            </div>

            <div className="doc-section" id="type-decisionanswer">
              <h4>DecisionAnswer</h4>
              <pre className="code-block">
                <code>{`type DecisionAnswer = decision.DecisionAnswer`}</code>
              </pre>
              <p className="doc-description">DecisionAnswer contains the typed answer to one decision question. Choice is populated for Choice, Score and Legend for Score, Noul for Noul, and Probabilities and Confidence for Choice and Score.</p>
            </div>

            <div className="doc-section" id="type-decisionaudioinstructions">
              <h4>DecisionAudioInstructions</h4>
              <pre className="code-block">
                <code>{`type DecisionAudioInstructions = decision.DecisionAudioInstructions`}</code>
              </pre>
              <p className="doc-description">DecisionAudioInstructions supplies encoded audio in place of a question's text instructions. It requires an audio-capable decision protocol and projector.</p>
            </div>

            <div className="doc-section" id="type-decisionnoulcriteria">
              <h4>DecisionNoulCriteria</h4>
              <pre className="code-block">
                <code>{`type DecisionNoulCriteria = decision.DecisionNoulCriteria`}</code>
              </pre>
              <p className="doc-description">DecisionNoulCriteria optionally describes the false and true boundaries of a Noul question.</p>
            </div>

            <div className="doc-section" id="type-decisionoption">
              <h4>DecisionOption</h4>
              <pre className="code-block">
                <code>{`type DecisionOption = decision.DecisionOption`}</code>
              </pre>
              <p className="doc-description">DecisionOption is one ordered choice option.</p>
            </div>

            <div className="doc-section" id="type-decisionprotocol">
              <h4>DecisionProtocol</h4>
              <pre className="code-block">
                <code>{`type DecisionProtocol struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">DecisionProtocol identifies the prompt and readout protocol used by a decision model.</p>
            </div>

            <div className="doc-section" id="type-decisionquestion">
              <h4>DecisionQuestion</h4>
              <pre className="code-block">
                <code>{`type DecisionQuestion = decision.DecisionQuestion`}</code>
              </pre>
              <p className="doc-description">DecisionQuestion is one named, typed question. Construct values with DecisionQuestionChoice, DecisionQuestionScore, and DecisionQuestionNoul so criteria remain ordered.</p>
            </div>

            <div className="doc-section" id="type-decisionquestiontype">
              <h4>DecisionQuestionType</h4>
              <pre className="code-block">
                <code>{`type DecisionQuestionType = decision.DecisionQuestionType`}</code>
              </pre>
              <p className="doc-description">DecisionQuestionType identifies the answer shape. Its zero value is unset.</p>
            </div>

            <div className="doc-section" id="type-decisionrequest">
              <h4>DecisionRequest</h4>
              <pre className="code-block">
                <code>{`type DecisionRequest = decision.DecisionRequest`}</code>
              </pre>
              <p className="doc-description">DecisionRequest evaluates ordered questions independently against one shared state.</p>
            </div>

            <div className="doc-section" id="type-decisionresponse">
              <h4>DecisionResponse</h4>
              <pre className="code-block">
                <code>{`type DecisionResponse = decision.DecisionResponse`}</code>
              </pre>
              <p className="doc-description">DecisionResponse contains answers keyed by the caller's question IDs.</p>
            </div>

            <div className="doc-section" id="type-decisionstatefield">
              <h4>DecisionStateField</h4>
              <pre className="code-block">
                <code>{`type DecisionStateField = decision.DecisionStateField`}</code>
              </pre>
              <p className="doc-description">DecisionStateField is one ordered field in a DecisionStateValue.</p>
            </div>

            <div className="doc-section" id="type-decisionstatevalue">
              <h4>DecisionStateValue</h4>
              <pre className="code-block">
                <code>{`type DecisionStateValue = decision.DecisionStateValue`}</code>
              </pre>
              <p className="doc-description">DecisionStateValue represents a JSON object whose field order must be retained. Use this for structured state, instructions, or criteria when prompt byte compatibility matters. Plain Go maps are accepted but have sorted keys.</p>
            </div>

            <div className="doc-section" id="type-decisionusage">
              <h4>DecisionUsage</h4>
              <pre className="code-block">
                <code>{`type DecisionUsage = decision.DecisionUsage`}</code>
              </pre>
              <p className="doc-description">DecisionUsage contains model token usage. Decision readouts do not generate output tokens, so OutputTokens is zero.</p>
            </div>

            <div className="doc-section" id="type-draftmodelconfig">
              <h4>DraftModelConfig</h4>
              <pre className="code-block">
                <code>{`type DraftModelConfig struct {
	ModelFiles    []string  // Path to classic draft GGUF file(s); empty means companion/embedded nDraft override
	NDraft        int       // Proposal count (classic default 5, MTP/DFlash2/DSpark default 3)
	PtrNGpuLayers *int      // GPU layers for draft model (nil = all layers on GPU)
	Devices       []string  // Devices for draft model (e.g., ["CUDA0"])
	PtrMainGPU    *int      // Primary GPU index for draft model
	TensorSplit   []float32 // Per-device tensor split for draft model
}`}</code>
              </pre>
              <p className="doc-description">DraftModelConfig configures speculative decoding for a target model. It serves two purposes depending on whether ModelFiles is set:</p>
              <p className="doc-description">1. Separate-GGUF draft (ModelFiles set): a smaller, faster model generates candidate tokens that the target verifies in a single forward pass. Requires NSeqMax == 1 (single-slot mode) and a draft that shares the target's vocabulary (same tokenizer).</p>
              <p className="doc-description">2. Companion/embedded nDraft override (ModelFiles empty): this block sets the proposal count for MTP, DFlash2, or DSpark without supplying a classic draft model. All default to 3; DFlash2 and DSpark cap the count at their trained block size minus the anchor.</p>
              <p className="doc-description">A model can have at most one drafter. If ModelFiles is set, the separate-GGUF drafter wins even on a target that also has an MTP head.</p>
            </div>

            <div className="doc-section" id="type-embeddata">
              <h4>EmbedData</h4>
              <pre className="code-block">
                <code>{`type EmbedData struct {
	Object    string    \`json:"object"\`
	Index     int       \`json:"index"\`
	Embedding []float32 \`json:"embedding"\`
}`}</code>
              </pre>
              <p className="doc-description">EmbedData represents the data associated with an embedding call.</p>
            </div>

            <div className="doc-section" id="type-embedreponse">
              <h4>EmbedReponse</h4>
              <pre className="code-block">
                <code>{`type EmbedReponse struct {
	Object  string      \`json:"object"\`
	Created int64       \`json:"created"\`
	Model   string      \`json:"model"\`
	Data    []EmbedData \`json:"data"\`
	Usage   EmbedUsage  \`json:"usage"\`
}`}</code>
              </pre>
              <p className="doc-description">EmbedReponse represents the output for an embedding call.</p>
            </div>

            <div className="doc-section" id="type-embedusage">
              <h4>EmbedUsage</h4>
              <pre className="code-block">
                <code>{`type EmbedUsage struct {
	PromptTokens int \`json:"prompt_tokens"\`
	TotalTokens  int \`json:"total_tokens"\`
}`}</code>
              </pre>
              <p className="doc-description">EmbedUsage provides token usage information for embeddings.</p>
            </div>

            <div className="doc-section" id="type-fingerprint">
              <h4>Fingerprint</h4>
              <pre className="code-block">
                <code>{`type Fingerprint struct {
	ChatTemplate string // raw jinja chat template
	Architecture string // gguf "general.architecture" (e.g. "llama", "qwen2")
	ModelName    string // gguf "general.name" (e.g. "Qwen3-Coder-30B-A3B")
}`}</code>
              </pre>
              <p className="doc-description">Fingerprint carries the model metadata that parser selection logic inspects at Model.Load time.</p>
            </div>

            <div className="doc-section" id="type-flashattentiontype">
              <h4>FlashAttentionType</h4>
              <pre className="code-block">
                <code>{`type FlashAttentionType struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">FlashAttentionType controls Flash Attention. Its zero value is enabled.</p>
            </div>

            <div className="doc-section" id="type-ggmltype">
              <h4>GGMLType</h4>
              <pre className="code-block">
                <code>{`type GGMLType struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">GGMLType represents a ggml data type for the KV cache. Its zero value is auto.</p>
            </div>

            <div className="doc-section" id="type-imcsessiondetail">
              <h4>IMCSessionDetail</h4>
              <pre className="code-block">
                <code>{`type IMCSessionDetail struct {
	ID             int
	State          IMCSessionState
	Context        int
	Allocated      int
	TotalAllocated int
	SnapshotBytes  int
	PeakContext    int
	Messages       int
	InputMessages  int
	InputTokens    int
	OutputTokens   int
	ContextWindow  int
	LastUsed       time.Time
	HasMedia       bool
}`}</code>
              </pre>
              <p className="doc-description">IMCSessionDetail is a scalar snapshot of one allocated IMC cache entry.</p>
            </div>

            <div className="doc-section" id="type-imcsessionstate">
              <h4>IMCSessionState</h4>
              <pre className="code-block">
                <code>{`type IMCSessionState struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">IMCSessionState describes an allocated IMC entry. Its zero value is unset.</p>
            </div>

            <div className="doc-section" id="type-imcsystemcachedetail">
              <h4>IMCSystemCacheDetail</h4>
              <pre className="code-block">
                <code>{`type IMCSystemCacheDetail struct {
	ID             int
	Tokens         int
	Allocated      int
	SnapshotBytes  int
	RestoreCount   uint64
	ActiveRestores int
	LastUsed       time.Time
}`}</code>
              </pre>
              <p className="doc-description">IMCSystemCacheDetail is a scalar snapshot of one System cache pool entry.</p>
            </div>

            <div className="doc-section" id="type-inputcapabilities">
              <h4>InputCapabilities</h4>
              <pre className="code-block">
                <code>{`type InputCapabilities struct {
	Available bool \`json:"available"\`
	Chat      bool \`json:"chat"\`
	Vision    bool \`json:"vision"\`
	Audio     bool \`json:"audio"\`
}`}</code>
              </pre>
              <p className="doc-description">InputCapabilities describes detected chat inputs for the loaded model, projector, and native build. Available is false when detection is unavailable; the remaining fields must not then be interpreted as confirmed support.</p>
            </div>

            <div className="doc-section" id="type-kvcachemode">
              <h4>KVCacheMode</h4>
              <pre className="code-block">
                <code>{`type KVCacheMode struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">KVCacheMode controls whether slots use dedicated partitions or shared capacity. The zero value is unset; Config defaults a nil pointer to partitioned.</p>
            </div>

            <div className="doc-section" id="type-kvcacheoffload">
              <h4>KVCacheOffload</h4>
              <pre className="code-block">
                <code>{`type KVCacheOffload struct {
	Enabled   bool   \`yaml:"enabled" json:"enabled"\`
	Directory string \`yaml:"directory" json:"directory"\`
}`}</code>
              </pre>
              <p className="doc-description">KVCacheOffload configures temporary file storage for sparse attention KV rows on Linux and macOS. An empty directory uses kv-cache-offload under the Kronk base directory. The directory is ignored when disabled.</p>
            </div>

            <div className="doc-section" id="type-lazymode">
              <h4>LazyMode</h4>
              <pre className="code-block">
                <code>{`type LazyMode struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">LazyMode controls on-demand tensor reading. Its zero value is auto.</p>
            </div>

            <div className="doc-section" id="type-loadmode">
              <h4>LoadMode</h4>
              <pre className="code-block">
                <code>{`type LoadMode struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">LoadMode controls model weight loading. Its zero value is auto.</p>
            </div>

            <div className="doc-section" id="type-logprobs">
              <h4>Logprobs</h4>
              <pre className="code-block">
                <code>{`type Logprobs struct {
	Content []ContentLogprob \`json:"content,omitempty"\`
}`}</code>
              </pre>
              <p className="doc-description">Logprobs contains log probability information for the response.</p>
            </div>

            <div className="doc-section" id="type-mediatype">
              <h4>MediaType</h4>
              <pre className="code-block">
                <code>{`type MediaType struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">MediaType identifies input media. Its zero value is none.</p>
            </div>

            <div className="doc-section" id="type-moeconfig">
              <h4>MoEConfig</h4>
              <pre className="code-block">
                <code>{`type MoEConfig struct {
	// Mode controls expert placement strategy.
	Mode MoEMode \`yaml:"mode,omitempty"\`

	// PtrKeepExpertsOnGPUForTopNLayers keeps routed expert tensors on GPU for the
	// top N layers (highest-index layers). All other expert layers go to CPU.
	// Only used when Mode is MoEModeKeepTopN. 0 means all experts on CPU.
	// llama.cpp convention: "top" means highest-numbered layers.
	PtrKeepExpertsOnGPUForTopNLayers *int \`yaml:"keep-experts-top-n,omitempty"\`

	// PtrCacheSize sets the experimental GPU expert-cache budget in bytes per
	// context, shared across GPUs. Zero uses llama.cpp's default (disabled).
	// Original host weights remain resident. Ignored for non-MoE models.
	PtrCacheSize *int64 \`yaml:"cache-size,omitempty"\`

	// PtrCacheHostSize sets the experimental host RAM budget in bytes per
	// context for memory-mapped experts missed by the GPU cache. A positive
	// budget requires a positive PtrCacheSize. Unset or zero disables it.
	PtrCacheHostSize *int64 \`yaml:"cache-host-size,omitempty"\`

	// PtrCacheCPUShare sets the experimental fraction of GPU expert-cache misses
	// computed on CPU instead of uploaded once the cache is full. Values must be
	// finite and between 0 and 1. Unset or zero uploads all misses. This does not
	// reduce the cache-size budget. Ignored without an active MoE expert cache.
	PtrCacheCPUShare *float32 \`yaml:"cache-cpu-share,omitempty"\`
}`}</code>
              </pre>
              <p className="doc-description">MoEConfig configures Mixture of Experts tensor placement. When nil, no MoE-specific behavior is applied.</p>
            </div>

            <div className="doc-section" id="type-moemode">
              <h4>MoEMode</h4>
              <pre className="code-block">
                <code>{`type MoEMode struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">MoEMode controls expert placement strategy for Mixture of Experts models.</p>
            </div>

            <div className="doc-section" id="type-model">
              <h4>Model</h4>
              <pre className="code-block">
                <code>{`type Model struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">Model represents a model and provides a low-level API for working with it.</p>
            </div>

            <div className="doc-section" id="type-modelinfo">
              <h4>ModelInfo</h4>
              <pre className="code-block">
                <code>{`type ModelInfo struct {
	ID                 string
	HasProjection      bool
	Desc               string
	Size               uint64
	FileType           int32
	Quantization       string
	VRAMTotal          int64
	SlotMemory         int64
	NSWA               int32  // Effective SWA window in tokens; zero means the model does not use SWA.
	Type               string // Dense or MoE feed-forward parameter activation; independent of sequence processing.
	SequenceProcessing string // Attention-only, Recurrent, Hybrid, or Unknown topology.
	Architecture       string // GGUF architecture identifier.
	IsEmbedModel       bool
	IsRerankModel      bool
	IsDecisionModel    bool
	IsSpeechModel      bool
	Metadata           map[string]string
	Template           Template

	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">ModelInfo represents the model's card information.</p>
            </div>

            <div className="doc-section" id="type-numastrategy">
              <h4>NUMAStrategy</h4>
              <pre className="code-block">
                <code>{`type NUMAStrategy struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">NUMAStrategy controls NUMA placement. Its zero value disables NUMA.</p>
            </div>

            <div className="doc-section" id="type-option">
              <h4>Option</h4>
              <pre className="code-block">
                <code>{`type Option func(*Config)`}</code>
              </pre>
              <p className="doc-description">Option represents a functional option for configuring a Config.</p>
            </div>

            <div className="doc-section" id="type-params">
              <h4>Params</h4>
              <pre className="code-block">
                <code>{`type Params struct {
	// AdaptivePDecay controls how quickly the Adaptive-P sampler adjusts.
	// Default is 0.0.
	AdaptivePDecay float32 \`json:"adaptive_p_decay"\`

	// AdaptivePTarget is the target probability threshold for Adaptive-P
	// sampling. When > 0, enables adaptive sampling that dynamically adjusts
	// based on the probability distribution to prevent predictable patterns.
	// Default is 0.0 (disabled).
	AdaptivePTarget float32 \`json:"adaptive_p_target"\`

	// DryAllowedLen is the minimum n-gram length before DRY applies. Default is 2.
	DryAllowedLen int32 \`json:"dry_allowed_length"\`

	// DryBase is the base for exponential penalty growth in DRY. Default is 1.75.
	DryBase float32 \`json:"dry_base"\`

	// DryMultiplier controls the DRY (Don't Repeat Yourself) sampler which
	// penalizes n-gram pattern repetition. 0.8 - Light repetition penalty,
	// 1.0–1.5 - Moderate (typical starting point), 2.0–3.0 - Aggressive.
	// Default is 0 (disabled). A nonpositive request uses the configured default.
	DryMultiplier float32 \`json:"dry_multiplier"\`

	// DryPenaltyLast limits how many recent tokens DRY considers. A value of 0
	// disables DRY and -1 uses the full context.
	DryPenaltyLast int32 \`json:"dry_penalty_last_n"\`

	// FrequencyPenalty penalizes tokens proportionally to how often they have
	// appeared in the output. Higher values more strongly discourage frequent
	// repetition. Default is 0.0 (disabled).
	FrequencyPenalty float32 \`json:"frequency_penalty"\`

	// Grammar constrains output to match a GBNF grammar specification.
	// When set, the model output will be forced to conform to this grammar.
	// Use preset grammars like GrammarJSON or generate from JSON Schema.
	Grammar string \`json:"grammar"\`

	// IMCIgnore bypasses IMC lookup, resident reuse, checkpoint publication,
	// and persistence for this request. It takes precedence over IMCReadOnly.
	IMCIgnore bool \`json:"imc_ignore,omitempty"\`

	// IMCReadOnly lets a text request reuse a RAM IMC checkpoint without
	// changing or replacing it. On a miss the request prefills normally
	// without creating or importing a session.
	IMCReadOnly bool \`json:"imc_readonly,omitempty"\`

	// IncludeUsage determines whether to include token usage information in
	// streaming responses. Default is false.
	IncludeUsage bool \`json:"include_usage"\`

	// Logprobs determines whether to return log probabilities of output tokens.
	// When enabled, the response includes probability data for each generated
	// token. Default is false.
	Logprobs bool \`json:"logprobs"\`

	// MaxTokens is the maximum tokens for generation when not derived from the
	// model's context window the default is 4096.
	MaxTokens int \`json:"max_tokens"\`

	// MaxReasoningTokens limits reasoning tokens across the entire response.
	// Zero leaves reasoning unlimited within the overall generation limit.
	MaxReasoningTokens int \`json:"max_reasoning_tokens"\`

	// MinP is a dynamic sampling threshold that helps balance the coherence
	// (quality) and diversity (creativity) of the generated text. Default is 0.0.
	MinP float32 \`json:"min_p"\`

	// PresencePenalty applies a flat penalty to any token that has already
	// appeared in the output, regardless of frequency. Higher values encourage
	// the model to introduce new topics. Default is 0.0 (disabled).
	PresencePenalty float32 \`json:"presence_penalty"\`

	// ReasoningEffort requests a model-specific reasoning level. When empty, the
	// chat template determines its default.
	ReasoningEffort string \`json:"reasoning_effort"\`

	// RepeatLastN limits the history for repeat, frequency and presence penalties.
	// A request of 0 disables them and -1 uses the full context. Default is 64.
	RepeatLastN int32 \`json:"repeat_last_n"\`

	// RepeatPenalty applies a penalty to tokens that have already appeared in
	// the output, reducing repetitive text. A value of 1.0 means no penalty.
	// Values above 1.0 reduce repetition (e.g., 1.1 is a mild penalty, 1.5 is
	// strong). Default is 1.0 which turns it off.
	RepeatPenalty float32 \`json:"repeat_penalty"\`

	// Seed initializes sampling randomness. An explicit request seed, including
	// zero, takes precedence over a matched IMC session's seed, then the configured
	// seed, then a generated seed. Only an attached session retains the selected
	// seed. A read-only fork never changes the original session's seed.
	Seed *uint32 \`json:"seed,omitempty"\`

	// Stop contains sequences that terminate generation.
	Stop []string \`json:"stop,omitempty"\`

	// Stream determines whether to stream the response.
	Stream bool \`json:"stream"\`

	// Temperature controls the randomness of the output. It rescales the
	// probability distribution of possible next tokens. Default is 1.0.
	Temperature float32 \`json:"temperature"\`

	// Thinking requests ThinkingEnabled or ThinkingDisabled. An empty value
	// leaves the choice to the chat template unless a grammar disables thinking.
	Thinking string \`json:"enable_thinking"\`

	// TopK keeps the K most probable tokens before temperature scaling.
	// Default is 20.
	TopK int32 \`json:"top_k"\`

	// TopLogprobs specifies how many of the most likely tokens to return at
	// each position, along with their log probabilities. Integer requests are
	// clamped to 0–5. Positive values implicitly enable logprobs. Default is 0.
	TopLogprobs int \`json:"top_logprobs"\`

	// TopP, also known as nucleus sampling, works differently than top_k by
	// selecting a dynamic pool of tokens whose cumulative probability exceeds a
	// threshold P. Instead of a fixed number of tokens (K), it selects the
	// minimum number of most probable tokens required to reach the cumulative
	// probability P. Default is 0.95.
	TopP float32 \`json:"top_p"\`

	// XtcMinKeep is the minimum tokens to keep after XTC culling. Default is 1.
	XtcMinKeep uint32 \`json:"xtc_min_keep"\`

	// XtcProbability controls XTC (eXtreme Token Culling) which randomly removes
	// tokens close to top probability. Must be > 0 to activate. Default is 0.0
	// (disabled).
	XtcProbability float32 \`json:"xtc_probability"\`

	// XtcThreshold is the probability threshold for XTC culling. Default is 0.1.
	XtcThreshold float32 \`json:"xtc_threshold"\`
}`}</code>
              </pre>
            </div>

            <div className="doc-section" id="type-paramsadjuster">
              <h4>ParamsAdjuster</h4>
              <pre className="code-block">
                <code>{`type ParamsAdjuster interface {
	AdjustParams(p Params) Params
}`}</code>
              </pre>
              <p className="doc-description">ParamsAdjuster is an optional interface a Parser may implement to coerce request Params into values its model lineage's chat template will accept. It is invoked at the end of Model.adjustParams, after global defaults have been applied. Use cases include clamping reasoning_effort to the subset of values a strict template (e.g. Mistral Medium 3.5) will validate.</p>
            </div>

            <div className="doc-section" id="type-parser">
              <h4>Parser</h4>
              <pre className="code-block">
                <code>{`type Parser interface {
	// Name returns the parser identifier (e.g. "fallback", "gpt-oss").
	// Used for logging and as the override key in model configs.
	Name() string

	// NewStateMachine returns a fresh per-slot state machine. Callers must
	// not share StateMachine instances across slots.
	NewStateMachine() StateMachine

	// ToolCall parses the accumulated tool-call buffer into structured
	// tool calls. Called once when generation finishes, never on the hot
	// per-token path. The logger is used for repair/parse failures; tests
	// may pass a no-op logger.
	ToolCall(ctx context.Context, log applog.Logger, buf string) []ResponseToolCall
}`}</code>
              </pre>
              <p className="doc-description">Parser is the plugin interface implemented by each model lineage. Built-in implementations are model-internal. Applications implement this interface to add custom parsers through RegisterParser.</p>
            </div>

            <div className="doc-section" id="type-parserfactory">
              <h4>ParserFactory</h4>
              <pre className="code-block">
                <code>{`type ParserFactory func(Fingerprint) (Parser, bool)`}</code>
              </pre>
              <p className="doc-description">ParserFactory is the constructor signature each parser package's New function satisfies. The bool return reports whether this parser claims the given Fingerprint; on false, the registry continues to the next factory.</p>
            </div>

            <div className="doc-section" id="type-prompttokensdetails">
              <h4>PromptTokensDetails</h4>
              <pre className="code-block">
                <code>{`type PromptTokensDetails struct {
	CachedTokens int \`json:"cached_tokens"\`
}`}</code>
              </pre>
              <p className="doc-description">PromptTokensDetails provides a breakdown of prompt tokens.</p>
            </div>

            <div className="doc-section" id="type-rerankresponse">
              <h4>RerankResponse</h4>
              <pre className="code-block">
                <code>{`type RerankResponse struct {
	Object  string         \`json:"object"\`
	Created int64          \`json:"created"\`
	Model   string         \`json:"model"\`
	Data    []RerankResult \`json:"data"\`
	Usage   RerankUsage    \`json:"usage"\`
}`}</code>
              </pre>
              <p className="doc-description">RerankResponse represents the output for a reranking call.</p>
            </div>

            <div className="doc-section" id="type-rerankresult">
              <h4>RerankResult</h4>
              <pre className="code-block">
                <code>{`type RerankResult struct {
	Index          int     \`json:"index"\`
	RelevanceScore float32 \`json:"relevance_score"\`
	Document       string  \`json:"document,omitempty"\`
}`}</code>
              </pre>
              <p className="doc-description">RerankResult represents a single document's reranking result.</p>
            </div>

            <div className="doc-section" id="type-rerankusage">
              <h4>RerankUsage</h4>
              <pre className="code-block">
                <code>{`type RerankUsage struct {
	PromptTokens int \`json:"prompt_tokens"\`
	TotalTokens  int \`json:"total_tokens"\`
}`}</code>
              </pre>
              <p className="doc-description">RerankUsage provides token usage information for reranking.</p>
            </div>

            <div className="doc-section" id="type-responsemessage">
              <h4>ResponseMessage</h4>
              <pre className="code-block">
                <code>{`type ResponseMessage struct {
	Role           string                  \`json:"role,omitempty"\`
	Content        string                  \`json:"content"\`
	Reasoning      string                  \`json:"reasoning_content,omitempty"\`
	ToolCalls      []ResponseToolCall      \`json:"tool_calls,omitempty"\`
	ToolCallDeltas []ResponseToolCallDelta \`json:"-"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseMessage represents a single message in a response.</p>
            </div>

            <div className="doc-section" id="type-responsetoolcall">
              <h4>ResponseToolCall</h4>
              <pre className="code-block">
                <code>{`type ResponseToolCall struct {
	ID       string                   \`json:"id"\`
	Index    int                      \`json:"-"\`
	Type     string                   \`json:"type"\`
	Function ResponseToolCallFunction \`json:"function"\`
	Status   int                      \`json:"status,omitempty"\`
	Raw      string                   \`json:"raw,omitempty"\`
	Error    string                   \`json:"error,omitempty"\`
}`}</code>
              </pre>
            </div>

            <div className="doc-section" id="type-responsetoolcalldelta">
              <h4>ResponseToolCallDelta</h4>
              <pre className="code-block">
                <code>{`type ResponseToolCallDelta struct {
	ID       string                        \`json:"id,omitempty"\`
	Index    int                           \`json:"index"\`
	Type     string                        \`json:"type,omitempty"\`
	Function ResponseToolCallDeltaFunction \`json:"function"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseToolCallDelta represents an incremental OpenAI tool-call delta.</p>
            </div>

            <div className="doc-section" id="type-responsetoolcalldeltafunction">
              <h4>ResponseToolCallDeltaFunction</h4>
              <pre className="code-block">
                <code>{`type ResponseToolCallDeltaFunction struct {
	Name      string \`json:"name,omitempty"\`
	Arguments string \`json:"arguments"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseToolCallDeltaFunction represents an incremental function-call delta.</p>
            </div>

            <div className="doc-section" id="type-responsetoolcallfunction">
              <h4>ResponseToolCallFunction</h4>
              <pre className="code-block">
                <code>{`type ResponseToolCallFunction struct {
	Name      string            \`json:"name"\`
	Arguments ToolCallArguments \`json:"arguments"\`
}`}</code>
              </pre>
            </div>

            <div className="doc-section" id="type-result">
              <h4>Result</h4>
              <pre className="code-block">
                <code>{`type Result struct {
	Channel Channel
	Content string
}`}</code>
              </pre>
              <p className="doc-description">Result is the per-token outcome returned by StateMachine.Classify.</p>
              <p className="doc-description">Content may be empty when the token is a structural marker that has been fully consumed by the state machine (e.g. &lt;think&gt;, &lt;tool_call&gt;). When Content is non-empty, it is routed to the appropriate accumulator based on Channel.</p>
            </div>

            <div className="doc-section" id="type-ropescalingtype">
              <h4>RopeScalingType</h4>
              <pre className="code-block">
                <code>{`type RopeScalingType struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">RopeScalingType controls RoPE scaling. Its zero value is none.</p>
            </div>

            <div className="doc-section" id="type-speculationmode">
              <h4>SpeculationMode</h4>
              <pre className="code-block">
                <code>{`type SpeculationMode = internalspec.Mode`}</code>
              </pre>
              <p className="doc-description">SpeculationMode selects the speculative-decoding implementation for a model.</p>
            </div>

            <div className="doc-section" id="type-speechconfig">
              <h4>SpeechConfig</h4>
              <pre className="code-block">
                <code>{`type SpeechConfig struct {
	// MaxFrames limits autoregressive speech frames. Zero uses 512. The
	// supported range is 1 through 512. Frames are model-specific units, not
	// samples or seconds. Exhausting the limit fails the request rather than
	// returning successful truncated audio. Models without a frame budget may
	// reject overrides instead of applying an autoregressive output limit.
	MaxFrames int
}`}</code>
              </pre>
              <p className="doc-description">SpeechConfig configures speech generation limits. It does not select the model's runtime; speech models are identified from their model bundle. NSeqMax controls overlapping requests (default one); native execution remains serialized. Models validate their own limits and supported settings during loading. Chat sampling settings do not configure speech generation.</p>
            </div>

            <div className="doc-section" id="type-speechreference">
              <h4>SpeechReference</h4>
              <pre className="code-block">
                <code>{`type SpeechReference struct {
	Audio []byte // Encoded speaker recording, not a filename or base64.
	Text  string // Optional transcript of Audio, not the new text to generate.
}`}</code>
              </pre>
              <p className="doc-description">SpeechReference supplies an optional speaker recording. Its zero value means no reference. Audio must be a PCM16 little-endian mono WAV at 8–48 kHz, no longer than 30 seconds and at most 8 MiB including container metadata. Text is an optional nonblank UTF-8 transcript of Audio, at most 64 KiB; support for recordings and transcripts depends on the loaded model bundle. Qwen3-TTS decoders without a reference codec encoder accept a valid transcript but ignore it and use only the recording to identify the speaker. The caller must not modify Audio until Speech returns. Use recordings you own or have permission to use.</p>
            </div>

            <div className="doc-section" id="type-speechrequest">
              <h4>SpeechRequest</h4>
              <pre className="code-block">
                <code>{`type SpeechRequest struct {
	Input     string          // Text to speak.
	Voice     string          // Preset voice name; empty or "default" uses default conditioning.
	Language  string          // Model-supported language name or code; empty uses its default.
	Reference SpeechReference // Optional; the zero value preserves default/preset conditioning.
}`}</code>
              </pre>
              <p className="doc-description">SpeechRequest supplies text and optional conditioning for speech generation. Input must be nonblank UTF-8 without NUL bytes, at most 64 KiB, and fit the loaded model's text and conditioning budget after any required normalization. Empty Voice or "default" uses default model conditioning; other names must be presets in the loaded decoder. A bundle need not contain a named preset. Unknown voices return ErrInvalidRequest listing the supported presets and the "default" alias. Presets requiring unsupported languages are not listed. Reference audio replaces default conditioning and cannot be combined with a named preset. Supported languages, conditioning, and defaults depend on the model bundle. Unsupported controls are rejected except for the Qwen3-TTS transcript fallback described in SpeechReference.</p>
            </div>

            <div className="doc-section" id="type-speechresponse">
              <h4>SpeechResponse</h4>
              <pre className="code-block">
                <code>{`type SpeechResponse struct {
	Audio      []byte // Complete WAV file, including its header.
	SampleRate int    // Samples per second per channel.
	Samples    int    // Sample count per channel, excluding the WAV header.
	Stereo     bool   // False is mono; true is stereo.
}`}</code>
              </pre>
              <p className="doc-description">SpeechResponse contains a complete PCM16 little-endian WAV. Audio is caller-owned and remains valid after subsequent requests or model unload. Currently supported speech models return mono audio (Stereo is false).</p>
            </div>

            <div className="doc-section" id="type-splitmode">
              <h4>SplitMode</h4>
              <pre className="code-block">
                <code>{`type SplitMode struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">SplitMode controls splitting across GPUs. Its zero value is none.</p>
            </div>

            <div className="doc-section" id="type-statemachine">
              <h4>StateMachine</h4>
              <pre className="code-block">
                <code>{`type StateMachine interface {
	// Classify classifies a single decoded token's content and returns the
	// Result plus whether the model has signaled end-of-generation.
	Classify(content string) (r Result, eog bool)

	// Reset returns the state machine to its initial state for reuse.
	Reset()
}`}</code>
              </pre>
              <p className="doc-description">StateMachine is the per-request, per-slot streaming state machine. One instance is created per slot via Parser.NewStateMachine and reused across requests on that slot via Reset.</p>
              <p className="doc-description">Implementations may consume protocol framing. Once content has been recognized as answer, reasoning, or tool payload, unexpected non-whitespace continuations must be returned on an appropriate channel so final parsing can reject malformed output atomically.</p>
              <p className="doc-description">Behavior is undefined if Classify is called after a previous call returned eog=true. Callers must invoke Reset before reusing the state machine.</p>
            </div>

            <div className="doc-section" id="type-statemachineflusher">
              <h4>StateMachineFlusher</h4>
              <pre className="code-block">
                <code>{`type StateMachineFlusher interface {
	Flush() Result
}`}</code>
              </pre>
              <p className="doc-description">StateMachineFlusher is implemented by state machines that may retain model output not yet returned by Classify.</p>
              <p className="doc-description">Flush drains that output at successful end-of-generation. It must not return content previously returned by Classify. Callers invoke Flush until it returns a zero Result so state machines can preserve multiple channel transitions retained from one decoded piece.</p>
            </div>

            <div className="doc-section" id="type-storageconfig">
              <h4>StorageConfig</h4>
              <pre className="code-block">
                <code>{`type StorageConfig struct {
	Store    imc.Store
	Timeout  time.Duration
	MaxBytes int64
}`}</code>
              </pre>
              <p className="doc-description">StorageConfig enables best-effort persistence of IMC sessions. The application owns Store and manages its namespacing and access isolation. Storage isolation does not partition RAM session matching within a model instance. Timeout bounds each save or complete discovery/import attempt (default 5s). MaxBytes bounds the combined uncompressed target, draft, and media payloads on save and import (default 4 GiB). Zero values select these defaults. Calls are synchronous and implementations must honor context cancellation; slow saves delay the batch engine. There is no background retry queue.</p>
            </div>

            <div className="doc-section" id="type-streamingresponselogger">
              <h4>StreamingResponseLogger</h4>
              <pre className="code-block">
                <code>{`type StreamingResponseLogger struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">StreamingResponseLogger captures the final streaming response for logging. It must capture data before forwarding since the caller may mutate the response.</p>
            </div>

            <div className="doc-section" id="type-template">
              <h4>Template</h4>
              <pre className="code-block">
                <code>{`type Template struct {
	FileName string
	Script   string
}`}</code>
              </pre>
              <p className="doc-description">Template provides the template file name.</p>
            </div>

            <div className="doc-section" id="type-tokenstatemachine">
              <h4>TokenStateMachine</h4>
              <pre className="code-block">
                <code>{`type TokenStateMachine interface {
	ClassifyToken(content string, special bool) (r Result, eog bool)
}`}</code>
              </pre>
              <p className="doc-description">TokenStateMachine optionally classifies decoded output with native token provenance. The engine calls ClassifyToken instead of Classify when supported. special is true only when content is one complete vocabulary token marked CONTROL or USER_DEFINED. Ordinary text, UTF-8 assembly, and truncated tokens are not special, even when their text spells a protocol marker. Implementations decide which special tokens have protocol meaning.</p>
            </div>

            <div className="doc-section" id="type-tokenizeresponse">
              <h4>TokenizeResponse</h4>
              <pre className="code-block">
                <code>{`type TokenizeResponse struct {
	Object  string \`json:"object"\`
	Created int64  \`json:"created"\`
	Model   string \`json:"model"\`
	Tokens  int    \`json:"tokens"\`
}`}</code>
              </pre>
              <p className="doc-description">TokenizeResponse represents the output for a tokenize call.</p>
            </div>

            <div className="doc-section" id="type-toolawarestatemachine">
              <h4>ToolAwareStateMachine</h4>
              <pre className="code-block">
                <code>{`type ToolAwareStateMachine interface {
	SetTools(tools []D)
}`}</code>
              </pre>
              <p className="doc-description">ToolAwareStateMachine is optionally implemented by state machines that need the request's declared tools to distinguish an unmarked tool call from ordinary answer content.</p>
            </div>

            <div className="doc-section" id="type-toolcallarguments">
              <h4>ToolCallArguments</h4>
              <pre className="code-block">
                <code>{`type ToolCallArguments map[string]any`}</code>
              </pre>
              <p className="doc-description">ToolCallArguments represents tool call arguments that marshal to a JSON string per OpenAI API spec, but can unmarshal from either a string or object.</p>
            </div>

            <div className="doc-section" id="type-toolcalldeltastreamer">
              <h4>ToolCallDeltaStreamer</h4>
              <pre className="code-block">
                <code>{`type ToolCallDeltaStreamer interface {
	ToolCallDeltas() []ResponseToolCallDelta

	// StartedToolCalls returns the tool-call identities emitted during the
	// current request. Callers must not modify the returned slice.
	StartedToolCalls() []ResponseToolCallDelta
}`}</code>
              </pre>
              <p className="doc-description">ToolCallDeltaStreamer is implemented by state machines that can translate model-native tool-call starts into OpenAI-compatible activity deltas. ToolCallDeltas drains deltas produced by the most recent Classify call.</p>
            </div>

            <div className="doc-section" id="type-toolcallschemaparser">
              <h4>ToolCallSchemaParser</h4>
              <pre className="code-block">
                <code>{`type ToolCallSchemaParser interface {
	ToolCallWithSchema(ctx context.Context, log applog.Logger, buf string, tools []D) []ResponseToolCall
}`}</code>
              </pre>
              <p className="doc-description">ToolCallSchemaParser is optionally implemented by parsers whose native tool call format does not encode argument types. The request's tool declarations are supplied so the parser can convert raw values according to their schema.</p>
            </div>

            <div className="doc-section" id="type-toplogprob">
              <h4>TopLogprob</h4>
              <pre className="code-block">
                <code>{`type TopLogprob struct {
	Token   string  \`json:"token"\`
	Logprob float32 \`json:"logprob"\`
	Bytes   []byte  \`json:"bytes,omitempty"\`
}`}</code>
              </pre>
              <p className="doc-description">TopLogprob represents a single token with its log probability.</p>
            </div>

            <div className="doc-section" id="type-usage">
              <h4>Usage</h4>
              <pre className="code-block">
                <code>{`type Usage struct {
	PromptTokens            int                     \`json:"prompt_tokens"\`
	PromptTokensDetails     PromptTokensDetails     \`json:"prompt_tokens_details"\`
	CompletionTokens        int                     \`json:"completion_tokens"\`
	CompletionTokensDetails CompletionTokensDetails \`json:"completion_tokens_details"\`
	TotalTokens             int                     \`json:"total_tokens"\`
	TokensPerSecond         float64                 \`json:"tokens_per_second"\`
	TimeToFirstTokenMS      float64                 \`json:"time_to_first_token_ms"\`
	DraftTokens             int                     \`json:"draft_tokens,omitempty"\`
	DraftAcceptedTokens     int                     \`json:"draft_accepted_tokens,omitempty"\`
	DraftAcceptanceRate     float64                 \`json:"draft_acceptance_rate,omitempty"\`
	DraftCoverage           float64                 \`json:"draft_coverage,omitempty"\`
	DraftDisableReason      string                  \`json:"draft_disable_reason,omitempty"\`
}`}</code>
              </pre>
              <p className="doc-description">Usage provides token usage information for a chat completion request.</p>
              <p className="doc-description">CompletionTokens includes all generated tokens, including reasoning tokens. CompletionTokensDetails provides the reasoning-token subset. TotalTokens is the sum of PromptTokens and CompletionTokens.</p>
              <p className="doc-description">DraftAcceptanceRate is the ratio of accepted drafts to total drafts across the spec rounds that actually ran. It is "quality per round" and says nothing about how much of the request used speculation. DraftCoverage is the complementary "how much" metric: the fraction of emitted output positions produced through speculation. Together they distinguish "MTP ran the whole request at 94%" from "MTP ran for 4 rounds at 94% then was disabled and the rest was target-only" — the second case shows high DraftAcceptanceRate but low DraftCoverage. DraftDisableReason explains the latter case ("imc-hit", "mirror-error", or empty if MTP was never disabled).</p>
            </div>

            <div className="doc-section" id="type-vocabeogconsumer">
              <h4>VocabEOGConsumer</h4>
              <pre className="code-block">
                <code>{`type VocabEOGConsumer interface {
	// ConsumeVocabEOG consumes the textual representation of the sampled EOG
	// token before the state machine is flushed.
	ConsumeVocabEOG(content string)
}`}</code>
              </pre>
              <p className="doc-description">VocabEOGConsumer is optionally implemented by state machines whose native framing uses a token that the vocabulary also classifies as end-of-generation.</p>
            </div>
          </div>

          <div className="card" id="methods">
            <h3>Methods</h3>

            <div className="doc-section" id="method-activationtype-equal">
              <h4>ActivationType.Equal</h4>
              <pre className="code-block">
                <code>func (at ActivationType) Equal(other ActivationType) bool</code>
              </pre>
              <p className="doc-description">Equal reports whether both precisions are the same.</p>
            </div>

            <div className="doc-section" id="method-activationtype-iszero">
              <h4>ActivationType.IsZero</h4>
              <pre className="code-block">
                <code>func (at ActivationType) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the precision is unset.</p>
            </div>

            <div className="doc-section" id="method-activationtype-marshaltext">
              <h4>ActivationType.MarshalText</h4>
              <pre className="code-block">
                <code>func (at ActivationType) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText returns the configuration spelling.</p>
            </div>

            <div className="doc-section" id="method-activationtype-string">
              <h4>ActivationType.String</h4>
              <pre className="code-block">
                <code>func (at ActivationType) String() string</code>
              </pre>
              <p className="doc-description">String returns the precision name.</p>
            </div>

            <div className="doc-section" id="method-activationtype-unmarshaltext">
              <h4>ActivationType.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (at *ActivationType) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText accepts only activation precisions supported by llama.cpp.</p>
            </div>

            <div className="doc-section" id="method-channel-equal">
              <h4>Channel.Equal</h4>
              <pre className="code-block">
                <code>func (c Channel) Equal(other Channel) bool</code>
              </pre>
              <p className="doc-description">Equal reports whether the values match.</p>
            </div>

            <div className="doc-section" id="method-channel-iszero">
              <h4>Channel.IsZero</h4>
              <pre className="code-block">
                <code>func (c Channel) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the channel is none.</p>
            </div>

            <div className="doc-section" id="method-channel-marshaljson">
              <h4>Channel.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (c Channel) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON preserves the numeric wire representation.</p>
            </div>

            <div className="doc-section" id="method-channel-marshaltext">
              <h4>Channel.MarshalText</h4>
              <pre className="code-block">
                <code>func (c Channel) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText serializes the channel name.</p>
            </div>

            <div className="doc-section" id="method-channel-marshalyaml">
              <h4>Channel.MarshalYAML</h4>
              <pre className="code-block">
                <code>func (c Channel) MarshalYAML() (any, error)</code>
              </pre>
              <p className="doc-description">MarshalYAML preserves the numeric wire representation.</p>
            </div>

            <div className="doc-section" id="method-channel-string">
              <h4>Channel.String</h4>
              <pre className="code-block">
                <code>func (c Channel) String() string</code>
              </pre>
              <p className="doc-description">String returns the channel name.</p>
            </div>

            <div className="doc-section" id="method-channel-unmarshaljson">
              <h4>Channel.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (c *Channel) UnmarshalJSON(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalJSON validates a numeric wire value.</p>
            </div>

            <div className="doc-section" id="method-channel-unmarshaltext">
              <h4>Channel.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (c *Channel) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a registered channel name.</p>
            </div>

            <div className="doc-section" id="method-channel-unmarshalyaml">
              <h4>Channel.UnmarshalYAML</h4>
              <pre className="code-block">
                <code>func (c *Channel) UnmarshalYAML(unmarshal func(any) error) error</code>
              </pre>
              <p className="doc-description">UnmarshalYAML validates a numeric wire value.</p>
            </div>

            <div className="doc-section" id="method-chatresponse-answerbeforereasoning">
              <h4>ChatResponse.AnswerBeforeReasoning</h4>
              <pre className="code-block">
                <code>func (r ChatResponse) AnswerBeforeReasoning() bool</code>
              </pre>
              <p className="doc-description">AnswerBeforeReasoning reports whether answer text preceded the first reasoning text in this completed generation. Chat JSON groups both fields by channel and does not encode their order.</p>
            </div>

            <div className="doc-section" id="method-choice-finishreason">
              <h4>Choice.FinishReason</h4>
              <pre className="code-block">
                <code>func (c Choice) FinishReason() string</code>
              </pre>
              <p className="doc-description">FinishReason return the finish reason as an empty string if it is nil.</p>
            </div>

            <div className="doc-section" id="method-config-activationtype">
              <h4>Config.ActivationType</h4>
              <pre className="code-block">
                <code>func (cfg Config) ActivationType() ActivationType</code>
              </pre>
              <p className="doc-description">ActivationType returns the requested precision before any native fallback.</p>
            </div>

            <div className="doc-section" id="method-config-admissiontimeout">
              <h4>Config.AdmissionTimeout</h4>
              <pre className="code-block">
                <code>func (cfg Config) AdmissionTimeout() time.Duration</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-batchbasesize">
              <h4>Config.BatchBaseSize</h4>
              <pre className="code-block">
                <code>func (cfg Config) BatchBaseSize() int</code>
              </pre>
              <p className="doc-description">BatchBaseSize returns the native capacity base without the generation reserve. The text scheduler continues to use PrefillBatchSize independently.</p>
            </div>

            <div className="doc-section" id="method-config-cachemintokens">
              <h4>Config.CacheMinTokens</h4>
              <pre className="code-block">
                <code>func (cfg Config) CacheMinTokens() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-contextwindow">
              <h4>Config.ContextWindow</h4>
              <pre className="code-block">
                <code>func (cfg Config) ContextWindow() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-effectivenbatch">
              <h4>Config.EffectiveNBatch</h4>
              <pre className="code-block">
                <code>func (cfg Config) EffectiveNBatch() int</code>
              </pre>
              <p className="doc-description">EffectiveNBatch returns the derived llama.cpp logical batch capacity.</p>
            </div>

            <div className="doc-section" id="method-config-effectivenubatch">
              <h4>Config.EffectiveNUBatch</h4>
              <pre className="code-block">
                <code>func (cfg Config) EffectiveNUBatch() int</code>
              </pre>
              <p className="doc-description">EffectiveNUBatch returns the derived llama.cpp physical batch capacity.</p>
            </div>

            <div className="doc-section" id="method-config-expertlayersongpu">
              <h4>Config.ExpertLayersOnGPU</h4>
              <pre className="code-block">
                <code>func (cfg Config) ExpertLayersOnGPU() int64</code>
              </pre>
              <p className="doc-description">ExpertLayersOnGPU translates the model's MoE configuration into the value the vram calculator expects so every prediction site (resman planner, post-load model logging, BUI display) reflects what llama.cpp will actually do at runtime. With no MoE override we mirror llama.cpp's default behavior: experts follow the layer they belong to, and full GPU offload puts every expert on the GPU. Without this resolution the calculator defaults experts to CPU even when the runtime puts them on GPU, producing the inverse of the placement that's actually loaded and silently under-accounting expert weight memory in the BUI VRAM column.</p>
            </div>

            <div className="doc-section" id="method-config-flashattention">
              <h4>Config.FlashAttention</h4>
              <pre className="code-block">
                <code>func (cfg Config) FlashAttention() FlashAttentionType</code>
              </pre>
              <p className="doc-description">FlashAttention returns the configured flash attention mode. An unset value defaults to auto so llama.cpp can select the supported mode.</p>
            </div>

            <div className="doc-section" id="method-config-generationbatchsizes">
              <h4>Config.GenerationBatchSizes</h4>
              <pre className="code-block">
                <code>func (cfg Config) GenerationBatchSizes(generationRowsPerSlot int, singlePhysicalBatch bool) (int, int)</code>
              </pre>
              <p className="doc-description">GenerationBatchSizes derives native batch capacities for both memory planning and runtime configuration. Requests do not change the logical generation reserve. MTP defaults to one physical batch including rollback rows unless a physical capacity is requested. A zero row count selects the configured/default MTP reserve when singlePhysicalBatch is true. Unrepresentable capacities return zero for both sizes.</p>
            </div>

            <div className="doc-section" id="method-config-imcramcopy">
              <h4>Config.IMCRAMCopy</h4>
              <pre className="code-block">
                <code>func (cfg Config) IMCRAMCopy() bool</code>
              </pre>
              <p className="doc-description">IMCRAMCopy reports whether IMC can save portable checkpoints.</p>
            </div>

            <div className="doc-section" id="method-config-imcsessioncapacity">
              <h4>Config.IMCSessionCapacity</h4>
              <pre className="code-block">
                <code>func (cfg Config) IMCSessionCapacity() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-imagebatchtokencapacity">
              <h4>Config.ImageBatchTokenCapacity</h4>
              <pre className="code-block">
                <code>func (cfg Config) ImageBatchTokenCapacity() int</code>
              </pre>
              <p className="doc-description">ImageBatchTokenCapacity returns the explicit image-capacity floor, or zero.</p>
            </div>

            <div className="doc-section" id="method-config-imagetokenbudget">
              <h4>Config.ImageTokenBudget</h4>
              <pre className="code-block">
                <code>func (cfg Config) ImageTokenBudget() int</code>
              </pre>
              <p className="doc-description">ImageTokenBudget returns the explicit preprocessing budget, or zero when unset.</p>
            </div>

            <div className="doc-section" id="method-config-incrementalcache">
              <h4>Config.IncrementalCache</h4>
              <pre className="code-block">
                <code>func (cfg Config) IncrementalCache() bool</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-insecurelogging">
              <h4>Config.InsecureLogging</h4>
              <pre className="code-block">
                <code>func (cfg Config) InsecureLogging() bool</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-kvcachemode">
              <h4>Config.KVCacheMode</h4>
              <pre className="code-block">
                <code>func (cfg Config) KVCacheMode() KVCacheMode</code>
              </pre>
              <p className="doc-description">KVCacheMode returns the cache layout, defaulting to partitioned.</p>
            </div>

            <div className="doc-section" id="method-config-kvcacheoffload">
              <h4>Config.KVCacheOffload</h4>
              <pre className="code-block">
                <code>func (cfg Config) KVCacheOffload() KVCacheOffload</code>
              </pre>
              <p className="doc-description">KVCacheOffload returns the file-backed cache settings, disabled by default.</p>
            </div>

            <div className="doc-section" id="method-config-maingpu">
              <h4>Config.MainGPU</h4>
              <pre className="code-block">
                <code>func (cfg Config) MainGPU() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-moecachecpushare">
              <h4>Config.MoECacheCPUShare</h4>
              <pre className="code-block">
                <code>func (cfg Config) MoECacheCPUShare() float32</code>
              </pre>
              <p className="doc-description">MoECacheCPUShare returns the fraction of expert-cache misses computed on CPU. Unset or zero uploads all misses; the cache must be full before sharing starts.</p>
            </div>

            <div className="doc-section" id="method-config-moecachehostsize">
              <h4>Config.MoECacheHostSize</h4>
              <pre className="code-block">
                <code>func (cfg Config) MoECacheHostSize() int64</code>
              </pre>
              <p className="doc-description">MoECacheHostSize returns the requested host expert-cache budget in bytes.</p>
            </div>

            <div className="doc-section" id="method-config-moecachesize">
              <h4>Config.MoECacheSize</h4>
              <pre className="code-block">
                <code>func (cfg Config) MoECacheSize() int64</code>
              </pre>
              <p className="doc-description">MoECacheSize returns the requested GPU expert-cache budget in bytes.</p>
            </div>

            <div className="doc-section" id="method-config-ngpulayers">
              <h4>Config.NGpuLayers</h4>
              <pre className="code-block">
                <code>func (cfg Config) NGpuLayers() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-nseqmax">
              <h4>Config.NSeqMax</h4>
              <pre className="code-block">
                <code>func (cfg Config) NSeqMax() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-nthreads">
              <h4>Config.NThreads</h4>
              <pre className="code-block">
                <code>func (cfg Config) NThreads() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-nthreadsbatch">
              <h4>Config.NThreadsBatch</h4>
              <pre className="code-block">
                <code>func (cfg Config) NThreadsBatch() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-physicalbatchsize">
              <h4>Config.PhysicalBatchSize</h4>
              <pre className="code-block">
                <code>func (cfg Config) PhysicalBatchSize() int</code>
              </pre>
              <p className="doc-description">PhysicalBatchSize returns the requested physical capacity, or zero when unset.</p>
            </div>

            <div className="doc-section" id="method-config-prefillbatchsize">
              <h4>Config.PrefillBatchSize</h4>
              <pre className="code-block">
                <code>func (cfg Config) PrefillBatchSize() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-prefillbatchsizewhilegenerating">
              <h4>Config.PrefillBatchSizeWhileGenerating</h4>
              <pre className="code-block">
                <code>func (cfg Config) PrefillBatchSizeWhileGenerating() int</code>
              </pre>
              <p className="doc-description">PrefillBatchSizeWhileGenerating returns the requested contention limit, defaulting to PrefillBatchSize when unset.</p>
            </div>

            <div className="doc-section" id="method-config-queuedepth">
              <h4>Config.QueueDepth</h4>
              <pre className="code-block">
                <code>func (cfg Config) QueueDepth() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-ropefreqbase">
              <h4>Config.RopeFreqBase</h4>
              <pre className="code-block">
                <code>func (cfg Config) RopeFreqBase() float32</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-ropefreqscale">
              <h4>Config.RopeFreqScale</h4>
              <pre className="code-block">
                <code>func (cfg Config) RopeFreqScale() float32</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-swafull">
              <h4>Config.SWAFull</h4>
              <pre className="code-block">
                <code>func (cfg Config) SWAFull() bool</code>
              </pre>
              <p className="doc-description">SWAFull reports whether a full-size sliding-window attention cache is enabled. The default is false (compact), independent of the native library's default.</p>
            </div>

            <div className="doc-section" id="method-config-speculationmode">
              <h4>Config.SpeculationMode</h4>
              <pre className="code-block">
                <code>func (cfg Config) SpeculationMode() SpeculationMode</code>
              </pre>
              <p className="doc-description">SpeculationMode returns the selected speculative-decoding implementation. The zero value preserves automatic selection.</p>
            </div>

            <div className="doc-section" id="method-config-speechmaxframes">
              <h4>Config.SpeechMaxFrames</h4>
              <pre className="code-block">
                <code>func (cfg Config) SpeechMaxFrames() int</code>
              </pre>
              <p className="doc-description">SpeechMaxFrames returns the speech frame limit. An unset or zero limit defaults to 512. Model loading rejects limits outside 1 through 512.</p>
            </div>

            <div className="doc-section" id="method-config-string">
              <h4>Config.String</h4>
              <pre className="code-block">
                <code>func (cfg Config) String() string</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-vramweightloading">
              <h4>Config.VRAMWeightLoading</h4>
              <pre className="code-block">
                <code>func (cfg Config) VRAMWeightLoading(devs devices.Devices) vram.WeightLoading</code>
              </pre>
              <p className="doc-description">VRAMWeightLoading returns the native loading facts shared by planning, diagnostics, and auto-tuning. yzma does not expose device mmap capabilities; only CPU and Metal are verified here. Other backends conservatively retain the full table in auto mode, but explicit on only needs platform support. Mapped MoE experts may also need 64 MiB of host staging per selected GPU and context on Linux/Windows. Reserve that upper bound independently of runtime memory pressure, host-registration success, or filesystem support.</p>
            </div>

            <div className="doc-section" id="method-config-yarnattnfactor">
              <h4>Config.YarnAttnFactor</h4>
              <pre className="code-block">
                <code>func (cfg Config) YarnAttnFactor() float32</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-yarnbetafast">
              <h4>Config.YarnBetaFast</h4>
              <pre className="code-block">
                <code>func (cfg Config) YarnBetaFast() float32</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-yarnbetaslow">
              <h4>Config.YarnBetaSlow</h4>
              <pre className="code-block">
                <code>func (cfg Config) YarnBetaSlow() float32</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-yarnextfactor">
              <h4>Config.YarnExtFactor</h4>
              <pre className="code-block">
                <code>func (cfg Config) YarnExtFactor() float32</code>
              </pre>
            </div>

            <div className="doc-section" id="method-config-yarnorigctx">
              <h4>Config.YarnOrigCtx</h4>
              <pre className="code-block">
                <code>func (cfg Config) YarnOrigCtx() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-d-clone">
              <h4>D.Clone</h4>
              <pre className="code-block">
                <code>func (d D) Clone() D</code>
              </pre>
              <p className="doc-description">Clone creates a copy of the document. Mutable JSON maps and slices are cloned recursively so callers can reuse a request after submitting it. Byte slices are shared as immutable media payloads; scalar values are shared by value.</p>
            </div>

            <div className="doc-section" id="method-d-messages">
              <h4>D.Messages</h4>
              <pre className="code-block">
                <code>func (d D) Messages() string</code>
              </pre>
            </div>

            <div className="doc-section" id="method-d-shallowclone">
              <h4>D.ShallowClone</h4>
              <pre className="code-block">
                <code>func (d D) ShallowClone() D</code>
              </pre>
              <p className="doc-description">ShallowClone creates a copy of the top-level map and the messages slice. Individual message maps are shared with the original. Use this when downstream code treats message maps as read-only or performs its own copy-on-write when mutation is needed.</p>
            </div>

            <div className="doc-section" id="method-d-string">
              <h4>D.String</h4>
              <pre className="code-block">
                <code>func (d D) String() string</code>
              </pre>
              <p className="doc-description">String returns a string representation of the document containing only fields that are safe to log. This excludes sensitive fields like messages and input which may contain private user data.</p>
            </div>

            <div className="doc-section" id="method-decisionprotocol-equal">
              <h4>DecisionProtocol.Equal</h4>
              <pre className="code-block">
                <code>func (dp DecisionProtocol) Equal(dp2 DecisionProtocol) bool</code>
              </pre>
              <p className="doc-description">Equal provides support for the go-cmp package and testing.</p>
            </div>

            <div className="doc-section" id="method-decisionprotocol-iszero">
              <h4>DecisionProtocol.IsZero</h4>
              <pre className="code-block">
                <code>func (dp DecisionProtocol) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the decision protocol is unset.</p>
            </div>

            <div className="doc-section" id="method-decisionprotocol-marshaltext">
              <h4>DecisionProtocol.MarshalText</h4>
              <pre className="code-block">
                <code>func (dp DecisionProtocol) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText provides support for logging and serialization.</p>
            </div>

            <div className="doc-section" id="method-decisionprotocol-string">
              <h4>DecisionProtocol.String</h4>
              <pre className="code-block">
                <code>func (dp DecisionProtocol) String() string</code>
              </pre>
              <p className="doc-description">String returns the name of the decision protocol.</p>
            </div>

            <div className="doc-section" id="method-decisionprotocol-unmarshaltext">
              <h4>DecisionProtocol.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (dp *DecisionProtocol) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses serialized text into a known DecisionProtocol.</p>
            </div>

            <div className="doc-section" id="method-draftmodelconfig-isseparate">
              <h4>DraftModelConfig.IsSeparate</h4>
              <pre className="code-block">
                <code>func (d DraftModelConfig) IsSeparate() bool</code>
              </pre>
              <p className="doc-description">IsSeparate reports whether this config points at a separate draft GGUF. When false, the config is a companion/embedded nDraft override that carries no classic model files.</p>
            </div>

            <div className="doc-section" id="method-draftmodelconfig-maingpu">
              <h4>DraftModelConfig.MainGPU</h4>
              <pre className="code-block">
                <code>func (d DraftModelConfig) MainGPU() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-draftmodelconfig-ngpulayers">
              <h4>DraftModelConfig.NGpuLayers</h4>
              <pre className="code-block">
                <code>func (d DraftModelConfig) NGpuLayers() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-flashattentiontype-equal">
              <h4>FlashAttentionType.Equal</h4>
              <pre className="code-block">
                <code>func (fat FlashAttentionType) Equal(other FlashAttentionType) bool</code>
              </pre>
              <p className="doc-description">Equal provides support for comparison and testing.</p>
            </div>

            <div className="doc-section" id="method-flashattentiontype-iszero">
              <h4>FlashAttentionType.IsZero</h4>
              <pre className="code-block">
                <code>func (fat FlashAttentionType) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the mode is unset.</p>
            </div>

            <div className="doc-section" id="method-flashattentiontype-marshaljson">
              <h4>FlashAttentionType.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (fat FlashAttentionType) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON implements json.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-flashattentiontype-marshaltext">
              <h4>FlashAttentionType.MarshalText</h4>
              <pre className="code-block">
                <code>func (fat FlashAttentionType) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText provides support for logging and serialization.</p>
            </div>

            <div className="doc-section" id="method-flashattentiontype-marshalyaml">
              <h4>FlashAttentionType.MarshalYAML</h4>
              <pre className="code-block">
                <code>func (fat FlashAttentionType) MarshalYAML() (any, error)</code>
              </pre>
              <p className="doc-description">MarshalYAML implements yaml.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-flashattentiontype-string">
              <h4>FlashAttentionType.String</h4>
              <pre className="code-block">
                <code>func (fat FlashAttentionType) String() string</code>
              </pre>
              <p className="doc-description">String returns the canonical Flash Attention name.</p>
            </div>

            <div className="doc-section" id="method-flashattentiontype-unmarshaljson">
              <h4>FlashAttentionType.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (fat *FlashAttentionType) UnmarshalJSON(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalJSON implements json.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-flashattentiontype-unmarshaltext">
              <h4>FlashAttentionType.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (fat *FlashAttentionType) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a known Flash Attention mode.</p>
            </div>

            <div className="doc-section" id="method-flashattentiontype-unmarshalyaml">
              <h4>FlashAttentionType.UnmarshalYAML</h4>
              <pre className="code-block">
                <code>func (fat *FlashAttentionType) UnmarshalYAML(unmarshal func(any) error) error</code>
              </pre>
              <p className="doc-description">UnmarshalYAML implements yaml.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-equal">
              <h4>GGMLType.Equal</h4>
              <pre className="code-block">
                <code>func (gt GGMLType) Equal(other GGMLType) bool</code>
              </pre>
              <p className="doc-description">Equal provides support for comparison and testing.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-iszero">
              <h4>GGMLType.IsZero</h4>
              <pre className="code-block">
                <code>func (gt GGMLType) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the cache type is unset.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-marshaljson">
              <h4>GGMLType.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (gt GGMLType) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON implements json.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-marshaltext">
              <h4>GGMLType.MarshalText</h4>
              <pre className="code-block">
                <code>func (gt GGMLType) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText provides support for logging and serialization.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-marshalyaml">
              <h4>GGMLType.MarshalYAML</h4>
              <pre className="code-block">
                <code>func (gt GGMLType) MarshalYAML() (any, error)</code>
              </pre>
              <p className="doc-description">MarshalYAML implements yaml.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-string">
              <h4>GGMLType.String</h4>
              <pre className="code-block">
                <code>func (gt GGMLType) String() string</code>
              </pre>
              <p className="doc-description">String returns the canonical cache type name.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-tovramtype">
              <h4>GGMLType.ToVRAMType</h4>
              <pre className="code-block">
                <code>func (gt GGMLType) ToVRAMType() int32</code>
              </pre>
              <p className="doc-description">ToVRAMType returns the cache type ID used by Kronk's memory estimators. Unlike native GGML IDs, 0 means auto and 50 means F32.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-toyzmatype">
              <h4>GGMLType.ToYZMAType</h4>
              <pre className="code-block">
                <code>func (gt GGMLType) ToYZMAType() llama.GGMLType</code>
              </pre>
              <p className="doc-description">ToYZMAType converts to the native cache type; auto is the native -1 sentinel.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-unmarshaljson">
              <h4>GGMLType.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (gt *GGMLType) UnmarshalJSON(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalJSON implements json.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-unmarshaltext">
              <h4>GGMLType.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (gt *GGMLType) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a known cache type.</p>
            </div>

            <div className="doc-section" id="method-ggmltype-unmarshalyaml">
              <h4>GGMLType.UnmarshalYAML</h4>
              <pre className="code-block">
                <code>func (gt *GGMLType) UnmarshalYAML(unmarshal func(any) error) error</code>
              </pre>
              <p className="doc-description">UnmarshalYAML implements yaml.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-imcsessionstate-equal">
              <h4>IMCSessionState.Equal</h4>
              <pre className="code-block">
                <code>func (iss IMCSessionState) Equal(other IMCSessionState) bool</code>
              </pre>
              <p className="doc-description">Equal reports whether the values match.</p>
            </div>

            <div className="doc-section" id="method-imcsessionstate-iszero">
              <h4>IMCSessionState.IsZero</h4>
              <pre className="code-block">
                <code>func (iss IMCSessionState) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the state is unset.</p>
            </div>

            <div className="doc-section" id="method-imcsessionstate-marshaltext">
              <h4>IMCSessionState.MarshalText</h4>
              <pre className="code-block">
                <code>func (iss IMCSessionState) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText serializes the state name.</p>
            </div>

            <div className="doc-section" id="method-imcsessionstate-string">
              <h4>IMCSessionState.String</h4>
              <pre className="code-block">
                <code>func (iss IMCSessionState) String() string</code>
              </pre>
              <p className="doc-description">String returns the state name.</p>
            </div>

            <div className="doc-section" id="method-imcsessionstate-unmarshaltext">
              <h4>IMCSessionState.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (iss *IMCSessionState) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a known state or an unset value.</p>
            </div>

            <div className="doc-section" id="method-kvcachemode-equal">
              <h4>KVCacheMode.Equal</h4>
              <pre className="code-block">
                <code>func (kcm KVCacheMode) Equal(other KVCacheMode) bool</code>
              </pre>
              <p className="doc-description">Equal provides support for comparison and testing.</p>
            </div>

            <div className="doc-section" id="method-kvcachemode-iszero">
              <h4>KVCacheMode.IsZero</h4>
              <pre className="code-block">
                <code>func (kcm KVCacheMode) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the layout is unset.</p>
            </div>

            <div className="doc-section" id="method-kvcachemode-marshaljson">
              <h4>KVCacheMode.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (kcm KVCacheMode) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON implements json.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-kvcachemode-marshaltext">
              <h4>KVCacheMode.MarshalText</h4>
              <pre className="code-block">
                <code>func (kcm KVCacheMode) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText provides support for logging and serialization.</p>
            </div>

            <div className="doc-section" id="method-kvcachemode-marshalyaml">
              <h4>KVCacheMode.MarshalYAML</h4>
              <pre className="code-block">
                <code>func (kcm KVCacheMode) MarshalYAML() (any, error)</code>
              </pre>
              <p className="doc-description">MarshalYAML implements yaml.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-kvcachemode-string">
              <h4>KVCacheMode.String</h4>
              <pre className="code-block">
                <code>func (kcm KVCacheMode) String() string</code>
              </pre>
              <p className="doc-description">String returns the cache layout name.</p>
            </div>

            <div className="doc-section" id="method-kvcachemode-unmarshaljson">
              <h4>KVCacheMode.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (kcm *KVCacheMode) UnmarshalJSON(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalJSON implements json.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-kvcachemode-unmarshaltext">
              <h4>KVCacheMode.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (kcm *KVCacheMode) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a known cache layout.</p>
            </div>

            <div className="doc-section" id="method-kvcachemode-unmarshalyaml">
              <h4>KVCacheMode.UnmarshalYAML</h4>
              <pre className="code-block">
                <code>func (kcm *KVCacheMode) UnmarshalYAML(unmarshal func(any) error) error</code>
              </pre>
              <p className="doc-description">UnmarshalYAML implements yaml.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-lazymode-equal">
              <h4>LazyMode.Equal</h4>
              <pre className="code-block">
                <code>func (lm LazyMode) Equal(other LazyMode) bool</code>
              </pre>
              <p className="doc-description">Equal provides support for comparison and testing.</p>
            </div>

            <div className="doc-section" id="method-lazymode-iszero">
              <h4>LazyMode.IsZero</h4>
              <pre className="code-block">
                <code>func (lm LazyMode) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the mode is unset.</p>
            </div>

            <div className="doc-section" id="method-lazymode-marshaljson">
              <h4>LazyMode.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (lm LazyMode) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON implements json.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-lazymode-marshaltext">
              <h4>LazyMode.MarshalText</h4>
              <pre className="code-block">
                <code>func (lm LazyMode) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText provides support for logging and serialization.</p>
            </div>

            <div className="doc-section" id="method-lazymode-marshalyaml">
              <h4>LazyMode.MarshalYAML</h4>
              <pre className="code-block">
                <code>func (lm LazyMode) MarshalYAML() (any, error)</code>
              </pre>
              <p className="doc-description">MarshalYAML implements yaml.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-lazymode-string">
              <h4>LazyMode.String</h4>
              <pre className="code-block">
                <code>func (lm LazyMode) String() string</code>
              </pre>
              <p className="doc-description">String returns the canonical lazy mode name.</p>
            </div>

            <div className="doc-section" id="method-lazymode-toyzmatype">
              <h4>LazyMode.ToYZMAType</h4>
              <pre className="code-block">
                <code>func (lm LazyMode) ToYZMAType() llama.LazyMode</code>
              </pre>
              <p className="doc-description">ToYZMAType converts to the native lazy mode.</p>
            </div>

            <div className="doc-section" id="method-lazymode-unmarshaljson">
              <h4>LazyMode.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (lm *LazyMode) UnmarshalJSON(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalJSON implements json.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-lazymode-unmarshaltext">
              <h4>LazyMode.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (lm *LazyMode) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a known lazy mode.</p>
            </div>

            <div className="doc-section" id="method-lazymode-unmarshalyaml">
              <h4>LazyMode.UnmarshalYAML</h4>
              <pre className="code-block">
                <code>func (lm *LazyMode) UnmarshalYAML(unmarshal func(any) error) error</code>
              </pre>
              <p className="doc-description">UnmarshalYAML implements yaml.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-loadmode-equal">
              <h4>LoadMode.Equal</h4>
              <pre className="code-block">
                <code>func (lm LoadMode) Equal(other LoadMode) bool</code>
              </pre>
              <p className="doc-description">Equal provides support for comparison and testing.</p>
            </div>

            <div className="doc-section" id="method-loadmode-iszero">
              <h4>LoadMode.IsZero</h4>
              <pre className="code-block">
                <code>func (lm LoadMode) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the mode is unset.</p>
            </div>

            <div className="doc-section" id="method-loadmode-marshaljson">
              <h4>LoadMode.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (lm LoadMode) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON implements json.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-loadmode-marshaltext">
              <h4>LoadMode.MarshalText</h4>
              <pre className="code-block">
                <code>func (lm LoadMode) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText provides support for logging and serialization.</p>
            </div>

            <div className="doc-section" id="method-loadmode-marshalyaml">
              <h4>LoadMode.MarshalYAML</h4>
              <pre className="code-block">
                <code>func (lm LoadMode) MarshalYAML() (any, error)</code>
              </pre>
              <p className="doc-description">MarshalYAML implements yaml.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-loadmode-string">
              <h4>LoadMode.String</h4>
              <pre className="code-block">
                <code>func (lm LoadMode) String() string</code>
              </pre>
              <p className="doc-description">String returns the canonical load mode name.</p>
            </div>

            <div className="doc-section" id="method-loadmode-toyzmatype">
              <h4>LoadMode.ToYZMAType</h4>
              <pre className="code-block">
                <code>func (lm LoadMode) ToYZMAType() llama.LoadMode</code>
              </pre>
              <p className="doc-description">ToYZMAType converts to the native load mode.</p>
            </div>

            <div className="doc-section" id="method-loadmode-unmarshaljson">
              <h4>LoadMode.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (lm *LoadMode) UnmarshalJSON(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalJSON implements json.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-loadmode-unmarshaltext">
              <h4>LoadMode.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (lm *LoadMode) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a known load mode.</p>
            </div>

            <div className="doc-section" id="method-loadmode-unmarshalyaml">
              <h4>LoadMode.UnmarshalYAML</h4>
              <pre className="code-block">
                <code>func (lm *LoadMode) UnmarshalYAML(unmarshal func(any) error) error</code>
              </pre>
              <p className="doc-description">UnmarshalYAML implements yaml.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-mediatype-equal">
              <h4>MediaType.Equal</h4>
              <pre className="code-block">
                <code>func (mt MediaType) Equal(other MediaType) bool</code>
              </pre>
              <p className="doc-description">Equal reports whether the values match.</p>
            </div>

            <div className="doc-section" id="method-mediatype-iszero">
              <h4>MediaType.IsZero</h4>
              <pre className="code-block">
                <code>func (mt MediaType) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether there is no media.</p>
            </div>

            <div className="doc-section" id="method-mediatype-marshaljson">
              <h4>MediaType.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (mt MediaType) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON preserves the numeric wire representation.</p>
            </div>

            <div className="doc-section" id="method-mediatype-marshaltext">
              <h4>MediaType.MarshalText</h4>
              <pre className="code-block">
                <code>func (mt MediaType) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText serializes the media name.</p>
            </div>

            <div className="doc-section" id="method-mediatype-marshalyaml">
              <h4>MediaType.MarshalYAML</h4>
              <pre className="code-block">
                <code>func (mt MediaType) MarshalYAML() (any, error)</code>
              </pre>
              <p className="doc-description">MarshalYAML preserves the numeric wire representation.</p>
            </div>

            <div className="doc-section" id="method-mediatype-string">
              <h4>MediaType.String</h4>
              <pre className="code-block">
                <code>func (mt MediaType) String() string</code>
              </pre>
              <p className="doc-description">String returns the media name.</p>
            </div>

            <div className="doc-section" id="method-mediatype-unmarshaljson">
              <h4>MediaType.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (mt *MediaType) UnmarshalJSON(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalJSON validates a numeric wire value.</p>
            </div>

            <div className="doc-section" id="method-mediatype-unmarshaltext">
              <h4>MediaType.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (mt *MediaType) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a registered media name.</p>
            </div>

            <div className="doc-section" id="method-mediatype-unmarshalyaml">
              <h4>MediaType.UnmarshalYAML</h4>
              <pre className="code-block">
                <code>func (mt *MediaType) UnmarshalYAML(unmarshal func(any) error) error</code>
              </pre>
              <p className="doc-description">UnmarshalYAML validates a numeric wire value.</p>
            </div>

            <div className="doc-section" id="method-moeconfig-keepexpertsongpufortopnlayers">
              <h4>MoEConfig.KeepExpertsOnGPUForTopNLayers</h4>
              <pre className="code-block">
                <code>func (m MoEConfig) KeepExpertsOnGPUForTopNLayers() int</code>
              </pre>
            </div>

            <div className="doc-section" id="method-moemode-equal">
              <h4>MoEMode.Equal</h4>
              <pre className="code-block">
                <code>func (mm MoEMode) Equal(mm2 MoEMode) bool</code>
              </pre>
              <p className="doc-description">Equal provides support for the go-cmp package and testing.</p>
            </div>

            <div className="doc-section" id="method-moemode-iszero">
              <h4>MoEMode.IsZero</h4>
              <pre className="code-block">
                <code>func (mm MoEMode) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the MoE mode is unset.</p>
            </div>

            <div className="doc-section" id="method-moemode-marshaltext">
              <h4>MoEMode.MarshalText</h4>
              <pre className="code-block">
                <code>func (mm MoEMode) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText provides support for logging and serialization.</p>
            </div>

            <div className="doc-section" id="method-moemode-string">
              <h4>MoEMode.String</h4>
              <pre className="code-block">
                <code>func (mm MoEMode) String() string</code>
              </pre>
              <p className="doc-description">String returns the name of the MoE mode.</p>
            </div>

            <div className="doc-section" id="method-moemode-unmarshaltext">
              <h4>MoEMode.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (mm *MoEMode) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses serialized text into a known MoEMode.</p>
            </div>

            <div className="doc-section" id="method-model-batchenginesnapshot">
              <h4>Model.BatchEngineSnapshot</h4>
              <pre className="code-block">
                <code>func (m *Model) BatchEngineSnapshot() (BatchEngineSnapshot, bool)</code>
              </pre>
              <p className="doc-description">BatchEngineSnapshot returns the latest generation scheduler snapshot. Models used only for embeddings or reranking do not have a generation batch engine.</p>
            </div>

            <div className="doc-section" id="method-model-chat">
              <h4>Model.Chat</h4>
              <pre className="code-block">
                <code>func (m *Model) Chat(ctx context.Context, d D) (ChatResponse, error)</code>
              </pre>
              <p className="doc-description">Chat performs a chat request and returns the final response. All requests (including vision/audio) use batch processing and can run concurrently based on the NSeqMax config value, which controls parallel sequence processing.</p>
            </div>

            <div className="doc-section" id="method-model-chatstreaming">
              <h4>Model.ChatStreaming</h4>
              <pre className="code-block">
                <code>func (m *Model) ChatStreaming(ctx context.Context, d D) (&lt;-chan ChatResponse, error)</code>
              </pre>
              <p className="doc-description">ChatStreaming performs a chat request and streams the response. All requests (including vision/audio) use batch processing and can run concurrently based on the NSeqMax config value, which controls parallel sequence processing. When stream_options.include_usage is true, the terminal choice is followed by a usage response with an empty Choices slice. Validation failures are returned before a response channel is created. Drain the channel to close or cancel ctx when you stop reading early.</p>
            </div>

            <div className="doc-section" id="method-model-config">
              <h4>Model.Config</h4>
              <pre className="code-block">
                <code>func (m *Model) Config() Config</code>
              </pre>
            </div>

            <div className="doc-section" id="method-model-decision">
              <h4>Model.Decision</h4>
              <pre className="code-block">
                <code>func (m *Model) Decision(ctx context.Context, req DecisionRequest) (_ DecisionResponse, err error)</code>
              </pre>
              <p className="doc-description">Decision evaluates a set of decision questions against shared state.</p>
            </div>

            <div className="doc-section" id="method-model-embeddings">
              <h4>Model.Embeddings</h4>
              <pre className="code-block">
                <code>func (m *Model) Embeddings(ctx context.Context, d D) (response EmbedReponse, err error)</code>
              </pre>
              <p className="doc-description">Embeddings embeds one string or a nonempty array of strings in input. Set truncate to discard excess content from the right (default) or set truncate_direction to "left" to discard it from the beginning. Set dimensions to a positive integer to select a vector prefix before normalization.</p>
            </div>

            <div className="doc-section" id="method-model-imcsessions">
              <h4>Model.IMCSessions</h4>
              <pre className="code-block">
                <code>func (m *Model) IMCSessions() []IMCSessionDetail</code>
              </pre>
              <p className="doc-description">IMCSessions returns the current state of the model's allocated IMC cache entries. It does not retain history or expose the cached content.</p>
            </div>

            <div className="doc-section" id="method-model-imcsystemcaches">
              <h4>Model.IMCSystemCaches</h4>
              <pre className="code-block">
                <code>func (m *Model) IMCSystemCaches() []IMCSystemCacheDetail</code>
              </pre>
              <p className="doc-description">IMCSystemCaches returns every entry in the immutable System preload pool.</p>
            </div>

            <div className="doc-section" id="method-model-inputcapabilities">
              <h4>Model.InputCapabilities</h4>
              <pre className="code-block">
                <code>func (m *Model) InputCapabilities() InputCapabilities</code>
              </pre>
              <p className="doc-description">InputCapabilities returns cached runtime input capabilities. Native output capabilities do not imply that Kronk implements those output pipelines.</p>
            </div>

            <div className="doc-section" id="method-model-modelinfo">
              <h4>Model.ModelInfo</h4>
              <pre className="code-block">
                <code>func (m *Model) ModelInfo() ModelInfo</code>
              </pre>
            </div>

            <div className="doc-section" id="method-model-ready">
              <h4>Model.Ready</h4>
              <pre className="code-block">
                <code>func (m *Model) Ready() bool</code>
              </pre>
              <p className="doc-description">Ready reports whether the model can accept inference requests. A busy engine remains ready. Unload or a terminal engine failure closes admission.</p>
            </div>

            <div className="doc-section" id="method-model-rerank">
              <h4>Model.Rerank</h4>
              <pre className="code-block">
                <code>func (m *Model) Rerank(ctx context.Context, d D) (response RerankResponse, err error)</code>
              </pre>
              <p className="doc-description">Rerank performs reranking for a query against multiple documents. It scores each document's relevance to the query and returns results sorted by relevance score (highest first).</p>
              <p className="doc-description">Supported options in d: - query (string): the query to rank documents against (required) - documents ([]string): the documents to rank (required) - top_n (int): return only the top N results (optional, default: all) - return_documents (bool): include document text in results (default: false)</p>
              <p className="doc-description">Documents share sequence batches with other requests on the same model.</p>
            </div>

            <div className="doc-section" id="method-model-speech">
              <h4>Model.Speech</h4>
              <pre className="code-block">
                <code>func (m *Model) Speech(ctx context.Context, req SpeechRequest) (SpeechResponse, error)</code>
              </pre>
              <p className="doc-description">Speech generates one complete utterance. Calls may overlap across NSeqMax slots; native inference is serialized. Cancellation is checked between native steps and after vocoding, and returns only after sequence cleanup completes.</p>
            </div>

            <div className="doc-section" id="method-model-tokenize">
              <h4>Model.Tokenize</h4>
              <pre className="code-block">
                <code>func (m *Model) Tokenize(ctx context.Context, d D) (TokenizeResponse, error)</code>
              </pre>
              <p className="doc-description">Tokenize returns the token count for a text input.</p>
              <p className="doc-description">Supported options in d: - input (string): the text to tokenize (required) - apply_template (bool): if true, wrap input as a user message and apply the model's chat template before tokenizing (default: false) - add_generation_prompt (bool): when apply_template is true, controls whether the assistant role prefix is appended (model default, otherwise true)</p>
              <p className="doc-description">Templated counts use Chat's configured template arguments, thinking and reasoning effort for a single user message. Raw counts ignore the prefix flag.</p>
            </div>

            <div className="doc-section" id="method-model-unload">
              <h4>Model.Unload</h4>
              <pre className="code-block">
                <code>func (m *Model) Unload(ctx context.Context) error</code>
              </pre>
            </div>

            <div className="doc-section" id="method-modelinfo-string">
              <h4>ModelInfo.String</h4>
              <pre className="code-block">
                <code>func (mi ModelInfo) String() string</code>
              </pre>
            </div>

            <div className="doc-section" id="method-numastrategy-equal">
              <h4>NUMAStrategy.Equal</h4>
              <pre className="code-block">
                <code>func (ns NUMAStrategy) Equal(other NUMAStrategy) bool</code>
              </pre>
              <p className="doc-description">Equal reports whether the values match.</p>
            </div>

            <div className="doc-section" id="method-numastrategy-iszero">
              <h4>NUMAStrategy.IsZero</h4>
              <pre className="code-block">
                <code>func (ns NUMAStrategy) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether NUMA is disabled.</p>
            </div>

            <div className="doc-section" id="method-numastrategy-marshaltext">
              <h4>NUMAStrategy.MarshalText</h4>
              <pre className="code-block">
                <code>func (ns NUMAStrategy) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText serializes the strategy name.</p>
            </div>

            <div className="doc-section" id="method-numastrategy-string">
              <h4>NUMAStrategy.String</h4>
              <pre className="code-block">
                <code>func (ns NUMAStrategy) String() string</code>
              </pre>
              <p className="doc-description">String returns the strategy name, empty when disabled.</p>
            </div>

            <div className="doc-section" id="method-numastrategy-unmarshaltext">
              <h4>NUMAStrategy.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (ns *NUMAStrategy) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a registered strategy.</p>
            </div>

            <div className="doc-section" id="method-params-string">
              <h4>Params.String</h4>
              <pre className="code-block">
                <code>func (p Params) String() string</code>
              </pre>
              <p className="doc-description">String returns a string representation of all resolved Params values in the format key[value]\nkey[value]\n ... Grammar contents are intentionally redacted; only whether a grammar is active is reported.</p>
            </div>

            <div className="doc-section" id="method-responsemessage-marshaljson">
              <h4>ResponseMessage.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (m ResponseMessage) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON emits incremental and completed tool calls through the same OpenAI-compatible tool_calls wire field.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-equal">
              <h4>RopeScalingType.Equal</h4>
              <pre className="code-block">
                <code>func (rst RopeScalingType) Equal(other RopeScalingType) bool</code>
              </pre>
              <p className="doc-description">Equal provides support for comparison and testing.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-iszero">
              <h4>RopeScalingType.IsZero</h4>
              <pre className="code-block">
                <code>func (rst RopeScalingType) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the scaling mode is unset.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-marshaljson">
              <h4>RopeScalingType.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (rst RopeScalingType) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON implements json.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-marshaltext">
              <h4>RopeScalingType.MarshalText</h4>
              <pre className="code-block">
                <code>func (rst RopeScalingType) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText provides support for logging and serialization.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-marshalyaml">
              <h4>RopeScalingType.MarshalYAML</h4>
              <pre className="code-block">
                <code>func (rst RopeScalingType) MarshalYAML() (any, error)</code>
              </pre>
              <p className="doc-description">MarshalYAML implements yaml.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-string">
              <h4>RopeScalingType.String</h4>
              <pre className="code-block">
                <code>func (rst RopeScalingType) String() string</code>
              </pre>
              <p className="doc-description">String returns the canonical scaling name.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-toyzmatype">
              <h4>RopeScalingType.ToYZMAType</h4>
              <pre className="code-block">
                <code>func (rst RopeScalingType) ToYZMAType() llama.RopeScalingType</code>
              </pre>
              <p className="doc-description">ToYZMAType converts to the native scaling mode.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-unmarshaljson">
              <h4>RopeScalingType.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (rst *RopeScalingType) UnmarshalJSON(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalJSON implements json.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-unmarshaltext">
              <h4>RopeScalingType.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (rst *RopeScalingType) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a known scaling mode.</p>
            </div>

            <div className="doc-section" id="method-ropescalingtype-unmarshalyaml">
              <h4>RopeScalingType.UnmarshalYAML</h4>
              <pre className="code-block">
                <code>func (rst *RopeScalingType) UnmarshalYAML(unmarshal func(any) error) error</code>
              </pre>
              <p className="doc-description">UnmarshalYAML implements yaml.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-splitmode-equal">
              <h4>SplitMode.Equal</h4>
              <pre className="code-block">
                <code>func (sm SplitMode) Equal(other SplitMode) bool</code>
              </pre>
              <p className="doc-description">Equal provides support for comparison and testing.</p>
            </div>

            <div className="doc-section" id="method-splitmode-iszero">
              <h4>SplitMode.IsZero</h4>
              <pre className="code-block">
                <code>func (sm SplitMode) IsZero() bool</code>
              </pre>
              <p className="doc-description">IsZero reports whether the mode is unset.</p>
            </div>

            <div className="doc-section" id="method-splitmode-marshaljson">
              <h4>SplitMode.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (sm SplitMode) MarshalJSON() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalJSON implements json.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-splitmode-marshaltext">
              <h4>SplitMode.MarshalText</h4>
              <pre className="code-block">
                <code>func (sm SplitMode) MarshalText() ([]byte, error)</code>
              </pre>
              <p className="doc-description">MarshalText provides support for logging and serialization.</p>
            </div>

            <div className="doc-section" id="method-splitmode-marshalyaml">
              <h4>SplitMode.MarshalYAML</h4>
              <pre className="code-block">
                <code>func (sm SplitMode) MarshalYAML() (any, error)</code>
              </pre>
              <p className="doc-description">MarshalYAML implements yaml.Marshaler.</p>
            </div>

            <div className="doc-section" id="method-splitmode-string">
              <h4>SplitMode.String</h4>
              <pre className="code-block">
                <code>func (sm SplitMode) String() string</code>
              </pre>
              <p className="doc-description">String returns the canonical split mode name.</p>
            </div>

            <div className="doc-section" id="method-splitmode-toyzmatype">
              <h4>SplitMode.ToYZMAType</h4>
              <pre className="code-block">
                <code>func (sm SplitMode) ToYZMAType() llama.SplitMode</code>
              </pre>
              <p className="doc-description">ToYZMAType converts to the native split mode.</p>
            </div>

            <div className="doc-section" id="method-splitmode-unmarshaljson">
              <h4>SplitMode.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (sm *SplitMode) UnmarshalJSON(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalJSON implements json.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-splitmode-unmarshaltext">
              <h4>SplitMode.UnmarshalText</h4>
              <pre className="code-block">
                <code>func (sm *SplitMode) UnmarshalText(data []byte) error</code>
              </pre>
              <p className="doc-description">UnmarshalText parses a known split mode.</p>
            </div>

            <div className="doc-section" id="method-splitmode-unmarshalyaml">
              <h4>SplitMode.UnmarshalYAML</h4>
              <pre className="code-block">
                <code>func (sm *SplitMode) UnmarshalYAML(unmarshal func(any) error) error</code>
              </pre>
              <p className="doc-description">UnmarshalYAML implements yaml.Unmarshaler.</p>
            </div>

            <div className="doc-section" id="method-streamingresponselogger-capture">
              <h4>StreamingResponseLogger.Capture</h4>
              <pre className="code-block">
                <code>func (l *StreamingResponseLogger) Capture(resp ChatResponse)</code>
              </pre>
              <p className="doc-description">Capture captures data from a streaming response. Call this for each response before forwarding it. It only captures from the final response (when FinishReason is set).</p>
            </div>

            <div className="doc-section" id="method-streamingresponselogger-string">
              <h4>StreamingResponseLogger.String</h4>
              <pre className="code-block">
                <code>func (l *StreamingResponseLogger) String() string</code>
              </pre>
              <p className="doc-description">String returns a formatted string for logging.</p>
            </div>

            <div className="doc-section" id="method-toolcallarguments-marshaljson">
              <h4>ToolCallArguments.MarshalJSON</h4>
              <pre className="code-block">
                <code>func (a ToolCallArguments) MarshalJSON() ([]byte, error)</code>
              </pre>
            </div>

            <div className="doc-section" id="method-toolcallarguments-unmarshaljson">
              <h4>ToolCallArguments.UnmarshalJSON</h4>
              <pre className="code-block">
                <code>func (a *ToolCallArguments) UnmarshalJSON(data []byte) error</code>
              </pre>
            </div>
          </div>

          <div className="card" id="constants">
            <h3>Constants</h3>

            <div className="doc-section" id="const-objectchatunknown">
              <h4>ObjectChatUnknown</h4>
              <pre className="code-block">
                <code>{`const (
	ObjectChatUnknown   = "chat.unknown"
	ObjectChatText      = "chat.completion.chunk"
	ObjectChatTextFinal = "chat.completion"
	ObjectChatMedia     = "chat.media"
)`}</code>
              </pre>
              <p className="doc-description">Objects represent the different types of data that is being processed.</p>
            </div>

            <div className="doc-section" id="const-roleuser">
              <h4>RoleUser</h4>
              <pre className="code-block">
                <code>{`const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleSystem    = "system"
	RoleTool      = "tool"
)`}</code>
              </pre>
              <p className="doc-description">Roles represent the different roles that can be used in a chat.</p>
            </div>

            <div className="doc-section" id="const-finishreasonstop">
              <h4>FinishReasonStop</h4>
              <pre className="code-block">
                <code>{`const (
	FinishReasonStop   = "stop"
	FinishReasonLength = "length"
	FinishReasonTool   = "tool_calls"
	FinishReasonError  = "error"
)`}</code>
              </pre>
              <p className="doc-description">FinishReasons represent the different reasons a response can be finished.</p>
            </div>

            <div className="doc-section" id="const-defadaptivepdecay">
              <h4>DefAdaptivePDecay</h4>
              <pre className="code-block">
                <code>{`const (
	// DefAdaptivePDecay controls how quickly the Adaptive-P sampler adjusts.
	DefAdaptivePDecay = 0.0

	// DefAdaptivePTarget is the target probability threshold for Adaptive-P
	// sampling. When > 0, enables adaptive sampling that dynamically adjusts
	// based on the probability distribution to prevent predictable patterns.
	DefAdaptivePTarget = 0.0

	// DefDryAllowedLen is the minimum n-gram length before DRY applies.
	DefDryAllowedLen = 2

	// DefDryBase is the base for exponential penalty growth in DRY.
	DefDryBase = 1.75

	// DefDryMultiplier controls the DRY (Don't Repeat Yourself) sampler which penalizes
	// n-gram pattern repetition. 0.8 - Light repetition penalty,
	// 1.0–1.5 - Moderate (typical starting point), 2.0–3.0 - Aggressive.
	// Default is 0.0 (disabled) to match Ollama and maximize tool calling stability.
	DefDryMultiplier = 0.0

	// DefDryPenaltyLast limits how many recent tokens DRY considers. A value
	// of -1 uses the full context.
	DefDryPenaltyLast = -1

	// DefEnableThinking leaves the choice to the chat template.
	DefEnableThinking = ""

	// DefFrequencyPenalty penalizes tokens proportionally to how often they have
	// appeared in the output. Higher values more strongly discourage frequent
	// repetition. Default is 0.0 (disabled).
	DefFrequencyPenalty float32 = 0.0

	// DefIncludeUsage determines whether to include token usage information in
	// streaming responses.
	DefIncludeUsage = false

	// DefLogprobs determines whether to return log probabilities of output tokens.
	// When enabled, the response includes probability data for each generated token.
	DefLogprobs = false

	// DefMaxTokens exists for backward compatibility. When max_tokens is
	// not specified in a request, adjustParams defaults to the model's
	// context window size.
	DefMaxTokens = 4096

	// DefMaxTopLogprobs defines the number of maximum logprobs to use.
	DefMaxTopLogprobs = 5

	// DefMinP is a dynamic sampling threshold that helps balance the coherence
	// (quality) and diversity (creativity) of the generated text.
	DefMinP = 0.0

	// DefPresencePenalty applies a flat penalty to any token that has already
	// appeared in the output, regardless of frequency. Higher values encourage
	// the model to introduce new topics. Default is 0.0 (disabled).
	DefPresencePenalty float32 = 0.0

	// DefRepeatLastN specifies how many recent tokens to consider when applying the
	// repetition penalty. A larger value considers more context but may be slower.
	DefRepeatLastN = 64

	// DefRepeatPenalty applies a penalty to tokens that have already appeared in the
	// output, reducing repetitive text. A value of 1.0 means no penalty. Values
	// above 1.0 reduce repetition (e.g., 1.1 is a mild penalty, 1.5 is strong).
	// Default is 1.0 (disabled) because even mild penalties suppress structural
	// JSON tokens like { in tool call formats (e.g., Gemma's call:func{{...}}),
	// causing the model to substitute [ for { and producing invalid arguments.
	DefRepeatPenalty = 1.0

	// DefTemp controls the randomness of the output. It rescales the probability
	// distribution of possible next tokens.
	DefTemp = 1.0

	// DefTopK limits the pool of possible next tokens to the K number of most
	// probable tokens.
	DefTopK int32 = 20

	// DefTopLogprobs specifies how many of the most likely tokens to return at each
	// position, along with their log probabilities. Requests are clamped to 0–5.
	DefTopLogprobs = 0

	// DefTopP, also known as nucleus sampling, works differently than top_k by
	// selecting a dynamic pool of tokens whose cumulative probability exceeds a
	// threshold P. Instead of a fixed number of tokens (K), it selects the minimum
	// number of most probable tokens required to reach the cumulative probability P.
	DefTopP = 0.95

	// DefXtcMinKeep is the minimum tokens to keep after XTC culling.
	DefXtcMinKeep = 1

	// DefXtcProbability controls XTC (eXtreme Token Culling) which randomly removes
	// tokens close to top probability. Must be > 0 to activate.
	DefXtcProbability = 0.0

	// DefXtcThreshold is the probability threshold for XTC culling.
	DefXtcThreshold = 0.1
)`}</code>
              </pre>
            </div>

            <div className="doc-section" id="const-thinkingenabled">
              <h4>ThinkingEnabled</h4>
              <pre className="code-block">
                <code>{`const (
	// The model will perform thinking. This is the default setting.
	ThinkingEnabled = "true"

	// The model will not perform thinking.
	ThinkingDisabled = "false"
)`}</code>
              </pre>
            </div>

            <div className="doc-section" id="const-reasoningeffortnone">
              <h4>ReasoningEffortNone</h4>
              <pre className="code-block">
                <code>{`const (
	// The model does not perform reasoning This setting is fastest and lowest
	// cost, ideal for latency-sensitive tasks that do not require complex logic,
	// such as simple translation or data reformatting.
	ReasoningEffortNone = "none"

	// GPT: A very low amount of internal reasoning, optimized for throughput
	// and speed.
	ReasoningEffortMinimal = "minimal"

	// GPT: Light reasoning that favors speed and lower token usage, suitable
	// for triage or short answers.
	ReasoningEffortLow = "low"

	// GPT: The default setting, providing a balance between speed and reasoning
	// accuracy. This is a good general-purpose choice for most tasks like
	// content drafting or standard Q&A.
	ReasoningEffortMedium = "medium"

	// GPT: Extensive reasoning for complex, multi-step problems. This setting
	// leads to the most thorough and accurate analysis but increases latency
	// and cost due to a larger number of internal reasoning tokens used.
	ReasoningEffortHigh = "high"
)`}</code>
              </pre>
            </div>

            <div className="doc-section" id="const-defaultprefillbatchsize">
              <h4>DefaultPrefillBatchSize</h4>
              <pre className="code-block">
                <code>{`const DefaultPrefillBatchSize = int(vram.DefaultNUBatch)`}</code>
              </pre>
              <p className="doc-description">DefaultPrefillBatchSize is the prompt-token capacity used when prefill batch size is not explicitly configured.</p>
            </div>

            <div className="doc-section" id="const-defaultqueuedepth">
              <h4>DefaultQueueDepth</h4>
              <pre className="code-block">
                <code>{`const DefaultQueueDepth = 2`}</code>
              </pre>
              <p className="doc-description">DefaultQueueDepth is the number of admitted request layers used when queue depth is not explicitly configured.</p>
            </div>

            <div className="doc-section" id="const-expertsallongpu">
              <h4>ExpertsAllOnGPU</h4>
              <pre className="code-block">
                <code>{`const ExpertsAllOnGPU = int64(math.MaxInt32)`}</code>
              </pre>
              <p className="doc-description">ExpertsAllOnGPU is the sentinel value used for vram.Config.ExpertLayersOnGPU to request that every routed-expert layer be charged against GPU VRAM. The vram package treats any value greater than or equal to the model's block count as "all layers on GPU", so a large constant works regardless of model depth and avoids a metadata round-trip just to discover it.</p>
            </div>
          </div>

          <div className="card" id="variables">
            <h3>Variables</h3>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// IMCSessionStateActive means a request holds the entry's reservation. IMCSessionStateActive = newIMCSessionState("active") // IMCSessionStateIdle means the entry contains a reusable snapshot. IMCSessionStateIdle = newIMCSessionState("idle") // IMCSessionStateEmpty means the entry has no snapshot. IMCSessionStateEmpty = newIMCSessionState("empty")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// GGMLTypeAuto uses the native default. GGMLTypeAuto = newGGMLType("auto") // GGMLTypeF32 uses 32-bit floating point. GGMLTypeF32 = newGGMLType("f32") // GGMLTypeF16 uses 16-bit floating point. GGMLTypeF16 = newGGMLType("f16") // GGMLTypeF8E4M3 uses 8-bit floating point with four exponent and three // mantissa bits. Model and backend support is required; this is not Q8_0. GGMLTypeF8E4M3 = newGGMLType("f8_e4m3") // GGMLTypeQ4_0 uses 4-bit quantization (type 0). GGMLTypeQ4_0 = newGGMLType("q4_0") // GGMLTypeQ4_1 uses 4-bit quantization (type 1). GGMLTypeQ4_1 = newGGMLType("q4_1") // GGMLTypeQ5_0 uses 5-bit quantization (type 0). GGMLTypeQ5_0 = newGGMLType("q5_0") // GGMLTypeQ5_1 uses 5-bit quantization (type 1). GGMLTypeQ5_1 = newGGMLType("q5_1") // GGMLTypeQ8_0 uses 8-bit quantization. GGMLTypeQ8_0 = newGGMLType("q8_0") // GGMLTypeBF16 uses brain floating point 16-bit. GGMLTypeBF16 = newGGMLType("bf16")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// FlashAttentionEnabled forces Flash Attention on. FlashAttentionEnabled = newFlashAttentionType("enabled") // FlashAttentionDisabled forces Flash Attention off. FlashAttentionDisabled = newFlashAttentionType("disabled") // FlashAttentionAuto lets llama.cpp decide. FlashAttentionAuto = newFlashAttentionType("auto")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// KVCachePartitioned reserves a context-window-sized partition per slot. KVCachePartitioned = newKVCacheMode("partitioned") // KVCacheShared shares aggregate capacity while Kronk limits each request. KVCacheShared = newKVCacheMode("shared")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// ActivationTypeBF16 requests BF16 where supported, with F32 fallback. ActivationTypeBF16 = newActivationType("bf16") // ActivationTypeF32 keeps activations in full precision. ActivationTypeF32 = newActivationType("f32")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// LazyModeAuto enables lazy reading for eligible tensors larger than 4 GiB // when all selected devices support mmap. LazyModeAuto = newLazyMode("auto") // LazyModeOff reads eligible tensors up front like ordinary weights. LazyModeOff = newLazyMode("off") // LazyModeOn requests lazy reading regardless of eligible tensor size. LazyModeOn = newLazyMode("on")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// LoadModeAuto uses mmap when every selected device supports it. LoadModeAuto = newLoadMode("auto") // LoadModeMMap forces memory mapped weights. LoadModeMMap = newLoadMode("mmap") // LoadModeNone loads without mmap, mlock, or direct I/O. LoadModeNone = newLoadMode("none") // LoadModeMLock requests resident pages without forcing mmap. LoadModeMLock = newLoadMode("mlock") // LoadModeDirectIO bypasses the page cache where supported. LoadModeDirectIO = newLoadMode("direct-io") // LoadModeMMapMLock combines mmap and resident pages. LoadModeMMapMLock = newLoadMode("mmap+mlock")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// SplitModeNone uses a single GPU. SplitModeNone = newSplitMode("none") // SplitModeLayer splits layers and KV across GPUs. SplitModeLayer = newSplitMode("layer") // SplitModeRow uses legacy row-split parallelism. SplitModeRow = newSplitMode("row") // SplitModeTensor uses tensor parallelism. SplitModeTensor = newSplitMode("tensor")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// RopeScalingNone leaves native scaling defaults unchanged. RopeScalingNone = newRopeScalingType("none") // RopeScalingLinear uses linear interpolation scaling. RopeScalingLinear = newRopeScalingType("linear") // RopeScalingYaRN uses YaRN scaling. RopeScalingYaRN = newRopeScalingType("yarn")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// DecisionProtocolOpenJEV identifies the OpenJEV letter-readout protocol. DecisionProtocolOpenJEV = newDecisionProtocol("openjev")</p>
              <p className="doc-description">// DecisionProtocolJevStyle identifies the macjev-render-v1 protocol. DecisionProtocolJevStyle = newDecisionProtocol("jev-style")</p>
              <p className="doc-description">// DecisionProtocolLaya identifies the Laya and Julia marker-embedding protocol. DecisionProtocolLaya = newDecisionProtocol("laya")</p>
              <p className="doc-description">// DecisionProtocolLev identifies the Lev label-readout protocol. DecisionProtocolLev = newDecisionProtocol("lev")</p>
              <p className="doc-description">// DecisionProtocolKev identifies the Kev pointer-head protocol. DecisionProtocolKev = newDecisionProtocol("kev")</p>
              <p className="doc-description">// DecisionProtocolNimble identifies the Nimble label-readout protocol. DecisionProtocolNimble = newDecisionProtocol("nimble")</p>
              <p className="doc-description">// DecisionProtocolClef identifies the Clef joint-head protocol. DecisionProtocolClef = newDecisionProtocol("clef")</p>
              <p className="doc-description">// DecisionProtocolClefOmni identifies the Cloudflare Clef-omni joint-head protocol. DecisionProtocolClefOmni = newDecisionProtocol("cloudflare-clef-omni")</p>
              <p className="doc-description">// DecisionProtocolPplxDecider identifies the Perplexity label-readout protocol. DecisionProtocolPplxDecider = newDecisionProtocol("pplx-decider")</p>
              <p className="doc-description">// DecisionProtocolGraniteSwitch identifies the Granite Switch label-readout protocol. DecisionProtocolGraniteSwitch = newDecisionProtocol("granite-switch")</p>
              <p className="doc-description">// DecisionProtocolH2OLightning identifies the H2O Lightning label-readout protocol. DecisionProtocolH2OLightning = newDecisionProtocol("h2o-lightning")</p>
              <p className="doc-description">// DecisionProtocolNvidiaNemotronDecision identifies NVIDIA's masked decision protocol. DecisionProtocolNvidiaNemotronDecision = newDecisionProtocol("nvidia-nemotron-decision")</p>
              <p className="doc-description">// DecisionProtocolLfm2D1 identifies the LFM2 grouped-label protocol. DecisionProtocolLfm2D1 = newDecisionProtocol("lfm2-d1")</p>
              <p className="doc-description">// DecisionProtocolLfm2D1Omni identifies the LFM2 whole-prompt embedding-readout protocol. DecisionProtocolLfm2D1Omni = newDecisionProtocol("lfm2-d1-omni")</p>
              <p className="doc-description">// DecisionProtocolLfm3D1 identifies the LFM3 whole-prompt grouped-label protocol. DecisionProtocolLfm3D1 = newDecisionProtocol("lfm3-d1")</p>
              <p className="doc-description">// DecisionProtocolLfm3D1Omni identifies the LFM3 multimodal grouped-label protocol. DecisionProtocolLfm3D1Omni = newDecisionProtocol("lfm3-d1-omni")</p>
              <p className="doc-description">// DecisionProtocolVllmDecision2 identifies the single-question decision-head protocol. DecisionProtocolVllmDecision2 = newDecisionProtocol("vllm-decision2")</p>
              <p className="doc-description">// DecisionProtocolVllmD3 identifies the non-causal whole-prompt label protocol. DecisionProtocolVllmD3 = newDecisionProtocol("vllm-d3")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// MoEModeAuto uses catalog defaults. MoEModeAuto = newMoEMode("auto")</p>
              <p className="doc-description">// MoEModeExpertsCPU places all routed expert tensors on CPU. // Recommended for VRAM-constrained setups. MoEModeExpertsCPU = newMoEMode("experts_cpu")</p>
              <p className="doc-description">// MoEModeExpertsGPU keeps all expert tensors on GPU. // Requires sufficient VRAM for the full model. MoEModeExpertsGPU = newMoEMode("experts_gpu")</p>
              <p className="doc-description">// MoEModeKeepTopN keeps routed experts on GPU for the top N layers. // All other expert layers go to CPU. MoEModeKeepTopN = newMoEMode("keep_top_n")</p>
              <p className="doc-description">// MoEModeCustom defers to TensorBuftOverrides for expert placement. MoEModeCustom = newMoEMode("custom")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// SpeculationAuto prefers a configured classic drafter, then companion or // embedded MTP, then a compatible DFlash2 or DSpark companion. SpeculationAuto = internalspec.ModeAuto // SpeculationDisabled runs target-only generation. SpeculationDisabled = internalspec.ModeDisabled // SpeculationClassic requires a separate draft model. SpeculationClassic = internalspec.ModeClassic // SpeculationMTP requires a companion or embedded MTP implementation. SpeculationMTP = internalspec.ModeMTP // SpeculationDFlash2 requires a compatible DFlash2 companion implementation. SpeculationDFlash2 = internalspec.ModeDFlash2 // SpeculationDSpark requires a compatible DSpark companion implementation. SpeculationDSpark = internalspec.ModeDSpark</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// DecisionQuestionTypeChoice selects one named option. DecisionQuestionTypeChoice = decision.DecisionQuestionTypeChoice // DecisionQuestionTypeScore rates state against ordered levels. DecisionQuestionTypeScore = decision.DecisionQuestionTypeScore // DecisionQuestionTypeNoul returns a calibrated yes probability. DecisionQuestionTypeNoul = decision.DecisionQuestionTypeNoul</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// MediaTypeNone identifies text-only input. MediaTypeNone = newMediaType("none", 0) // MediaTypeVision identifies visual input. MediaTypeVision = newMediaType("vision", 1) // MediaTypeAudio identifies audio input. MediaTypeAudio = newMediaType("audio", 2)</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// NUMADisabled disables NUMA placement. NUMADisabled = newNUMAStrategy("") // NUMADistribute distributes work across nodes. NUMADistribute = newNUMAStrategy("distribute") // NUMAIsolate restricts work to one node. NUMAIsolate = newNUMAStrategy("isolate") // NUMANumactl uses the numactl configuration. NUMANumactl = newNUMAStrategy("numactl") // NUMAMirror mirrors work across nodes. NUMAMirror = newNUMAStrategy("mirror")</p>
            </div>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">// ChannelNone identifies a structural marker, counted but not surfaced. ChannelNone = newChannel("none", 0) // ChannelReasoning identifies reasoning_content deltas. ChannelReasoning = newChannel("reasoning", 1) // ChannelAnswer identifies content deltas. ChannelAnswer = newChannel("answer", 2) // ChannelTool identifies content accumulated for ToolCall parsing. ChannelTool = newChannel("tool", 3)</p>
            </div>

            <div className="doc-section" id="var-errartifactsizemismatch">
              <h4>ErrArtifactSizeMismatch</h4>
              <pre className="code-block">
                <code>{`var ErrArtifactSizeMismatch = errors.New("model artifact size mismatch; wait for any active pull to finish or run \`kronk model pull\` again")`}</code>
              </pre>
              <p className="doc-description">ErrArtifactSizeMismatch indicates an incomplete or invalid model artifact.</p>
            </div>

            <div className="doc-section" id="var-errdecisionbudget">
              <h4>ErrDecisionBudget</h4>
              <pre className="code-block">
                <code>{`var ErrDecisionBudget = decision.ErrDecisionBudget`}</code>
              </pre>
              <p className="doc-description">ErrDecisionBudget indicates that a rendered decision input exceeds its token budget. Laya/Julia trims question and option text before this check.</p>
            </div>

            <div className="doc-section" id="var-errdecisionrequest">
              <h4>ErrDecisionRequest</h4>
              <pre className="code-block">
                <code>{`var ErrDecisionRequest = decision.ErrDecisionRequest`}</code>
              </pre>
              <p className="doc-description">ErrDecisionRequest indicates that a decision request is invalid.</p>
            </div>

            <div className="doc-section" id="var-errfileinputsunsupported">
              <h4>ErrFileInputsUnsupported</h4>
              <pre className="code-block">
                <code>{`var ErrFileInputsUnsupported = errors.New("file inputs are not currently supported")`}</code>
              </pre>
              <p className="doc-description">ErrFileInputsUnsupported indicates file content parts are not supported.</p>
            </div>

            <div className="doc-section" id="var-errinvalidrequest">
              <h4>ErrInvalidRequest</h4>
              <pre className="code-block">
                <code>{`var ErrInvalidRequest = errors.New("validate-document: invalid request")`}</code>
              </pre>
              <p className="doc-description">ErrInvalidRequest indicates that a model request contains an invalid or unsupported field value.</p>
            </div>

            <div className="doc-section" id="var-errmessagesinvalid">
              <h4>ErrMessagesInvalid</h4>
              <pre className="code-block">
                <code>{`var ErrMessagesInvalid = errors.New("validate-document: messages is not a slice of documents")`}</code>
              </pre>
              <p className="doc-description">ErrMessagesInvalid indicates that a chat request's messages field has an invalid type.</p>
            </div>

            <div className="doc-section" id="var-errmessagesmissing">
              <h4>ErrMessagesMissing</h4>
              <pre className="code-block">
                <code>{`var ErrMessagesMissing = errors.New("validate-document: no messages found in request")`}</code>
              </pre>
              <p className="doc-description">ErrMessagesMissing indicates that a chat request has no messages field.</p>
            </div>

            <div className="doc-section" id="var-errspeechlimit">
              <h4>ErrSpeechLimit</h4>
              <pre className="code-block">
                <code>{`var ErrSpeechLimit = errors.New("speech frame limit reached")`}</code>
              </pre>
              <p className="doc-description">ErrSpeechLimit indicates that speech did not reach EOS within MaxFrames. No partial audio is returned.</p>
            </div>

            <div className="doc-section" id="var-errspeechunsupported">
              <h4>ErrSpeechUnsupported</h4>
              <pre className="code-block">
                <code>{`var ErrSpeechUnsupported = errors.New("speech generation is not supported")`}</code>
              </pre>
              <p className="doc-description">ErrSpeechUnsupported indicates that a detected speech model cannot be served by the current SDK/native runtime or is missing its required decoder.</p>
            </div>
          </div>
        </div>

        <nav className="doc-sidebar">
          <div className="doc-sidebar-content">
            <div className="doc-index-section">
              <a href="#functions" className="doc-index-header">Functions</a>
              <ul>
                <li><a href="#func-addparams">AddParams</a></li>
                <li><a href="#func-companionmemory">CompanionMemory</a></li>
                <li><a href="#func-inityzmaworkarounds">InitYzmaWorkarounds</a></li>
                <li><a href="#func-recurrentstatecopies">RecurrentStateCopies</a></li>
                <li><a href="#func-registerparser">RegisterParser</a></li>
                <li><a href="#func-speculativecontextcount">SpeculativeContextCount</a></li>
                <li><a href="#func-validatechatrequest">ValidateChatRequest</a></li>
                <li><a href="#func-validatemessages">ValidateMessages</a></li>
                <li><a href="#func-newgrammarsampler">NewGrammarSampler</a></li>
                <li><a href="#func-parseactivationtype">ParseActivationType</a></li>
                <li><a href="#func-verifyartifact">VerifyArtifact</a></li>
                <li><a href="#func-verifyartifactwithlogger">VerifyArtifactWithLogger</a></li>
                <li><a href="#func-parsechannel">ParseChannel</a></li>
                <li><a href="#func-resolvecompanionconfig">ResolveCompanionConfig</a></li>
                <li><a href="#func-resolvespeechconfig">ResolveSpeechConfig</a></li>
                <li><a href="#func-parsedecisionprotocol">ParseDecisionProtocol</a></li>
                <li><a href="#func-parsedecisionquestiontype">ParseDecisionQuestionType</a></li>
                <li><a href="#func-parseflashattentiontype">ParseFlashAttentionType</a></li>
                <li><a href="#func-parseggmltype">ParseGGMLType</a></li>
                <li><a href="#func-parseimcsessionstate">ParseIMCSessionState</a></li>
                <li><a href="#func-parsekvcachemode">ParseKVCacheMode</a></li>
                <li><a href="#func-parselazymode">ParseLazyMode</a></li>
                <li><a href="#func-parseloadmode">ParseLoadMode</a></li>
                <li><a href="#func-parsemediatype">ParseMediaType</a></li>
                <li><a href="#func-parsemoemode">ParseMoEMode</a></li>
                <li><a href="#func-parsenumastrategy">ParseNUMAStrategy</a></li>
                <li><a href="#func-parseropescalingtype">ParseRopeScalingType</a></li>
                <li><a href="#func-parsespeculationmode">ParseSpeculationMode</a></li>
                <li><a href="#func-parsesplitmode">ParseSplitMode</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#types" className="doc-index-header">Types</a>
              <ul>
                <li><a href="#type-activationtype">ActivationType</a></li>
                <li><a href="#type-adapterconfig">AdapterConfig</a></li>
                <li><a href="#type-artifactdigest">ArtifactDigest</a></li>
                <li><a href="#type-artifactintegrity">ArtifactIntegrity</a></li>
                <li><a href="#type-artifactverification">ArtifactVerification</a></li>
                <li><a href="#type-artifactverificationrecorder">ArtifactVerificationRecorder</a></li>
                <li><a href="#type-batchcompletedrequest">BatchCompletedRequest</a></li>
                <li><a href="#type-batchenginesnapshot">BatchEngineSnapshot</a></li>
                <li><a href="#type-batchgenerationcontribution">BatchGenerationContribution</a></li>
                <li><a href="#type-batchrequestperformance">BatchRequestPerformance</a></li>
                <li><a href="#type-batchslotsnapshot">BatchSlotSnapshot</a></li>
                <li><a href="#type-channel">Channel</a></li>
                <li><a href="#type-chatresponse">ChatResponse</a></li>
                <li><a href="#type-choice">Choice</a></li>
                <li><a href="#type-completiontokensdetails">CompletionTokensDetails</a></li>
                <li><a href="#type-config">Config</a></li>
                <li><a href="#type-contentlogprob">ContentLogprob</a></li>
                <li><a href="#type-d">D</a></li>
                <li><a href="#type-decisionanswer">DecisionAnswer</a></li>
                <li><a href="#type-decisionaudioinstructions">DecisionAudioInstructions</a></li>
                <li><a href="#type-decisionnoulcriteria">DecisionNoulCriteria</a></li>
                <li><a href="#type-decisionoption">DecisionOption</a></li>
                <li><a href="#type-decisionprotocol">DecisionProtocol</a></li>
                <li><a href="#type-decisionquestion">DecisionQuestion</a></li>
                <li><a href="#type-decisionquestiontype">DecisionQuestionType</a></li>
                <li><a href="#type-decisionrequest">DecisionRequest</a></li>
                <li><a href="#type-decisionresponse">DecisionResponse</a></li>
                <li><a href="#type-decisionstatefield">DecisionStateField</a></li>
                <li><a href="#type-decisionstatevalue">DecisionStateValue</a></li>
                <li><a href="#type-decisionusage">DecisionUsage</a></li>
                <li><a href="#type-draftmodelconfig">DraftModelConfig</a></li>
                <li><a href="#type-embeddata">EmbedData</a></li>
                <li><a href="#type-embedreponse">EmbedReponse</a></li>
                <li><a href="#type-embedusage">EmbedUsage</a></li>
                <li><a href="#type-fingerprint">Fingerprint</a></li>
                <li><a href="#type-flashattentiontype">FlashAttentionType</a></li>
                <li><a href="#type-ggmltype">GGMLType</a></li>
                <li><a href="#type-imcsessiondetail">IMCSessionDetail</a></li>
                <li><a href="#type-imcsessionstate">IMCSessionState</a></li>
                <li><a href="#type-imcsystemcachedetail">IMCSystemCacheDetail</a></li>
                <li><a href="#type-inputcapabilities">InputCapabilities</a></li>
                <li><a href="#type-kvcachemode">KVCacheMode</a></li>
                <li><a href="#type-kvcacheoffload">KVCacheOffload</a></li>
                <li><a href="#type-lazymode">LazyMode</a></li>
                <li><a href="#type-loadmode">LoadMode</a></li>
                <li><a href="#type-logprobs">Logprobs</a></li>
                <li><a href="#type-mediatype">MediaType</a></li>
                <li><a href="#type-moeconfig">MoEConfig</a></li>
                <li><a href="#type-moemode">MoEMode</a></li>
                <li><a href="#type-model">Model</a></li>
                <li><a href="#type-modelinfo">ModelInfo</a></li>
                <li><a href="#type-numastrategy">NUMAStrategy</a></li>
                <li><a href="#type-option">Option</a></li>
                <li><a href="#type-params">Params</a></li>
                <li><a href="#type-paramsadjuster">ParamsAdjuster</a></li>
                <li><a href="#type-parser">Parser</a></li>
                <li><a href="#type-parserfactory">ParserFactory</a></li>
                <li><a href="#type-prompttokensdetails">PromptTokensDetails</a></li>
                <li><a href="#type-rerankresponse">RerankResponse</a></li>
                <li><a href="#type-rerankresult">RerankResult</a></li>
                <li><a href="#type-rerankusage">RerankUsage</a></li>
                <li><a href="#type-responsemessage">ResponseMessage</a></li>
                <li><a href="#type-responsetoolcall">ResponseToolCall</a></li>
                <li><a href="#type-responsetoolcalldelta">ResponseToolCallDelta</a></li>
                <li><a href="#type-responsetoolcalldeltafunction">ResponseToolCallDeltaFunction</a></li>
                <li><a href="#type-responsetoolcallfunction">ResponseToolCallFunction</a></li>
                <li><a href="#type-result">Result</a></li>
                <li><a href="#type-ropescalingtype">RopeScalingType</a></li>
                <li><a href="#type-speculationmode">SpeculationMode</a></li>
                <li><a href="#type-speechconfig">SpeechConfig</a></li>
                <li><a href="#type-speechreference">SpeechReference</a></li>
                <li><a href="#type-speechrequest">SpeechRequest</a></li>
                <li><a href="#type-speechresponse">SpeechResponse</a></li>
                <li><a href="#type-splitmode">SplitMode</a></li>
                <li><a href="#type-statemachine">StateMachine</a></li>
                <li><a href="#type-statemachineflusher">StateMachineFlusher</a></li>
                <li><a href="#type-storageconfig">StorageConfig</a></li>
                <li><a href="#type-streamingresponselogger">StreamingResponseLogger</a></li>
                <li><a href="#type-template">Template</a></li>
                <li><a href="#type-tokenstatemachine">TokenStateMachine</a></li>
                <li><a href="#type-tokenizeresponse">TokenizeResponse</a></li>
                <li><a href="#type-toolawarestatemachine">ToolAwareStateMachine</a></li>
                <li><a href="#type-toolcallarguments">ToolCallArguments</a></li>
                <li><a href="#type-toolcalldeltastreamer">ToolCallDeltaStreamer</a></li>
                <li><a href="#type-toolcallschemaparser">ToolCallSchemaParser</a></li>
                <li><a href="#type-toplogprob">TopLogprob</a></li>
                <li><a href="#type-usage">Usage</a></li>
                <li><a href="#type-vocabeogconsumer">VocabEOGConsumer</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#methods" className="doc-index-header">Methods</a>
              <ul>
                <li><a href="#method-activationtype-equal">ActivationType.Equal</a></li>
                <li><a href="#method-activationtype-iszero">ActivationType.IsZero</a></li>
                <li><a href="#method-activationtype-marshaltext">ActivationType.MarshalText</a></li>
                <li><a href="#method-activationtype-string">ActivationType.String</a></li>
                <li><a href="#method-activationtype-unmarshaltext">ActivationType.UnmarshalText</a></li>
                <li><a href="#method-channel-equal">Channel.Equal</a></li>
                <li><a href="#method-channel-iszero">Channel.IsZero</a></li>
                <li><a href="#method-channel-marshaljson">Channel.MarshalJSON</a></li>
                <li><a href="#method-channel-marshaltext">Channel.MarshalText</a></li>
                <li><a href="#method-channel-marshalyaml">Channel.MarshalYAML</a></li>
                <li><a href="#method-channel-string">Channel.String</a></li>
                <li><a href="#method-channel-unmarshaljson">Channel.UnmarshalJSON</a></li>
                <li><a href="#method-channel-unmarshaltext">Channel.UnmarshalText</a></li>
                <li><a href="#method-channel-unmarshalyaml">Channel.UnmarshalYAML</a></li>
                <li><a href="#method-chatresponse-answerbeforereasoning">ChatResponse.AnswerBeforeReasoning</a></li>
                <li><a href="#method-choice-finishreason">Choice.FinishReason</a></li>
                <li><a href="#method-config-activationtype">Config.ActivationType</a></li>
                <li><a href="#method-config-admissiontimeout">Config.AdmissionTimeout</a></li>
                <li><a href="#method-config-batchbasesize">Config.BatchBaseSize</a></li>
                <li><a href="#method-config-cachemintokens">Config.CacheMinTokens</a></li>
                <li><a href="#method-config-contextwindow">Config.ContextWindow</a></li>
                <li><a href="#method-config-effectivenbatch">Config.EffectiveNBatch</a></li>
                <li><a href="#method-config-effectivenubatch">Config.EffectiveNUBatch</a></li>
                <li><a href="#method-config-expertlayersongpu">Config.ExpertLayersOnGPU</a></li>
                <li><a href="#method-config-flashattention">Config.FlashAttention</a></li>
                <li><a href="#method-config-generationbatchsizes">Config.GenerationBatchSizes</a></li>
                <li><a href="#method-config-imcramcopy">Config.IMCRAMCopy</a></li>
                <li><a href="#method-config-imcsessioncapacity">Config.IMCSessionCapacity</a></li>
                <li><a href="#method-config-imagebatchtokencapacity">Config.ImageBatchTokenCapacity</a></li>
                <li><a href="#method-config-imagetokenbudget">Config.ImageTokenBudget</a></li>
                <li><a href="#method-config-incrementalcache">Config.IncrementalCache</a></li>
                <li><a href="#method-config-insecurelogging">Config.InsecureLogging</a></li>
                <li><a href="#method-config-kvcachemode">Config.KVCacheMode</a></li>
                <li><a href="#method-config-kvcacheoffload">Config.KVCacheOffload</a></li>
                <li><a href="#method-config-maingpu">Config.MainGPU</a></li>
                <li><a href="#method-config-moecachecpushare">Config.MoECacheCPUShare</a></li>
                <li><a href="#method-config-moecachehostsize">Config.MoECacheHostSize</a></li>
                <li><a href="#method-config-moecachesize">Config.MoECacheSize</a></li>
                <li><a href="#method-config-ngpulayers">Config.NGpuLayers</a></li>
                <li><a href="#method-config-nseqmax">Config.NSeqMax</a></li>
                <li><a href="#method-config-nthreads">Config.NThreads</a></li>
                <li><a href="#method-config-nthreadsbatch">Config.NThreadsBatch</a></li>
                <li><a href="#method-config-physicalbatchsize">Config.PhysicalBatchSize</a></li>
                <li><a href="#method-config-prefillbatchsize">Config.PrefillBatchSize</a></li>
                <li><a href="#method-config-prefillbatchsizewhilegenerating">Config.PrefillBatchSizeWhileGenerating</a></li>
                <li><a href="#method-config-queuedepth">Config.QueueDepth</a></li>
                <li><a href="#method-config-ropefreqbase">Config.RopeFreqBase</a></li>
                <li><a href="#method-config-ropefreqscale">Config.RopeFreqScale</a></li>
                <li><a href="#method-config-swafull">Config.SWAFull</a></li>
                <li><a href="#method-config-speculationmode">Config.SpeculationMode</a></li>
                <li><a href="#method-config-speechmaxframes">Config.SpeechMaxFrames</a></li>
                <li><a href="#method-config-string">Config.String</a></li>
                <li><a href="#method-config-vramweightloading">Config.VRAMWeightLoading</a></li>
                <li><a href="#method-config-yarnattnfactor">Config.YarnAttnFactor</a></li>
                <li><a href="#method-config-yarnbetafast">Config.YarnBetaFast</a></li>
                <li><a href="#method-config-yarnbetaslow">Config.YarnBetaSlow</a></li>
                <li><a href="#method-config-yarnextfactor">Config.YarnExtFactor</a></li>
                <li><a href="#method-config-yarnorigctx">Config.YarnOrigCtx</a></li>
                <li><a href="#method-d-clone">D.Clone</a></li>
                <li><a href="#method-d-messages">D.Messages</a></li>
                <li><a href="#method-d-shallowclone">D.ShallowClone</a></li>
                <li><a href="#method-d-string">D.String</a></li>
                <li><a href="#method-decisionprotocol-equal">DecisionProtocol.Equal</a></li>
                <li><a href="#method-decisionprotocol-iszero">DecisionProtocol.IsZero</a></li>
                <li><a href="#method-decisionprotocol-marshaltext">DecisionProtocol.MarshalText</a></li>
                <li><a href="#method-decisionprotocol-string">DecisionProtocol.String</a></li>
                <li><a href="#method-decisionprotocol-unmarshaltext">DecisionProtocol.UnmarshalText</a></li>
                <li><a href="#method-draftmodelconfig-isseparate">DraftModelConfig.IsSeparate</a></li>
                <li><a href="#method-draftmodelconfig-maingpu">DraftModelConfig.MainGPU</a></li>
                <li><a href="#method-draftmodelconfig-ngpulayers">DraftModelConfig.NGpuLayers</a></li>
                <li><a href="#method-flashattentiontype-equal">FlashAttentionType.Equal</a></li>
                <li><a href="#method-flashattentiontype-iszero">FlashAttentionType.IsZero</a></li>
                <li><a href="#method-flashattentiontype-marshaljson">FlashAttentionType.MarshalJSON</a></li>
                <li><a href="#method-flashattentiontype-marshaltext">FlashAttentionType.MarshalText</a></li>
                <li><a href="#method-flashattentiontype-marshalyaml">FlashAttentionType.MarshalYAML</a></li>
                <li><a href="#method-flashattentiontype-string">FlashAttentionType.String</a></li>
                <li><a href="#method-flashattentiontype-unmarshaljson">FlashAttentionType.UnmarshalJSON</a></li>
                <li><a href="#method-flashattentiontype-unmarshaltext">FlashAttentionType.UnmarshalText</a></li>
                <li><a href="#method-flashattentiontype-unmarshalyaml">FlashAttentionType.UnmarshalYAML</a></li>
                <li><a href="#method-ggmltype-equal">GGMLType.Equal</a></li>
                <li><a href="#method-ggmltype-iszero">GGMLType.IsZero</a></li>
                <li><a href="#method-ggmltype-marshaljson">GGMLType.MarshalJSON</a></li>
                <li><a href="#method-ggmltype-marshaltext">GGMLType.MarshalText</a></li>
                <li><a href="#method-ggmltype-marshalyaml">GGMLType.MarshalYAML</a></li>
                <li><a href="#method-ggmltype-string">GGMLType.String</a></li>
                <li><a href="#method-ggmltype-tovramtype">GGMLType.ToVRAMType</a></li>
                <li><a href="#method-ggmltype-toyzmatype">GGMLType.ToYZMAType</a></li>
                <li><a href="#method-ggmltype-unmarshaljson">GGMLType.UnmarshalJSON</a></li>
                <li><a href="#method-ggmltype-unmarshaltext">GGMLType.UnmarshalText</a></li>
                <li><a href="#method-ggmltype-unmarshalyaml">GGMLType.UnmarshalYAML</a></li>
                <li><a href="#method-imcsessionstate-equal">IMCSessionState.Equal</a></li>
                <li><a href="#method-imcsessionstate-iszero">IMCSessionState.IsZero</a></li>
                <li><a href="#method-imcsessionstate-marshaltext">IMCSessionState.MarshalText</a></li>
                <li><a href="#method-imcsessionstate-string">IMCSessionState.String</a></li>
                <li><a href="#method-imcsessionstate-unmarshaltext">IMCSessionState.UnmarshalText</a></li>
                <li><a href="#method-kvcachemode-equal">KVCacheMode.Equal</a></li>
                <li><a href="#method-kvcachemode-iszero">KVCacheMode.IsZero</a></li>
                <li><a href="#method-kvcachemode-marshaljson">KVCacheMode.MarshalJSON</a></li>
                <li><a href="#method-kvcachemode-marshaltext">KVCacheMode.MarshalText</a></li>
                <li><a href="#method-kvcachemode-marshalyaml">KVCacheMode.MarshalYAML</a></li>
                <li><a href="#method-kvcachemode-string">KVCacheMode.String</a></li>
                <li><a href="#method-kvcachemode-unmarshaljson">KVCacheMode.UnmarshalJSON</a></li>
                <li><a href="#method-kvcachemode-unmarshaltext">KVCacheMode.UnmarshalText</a></li>
                <li><a href="#method-kvcachemode-unmarshalyaml">KVCacheMode.UnmarshalYAML</a></li>
                <li><a href="#method-lazymode-equal">LazyMode.Equal</a></li>
                <li><a href="#method-lazymode-iszero">LazyMode.IsZero</a></li>
                <li><a href="#method-lazymode-marshaljson">LazyMode.MarshalJSON</a></li>
                <li><a href="#method-lazymode-marshaltext">LazyMode.MarshalText</a></li>
                <li><a href="#method-lazymode-marshalyaml">LazyMode.MarshalYAML</a></li>
                <li><a href="#method-lazymode-string">LazyMode.String</a></li>
                <li><a href="#method-lazymode-toyzmatype">LazyMode.ToYZMAType</a></li>
                <li><a href="#method-lazymode-unmarshaljson">LazyMode.UnmarshalJSON</a></li>
                <li><a href="#method-lazymode-unmarshaltext">LazyMode.UnmarshalText</a></li>
                <li><a href="#method-lazymode-unmarshalyaml">LazyMode.UnmarshalYAML</a></li>
                <li><a href="#method-loadmode-equal">LoadMode.Equal</a></li>
                <li><a href="#method-loadmode-iszero">LoadMode.IsZero</a></li>
                <li><a href="#method-loadmode-marshaljson">LoadMode.MarshalJSON</a></li>
                <li><a href="#method-loadmode-marshaltext">LoadMode.MarshalText</a></li>
                <li><a href="#method-loadmode-marshalyaml">LoadMode.MarshalYAML</a></li>
                <li><a href="#method-loadmode-string">LoadMode.String</a></li>
                <li><a href="#method-loadmode-toyzmatype">LoadMode.ToYZMAType</a></li>
                <li><a href="#method-loadmode-unmarshaljson">LoadMode.UnmarshalJSON</a></li>
                <li><a href="#method-loadmode-unmarshaltext">LoadMode.UnmarshalText</a></li>
                <li><a href="#method-loadmode-unmarshalyaml">LoadMode.UnmarshalYAML</a></li>
                <li><a href="#method-mediatype-equal">MediaType.Equal</a></li>
                <li><a href="#method-mediatype-iszero">MediaType.IsZero</a></li>
                <li><a href="#method-mediatype-marshaljson">MediaType.MarshalJSON</a></li>
                <li><a href="#method-mediatype-marshaltext">MediaType.MarshalText</a></li>
                <li><a href="#method-mediatype-marshalyaml">MediaType.MarshalYAML</a></li>
                <li><a href="#method-mediatype-string">MediaType.String</a></li>
                <li><a href="#method-mediatype-unmarshaljson">MediaType.UnmarshalJSON</a></li>
                <li><a href="#method-mediatype-unmarshaltext">MediaType.UnmarshalText</a></li>
                <li><a href="#method-mediatype-unmarshalyaml">MediaType.UnmarshalYAML</a></li>
                <li><a href="#method-moeconfig-keepexpertsongpufortopnlayers">MoEConfig.KeepExpertsOnGPUForTopNLayers</a></li>
                <li><a href="#method-moemode-equal">MoEMode.Equal</a></li>
                <li><a href="#method-moemode-iszero">MoEMode.IsZero</a></li>
                <li><a href="#method-moemode-marshaltext">MoEMode.MarshalText</a></li>
                <li><a href="#method-moemode-string">MoEMode.String</a></li>
                <li><a href="#method-moemode-unmarshaltext">MoEMode.UnmarshalText</a></li>
                <li><a href="#method-model-batchenginesnapshot">Model.BatchEngineSnapshot</a></li>
                <li><a href="#method-model-chat">Model.Chat</a></li>
                <li><a href="#method-model-chatstreaming">Model.ChatStreaming</a></li>
                <li><a href="#method-model-config">Model.Config</a></li>
                <li><a href="#method-model-decision">Model.Decision</a></li>
                <li><a href="#method-model-embeddings">Model.Embeddings</a></li>
                <li><a href="#method-model-imcsessions">Model.IMCSessions</a></li>
                <li><a href="#method-model-imcsystemcaches">Model.IMCSystemCaches</a></li>
                <li><a href="#method-model-inputcapabilities">Model.InputCapabilities</a></li>
                <li><a href="#method-model-modelinfo">Model.ModelInfo</a></li>
                <li><a href="#method-model-ready">Model.Ready</a></li>
                <li><a href="#method-model-rerank">Model.Rerank</a></li>
                <li><a href="#method-model-speech">Model.Speech</a></li>
                <li><a href="#method-model-tokenize">Model.Tokenize</a></li>
                <li><a href="#method-model-unload">Model.Unload</a></li>
                <li><a href="#method-modelinfo-string">ModelInfo.String</a></li>
                <li><a href="#method-numastrategy-equal">NUMAStrategy.Equal</a></li>
                <li><a href="#method-numastrategy-iszero">NUMAStrategy.IsZero</a></li>
                <li><a href="#method-numastrategy-marshaltext">NUMAStrategy.MarshalText</a></li>
                <li><a href="#method-numastrategy-string">NUMAStrategy.String</a></li>
                <li><a href="#method-numastrategy-unmarshaltext">NUMAStrategy.UnmarshalText</a></li>
                <li><a href="#method-params-string">Params.String</a></li>
                <li><a href="#method-responsemessage-marshaljson">ResponseMessage.MarshalJSON</a></li>
                <li><a href="#method-ropescalingtype-equal">RopeScalingType.Equal</a></li>
                <li><a href="#method-ropescalingtype-iszero">RopeScalingType.IsZero</a></li>
                <li><a href="#method-ropescalingtype-marshaljson">RopeScalingType.MarshalJSON</a></li>
                <li><a href="#method-ropescalingtype-marshaltext">RopeScalingType.MarshalText</a></li>
                <li><a href="#method-ropescalingtype-marshalyaml">RopeScalingType.MarshalYAML</a></li>
                <li><a href="#method-ropescalingtype-string">RopeScalingType.String</a></li>
                <li><a href="#method-ropescalingtype-toyzmatype">RopeScalingType.ToYZMAType</a></li>
                <li><a href="#method-ropescalingtype-unmarshaljson">RopeScalingType.UnmarshalJSON</a></li>
                <li><a href="#method-ropescalingtype-unmarshaltext">RopeScalingType.UnmarshalText</a></li>
                <li><a href="#method-ropescalingtype-unmarshalyaml">RopeScalingType.UnmarshalYAML</a></li>
                <li><a href="#method-splitmode-equal">SplitMode.Equal</a></li>
                <li><a href="#method-splitmode-iszero">SplitMode.IsZero</a></li>
                <li><a href="#method-splitmode-marshaljson">SplitMode.MarshalJSON</a></li>
                <li><a href="#method-splitmode-marshaltext">SplitMode.MarshalText</a></li>
                <li><a href="#method-splitmode-marshalyaml">SplitMode.MarshalYAML</a></li>
                <li><a href="#method-splitmode-string">SplitMode.String</a></li>
                <li><a href="#method-splitmode-toyzmatype">SplitMode.ToYZMAType</a></li>
                <li><a href="#method-splitmode-unmarshaljson">SplitMode.UnmarshalJSON</a></li>
                <li><a href="#method-splitmode-unmarshaltext">SplitMode.UnmarshalText</a></li>
                <li><a href="#method-splitmode-unmarshalyaml">SplitMode.UnmarshalYAML</a></li>
                <li><a href="#method-streamingresponselogger-capture">StreamingResponseLogger.Capture</a></li>
                <li><a href="#method-streamingresponselogger-string">StreamingResponseLogger.String</a></li>
                <li><a href="#method-toolcallarguments-marshaljson">ToolCallArguments.MarshalJSON</a></li>
                <li><a href="#method-toolcallarguments-unmarshaljson">ToolCallArguments.UnmarshalJSON</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#constants" className="doc-index-header">Constants</a>
              <ul>
                <li><a href="#const-objectchatunknown">ObjectChatUnknown</a></li>
                <li><a href="#const-roleuser">RoleUser</a></li>
                <li><a href="#const-finishreasonstop">FinishReasonStop</a></li>
                <li><a href="#const-defadaptivepdecay">DefAdaptivePDecay</a></li>
                <li><a href="#const-thinkingenabled">ThinkingEnabled</a></li>
                <li><a href="#const-reasoningeffortnone">ReasoningEffortNone</a></li>
                <li><a href="#const-defaultprefillbatchsize">DefaultPrefillBatchSize</a></li>
                <li><a href="#const-defaultqueuedepth">DefaultQueueDepth</a></li>
                <li><a href="#const-expertsallongpu">ExpertsAllOnGPU</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#variables" className="doc-index-header">Variables</a>
              <ul>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-errartifactsizemismatch">ErrArtifactSizeMismatch</a></li>
                <li><a href="#var-errdecisionbudget">ErrDecisionBudget</a></li>
                <li><a href="#var-errdecisionrequest">ErrDecisionRequest</a></li>
                <li><a href="#var-errfileinputsunsupported">ErrFileInputsUnsupported</a></li>
                <li><a href="#var-errinvalidrequest">ErrInvalidRequest</a></li>
                <li><a href="#var-errmessagesinvalid">ErrMessagesInvalid</a></li>
                <li><a href="#var-errmessagesmissing">ErrMessagesMissing</a></li>
                <li><a href="#var-errspeechlimit">ErrSpeechLimit</a></li>
                <li><a href="#var-errspeechunsupported">ErrSpeechUnsupported</a></li>
              </ul>
            </div>
          </div>
        </nav>
      </div>
    </div>
  );
}
