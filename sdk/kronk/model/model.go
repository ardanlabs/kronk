// Package model provides the low-level api for working with models. This is an
// internal package and should not be used directly. If you use this package
// directly you are on your own. The project reserves the right to break this API.
package model

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ardanlabs/jinja"
	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/imc"
	"github.com/ardanlabs/kronk/sdk/kronk/internal/drain"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/decision"
	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	mtpengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/mtp"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/otel"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
	"go.opentelemetry.io/otel/attribute"
)

// compiledTemplate holds a pre-compiled Jinja template. Compiled once per
// Model via Model.templateOnce / Model.compiledTmpl in applyJinjaTemplate.
type compiledTemplate struct {
	tmpl *jinja.Template
	err  error
}

func imcSessionCapacity(nSlots, queueDepth int) int {
	return nSlots * queueDepth
}

// imcSeqIDUnbound marks an IMC session that is not currently resident
// in any execution slot's KV sequence. A session's seqID is set when
// startSlot binds it to a slot and reset to imcSeqIDUnbound in
// finishSlot when the request releases that binding. The KV-pressure
// eviction path must not clear independently retained slot state through
// an unbound session; the session owns only its portable checkpoint.
const imcSeqIDUnbound llama.SeqId = -1

// imcSession holds the state for a single IMC (Incremental Message Cache)
// session. Sessions are session-pool entries, sized by IMCSessionCapacity,
// which is validated to be at least as large as generation admission capacity.
// Each session externalizes its cached KV state in internal RAM storage
// between requests; the scheduler binds a session to
// whichever execution slot is free at startSlot time. The seqID field
// is dynamic: it holds the bound slot's KV sequence id while a
// request is in flight, and imcSeqIDUnbound otherwise.
type imcSession struct {
	id                 int            // Resident pool index, used for reservation release and diagnostics.
	cache              *imcPrefix     // Owned immutable prefix description and execution/recovery metadata.
	prefixLen          int            // Logical units covered by prefixHash, not physical media KV cells.
	prefixHash         [32]byte       // Reject-only lookup digest; exact resident verification is mandatory.
	seqID              llama.SeqId    // KV sequence id the session is currently bound to, or imcSeqIDUnbound when its state is externalized.
	kvState            *imcCheckpoint // Internal RAM checkpoint of the target sequence.
	rollbackState      imcCheckpoint  // RAM-only recurrent state at an earlier text boundary; ordinary KV comes from kvState.
	rollbackPosition   int            // Token boundary described by rollbackState within cache.cachedTokens.
	rollbackDraftState imcCheckpoint  // Partial independent MTP state at rollbackPosition, without ordinary attention KV.
	rollbackPendingH   []float32      // MTP hidden vector paired with the earlier boundary, never the latest pendingH.
	draftKVState       *imcCheckpoint // Independent draft KV paired with kvState; nil without the checkpoint capability.
	pendingH           []float32      // Optional algorithm-owned checkpoint vector. Legacy name retained in persisted metadata; interpreted only by the drafter.
	lastUsed           time.Time      // Last access time (for eviction)
	reserved           bool           // True when a build/extend is in-flight on this session — protects kvState from concurrent writers.
	replacing          bool           // Under cacheMu: a request goroutine may reset or replace the checkpoint outside the batch loop.
	restoring          bool           // Under cacheMu: the batch loop is borrowing this checkpoint; planners must not recycle it.
	allocatedContext   int            // Largest physical KV-cell count allocated for this session.
	snapshotBytes      int            // Reported target, compatible draft, and algorithm-state snapshot capacity in bytes.
	highWaterContext   int            // Largest current context published for this session across reuse and snapshot ownership changes.
	peakContext        int            // Largest live slot context observed for this session, including generated output.
	inputMessages      int            // Message count from the latest request completed by this session.
	inputTokens        int            // Complete input token count from the latest request, including the generation-template tail.
	outputTokens       int            // Generated reasoning and completion tokens from the latest request.
	usageVersion       uint64         // Request generation used to prevent an older completion from replacing newer diagnostics.
	completedHistory   D              // Owned request document with the finalized assistant message appended; not part of the KV prefix.
	samplingSeed       uint32         // Concrete master sampling seed retained for this conversation.
	hasSamplingSeed    bool           // True once samplingSeed has been generated or explicitly supplied.
	stored             imc.Summary    // Durable conversation identity; independent of the resident pool index.
	storageConflict    bool           // Stop saving this identity after a conflicting external writer.
}

// imcPrefix belongs to a resident session. Exact prefix
// verification, restoration, media replay and sampling need this state. Token
// slices and prompt plans remain immutable once published under cacheMu.
type imcPrefix struct {
	cachedMsgsHash        string
	cachedTokens          []llama.Token
	totalTokensCached     int // Physical KV cells in the cached prefix.
	nextLogicalPos        int // Next decode position; may differ from physical cells for media.
	cachedMsgCount        int
	hasMedia              bool
	useMRoPE              bool
	useNonCausal          bool
	mediaKVCounts         []int
	mediaNativeChunks     []imcMediaChunk
	promptPlan            promptPlan
	samplerPromptTokens   []llama.Token
	cachedRenderInputHash string // Guards exact hits against render-only input changes.
}

// imcSystemCache is one immutable, model-specific system-prompt preload image.
// Working sessions restore it into a slot but never take ownership of it.
type imcSystemCache struct {
	id               int
	cachedTokens     []llama.Token
	buildingTokens   []llama.Token // Pending replacement identity while building keeps published metadata separate.
	kvState          *imcCheckpoint
	draftKVState     *imcCheckpoint
	pendingH         []float32
	allocatedContext int
	snapshotBytes    int // Retained target, draft, and pending-H capacity, safe to read while the stores are rebuilt.
	lastUsed         time.Time
	activeRestores   int
	restoreCount     uint64
	building         bool // Exclusive rebuild reservation; planners must not restore this entry while true.
}

func (s *imcPrefix) logicalPosition() int {
	if s.nextLogicalPos > 0 {
		return s.nextLogicalPos
	}
	return s.totalTokensCached
}

// draftCore exposes native handles common to speculative-decoding strategies.
// Classic drafting owns these resources; MTP borrows them from its internal
// resource owner. Operations through core() must respect the concrete drafter's
// KV ownership and externalization capabilities, especially shared-target KV.
//
// The strategies using draftCore include:
//
//   - Separate-GGUF draft (*classicDrafter): a distinct, smaller GGUF
//     loaded into its own llama_model + context. Token-only decode loop
//     (no hidden-state plumbing).
//
//   - MTP draft (*mtpDrafter): an MTP (multi-token-prediction) head living
//     inside the TARGET GGUF (Qwen3.5 / Qwen3.6 architecture qwen35). The
//     llama_model pointer is SHARED with the target — there is no extra
//     file. The MTP head takes (token_id, pre_norm_hidden_state) per
//     position, so every target decode must be mirrored into the
//     draft context using NextN host rows or borrowed device-row references.
//     Internal MTP owns these resources; core only borrows their handles.
//
//   - Separate MTP draft (*separateMTPDrafter): the same own-KV MTP runtime
//     with the prediction head loaded from a companion GGUF.
//
//   - Shared MTP draft (*sharedMTPDrafter): a companion assistant model whose
//     context shares the target's KV memory.
type draftCore struct {
	model            llama.Model
	vocab            llama.Vocab
	suppressTokens   []llama.Token
	lctx             llama.Context
	mem              llama.Memory
	sampler          llama.Sampler
	batch            *extendedBatch
	graphAllocations graphAllocationLog
	nDraft           int
	draftBuf         []llama.Token // Reusable buffer for generateDraftTokens output

	// Pre-allocated buffers for speculative sampling to avoid per-round
	// allocations of vocab-sized slices (~600KB each for 152k vocab).
	targetProbs []float32   // Reusable buffer for target probability distribution
	sortIndices []int       // Reusable buffer for applySamplerFilters top-K indices
	filterBuf   filterState // Reusable buffers for applySamplerFilters heap/rawProbs

	// registeredSampler tracks the sampler currently registered on the draft
	// context via SetSampler for backend (GPU-side) sampling. This avoids
	// redundant set_sampler calls that trigger scheduler re-reservation.
	registeredSampler llama.Sampler
	registeredSeqID   llama.SeqId
}

// Model represents a model and provides a low-level API for working with it.
type Model struct {
	cfg              Config
	log              applog.Logger
	model            llama.Model
	vocab            llama.Vocab
	suppressTokens   []llama.Token
	ctxParams        llama.ContextParams
	lctx             llama.Context
	mem              llama.Memory
	adapterHandles   []llama.AdapterLora
	adapterScales    []float32
	batch            *batchEngine
	decision         *decisionEngine
	speech           *speechEngine
	protocol         decision.Protocol
	template         Template
	compiledTmpl     *compiledTemplate // Long-lived compiled jinja template (one-time init via templateOnce).
	templateOnce     sync.Once         // Guards one-time compile of compiledTmpl.
	projFile         string
	projDevice       llama.GGMLBackendDevice
	mtmdMetaCtx      mtmd.Context
	mtmdCapabilities mtmd.HelperCap
	mtmdCapsKnown    bool
	modelInfo        ModelInfo
	paramsResolved   bool
	activeStreams    atomic.Int32
	unloaded         atomic.Bool // Admission stays closed across interrupted unloads.
	readyMu          sync.Mutex  // Coordinates readiness probes with the start of unload.
	unloadMu         sync.Mutex
	unloadComplete   bool // Protected by unloadMu; native cleanup cannot be repeated.
	decodeMu         sync.Mutex
	pendingDecode    bool // Protected by decodeMu; submitted target work may still be executing.
	graphAllocations graphAllocationLog
	cacheMu          sync.RWMutex
	imcSessions      []*imcSession     // Resident checkpoint pool; buffers grow lazily in internal RAM.
	imcSystemCaches  []*imcSystemCache // Immutable system-prompt preload pool with the same capacity as imcSessions.
	imcCompatibility [32]byte          // Persistent checkpoint identity; zero disables storage after initialization failure.
	addBOSToken      bool              // Whether to add BOS token (from model metadata)
	batchSeq         *batchSeqEngine   // Sequence-batch engine for embed/rerank models.
	rerank           rerankSpec        // Validated input and scoring contract for reranking.
	parser           Parser            // Selected via selectParser at load time; nil for embed/rerank.
	draft            drafter           // Speculative-decoding strategy (nil, classic, or MTP); see draft.go
}

// NewModel loads a model from the GGUF files specified in cfg and returns
// a *Model ready to serve requests. It validates the configuration, builds
// llama.cpp model parameters, applies NUMA settings, performs the actual
// GGUF load, and discovers model/projector capabilities before resolving
// runtime configuration, VRAM/KV diagnostics, and the chat template.
// It then initializes the per-model runtime —
// the sequence-batch runtime for embed/rerank
// models, a dedicated speech runtime, or a batch engine plus parser plugin and
// optional draft model for generation models.
//
// The returned *Model owns the underlying llama.Model, llama.Context, KV
// memory, batch engine, and (when configured) draft model; release them
// via Model.Unload when finished.
func NewModel(ctx context.Context, cfg Config) (_ *Model, err error) {
	m := Model{cfg: cfg, log: cfg.Log, projFile: cfg.ProjFile}
	if err := m.prepareModelConfig(ctx); err != nil {
		return nil, err
	}

	mParams, ka, err := buildModelParams(ctx, &m.cfg, m.cfg.speculationPlan.LoadMTP, m.log)
	if err != nil {
		return nil, err
	}

	applyNUMA(ctx, m.cfg, m.log)
	mdl, loadDuration, err := loadModel(ctx, m.log, m.cfg.ModelFiles, mParams, ka)
	if err != nil {
		return nil, err
	}
	m.model = mdl

	// Until construction succeeds, this function owns the shared resources.
	// Runtime initialization releases its own partial resources on failure.
	// The projector must always be freed before the backbone it references.
	loaded := false
	defer func() {
		if !loaded {
			if m.mtmdMetaCtx != 0 {
				mtmd.Free(m.mtmdMetaCtx)
			}
			err = errors.Join(err, llama.ModelFree(mdl))
		}
	}()

	if err := m.resolveModelCapabilities(ctx); err != nil {
		return nil, err
	}

	if m.cfg.KVCacheOffload().Enabled && !vram.SupportsKVCacheOffload(m.modelInfo.profile.Architecture) {
		return nil, fmt.Errorf("kv-cache-offload: unsupported model architecture %q", m.modelInfo.profile.Architecture)
	}

	// Speech uses its own context and decoder, without a chat template.
	var estimate *vram.Result
	if m.modelInfo.IsSpeechModel {
		if err := m.initSpeechModel(ctx); err != nil {
			return nil, err
		}
		estimate = m.recordVRAM(ctx)
		metrics.AddModelFileLoadTime(m.modelInfo.ID, loadDuration)
	} else {
		if err := m.configureRuntime(ctx); err != nil {
			return nil, err
		}
		metrics.AddModelFileLoadTime(m.modelInfo.ID, loadDuration)
		estimate = m.recordVRAM(ctx)

		if err := m.resolveModelParameters(ctx); err != nil {
			return nil, err
		}
		if m.cfg.KVCacheOffload().Enabled {
			if estimate == nil || estimate.KVCacheOffloadBytes <= 0 {
				return nil, fmt.Errorf("kv-cache-offload: unable to estimate file-backed KV storage for %q", m.modelInfo.ID)
			}
			dir, err := m.cfg.prepareKVCacheOffload(estimate.KVCacheOffloadBytes)
			if err != nil {
				return nil, fmt.Errorf("kv-cache-offload: %w", err)
			}
			m.ctxParams.KvOffloadDir = dir
			m.log(ctx, "kv-cache-offload", "model_id", m.modelInfo.ID, "estimated_file_bytes", estimate.KVCacheOffloadBytes)
		}
		if err := m.loadAdapters(ctx); err != nil {
			return nil, err
		}
		if err := m.initRuntime(ctx); err != nil {
			return nil, errors.Join(err, m.freeAdapters())
		}
	}

	m.recordNativeMemory(ctx, estimate)
	loaded = true

	return &m, nil
}

func (m *Model) prepareModelConfig(ctx context.Context) error {
	if m.log == nil {
		m.log = func(ctx context.Context, msg string, args ...any) {}
	}
	if m.cfg.ChatTemplateKwargs != nil {
		m.cfg.ChatTemplateKwargs = m.cfg.ChatTemplateKwargs.Clone()
	}

	if len(m.cfg.ModelFiles) == 0 {
		return fmt.Errorf("model required")
	}
	if err := validateConfig(ctx, m.cfg, m.log); err != nil {
		return fmt.Errorf("validate-config: unable to validate config: %w", err)
	}

	if m.cfg.ProjDevice != "" {
		m.projDevice = resolveBackendDevice(m.cfg.ProjDevice)
		if m.projDevice == 0 {
			return fmt.Errorf("resolve projector device: unknown device: %s", m.cfg.ProjDevice)
		}
	}

	plan, err := resolveSpeculationPlan(ctx, m.log, m.cfg)
	if err != nil {
		return fmt.Errorf("resolve speculation: %w", err)
	}
	if m.cfg.companionPrepared && m.cfg.speculationPlan != plan {
		return errors.New("resolve speculation: companion selection changed after memory planning")
	}
	m.cfg.companionPrepared = false
	m.cfg.speculationPlan = plan
	return nil
}

func (m *Model) resolveModelCapabilities(ctx context.Context) error {
	plan := m.cfg.speculationPlan
	if plan.Source == speculationSourceMTP && plan.MTPArtifact == mtpArtifactEmbedded {
		targetEmbeddingWidth := llama.ModelNEmbd(m.model)
		mtpOutputWidth := llama.ModelNEmbdNextN(m.model)
		compatiblePlan, err := mtpengine.ResolveEmbeddedCompatibility(plan, targetEmbeddingWidth, mtpOutputWidth)
		if err != nil {
			return fmt.Errorf("resolve speculation compatibility: %w", err)
		}
		if compatiblePlan.Source == speculationSourceNone {
			m.log(ctx, "speculation", "status", "DISABLED",
				"source", "embedded-mtp",
				"reason", "embedding-width-mismatch",
				"mtp-output-width", mtpOutputWidth,
				"target-embedding-width", targetEmbeddingWidth)
		}
		m.cfg.speculationPlan = compatiblePlan
	}

	modelInfo, err := toModelInfo(m.cfg, m.model)
	if err != nil {
		return err
	}

	if modelInfo.IsRerankModel {
		m.rerank, err = loadRerankSpec(m.cfg.ModelFiles, modelInfo, m.model)
		if err != nil {
			return fmt.Errorf("load rerank model %q: %w", modelInfo.ID, err)
		}
	}

	m.cfg.DecisionProtocol = modelInfo.decisionProtocol

	// Capability discovery needs the same thread defaults as the eventual
	// runtime, but must precede its batch, cache, sampler and template setup.
	m.cfg = adjustThreads(m.cfg)
	m.modelInfo = modelInfo
	if err := m.loadCapabilities(ctx); err != nil {
		return err
	}

	// Native-only detection covers bundles without explicit speech metadata.
	// Mixed chat/audio models retain their existing chat runtime.
	if m.mtmdCapsKnown && m.mtmdCapabilities.AudioGen && !m.mtmdCapabilities.Chat &&
		(!modelInfo.IsEmbedModel && !modelInfo.IsRerankModel && !modelInfo.IsDecisionModel) {
		m.modelInfo.IsSpeechModel = true
		m.modelInfo.profile.Purpose = modelprofile.PurposeSpeech
	}
	return nil
}

func (m *Model) initSpeechModel(ctx context.Context) error {
	switch {
	case m.cfg.ProjFile == "":
		return fmt.Errorf("load speech model %q: matching audio decoder is required: %w", m.modelInfo.ID, ErrSpeechUnsupported)
	case !m.mtmdCapsKnown:
		return fmt.Errorf("load speech model %q: native audio-generation capabilities are unavailable: %w", m.modelInfo.ID, ErrSpeechUnsupported)
	case !m.mtmdCapabilities.AudioGen:
		return fmt.Errorf("load speech model %q: native bundle does not support audio generation: %w", m.modelInfo.ID, ErrSpeechUnsupported)
	}

	if err := initSpeechRuntime(ctx, m); err != nil {
		return fmt.Errorf("load speech model %q: %w", m.modelInfo.ID, err)
	}
	return nil
}

func (m *Model) configureRuntime(ctx context.Context) error {
	pooled := m.modelInfo.IsEmbedModel || m.modelInfo.IsRerankModel
	if err := validateIMCSessionCapacity(m.cfg, pooled); err != nil {
		return err
	}
	configuredPrefillBatchSize := m.cfg.PrefillBatchSize()
	cfg := adjustConfig(m.cfg, m.model, pooled)
	prefillChunk := cfg.PrefillBatchSize()

	if cfg.MoECacheSize() > 0 {
		switch {
		case !m.modelInfo.profile.MoE.IsMoE:
			moe := *cfg.PtrMoE
			moe.PtrCacheSize = nil
			moe.PtrCacheHostSize = nil
			cfg.PtrMoE = &moe
		case cfg.PtrSplitMode != nil && *cfg.PtrSplitMode == SplitModeTensor:
			return fmt.Errorf("validate-config: moe cache-size does not support tensor parallelism")
		}
	}

	plan := cfg.speculationPlan
	generationRowsPerSlot := 0
	if !pooled && cfg.DecisionProtocol.IsZero() {
		generationRowsPerSlot = plan.RowsPerSequence()
		cfg = adjustGenerationBatch(cfg, generationRowsPerSlot, plan.MTP() && plan.Active())
	}

	generationReserve := cfg.NSeqMax() * generationRowsPerSlot
	if err := validateGenerationBatchCapacity(cfg.EffectiveNBatch(), generationReserve); err != nil {
		return fmt.Errorf("resolve batch sizing: %w", err)
	}
	effectivePrefill := min(prefillChunk, max(cfg.EffectiveNBatch()-generationReserve, 0))
	m.log(ctx, "batch-sizing", "status", "resolved",
		"configured-prefill-batch-size", configuredPrefillBatchSize,
		"prefill-batch-size", prefillChunk,
		"physical-batch-size", cfg.PhysicalBatchSize(),
		"image-batch-token-capacity", cfg.ImageBatchTokenCapacity(),
		"image-token-budget", cfg.ImageTokenBudget(),
		"nseq-max", cfg.NSeqMax(),
		"generation-rows-per-slot", generationRowsPerSlot,
		"generation-reserve", generationReserve,
		"effective-prefill", effectivePrefill,
		"effective-nbatch", cfg.EffectiveNBatch(),
		"effective-nubatch", cfg.EffectiveNUBatch(),
		"speculation-mode", plan.Mode,
		"speculation-active", plan.Active(),
		"automatic-padding", true)

	cfg.DefaultParams = resolveSamplingDefaults(cfg.DefaultParams, m.modelInfo.Metadata, cfg.ContextWindow())
	m.cfg = cfg
	return nil
}

func (m *Model) recordVRAM(ctx context.Context) *vram.Result {
	info := &m.modelInfo
	estimate, diag := calculateVRAMDiag(m.cfg, *info)
	info.VRAMTotal = int64(info.Size)
	if estimate != nil {
		info.VRAMTotal, info.SlotMemory = estimate.TotalVRAM, estimate.SlotMemory
	}

	// The SDK-side calculation can return slot-memory=0 for architectures
	// whose head_count_kv is stored as a per-layer ARRAY (notably
	// gemma3/gemma4). llama.cpp's gguf_kv_to_str returns false for ARRAY
	// values so those keys never make it into modelInfo.Metadata. The pool
	// (and the BUI display path it feeds) overlays a more accurate value
	// using sdk/tools/models.CalculateVRAM in that case.
	args := []any{"model_id", info.ID, "vram-total", humanBytes(info.VRAMTotal), "slot-memory", humanBytes(info.SlotMemory)}
	if !info.IsSpeechModel {
		nativeSWALayers, swaErr := llama.ModelNLayerSWA(m.model)
		args = append(args, "n-swa", info.NSWA, "native-swa-layers", nativeSWALayers, "native-swa-layers-available", swaErr == nil)
	}
	m.log(ctx, "calculate-vram", append(args, "diag", diag)...)
	metrics.SetVRAM(info.ID, info.VRAMTotal, info.SlotMemory)
	return estimate
}

func (m *Model) resolveModelParameters(ctx context.Context) error {
	template, err := retrieveTemplate(m.cfg, m.modelInfo.ID, m.model)
	if err != nil {
		return fmt.Errorf("retrieve-template: failed to retrieve model template: %w", err)
	}

	m.template = template
	m.modelInfo.Template = template

	// Use the loaded vocabulary's effective BOS policy. llama.cpp resolves
	// metadata defaults and model-family overrides while loading the vocab.
	m.vocab = llama.ModelGetVocab(m.model)
	m.addBOSToken = llama.VocabGetAddBOS(m.vocab)
	m.ctxParams = modelCtxParams(m.cfg, m.modelInfo)

	// Reflect the KV cache types that llama.cpp will actually use back into
	// cfg. When the user leaves CacheTypeK/V as GGMLTypeAuto, modelCtxParams
	// lets llama_context_default_params() pick (typically f16). Surfacing
	// those resolved values via ModelConfig() keeps user-facing diagnostics
	// honest — krn.ModelConfig().CacheTypeK now reports "f16" instead of
	// "auto" when no explicit value was set.
	m.cfg.CacheTypeK = GGMLTypeFromYZMA(m.ctxParams.TypeK)
	m.cfg.CacheTypeV = GGMLTypeFromYZMA(m.ctxParams.TypeV)

	m.log(ctx, "MODEL-INFO", "values", m.modelInfo.String(), "addBOSToken", m.addBOSToken)
	m.log(ctx, "MODEL-CONFIG", "values", m.cfg.String())
	logMoEConfig(ctx, m.cfg, m.log)
	logContextParamsTrace(ctx, m.ctxParams, m.cfg.ContextWindow(), m.log)

	m.suppressTokens = copySuppressTokens(m.vocab)
	m.paramsResolved = true
	return nil
}

// Each runtime releases its partial resources before NewModel frees adapters.
func (m *Model) initRuntime(ctx context.Context) error {
	nSlots := max(m.cfg.NSeqMax(), 1)
	switch {
	case m.modelInfo.IsDecisionModel:
		if err := initDecisionRuntime(m); err != nil {
			return err
		}
		if err := initDecisionProtocol(m); err != nil {
			<-m.decision.scheduler.stop()
			batchErr := m.decision.batch.free()
			m.decision = nil
			llama.Free(m.lctx)
			m.lctx = 0
			m.mem = 0
			return errors.Join(err, batchErr)
		}

	case m.modelInfo.IsEmbedModel || m.modelInfo.IsRerankModel:
		return initBatchSeqRuntime(ctx, m)

	default:
		return initGenerationRuntime(ctx, m, nSlots, m.cfg.speculationPlan)
	}
	return nil
}

// loadCapabilities discovers native bundle capabilities before runtime-specific
// configuration and initialization. The metadata projector lives with the Model;
// per-request contexts remain owned by their respective runtime.
func (m *Model) loadCapabilities(ctx context.Context) error {
	mi := m.modelInfo
	if !(mi.IsEmbedModel || mi.IsRerankModel) && m.projFile != "" {
		m.log(ctx, "loading-prof-file", "status", "started", "proj", path.Base(m.projFile))
		start := time.Now()
		mtmdCtx, err := mtmd.InitFromFile(m.projFile, m.model, mtmdContextParams(m.cfg, m.projDevice))
		if err != nil {
			return fmt.Errorf("init-mtmd-meta-context: %w", err)
		}
		m.mtmdMetaCtx = mtmdCtx
		metrics.AddProjFileLoadTime(mi.ID, time.Since(start))
		m.log(ctx, "loading-prof-file", "status", "completed", "proj", path.Base(m.projFile))
	}

	capabilities, err := mtmd.HelperGetCapabilities(m.model, m.mtmdMetaCtx)
	if err != nil {
		return fmt.Errorf("discover native capabilities: %w", err)
	}

	// Do not expose duplex support: Kronk does not implement a duplex runtime.
	capabilities.AudioDuplex = false
	m.mtmdCapsKnown = true
	m.mtmdCapabilities = capabilities
	return nil
}

func validateGenerationBatchCapacity(nBatch, generationReserve int) error {
	if nBatch >= generationReserve {
		return nil
	}

	return fmt.Errorf("derived NBatch=%d cannot hold the worst-case generation reserve of %d rows; increase PrefillBatchSize or reduce NSeqMax or NDraft", nBatch, generationReserve)
}

// modelParamsKeepalive holds backing buffers that the C side of llama.cpp
// reads via pointer during ModelLoadFromFile. They must outlive the load
// call; the caller passes this to loadModel which holds the
// references via runtime.KeepAlive across the load.
type modelParamsKeepalive struct {
	devices     []llama.GGMLBackendDevice
	tensorSplit []float32
	tensorBuft  []llama.TensorBuftOverride
}

// buildModelParams translates Config into llama.ModelParams. It mutates cfg
// (passed by pointer so the changes are visible to the caller): it fills
// cfg.TensorBuftOverrides when MoE compilation produces an implicit override
// list, and writes the resolved cfg.PtrSplitMode back when none was set so
// ModelConfig() reports the effective device-aware split mode.
func buildModelParams(ctx context.Context, cfg *Config, loadMTP bool, l applog.Logger) (llama.ModelParams, modelParamsKeepalive, error) {
	mParams := llama.ModelDefaultParams()
	var ka modelParamsKeepalive
	if loadMTP {
		mParams.LoadMTP = 1
	}

	if len(cfg.Devices) > 0 {
		resolved, err := resolveBackendDevices(cfg.Devices)
		if err != nil {
			return mParams, ka, fmt.Errorf("resolve-devices: %w", err)
		}
		if err := mParams.SetDevices(resolved); err != nil {
			return mParams, ka, fmt.Errorf("set-devices: %w", err)
		}
		ka.devices = resolved
	}

	// llama.cpp has a -1 default for loading all layers into the GPU
	// However, we want to make it convenient to write the configuration.
	// So, we default to invert these two values after loading them.
	switch {
	case cfg.PtrNGpuLayers == nil:
		mParams.NGpuLayers = -1
	case *cfg.PtrNGpuLayers == 0:
		mParams.NGpuLayers = -1
	case *cfg.PtrNGpuLayers == -1:
		mParams.NGpuLayers = 0
	default:
		mParams.NGpuLayers = int32(*cfg.PtrNGpuLayers)
	}

	// Set split mode for multi-GPU distribution. Match llama.cpp's layer-split
	// default unless the user explicitly selects another mode. Layer splitting
	// works across backends and can distribute a single GGUF across GPUs without
	// requiring row split-buffer support.
	switch cfg.PtrSplitMode {
	case nil:
		split := DefaultSplitMode(len(cfg.Devices))
		mParams.SplitMode = split.ToYZMAType()
		// Surface the resolved split mode back into cfg so ModelConfig() reports
		// the effective value instead of nil. Tensor mode is only present when
		// the caller or AutoTune selected it before model parameter construction.
		cfg.PtrSplitMode = &split
		l(ctx, "BUILD-MODEL-PARAMS", "split_mode", split.String(), "source", "resolved")
	default:
		mParams.SplitMode = (*cfg.PtrSplitMode).ToYZMAType()
	}

	if cfg.PtrMainGPU != nil {
		mParams.MainGpu = int32(*cfg.PtrMainGPU)
	}

	// TensorSplit: proportional distribution of layers across multiple GPUs.
	if len(cfg.TensorSplit) > 0 {
		ka.tensorSplit = make([]float32, len(cfg.TensorSplit))
		copy(ka.tensorSplit, cfg.TensorSplit)
		mParams.TensorSplit = &ka.tensorSplit[0]
	}

	// Compile MoEConfig into TensorBuftOverrides if applicable.
	// Explicit TensorBuftOverrides take highest precedence.
	if cfg.PtrMoE != nil && len(cfg.TensorBuftOverrides) == 0 {
		switch cfg.PtrMoE.Mode {
		case MoEModeExpertsCPU:
			cfg.TensorBuftOverrides = []string{"moe-experts"}
		case MoEModeKeepTopN:
			if cfg.PtrMoE.PtrKeepExpertsOnGPUForTopNLayers != nil {
				topN := *cfg.PtrMoE.PtrKeepExpertsOnGPUForTopNLayers
				if topN == 0 {
					cfg.TensorBuftOverrides = []string{"moe-experts"}
				} else {
					data, err := gguf.ReadHeaderBytes(cfg.ModelFiles[0])
					if err != nil {
						return mParams, ka, fmt.Errorf("moe-placement: %w", err)
					}
					metadata, err := gguf.ParseMetadata(data)
					if err != nil {
						return mParams, ka, fmt.Errorf("moe-placement: %w", err)
					}
					blockCount := arch.Resolve(metadata).Dimensions.BlockCount
					for block := int64(0); block < blockCount-int64(topN); block++ {
						cfg.TensorBuftOverrides = append(cfg.TensorBuftOverrides, fmt.Sprintf("moe-experts:block:%d", block))
					}
				}
			}
		case MoEModeExpertsGPU, MoEModeAuto, MoEModeCustom, MoEMode{}:
			// No overrides needed
		}
	}

	// TensorBuftOverrides: force specific tensors to run on CPU.
	if len(cfg.TensorBuftOverrides) > 0 {
		overrides, err := parseTensorBuftOverrides(cfg.TensorBuftOverrides)
		if err != nil {
			return mParams, ka, fmt.Errorf("tensor-buft-overrides: %w", err)
		}
		if err := mParams.SetTensorBufOverrides(overrides); err != nil {
			return mParams, ka, fmt.Errorf("set-tensor-buft-overrides: %w", err)
		}
		ka.tensorBuft = overrides
	}

	mParams.LazyMode = cfg.LazyMode.ToYZMAType()
	mParams.LoadMode = cfg.LoadMode.ToYZMAType()
	logModelParamsTrace(ctx, mParams, cfg.Devices, cfg.TensorSplit, cfg.TensorBuftOverrides, l)

	return mParams, ka, nil
}

// applyNUMA initializes the llama.cpp NUMA strategy. NUMA init must happen
// once before any model load.
func applyNUMA(ctx context.Context, cfg Config, l applog.Logger) {
	if cfg.NUMA.IsZero() {
		return
	}

	var numaStrategy llama.NumaStrategy
	switch cfg.NUMA {
	case NUMADistribute:
		numaStrategy = llama.NumaStrategyDistribute
	case NUMAIsolate:
		numaStrategy = llama.NumaStrategyIsolate
	case NUMANumactl:
		numaStrategy = llama.NumaStrategyNumactl
	case NUMAMirror:
		numaStrategy = llama.NumaStrategyMirror
	}
	llama.NumaInit(numaStrategy)
	l(ctx, "NUMA", "strategy", cfg.NUMA)
}

// loadModel performs the actual GGUF load. The keepalive struct keeps the
// parameter-backing buffers alive across the C call.
func loadModel(ctx context.Context, l applog.Logger, modelFiles []string, mParams llama.ModelParams, ka modelParamsKeepalive) (llama.Model, time.Duration, error) {
	loadStart := time.Now()
	mdl, err := loadModelFromFiles(ctx, l, modelFiles, mParams)
	runtime.KeepAlive(ka.devices)
	runtime.KeepAlive(ka.tensorSplit)
	runtime.KeepAlive(ka.tensorBuft)

	if err != nil {
		return 0, 0, fmt.Errorf("load-model-from-files: unable to load model: %w", err)
	}

	return mdl, time.Since(loadStart), nil
}

// logMoEConfig emits a single MOE-CONFIG line summarizing the effective MoE
// settings. Skipped for unconfigured/auto modes since there is nothing
// meaningful to report.
func logMoEConfig(ctx context.Context, cfg Config, l applog.Logger) {
	if cfg.PtrMoE == nil || cfg.PtrMoE.Mode.IsZero() || cfg.PtrMoE.Mode == MoEModeAuto {
		return
	}

	topN := 0
	if cfg.PtrMoE.PtrKeepExpertsOnGPUForTopNLayers != nil {
		topN = *cfg.PtrMoE.PtrKeepExpertsOnGPUForTopNLayers
	}

	overrides := cfg.TensorBuftOverrides
	if overrides == nil {
		overrides = []string{}
	}

	l(ctx, "MOE-CONFIG",
		"mode", cfg.PtrMoE.Mode.String(),
		"experts_on_gpu_layers", topN,
		"overrides_applied", fmt.Sprintf("%v", overrides),
	)
}

// logContextParamsTrace emits the multi-line LLAMA-CONTEXT-PARAMS dump used
// for post-load diagnostics.
func logContextParamsTrace(ctx context.Context, ctxParams llama.ContextParams, contextWindow int, l applog.Logger) {
	faName := "unknown"
	switch ctxParams.FlashAttentionType {
	case llama.FlashAttentionTypeAuto:
		faName = "auto"
	case llama.FlashAttentionTypeDisabled:
		faName = "disabled"
	case llama.FlashAttentionTypeEnabled:
		faName = "enabled"
	}

	typeKName := GGMLTypeFromYZMA(ctxParams.TypeK).String()
	typeVName := GGMLTypeFromYZMA(ctxParams.TypeV).String()

	l(ctx, "LLAMA-CONTEXT-PARAMS", "values", fmt.Sprintf("\nAbortCallbackSet[%t]\nAttentionType[%d]\nCtxOtherSet[%t]\nCtxType[%d]\nEmbeddings[%d]\nEvalCallbackSet[%t]\nFlashAttentionType[%s]\nKVUnified[%d]\nNBatch[%d]\nNCtxTotal[%d]\nNCtxPerSeq[%d]\nNOutputsMax[%d]\nNOutputsMaxPerSeq[%d]\nNRsSeq[%d]\nNSamplers[%d]\nNSeqMax[%d]\nNThreads[%d]\nNThreadsBatch[%d]\nNUBatch[%d]\nNoPerf[%d]\nOffloadKQV[%d]\nOpOffload[%d]\nPoolingType[%d]\nRopeFreqBase[%g]\nRopeFreqScale[%g]\nRopeScalingType[%d]\nSamplersSet[%t]\nSwaFull[%d]\nTypeK[%s]\nTypeV[%s]\nYarnAttnFactor[%g]\nYarnBetaFast[%g]\nYarnBetaSlow[%g]\nYarnExtFactor[%g]\nYarnOrigCtx[%d]\n",
		ctxParams.AbortCallback != 0, ctxParams.AttentionType, ctxParams.CtxOther != 0, ctxParams.CtxType,
		ctxParams.Embeddings, ctxParams.CbEval != 0, faName, ctxParams.KVUnified,
		ctxParams.NBatch, ctxParams.NCtx, contextWindow, ctxParams.NOutputsMax, ctxParams.NOutputsMaxPerSeq, ctxParams.NRsSeq, ctxParams.NSamplers,
		ctxParams.NSeqMax, ctxParams.NThreads, ctxParams.NThreadsBatch, ctxParams.NUbatch, ctxParams.NoPerf,
		ctxParams.Offload_kqv, ctxParams.OpOffload, ctxParams.PoolingType, ctxParams.RopeFreqBase,
		ctxParams.RopeFreqScale, ctxParams.RopeScalingType, ctxParams.Samplers != 0, ctxParams.SwaFull,
		typeKName, typeVName, ctxParams.YarnAttnFactor, ctxParams.YarnBetaFast, ctxParams.YarnBetaSlow,
		ctxParams.YarnExtFactor, ctxParams.YarnOrigCtx))
}

// logModelParamsTrace emits the translated llama.ModelParams before loading.
// Pointer-backed arrays use their configured values so diagnostics remain
// readable without exposing process addresses.
func logModelParamsTrace(ctx context.Context, params llama.ModelParams, deviceNames []string, tensorSplit []float32, tensorBuftOverrides []string, l applog.Logger) {
	l(ctx, "LLAMA-MODEL-PARAMS", "values", fmt.Sprintf("\nCheckTensors[%d]\nDevices[%v]\nKvOverridesSet[%t]\nLazyMode[%d]\nLoadMode[%s]\nLoadMTP[%d]\nMainGPU[%d]\nNGpuLayers[%d]\nNoAlloc[%d]\nNoHost[%d]\nProgressCallbackSet[%t]\nProgressCallbackUserDataSet[%t]\nSplitMode[%s]\nTensorBuftOverrides[%v]\nTensorSplit[%v]\nUseExtraBufts[%d]\nVocabOnly[%d]\n",
		params.CheckTensors, deviceNames, params.KvOverrides != 0, params.LazyMode, loadModeName(params.LoadMode), params.LoadMTP,
		params.MainGpu, params.NGpuLayers, params.NoAlloc, params.NoHost, params.ProgressCallback != 0, params.ProgressCallbackUserData != 0, SplitModeFromYZMA(params.SplitMode).String(),
		tensorBuftOverrides, tensorSplit, params.UseExtraBufts, params.VocabOnly))
}

// initGenerationRuntime wires up the generation-only runtime: primary llama
// context, KV memory, IMC sessions, family plugin, batch engine, and the
// optional draft model for speculative decoding. On error the helper frees
// any partial state it created, but leaves m.model for the caller to free.
func initGenerationRuntime(ctx context.Context, m *Model, nSlots int, plan internalspec.Plan) error {
	lctx, err := llama.InitFromModel(m.model, m.ctxParams)
	// llama.cpp copies the path during initialization. Draft contexts that
	// inherit target parameters must not inherit its file mapping policy.
	m.ctxParams.KvOffloadDir = nil
	if err != nil {
		return fmt.Errorf("init-from-model: unable to init context: %w", err)
	}

	wantCtxSeq := uint32(m.cfg.ContextWindow())
	if m.ctxParams.KVUnified != 0 {
		// Unified NCtxSeq describes the shared, possibly padded allocation.
		// Request budgeting still uses cfg.ContextWindow, not this value.
		wantCtxSeq = llama.NCtx(lctx)
	}
	if gotCtxSeq := llama.NCtxSeq(lctx); gotCtxSeq != wantCtxSeq {
		llama.Free(lctx)
		return fmt.Errorf("init-from-model: context per sequence got %d, want %d", gotCtxSeq, wantCtxSeq)
	}

	// llama.cpp can clamp the requested capacities to the native context size.
	// Keep the scheduler, draft contexts, and user-facing diagnostics in agreement.
	m.cfg.nBatch = int(llama.NBatch(lctx))
	m.cfg.nUBatch = int(llama.NUBatch(lctx))
	m.ctxParams.NBatch = uint32(m.cfg.nBatch)
	m.ctxParams.NUbatch = uint32(m.cfg.nUBatch)
	reason := "requested-or-default"
	switch {
	case plan.MTP() && plan.Active() && m.cfg.PtrPhysicalBatchSize == nil:
		reason = "active-mtp-policy"
	case m.cfg.nUBatch < m.cfg.PhysicalBatchSize():
		reason = "native-logical-capacity-limit"
	case m.cfg.PtrPhysicalBatchSize != nil && m.cfg.nUBatch > m.cfg.PhysicalBatchSize():
		reason = "image-capacity-floor"
	}
	m.log(ctx, "batch-sizing", "status", "native-resolved",
		"physical-batch-size", m.cfg.PhysicalBatchSize(),
		"effective-nbatch", m.cfg.nBatch, "effective-nubatch", m.cfg.nUBatch, "reason", reason)

	mem, err := llama.GetMemory(lctx)
	if err != nil {
		llama.Free(lctx)
		return fmt.Errorf("get-memory: unable to get memory: %w", err)
	}

	llama.MemoryClear(mem, true)

	m.lctx = lctx
	m.mem = mem
	m.ctxParams.NRsSeq = llama.NRsSeq(lctx)

	// Initialize the IMC session pool. The default matches generation admission
	// capacity, while an explicit IMCSessionCapacity lets operators retain a
	// larger warm conversation working set. Config validation keeps the identity
	// count at least as large as generation admission capacity. Actual decode
	// concurrency stays capped at nSlots.
	// Sessions retain their KV state in RAM so any session can run on any free
	// slot. Checkpoint buffers are allocated lazily on first use.
	if m.cfg.IncrementalCache() && m.cfg.IMCRAMCopy() {
		nSessions := m.cfg.IMCSessionCapacity()
		m.imcSessions = make([]*imcSession, nSessions)
		m.imcSystemCaches = make([]*imcSystemCache, nSessions)
		for i := range nSessions {
			session := imcSession{
				id:      i,
				cache:   &imcPrefix{},
				seqID:   imcSeqIDUnbound,
				kvState: &imcCheckpoint{},
			}
			m.imcSessions[i] = &session
			m.imcSystemCaches[i] = &imcSystemCache{id: i}
		}
	}

	// Select the parser plugin once at load time. The selected
	// parser lives on *Model for the lifetime of the model and
	// provides the per-slot state machine and tool-call parser used by
	// the batch engine. Embed/rerank models do not reach this branch,
	// so m.parser stays nil for them.
	fp := Fingerprint{
		ChatTemplate: m.template.Script,
		Architecture: m.modelInfo.profile.Architecture,
		ModelName:    m.modelInfo.ID,
	}

	m.log(ctx, "select-parser",
		"status", "fingerprint",
		"model", fp.ModelName,
		"arch", fp.Architecture,
		"template-len", len(fp.ChatTemplate),
	)

	m.parser = selectParser(fp)

	if m.parser == nil {
		return m.cleanupGenerationRuntime(ctx, fmt.Errorf("select-parser: no parser registered for %q (register a catch-all parser at bootstrap)", m.modelInfo.ID))
	}

	if parser, ok := m.parser.(*builtinParser); ok {
		parser.vocab = m.vocab
	}

	m.log(ctx, "select-parser",
		"status", "selected",
		"model", fp.ModelName,
		"parser", m.parser.Name(),
	)

	if err := m.applyAdapters(lctx); err != nil {
		return m.cleanupGenerationRuntime(ctx, fmt.Errorf("init-generation-runtime: %w", err))
	}

	// Initialize draft model for speculative decoding. selectAndLoadDraft
	// picks between an explicit separate-GGUF draft, a compatible separate-file
	// MTP head, and an auto-detected MTP head inside the target GGUF. Returns
	// (nil, nil) when no draft applies.
	draft, err := selectAndLoadDraft(ctx, m.log, m.cfg, lctx, m.model, m.ctxParams, plan)
	if err != nil {
		return m.cleanupGenerationRuntime(ctx, fmt.Errorf("load-draft-model: %w", err))
	}
	m.draft = draft
	if plan.Active() && m.draft == nil {
		return m.cleanupGenerationRuntime(ctx, fmt.Errorf("load-draft-model: selected speculation implementation did not create a drafter"))
	}
	if err := m.applyAdaptersToDraft(m.draft); err != nil {
		return m.cleanupGenerationRuntime(ctx, err)
	}

	// Only checkpoint-capable independent draft KV gets a session store.
	// Target and draft snapshots are published at the same accepted boundary;
	// shared-KV strategies restore through the target and never get a store.
	_, externalizesDraftKV := m.draft.(draftKVExternalizer)
	if m.cfg.IncrementalCache() && externalizesDraftKV {
		for _, sess := range m.imcSessions {
			sess.draftKVState = &imcCheckpoint{}
		}
	}

	if m.cfg.Storage.Store != nil {
		identity, err := m.imcStorageCompatibility(ctx)
		if err != nil {
			m.log(ctx, "imc-storage", "status", "disabled", "err", err)
		} else {
			m.imcCompatibility = identity
		}
	}

	m.batch, err = newBatchEngine(m, nSlots)
	if err != nil {
		return m.cleanupGenerationRuntime(ctx, err)
	}
	m.batch.start(ctx)

	return nil
}

// cleanupGenerationRuntime releases partially initialized generation state.
// The order mirrors Unload: draft, batch, primary context, then session stores.
func (m *Model) cleanupGenerationRuntime(ctx context.Context, cause error) error {
	if m.draft != nil {
		m.draft.unload()
		m.draft = nil
	}
	if m.batch != nil {
		if err := m.batch.stop(ctx); err != nil {
			return errors.Join(cause, fmt.Errorf("cleanup-generation-runtime: %w", err))
		}
		m.batch.freeBatch()
		m.batch = nil
	}
	if m.lctx != 0 {
		llama.Synchronize(m.lctx)
		llama.Free(m.lctx)
		m.lctx = 0
		m.mem = 0
	}

	cleanupErrs := []error{cause}
	for i, sess := range m.imcSessions {
		if sess == nil {
			continue
		}
		if err := sess.rollbackState.Close(); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("cleanup-generation-runtime: session[%d] rollback store: %w", i, err))
		}
		if err := sess.rollbackDraftState.Close(); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("cleanup-generation-runtime: session[%d] draft rollback store: %w", i, err))
		}
		if sess.kvState != nil {
			if err := sess.kvState.Close(); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Errorf("cleanup-generation-runtime: session[%d] store: %w", i, err))
			}
		}
		if sess.draftKVState != nil {
			if err := sess.draftKVState.Close(); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Errorf("cleanup-generation-runtime: session[%d] draft store: %w", i, err))
			}
		}
	}
	for i, cache := range m.imcSystemCaches {
		if cache == nil {
			continue
		}
		if cache.kvState != nil {
			if err := cache.kvState.Close(); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Errorf("cleanup-generation-runtime: system-cache[%d] store: %w", i, err))
			}
		}
		if cache.draftKVState != nil {
			if err := cache.draftKVState.Close(); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Errorf("cleanup-generation-runtime: system-cache[%d] draft store: %w", i, err))
			}
		}
	}
	m.imcSessions = nil
	m.imcSystemCaches = nil
	m.parser = nil

	return errors.Join(cleanupErrs...)
}

// loadDraftModel loads the draft model for speculative decoding. It creates
// a separate model, context, and greedy sampler. The draft model uses the
// same context window as the target to support long prompts.
func loadDraftModel(ctx context.Context, log applog.Logger, cfg Config, targetModel llama.Model, targetCtxParams llama.ContextParams) (*classicDrafter, error) {
	dCfg := cfg.PtrDraftModel

	// Load draft model.
	mParams := llama.ModelDefaultParams()
	mParams.LazyMode = cfg.LazyMode.ToYZMAType()
	mParams.LoadMode = cfg.LoadMode.ToYZMAType()
	switch {
	case dCfg.PtrNGpuLayers == nil:
		mParams.NGpuLayers = -1
	case *dCfg.PtrNGpuLayers == 0:
		mParams.NGpuLayers = -1
	case *dCfg.PtrNGpuLayers == -1:
		mParams.NGpuLayers = 0
	default:
		mParams.NGpuLayers = int32(*dCfg.PtrNGpuLayers)
	}

	var draftDevicesBuf []llama.GGMLBackendDevice
	if len(dCfg.Devices) > 0 {
		resolved, err := resolveBackendDevices(dCfg.Devices)
		if err != nil {
			return nil, fmt.Errorf("draft-resolve-devices: %w", err)
		}
		if err := mParams.SetDevices(resolved); err != nil {
			return nil, fmt.Errorf("draft-set-devices: %w", err)
		}
		draftDevicesBuf = resolved
	}

	if dCfg.PtrMainGPU != nil {
		mParams.MainGpu = int32(*dCfg.PtrMainGPU)
	}

	var draftTensorSplitBuf []float32
	if len(dCfg.TensorSplit) > 0 {
		draftTensorSplitBuf = make([]float32, len(dCfg.TensorSplit))
		copy(draftTensorSplitBuf, dCfg.TensorSplit)
		mParams.TensorSplit = &draftTensorSplitBuf[0]
	}

	mtpArchitecture, err := modelFilesMTPArchitecture(dCfg.ModelFiles)
	if err != nil {
		return nil, fmt.Errorf("draft-detect-mtp-metadata: %w", err)
	}
	if modelprofile.MTPEnabled(mtpArchitecture) {
		mParams.LoadMTP = 1
	}
	logModelParamsTrace(ctx, mParams, dCfg.Devices, dCfg.TensorSplit, nil, log)

	log(ctx, "draft-model", "status", "loading",
		"files", fmt.Sprintf("%v", dCfg.ModelFiles),
		"devices", fmt.Sprintf("%v", dCfg.Devices),
		"nDraft", dCfg.NDraft,
		"gpu_layers", mParams.NGpuLayers)

	dModel, err := loadModelFromFiles(ctx, log, dCfg.ModelFiles, mParams)
	runtime.KeepAlive(draftDevicesBuf)
	runtime.KeepAlive(draftTensorSplitBuf)
	if err != nil {
		return nil, fmt.Errorf("unable to load draft model: %w", err)
	}

	// Validate vocabulary compatibility.
	dVocab := llama.ModelGetVocab(dModel)
	targetVocab := llama.ModelGetVocab(targetModel)
	targetVocabSize := llama.VocabNTokens(targetVocab)
	draftVocabSize := llama.VocabNTokens(dVocab)

	log(ctx, "draft-model", "status", "vocab-check",
		"target_vocab", targetVocabSize, "draft_vocab", draftVocabSize)

	if draftVocabSize != targetVocabSize {
		llama.ModelFree(dModel)
		return nil, fmt.Errorf("vocabulary mismatch: target has %d tokens, draft has %d tokens",
			targetVocabSize, draftVocabSize)
	}

	// Create draft context with same context window as target.
	dCtxParams := llama.ContextDefaultParams()
	dCtxParams.NCtx = targetCtxParams.NCtx
	dCtxParams.NBatch = targetCtxParams.NBatch
	dCtxParams.NUbatch = targetCtxParams.NUbatch
	dCtxParams.NSeqMax = 1
	dCtxParams.KVUnified = targetCtxParams.KVUnified
	dCtxParams.FlashAttentionType = targetCtxParams.FlashAttentionType
	dCtxParams.TypeAct = targetCtxParams.TypeAct
	dCtxParams.NThreads = targetCtxParams.NThreads
	dCtxParams.NThreadsBatch = targetCtxParams.NThreadsBatch

	dLctx, err := llama.InitFromModel(dModel, dCtxParams)
	if err != nil {
		llama.ModelFree(dModel)
		return nil, fmt.Errorf("unable to init draft context: %w", err)
	}

	dMem, err := llama.GetMemory(dLctx)
	if err != nil {
		llama.Free(dLctx)
		llama.ModelFree(dModel)
		return nil, fmt.Errorf("unable to get draft memory: %w", err)
	}

	llama.MemoryClear(dMem, true)

	// Create a context-bound batch shared by prefill and single-token drafting.
	batch, err := newExtendedBatch(dLctx)
	if err != nil {
		llama.Free(dLctx)
		llama.ModelFree(dModel)
		return nil, fmt.Errorf("unable to create draft batch: %w", err)
	}

	// Create greedy sampler for draft model (temperature=0 for speed).
	draftSuppressTokens := copySuppressTokens(dVocab)
	sampler := llama.SamplerChainInit(llama.SamplerChainDefaultParams())
	addSuppressTokenSampler(sampler, dVocab, draftSuppressTokens)
	llama.SamplerChainAdd(sampler, llama.SamplerInitGreedy())

	// Pre-allocate reusable buffers for speculative sampling.
	nVocab := int(llama.VocabNTokens(dVocab))

	return &classicDrafter{c: &draftCore{
		model:          dModel,
		vocab:          dVocab,
		suppressTokens: draftSuppressTokens,
		lctx:           dLctx,
		mem:            dMem,
		sampler:        sampler,
		batch:          batch,
		nDraft:         dCfg.NDraft,
		draftBuf:       make([]llama.Token, 0, dCfg.NDraft),
		targetProbs:    make([]float32, nVocab),
	}}, nil
}

// buildDraftSampler creates a sampler chain for draft token generation that
// matches the request's sampling parameters. This ensures the draft model's
// proposal distribution q(x) is consistent with the request's temperature,
// top-k, and other settings.
func buildDraftSampler(vocab llama.Vocab, suppressTokens []llama.Token, params Params, seed uint32) llama.Sampler {
	chain := llama.SamplerChainInit(llama.SamplerChainDefaultParams())
	addSuppressTokenSampler(chain, vocab, suppressTokens)

	// Build chain in the standard order: truncation → temperature → dist.
	llama.SamplerChainAdd(chain, llama.SamplerInitTopK(params.TopK))
	llama.SamplerChainAdd(chain, llama.SamplerInitTopP(params.TopP, 0))
	llama.SamplerChainAdd(chain, llama.SamplerInitMinP(params.MinP, 0))
	llama.SamplerChainAdd(chain, llama.SamplerInitTempExt(params.Temperature, 0, 1.0))
	llama.SamplerChainAdd(chain, llama.SamplerInitDist(seed))

	return chain
}

func loadModelFromFiles(ctx context.Context, log applog.Logger, modelFiles []string, params llama.ModelParams) (llama.Model, error) {
	// The first shard supplies llama.cpp's hyperparameters. Some load modes
	// skip estimation and speculation probes, so validate before either native call.
	data, err := gguf.ReadHeaderBytes(modelFiles[0])
	if err != nil {
		return 0, fmt.Errorf("model-load: %w", err)
	}

	if _, err := gguf.ParseMetadata(data); err != nil {
		return 0, fmt.Errorf("model-load: %w", err)
	}

	baseModelFile := path.Base(modelFiles[0])
	loadMode := loadModeName(params.LoadMode)

	log(ctx, "loading model from file", "status", "started", "model", baseModelFile, "load-mode", loadMode)
	defer log(ctx, "loading model from file", "status", "completed", "model", baseModelFile, "load-mode", loadMode)

	_, span := otel.AddSpan(ctx, "model-file-load-time",
		attribute.String("model-file", baseModelFile),
	)
	defer span.End()

	var mdl llama.Model

	switch len(modelFiles) {
	case 1:
		mdl, err = llama.ModelLoadFromFile(modelFiles[0], params)
		if err != nil {
			return 0, fmt.Errorf("model-load-from-file: unable to load model: %w", err)
		}

	default:
		mdl, err = llama.ModelLoadFromSplits(modelFiles, params)
		if err != nil {
			return 0, fmt.Errorf("model-load-from-splits: unable to load model from split: %w", err)
		}
	}

	return mdl, nil
}

func loadModeName(loadMode llama.LoadMode) string {
	if loadMode == llama.LoadModeDirectIO {
		return LoadModeDirectIO.String()
	}
	return llama.LoadModeName(loadMode)
}

// retrieveTemplate resolves the Jinja chat template for a model. The
// resolution order, from highest to lowest priority:
//
//  1. cfg.JinjaScript — request-scoped in-memory template override.
//  2. cfg.JinjaFile — explicit "template:" entry in model_config.yaml.
//  3. <jinjaDir>/<modelID>.jinja — exact match on the model id (e.g.
//     "Qwopus3.5-4B-Coder.Q8_0.jinja"), letting operators target a
//     specific quant.
//  4. <jinjaDir>/<stripQuantSuffix(modelID)>.jinja — match against the
//     base model name with any trailing quant tag removed (e.g.
//     "Qwopus3.5-4B-Coder.jinja"), so one file covers every quant of
//     the same model.
//  5. The GGUF-embedded "tokenizer.chat_template" — original fallback.
//
// Auto-discovery (steps 3-4) lets users drop a .jinja file into
// <basePath>/jinja/ and have it applied without editing model_config.yaml.
func retrieveTemplate(cfg Config, modelID string, mdl llama.Model) (Template, error) {
	if cfg.JinjaScript != "" {
		return Template{
			FileName: "playground-custom",
			Script:   cfg.JinjaScript,
		}, nil
	}

	if cfg.JinjaFile != "" {
		data, err := readJinjaTemplate(cfg.JinjaFile)
		if err != nil {
			return Template{}, fmt.Errorf("read-jinja-template: failed to read jinja template: %w", err)
		}

		if data == "" {
			return Template{}, fmt.Errorf("read-jinja-template: jinja template is empty")
		}

		return Template{
			FileName: cfg.JinjaFile,
			Script:   data,
		}, nil
	}

	if tmpl, ok := autoDiscoverTemplate(modelID, cfg.BasePath); ok {
		return tmpl, nil
	}

	data := llama.ModelChatTemplate(mdl, "")
	if data == "" {
		data, _ = llama.ModelMetaValStr(mdl, "tokenizer.chat_template")
	}

	return Template{
		FileName: "tokenizer.chat_template",
		Script:   data,
	}, nil
}

// autoDiscoverTemplate searches the base path's jinja directory for a template
// matching the model id. It tries the full id first, then the id with any
// trailing quant suffix stripped. Returns (Template{}, false) when nothing
// matches or the model id is empty. An empty base path uses environment/home defaults.
func autoDiscoverTemplate(modelID string, basePath string) (Template, bool) {
	if modelID == "" {
		return Template{}, false
	}

	jinjaDir := defaults.JinjaDir(basePath)

	candidates := []string{modelID}
	if stripped := stripQuantSuffix(modelID); stripped != "" && stripped != modelID {
		candidates = append(candidates, stripped)
	}

	for _, name := range candidates {
		filePath := filepath.Join(jinjaDir, name+".jinja")

		data, err := readJinjaTemplate(filePath)
		if err != nil || data == "" {
			continue
		}

		return Template{
			FileName: filePath,
			Script:   data,
		}, true
	}

	return Template{}, false
}

var errModelUnloading = errors.New("model is unloading")

// Ready reports whether the model can accept inference requests. A busy
// engine remains ready. Unload or a terminal engine failure closes admission.
func (m *Model) Ready() bool {
	m.readyMu.Lock()
	defer m.readyMu.Unlock()

	if m.unloaded.Load() {
		return false
	}

	var closed <-chan struct{}
	switch {
	case m.batchSeq != nil:
		closed = m.batchSeq.admissionCh
	case m.decision != nil:
		closed = m.decision.scheduler.admissionCh
	case m.speech != nil:
		closed = m.speech.stopCh
	case m.batch != nil:
		closed = m.batch.admissionCh
	default:
		return false
	}

	select {
	case <-closed:
		return false
	default:
		return true
	}
}

func (m *Model) beginActiveOperation() error {
	if m.unloaded.Load() {
		return errModelUnloading
	}

	m.activeStreams.Add(1)
	if m.unloaded.Load() {
		m.activeStreams.Add(-1)
		return errModelUnloading
	}
	metrics.AddPoolActiveStreams(m.modelInfo.ID, 1)

	return nil
}

func (m *Model) endActiveOperation() int32 {
	remaining := m.activeStreams.Add(-1)
	metrics.AddPoolActiveStreams(m.modelInfo.ID, -1)
	return remaining
}

func (m *Model) Unload(ctx context.Context) error {
	if !m.unloadMu.TryLock() {
		return errors.New("unload: already in progress")
	}
	defer m.unloadMu.Unlock()

	if m.unloadComplete {
		return nil
	}

	// Finish any probe reading the engine pointers. Later probes return false
	// without waiting for native cleanup or touching the released engines.
	m.readyMu.Lock()
	m.unloaded.Store(true)
	m.readyMu.Unlock()

	if _, exists := ctx.Deadline(); !exists {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}

	// Stop the batch engine if running.
	hasBatch := m.batch != nil
	if hasBatch {
		if err := m.batch.stop(ctx); err != nil {
			return fmt.Errorf("unload: %w", err)
		}
	}

	hasBatchSeq := m.batchSeq != nil
	if hasBatchSeq {
		if err := m.batchSeq.stop(ctx); err != nil {
			return fmt.Errorf("unload: %w", err)
		}
	}

	hasDecision := m.decision != nil
	if hasDecision {
		select {
		case <-m.decision.scheduler.stop():
		case <-ctx.Done():
			return fmt.Errorf("unload: stop decision engine: %w", ctx.Err())
		}
	}

	if m.speech != nil {
		if err := m.speech.stop(ctx); err != nil {
			return fmt.Errorf("unload: %w", err)
		}
	}

	m.log(ctx, "unload", "status", "waiting-for-streams", "active", m.activeStreams.Load())

	if err := drain.Wait(ctx, &m.activeStreams); err != nil {
		return fmt.Errorf("unload: cannot unload %d active streams: %w", m.activeStreams.Load(), err)
	}

	m.log(ctx, "unload", "status", "streams-drained")

	// Free draft model resources if loaded. Each strategy frees its own
	// resources in the correct order (classic frees its model; MTP shares
	// the target's model and skips ModelFree). See draft.go.
	if m.draft != nil {
		m.draft.unload()
		m.draft = nil
		m.log(ctx, "unload", "status", "draft-model-freed")
	}

	// Free batch buffer before context (batch references context internals).
	if hasBatch {
		m.batch.freeBatch()
	}
	var decisionBatchErr error
	if hasDecision {
		decisionBatchErr = m.decision.batch.free()
	}

	var batchSeqErr error
	if hasBatchSeq {
		batchSeqErr = m.batchSeq.freeBatch()
	}

	// Speech helpers borrow both the primary context and shared decoder.
	// Release them and their voice conditioning before either context is freed.
	if m.speech != nil {
		m.speech.free()
		m.speech = nil
	}

	// Free the primary generation, decision, or sequence-batch context if it
	// exists. Its owner goroutine and reusable batch are already gone.
	var batchSeqContextErr error
	if m.lctx != 0 {
		if hasBatchSeq {
			batchSeqContextErr = freeBatchSeqContext(m.lctx)
		} else {
			llama.Synchronize(m.lctx)
			llama.Free(m.lctx)
		}
	}
	if hasBatchSeq {
		m.batchSeq = nil
		m.lctx = 0
		m.mem = 0
	}
	if hasDecision {
		m.decision = nil
		m.lctx = 0
		m.mem = 0
	}

	// Release per-session RAM checkpoint resources.
	// Errors are logged and otherwise ignored — the model is going away.
	for i, sess := range m.imcSessions {
		if sess == nil {
			continue
		}
		if err := sess.rollbackState.Close(); err != nil {
			m.log(ctx, "unload", "status", "rollback-session-store-close-failed", "session", i, "err", err.Error())
		}
		if err := sess.rollbackDraftState.Close(); err != nil {
			m.log(ctx, "unload", "status", "draft-rollback-session-store-close-failed", "session", i, "err", err.Error())
		}
		if sess.kvState != nil {
			if err := sess.kvState.Close(); err != nil {
				m.log(ctx, "unload", "status", "session-store-close-failed", "session", i, "err", err.Error())
			}
		}
		if sess.draftKVState != nil {
			if err := sess.draftKVState.Close(); err != nil {
				m.log(ctx, "unload", "status", "draft-session-store-close-failed", "session", i, "err", err.Error())
			}
		}
	}
	for i, cache := range m.imcSystemCaches {
		if cache == nil {
			continue
		}
		if cache.kvState != nil {
			if err := cache.kvState.Close(); err != nil {
				m.log(ctx, "unload", "status", "system-cache-store-close-failed", "cache", i, "err", err.Error())
			}
		}
		if cache.draftKVState != nil {
			if err := cache.draftKVState.Close(); err != nil {
				m.log(ctx, "unload", "status", "system-cache-draft-store-close-failed", "cache", i, "err", err.Error())
			}
		}
	}
	// Free the long-lived metadata mtmd context before the model. mtmd
	// holds references into the loaded llama model, so the order matters.
	// Per-request slot mtmd contexts are freed in freeSlotResources during
	// stop()/drainSlots; by the time we get here they are all gone.
	if m.mtmdMetaCtx != 0 {
		mtmd.Free(m.mtmdMetaCtx)
		m.mtmdMetaCtx = 0
	}

	adapterErr := m.freeAdapters()
	llama.ModelFree(m.model)
	m.unloadComplete = true

	if err := errors.Join(batchSeqErr, batchSeqContextErr, decisionBatchErr, adapterErr); err != nil {
		return fmt.Errorf("unload: %w", err)
	}

	return nil
}

func (m *Model) Config() Config {
	cfg := m.cfg
	if cfg.ChatTemplateKwargs != nil {
		cfg.ChatTemplateKwargs = cfg.ChatTemplateKwargs.Clone()
	}
	return cfg
}

func (m *Model) ModelInfo() ModelInfo {
	return m.modelInfo
}

// InputCapabilities describes detected chat inputs for the loaded model,
// projector, and native build. Available is false when detection is unavailable;
// the remaining fields must not then be interpreted as confirmed support.
type InputCapabilities struct {
	Available bool `json:"available"`
	Chat      bool `json:"chat"`
	Vision    bool `json:"vision"`
	Audio     bool `json:"audio"`
}

// InputCapabilities returns cached runtime input capabilities. Native output
// capabilities do not imply that Kronk implements those output pipelines.
func (m *Model) InputCapabilities() InputCapabilities {
	return InputCapabilities{
		Available: m.mtmdCapsKnown,
		Chat:      m.mtmdCapabilities.Chat && !m.modelInfo.IsEmbedModel && !m.modelInfo.IsRerankModel && !m.modelInfo.IsDecisionModel && !m.modelInfo.IsSpeechModel,
		Vision:    m.mtmdCapabilities.Vision && !m.modelInfo.IsSpeechModel,
		Audio:     m.mtmdCapabilities.Audio && !m.modelInfo.IsSpeechModel,
	}
}

func (m *Model) responseModelID() string {
	if m.cfg.ResponseModelID != "" {
		return m.cfg.ResponseModelID
	}

	return m.modelInfo.ID
}

func (m *Model) isUnnecessaryCRLF(reasonFlag int, completionFlag int, content string) bool {
	// We just started reasoning or tool calling so remove leading CR.
	if reasonFlag == 1 && content == "\x0A" {
		return true
	}

	// We just started completion so remove leading CR.
	if completionFlag == 1 && (content == "\x0A\x0A" || content == "\x0A") {
		return true
	}

	return false
}

func (m *Model) sendDeltaResponse(job *chatJob, content string, channel Channel, reasoningTokens int, outputTokens int, logprob *ContentLogprob) error {
	ctx, id, object := job.ctx, job.id, job.object
	if outputTokens%500 == 0 {
		m.log(ctx, "chat-completion",
			"status", "delta",
			"id", id,
			"object", object,
			"channel", channelName(channel),
			"output_tokens", outputTokens,
			"reasoning_tokens", reasoningTokens,
			"completion_tokens", outputTokens-reasoningTokens,
			"chunk_bytes", len(content),
		)
	}

	return job.send(chatResponseDelta(id, object, m.responseModelID(), 0, content, channel == ChannelReasoning, logprob))
}

func (m *Model) sendToolCallDeltaResponse(job *chatJob, delta ResponseToolCallDelta) error {
	return job.send(chatResponseToolCallDelta(job.id, job.object, m.responseModelID(), 0, delta))
}

func (m *Model) sendFinalResponse(job *chatJob, finalContent *strings.Builder, finalReasoning *strings.Builder, respToolCalls []ResponseToolCall, terminalToolCallDeltas []ResponseToolCallDelta, logprobsData []ContentLogprob, finishReason string, stopSource string, finalChannel Channel, bufferedToolBytes int, streaming bool, includeUsage bool, usage Usage) error {
	ctx, id, object := job.ctx, job.id, job.object
	effectiveFinishReason := finishReason
	if effectiveFinishReason == "" {
		effectiveFinishReason = FinishReasonStop
		if len(respToolCalls) > 0 {
			effectiveFinishReason = FinishReasonTool
		}
	}

	emptyAnswer := finalContent.Len() == 0 && len(respToolCalls) == 0
	reasoningTokens := usage.CompletionTokensDetails.ReasoningTokens
	visibleCompletionTokens := usage.CompletionTokens - reasoningTokens
	args := []any{
		"status", "final",
		"id", id,
		"object", object,
		"finish_reason", effectiveFinishReason,
		"stop_source", stopSource,
		"final_channel", channelName(finalChannel),
		"empty_answer", emptyAnswer,
		"output_tokens", usage.CompletionTokens,
		"reasoning_tokens", reasoningTokens,
		"completion_tokens", visibleCompletionTokens,
		"reasoning_bytes", finalReasoning.Len(),
		"content_bytes", finalContent.Len(),
		"tool_calls", len(respToolCalls),
		"buffered_tool_bytes", bufferedToolBytes,
	}
	// When a draft model is configured, always emit draft metrics so the
	// log schema stays stable for scrapers/dashboards even when
	// speculation was disabled mid-request (collapsed acceptance EMA).
	// Models without a draft model omit the fields entirely.
	if m.draft != nil {
		args = append(args, "draft_tokens", usage.DraftTokens, "draft_accepted_tokens", usage.DraftAcceptedTokens, "draft_acceptance_rate", fmt.Sprintf("%.2f", usage.DraftAcceptanceRate), "draft_coverage", fmt.Sprintf("%.2f", usage.DraftCoverage))
		if usage.DraftDisableReason != "" {
			args = append(args, "draft_disable_reason", usage.DraftDisableReason)
		}
	}
	m.log(ctx, "chat-completion", args...)
	if emptyAnswer && reasoningTokens > 0 {
		m.log(ctx, "chat-completion",
			"status", "warning",
			"condition", "reasoning-only-response",
			"id", id,
			"stop_source", stopSource,
			"final_channel", channelName(finalChannel),
			"reasoning_tokens", reasoningTokens,
			"reasoning_bytes", finalReasoning.Len(),
		)
	}

	// For streaming responses, logprobs were already sent per-delta chunk.
	// Only include accumulated logprobs for non-streaming requests.
	finalLogprobs := logprobsData
	if streaming {
		finalLogprobs = nil
	}
	for _, delta := range terminalToolCallDeltas {
		if err := m.sendToolCallDeltaResponse(job, delta); err != nil {
			return err
		}
	}

	finalResp := chatResponseFinal(id, object, m.responseModelID(), 0,
		finalContent.String(),
		finalReasoning.String(),
		respToolCalls,
		finalLogprobs,
		finishReason,
		includeUsage && !streaming,
		usage)
	finalResp.internal.answerBeforeReasoning = job.answerBeforeReasoning

	if err := job.send(finalResp); err != nil {
		return err
	}

	if streaming && includeUsage {
		if err := job.send(chatResponseUsage(finalResp, usage)); err != nil {
			return err
		}
	}

	contextTokens := usage.TotalTokens
	contextWindow := m.cfg.ContextWindow()
	percentage := (float64(contextTokens) / float64(contextWindow)) * 100
	of := float32(contextWindow) / float32(1024)

	m.log(ctx, "chat-completion (send final response)", "prompt", usage.PromptTokens, "output", usage.CompletionTokens,
		"context", contextTokens, "down", fmt.Sprintf("(%.0f%% of %.0fK) TPS: %.2f", percentage, of, usage.TokensPerSecond))

	return nil
}

func (m *Model) sendErrorResponse(job *chatJob, err error, usage Usage) {
	m.log(job.ctx, "chat-completion", "status", "ERROR", "msg", err, "id", job.id, "object", job.object)
	resp := ChatResponseErr(job.id, job.object, m.responseModelID(), 0, err, usage)
	if job.send(resp) != nil {
		// A canceled caller may still be draining the stream.
		select {
		case job.ch <- resp:
		default:
		}
	}
}

// calculateVRAMDiag computes the predicted VRAM and KV-cache slot memory
// for a loaded model. The second return value is a short diagnostic
// describing which branch produced the result, intended for inclusion in
// the calling log line so unexpected zero-KV results can be traced.
//
// The whole calculation — file size, tensor parsing, MoE weight
// breakdown, KV cache, compute buffer — is delegated to
// sdk/kronk/vram.FromFiles so this function and the resman planner's
// tools/models.CalculateVRAM go through the exact same orchestrator.
// Reading metadata directly from the GGUF (rather than from the
// llama.cpp-populated ModelInfo.Metadata map) is what fixes hybrid
// architectures like gemma3/gemma4 whose attention.head_count_kv is
// stored as a per-layer ARRAY: llama.cpp's gguf_kv_to_str silently
// drops ARRAY values, so any path that reads from ModelInfo.Metadata
// will lose them. The SDK's own GGUF parser preserves them.
func calculateVRAMDiag(cfg Config, mi ModelInfo) (*vram.Result, string) {
	if len(cfg.ModelFiles) == 0 {
		return nil, "missing model files"
	}

	vramCfg := vram.Config{
		WeightLoading:          cfg.VRAMWeightLoading(devices.List(devices.WithIncludeMemory(false))),
		ComputeBackend:         devices.Backend(),
		ContextWindow:          int64(cfg.ContextWindow()),
		BytesPerElement:        int64(gguf.MaxBytesPerElement(cfg.CacheTypeK.ToVRAMType(), cfg.CacheTypeV.ToVRAMType())),
		TypeK:                  cfg.CacheTypeK.ToVRAMType(),
		TypeV:                  cfg.CacheTypeV.ToVRAMType(),
		Slots:                  int64(max(cfg.NSeqMax(), 1)),
		NBatch:                 int64(cfg.EffectiveNBatch()),
		NUBatch:                int64(cfg.EffectiveNUBatch()),
		ExpertLayersOnGPU:      cfg.ExpertLayersOnGPU(),
		MoECacheSize:           cfg.MoECacheSize(),
		MoECacheHostSize:       cfg.MoECacheHostSize(),
		GPULayers:              int64(cfg.NGpuLayers()),
		KVCacheOnCPU:           cfg.PtrOffloadKQV != nil && !*cfg.PtrOffloadKQV,
		KVCacheOffload:         cfg.KVCacheOffload().Enabled,
		KVUnified:              cfg.KVCacheMode() == KVCacheShared,
		VTransposed:            cfg.FlashAttention() == FlashAttentionDisabled,
		SWAFull:                cfg.SWAFull(),
		RecurrentStateCopies:   RecurrentStateCopies(cfg, false),
		EmbeddedMTPStateCopies: RecurrentStateCopies(cfg, true),
		ComputeContexts:        SpeculativeContextCount(cfg),
	}

	if cfg.PtrSpeech != nil {
		vramCfg.Speech = &vram.SpeechConfig{MaxFrames: int64(cfg.SpeechMaxFrames())}
	}

	swaFull := vramCfg.SWAFull

	result, err := vram.FromFiles(cfg.ModelFiles, vramCfg)
	if err != nil {
		return nil, err.Error()
	}

	companion, err := CompanionMemory(cfg, vramCfg)
	if err != nil {
		return nil, err.Error()
	}
	result.TotalVRAM += companion.TotalVRAM
	result.SlotMemory += companion.SlotMemory

	diag := fmt.Sprintf("ok arch[%s] block_count[%d] head_count_kv[%d] key_length[%d] value_length[%d] bytes_per_element[%d] context_window[%d] nseq[%d] n_swa[%d] swa_full[%t] swa_window_metadata[%d] swa_layers[%d] recurrent_layers[%d] recurrent_state_copies[%d] nextn_layers[%d]",
		mi.profile.Architecture,
		result.Input.BlockCount, result.Input.HeadCountKV,
		result.Input.KeyLength, result.Input.ValueLength,
		result.Input.BytesPerElement, result.Input.ContextWindow,
		result.Input.Slots, mi.NSWA, swaFull, result.Input.SlidingWindow,
		result.Input.SlidingWindowLayers, countTrue(result.Input.RecurrentPattern),
		result.Input.RecurrentStateCopies, result.Input.NextNPredictLayers,
	)

	return &result, diag
}

// VRAMWeightLoading returns the native loading facts shared by planning,
// diagnostics, and auto-tuning. yzma does not expose device mmap capabilities;
// only CPU and Metal are verified here. Other backends conservatively retain
// the full table in auto mode, but explicit on only needs platform support.
// Mapped MoE experts may also need 64 MiB of host staging per selected GPU
// and context on Linux/Windows. Reserve that upper bound independently of
// runtime memory pressure, host-registration success, or filesystem support.
func (cfg Config) VRAMWeightLoading(devs devices.Devices) vram.WeightLoading {
	loading := vram.WeightLoading{LazyMode: cfg.LazyMode.String(), LoadMode: cfg.LoadMode.String()}
	loading.MMapSupported = devs.MMapSupported
	loading.AutoMMapSupported = true
	var selected int
	for _, device := range devs.Devices {
		if len(cfg.Devices) == 0 && (device.Type == "cpu" || device.HardwareType == "ACCEL") {
			// Native automatic model selection excludes CPU/ACCEL entries;
			// BLAS must not disable lazy-auto on an otherwise Metal host.
			continue
		}
		if len(cfg.Devices) > 0 && !slices.Contains(cfg.Devices, device.Name) {
			continue
		}
		selected++
		loading.Metal = loading.Metal || device.Type == "gpu_metal"
		if strings.HasPrefix(device.Type, "gpu_") {
			loading.MoEStagingBytes += 64 << 20
		}
		if !device.MMapSupported {
			loading.AutoMMapSupported = false
		}
	}
	if len(cfg.Devices) > 0 && selected != len(cfg.Devices) {
		// Unresolved names (including backend aliases) cannot prove that
		// Metal mapping overlap is absent.
		loading.Metal = true
		loading.AutoMMapSupported = false
	}
	if cfg.PtrSplitMode != nil && *cfg.PtrSplitMode == SplitModeTensor {
		loading.AutoMMapSupported = false
	}
	if cfg.PtrSplitMode != nil && *cfg.PtrSplitMode == SplitModeNone {
		loading.MoEStagingBytes = min(loading.MoEStagingBytes, 64<<20)
	}
	switch {
	case runtime.GOOS != "linux" && runtime.GOOS != "windows",
		!loading.MMapSupported, os.Getenv("LLAMA_MOE_CACHE_DIRECT_IO") == "0":
		loading.MoEStagingBytes = 0
	case loading.LoadMode == "none" || loading.LoadMode == "mlock" || loading.LoadMode == "direct-io":
		loading.MoEStagingBytes = 0
	}
	return loading
}

func countTrue(values []bool) int {
	var count int
	for _, value := range values {
		if value {
			count++
		}
	}
	return count
}

// resolveBackendDevice maps a user-facing device name to the ggml backend
// device handle. ROCm libraries register under the "hip" backend name in
// llama.cpp, so "rocm" is treated as an alias for "hip".
func resolveBackendDevice(name string) llama.GGMLBackendDevice {
	if dev := llama.GGMLBackendDeviceByName(name); dev != 0 {
		return dev
	}

	// "rocm"/"hip" are aliases for the same backend, but neither is
	// necessarily an enumerated device name. Scan the registered devices by
	// backend metadata when an exact by-name lookup misses.
	if strings.EqualFold(name, "rocm") || strings.EqualFold(name, "hip") {
		for i := range llama.GGMLBackendDeviceCount() {
			dev := llama.GGMLBackendDeviceGet(i)
			if dev != 0 && devices.ClassifyDeviceType(dev) == "gpu_rocm" {
				return dev
			}
		}
	}

	return 0
}

// resolveBackendDevices resolves a list of device names to ggml backend device
// handles. The returned slice is NULL-terminated as required by llama.cpp.
// Returns an error if any device name cannot be resolved.
func resolveBackendDevices(names []string) ([]llama.GGMLBackendDevice, error) {
	devices := make([]llama.GGMLBackendDevice, 0, len(names)+1)
	for _, name := range names {
		dev := resolveBackendDevice(name)
		if dev == 0 {
			return nil, fmt.Errorf("unknown device: %s", name)
		}
		devices = append(devices, dev)
	}
	devices = append(devices, 0) // NULL terminator
	return devices, nil
}

// parseTensorBuftOverrides converts config string patterns into yzma
// TensorBuftOverride values. The returned slice is sentinel-terminated
// (last element has Pattern == nil) as required by llama.cpp.
// Supports shortcuts:
//   - "all-ffn": offload all FFN expression tensors to CPU
//   - "block:N": offload FFN tensors for block N to CPU
//   - any other string: treated as a raw regex pattern
func parseTensorBuftOverrides(patterns []string) ([]llama.TensorBuftOverride, error) {
	overrides := make([]llama.TensorBuftOverride, 0, len(patterns)+1)
	for _, p := range patterns {
		var o llama.TensorBuftOverride
		switch {
		case p == "moe-experts":
			o = llama.NewTensorBuftAllFFNExprsOverride()
		case strings.HasPrefix(p, "moe-experts:block:"):
			idx, err := strconv.Atoi(strings.TrimPrefix(p, "moe-experts:block:"))
			if err != nil {
				return nil, fmt.Errorf("invalid block index in %q: %w", p, err)
			}
			o = llama.NewTensorBuftBlockOverride(idx)
		case p == "all-ffn":
			o = llama.NewTensorBuftAllFFNExprsOverride()
		case strings.HasPrefix(p, "block:"):
			idx, err := strconv.Atoi(strings.TrimPrefix(p, "block:"))
			if err != nil {
				return nil, fmt.Errorf("invalid block index in %q: %w", p, err)
			}
			o = llama.NewTensorBuftBlockOverride(idx)
		default:
			o = llama.NewTensorBuftOverride(p)
		}
		overrides = append(overrides, o)
	}
	overrides = append(overrides, llama.TensorBuftOverride{}) // sentinel
	return overrides, nil
}

// humanBytes formats a byte count using binary (IEC) units. Mirrors the
// helper in sdk/pool to keep log output consistent.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}

	div, exp := int64(unit), 0
	for x := n / unit; x >= unit && exp < 4; x /= unit {
		div *= unit
		exp++
	}

	suffixes := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	if exp >= len(suffixes) {
		exp = len(suffixes) - 1
	}

	return fmt.Sprintf("%.1f%s", float64(n)/float64(div), suffixes[exp])
}

// mtmdContextParams returns the mtmd context parameters to use for the given
// model configuration.
func mtmdContextParams(cfg Config, device llama.GGMLBackendDevice) mtmd.ContextParamsType {
	params := mtmd.ContextParamsDefault()
	if cfg.PtrImageTokenBudget != nil {
		params.ImageMaxTokens = int32(cfg.ImageTokenBudget())
	}
	if cfg.NThreads() > 0 {
		params.Threads = int32(cfg.NThreads())
	}

	if cfg.PtrProjOnCPU != nil {
		params.UseGPU = !*cfg.PtrProjOnCPU
	}
	if device != 0 {
		params.UseGPU = true
		params.Device = device
	}

	return params
}
