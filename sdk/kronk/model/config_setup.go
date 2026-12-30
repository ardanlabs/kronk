package model

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/decision"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func validateConfig(ctx context.Context, cfg Config, log applog.Logger) error {
	if len(cfg.ModelFiles) == 0 {
		return fmt.Errorf("validate-config: model file is required")
	}

	if err := validateSamplingDefaults(cfg.DefaultParams); err != nil {
		return fmt.Errorf("validate-config: default params: %w", err)
	}

	if cfg.Storage.Store != nil {
		if cfg.PtrIncrementalCache != nil && !cfg.IncrementalCache() {
			return fmt.Errorf("validate-config: storage requires incremental caching")
		}
		if !cfg.IMCRAMCopy() {
			return fmt.Errorf("validate-config: storage requires IMC RAM copies")
		}
		if cfg.Storage.Timeout < 0 || cfg.Storage.MaxBytes < 0 {
			return fmt.Errorf("validate-config: storage limits must not be negative")
		}
	}

	if _, err := ParseKVCacheMode(cfg.KVCacheMode().String()); err != nil {
		return fmt.Errorf("validate-config: %w", err)
	}

	if offload := cfg.KVCacheOffload(); offload.Enabled {
		switch {
		case runtime.GOOS != "linux" && runtime.GOOS != "darwin":
			return fmt.Errorf("kv-cache-offload requires Linux or macOS")
		case offload.Directory != "" && (!filepath.IsAbs(offload.Directory) || strings.IndexByte(offload.Directory, 0) >= 0):
			return fmt.Errorf("kv-cache-offload directory must be an absolute path without NUL bytes: %q", offload.Directory)
		}
	}

	if !cfg.DecisionProtocol.IsZero() {
		if !decision.Supports(cfg.DecisionProtocol.String()) {
			return fmt.Errorf("validate-config: unsupported decision protocol %q", cfg.DecisionProtocol)
		}
	}

	if cfg.QueueDepth() < 0 {
		return fmt.Errorf("validate-config: queue depth must be >= 0, got %d", cfg.QueueDepth())
	}

	if n := cfg.SpeechMaxFrames(); n < 1 || n > 512 {
		return fmt.Errorf("validate-config: speech max frames must be between 1 and 512, got %d", n)
	}

	if cfg.IMCSessionCapacity() < 0 {
		return fmt.Errorf("validate-config: IMC session capacity must be >= 0, got %d", cfg.IMCSessionCapacity())
	}

	if cfg.AdmissionTimeout() < 0 {
		return fmt.Errorf("validate-config: admission timeout must be >= 0, got %s", cfg.AdmissionTimeout())
	}

	if cfg.PtrPrefillBatchSize != nil && cfg.PrefillBatchSize() <= 0 {
		return fmt.Errorf("validate-config: prefill batch size must be > 0, got %d", cfg.PrefillBatchSize())
	}

	if cfg.PtrPrefillBatchSizeWhileGenerating != nil && cfg.PrefillBatchSizeWhileGenerating() <= 0 {
		return fmt.Errorf("validate-config: prefill batch size while generating must be > 0, got %d", cfg.PrefillBatchSizeWhileGenerating())
	}

	if cfg.PtrPhysicalBatchSize != nil && (cfg.PhysicalBatchSize() <= 0 || cfg.PhysicalBatchSize() > math.MaxInt32) {
		return fmt.Errorf("validate-config: physical batch size must be between 1 and %d, got %d", math.MaxInt32, cfg.PhysicalBatchSize())
	}

	if cfg.ImageBatchTokenCapacity() < 0 {
		return fmt.Errorf("validate-config: image batch token capacity must be >= 0, got %d", cfg.ImageBatchTokenCapacity())
	}

	if cfg.PtrImageTokenBudget != nil && (cfg.ImageTokenBudget() <= 0 || cfg.ImageTokenBudget() > math.MaxInt32) {
		return fmt.Errorf("validate-config: image token budget must be between 1 and %d, got %d", math.MaxInt32, cfg.ImageTokenBudget())
	}

	if cfg.ProjDevice != "" && cfg.PtrProjOnCPU != nil && *cfg.PtrProjOnCPU {
		return fmt.Errorf("validate-config: projector device cannot be combined with proj-on-cpu=true")
	}

	if cfg.MoECacheSize() < 0 {
		return fmt.Errorf("validate-config: moe cache-size must be >= 0")
	}

	if cfg.MoECacheHostSize() < 0 {
		return fmt.Errorf("validate-config: moe cache-host-size must be >= 0")
	}

	if cfg.MoECacheHostSize() > 0 && cfg.MoECacheSize() == 0 {
		return fmt.Errorf("validate-config: moe cache-host-size requires cache-size > 0")
	}

	if share := cfg.MoECacheCPUShare(); math.IsNaN(float64(share)) || math.IsInf(float64(share), 0) || share < 0 || share > 1 {
		return fmt.Errorf("validate-config: moe cache-cpu-share must be finite and between 0 and 1")
	}

	switch cfg.CacheTypeV {
	case GGMLTypeQ4_0, GGMLTypeQ4_1, GGMLTypeQ5_0, GGMLTypeQ5_1, GGMLTypeQ8_0:
		if cfg.FlashAttention() == FlashAttentionDisabled {
			return fmt.Errorf("validate-config: quantized V cache type %s requires Flash Attention to be enabled or auto", cfg.CacheTypeV)
		}
	}

	seenAdapters := make(map[string]struct{}, len(cfg.Adapters))
	for i, adapter := range cfg.Adapters {
		if !filepath.IsAbs(adapter.Path) {
			return fmt.Errorf("validate-config: adapter[%d] path must be absolute: %q", i, adapter.Path)
		}
		if !strings.EqualFold(filepath.Ext(adapter.Path), ".gguf") {
			return fmt.Errorf("validate-config: adapter[%d] path must have a .gguf extension: %q", i, adapter.Path)
		}
		if adapter.Scale < 0 || math.IsNaN(float64(adapter.Scale)) || math.IsInf(float64(adapter.Scale), 0) {
			return fmt.Errorf("validate-config: adapter[%d] scale must be finite and >= 0, got %g", i, adapter.Scale)
		}

		adapterPath := filepath.Clean(adapter.Path)
		if _, exists := seenAdapters[adapterPath]; exists {
			return fmt.Errorf("validate-config: duplicate adapter path: %q", adapterPath)
		}
		seenAdapters[adapterPath] = struct{}{}

		fi, err := os.Stat(adapterPath)
		if err != nil {
			return fmt.Errorf("validate-config: adapter[%d] path %q: %w", i, adapterPath, err)
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("validate-config: adapter[%d] path is not a regular file: %q", i, adapterPath)
		}
	}

	if len(cfg.TensorSplit) > 0 && len(cfg.Devices) > 0 && len(cfg.TensorSplit) != len(cfg.Devices) {
		return fmt.Errorf("validate-config: TensorSplit length (%d) must match Devices length (%d)", len(cfg.TensorSplit), len(cfg.Devices))
	}

	switch cfg.NUMA {
	case NUMADisabled, NUMADistribute, NUMAIsolate, NUMANumactl, NUMAMirror:
		// valid
	default:
		return fmt.Errorf("validate-config: unknown NUMA strategy: %s (valid: distribute, isolate, numactl, mirror)", cfg.NUMA)
	}

	switch cfg.LazyMode {
	case LazyMode{}, LazyModeAuto, LazyModeOff, LazyModeOn:
		// valid
	default:
		return fmt.Errorf("validate-config: unknown lazy mode: %s (valid: auto, off, on)", cfg.LazyMode)
	}

	switch cfg.LoadMode {
	case LoadMode{}, LoadModeAuto, LoadModeMMap, LoadModeNone, LoadModeMLock, LoadModeMMapMLock, LoadModeDirectIO:
		// valid
	default:
		return fmt.Errorf("validate-config: unknown load mode: %s (valid: auto, mmap, none, mlock, mmap+mlock, direct-io)", cfg.LoadMode)
	}

	switch cfg.SpeculationMode() {
	case SpeculationAuto, SpeculationDisabled, SpeculationClassic, SpeculationMTP, SpeculationDFlash2, SpeculationDSpark:
		// valid
	default:
		return fmt.Errorf("validate-config: unknown speculation mode %q (valid: auto, disabled, classic, mtp, dflash2, dspark)", cfg.Speculation)
	}

	if cfg.SpeculationMode() != SpeculationDisabled && cfg.PtrDraftModel != nil {
		if cfg.PtrDraftModel.IsSeparate() {
			// Separate-GGUF drafter: requires single-slot mode and a
			// readable draft GGUF that shares the target's tokenizer.
			if cfg.NSeqMax() > 1 {
				return fmt.Errorf("validate-config: speculative decoding requires NSeqMax=1, got %d", cfg.NSeqMax())
			}
			for _, modelFile := range cfg.PtrDraftModel.ModelFiles {
				log(ctx, "validate-config", "draft-model-file", modelFile)
				if err := verifyConfiguredArtifact(ctx, cfg, log, modelFile); err != nil {
					return fmt.Errorf("validate-config: draft model: %w", err)
				}
			}
		} else {
			// Companion/embedded override: only the proposal count applies.
			if cfg.PtrDraftModel.NDraft < 0 {
				return fmt.Errorf("validate-config: draft model ndraft must be >= 0, got %d", cfg.PtrDraftModel.NDraft)
			}
		}
	}

	if cfg.PtrMoE != nil {
		switch cfg.PtrMoE.Mode {
		case MoEMode{}, MoEModeAuto, MoEModeExpertsCPU, MoEModeExpertsGPU, MoEModeKeepTopN, MoEModeCustom:
			// valid
		default:
			return fmt.Errorf("validate-config: unknown MoE mode: %s (valid: auto, experts_cpu, experts_gpu, keep_top_n, custom)", cfg.PtrMoE.Mode)
		}

		if cfg.PtrMoE.Mode == MoEModeKeepTopN && cfg.PtrMoE.PtrKeepExpertsOnGPUForTopNLayers == nil {
			return fmt.Errorf("validate-config: MoE mode keep_top_n requires KeepExpertsOnGPUForTopNLayers to be set")
		}

		if cfg.PtrMoE.PtrKeepExpertsOnGPUForTopNLayers != nil && *cfg.PtrMoE.PtrKeepExpertsOnGPUForTopNLayers < 0 {
			return fmt.Errorf("validate-config: MoE KeepExpertsOnGPUForTopNLayers must be >= 0, got %d", *cfg.PtrMoE.PtrKeepExpertsOnGPUForTopNLayers)
		}

		if !cfg.PtrMoE.Mode.IsZero() && cfg.PtrMoE.Mode != MoEModeAuto && cfg.PtrMoE.Mode != MoEModeCustom && len(cfg.TensorBuftOverrides) > 0 {
			return fmt.Errorf("validate-config: MoE mode %s and TensorBuftOverrides are mutually exclusive; use MoE mode 'custom' with TensorBuftOverrides", cfg.PtrMoE.Mode)
		}
	}

	for _, modelFile := range cfg.ModelFiles {
		log(ctx, "validate-config", "model-file", modelFile)

		if err := verifyConfiguredArtifact(ctx, cfg, log, modelFile); err != nil {
			return fmt.Errorf("validate-config: %w", err)
		}
	}

	if cfg.ProjFile != "" {
		log(ctx, "validate-config", "model-file", cfg.ProjFile)

		if err := verifyConfiguredArtifact(ctx, cfg, log, cfg.ProjFile); err != nil {
			return fmt.Errorf("validate-config: prog-file[%s]: %w", cfg.ProjFile, err)
		}
	}

	if cfg.SpeculationMode() != SpeculationDisabled && cfg.SpeculationMode() != SpeculationClassic && cfg.SpeculationMode() != SpeculationDSpark && cfg.SpeculationMode() != SpeculationDFlash2 && cfg.DrafterFile != "" {
		log(ctx, "validate-config", "model-file", cfg.DrafterFile)

		if err := verifyConfiguredArtifact(ctx, cfg, log, cfg.DrafterFile); err != nil {
			return fmt.Errorf("validate-config: drafter-file[%s]: %w", cfg.DrafterFile, err)
		}
	}

	return nil
}

func verifyConfiguredArtifact(ctx context.Context, cfg Config, log applog.Logger, modelFile string) error {
	integrity, exists := cfg.ArtifactIntegrity[modelFile]
	if !exists {
		return nil
	}

	verification, changed, err := VerifyArtifact(modelFile, integrity.Digest, integrity.Verification, true)
	if err != nil {
		return err
	}
	if changed && cfg.RecordArtifactVerification != nil {
		if err := cfg.RecordArtifactVerification(modelFile, verification); err != nil {
			log(ctx, "record-artifact-verification", "model-file", modelFile, "ERROR", err)
		}
	}

	return nil
}

func adjustQueueDepth(cfg Config) Config {
	if cfg.QueueDepth() == 0 {
		cfg.PtrQueueDepth = new(DefaultQueueDepth)
	}

	return cfg
}

func adjustAdmissionTimeout(cfg Config) Config {
	if cfg.AdmissionTimeout() == 0 {
		cfg.PtrAdmissionTimeout = new(defaultAdmissionTimeout)
	}

	return cfg
}

// validateIMCSessionCapacity runs after model classification because pooled
// embedding/reranking models do not use generation admission or IMC sessions.
func validateIMCSessionCapacity(cfg Config, pooled bool) error {
	if cfg.IMCSessionCapacity() > 0 && !pooled {
		nSeqMax := max(cfg.NSeqMax(), defNSeqMax)
		queueDepth := cfg.QueueDepth()
		if queueDepth == 0 {
			queueDepth = DefaultQueueDepth
		}
		admissionCapacity := nSeqMax * queueDepth
		if cfg.IMCSessionCapacity() < admissionCapacity {
			return fmt.Errorf("validate-config: IMC session capacity must be >= admission capacity %d, got %d", admissionCapacity, cfg.IMCSessionCapacity())
		}
	}
	return nil
}

func adjustIMCSessionCapacity(cfg Config, pooled bool) Config {
	if cfg.IMCSessionCapacity() == 0 && !pooled {
		capacity := imcSessionCapacity(cfg.NSeqMax(), cfg.QueueDepth())
		cfg.PtrIMCSessionCapacity = new(capacity)
	}

	return cfg
}

// adjustThreads resolves shared thread defaults before either capability
// discovery or runtime initialization creates native contexts.
func adjustThreads(cfg Config) Config {
	nThreads := max(defNThreads, runtime.GOMAXPROCS(0))
	if cfg.NThreads() <= 0 {
		cfg.PtrNThreads = new(nThreads)
	}
	if cfg.NThreadsBatch() <= 0 {
		cfg.PtrNThreadsBatch = new(nThreads)
	}
	return cfg
}

func adjustConfig(cfg Config, model llama.Model, pooled bool) Config {
	cfg = adjustQueueDepth(cfg)
	cfg = adjustAdmissionTimeout(cfg)

	cfg = adjustContextWindow(cfg, model)

	// Resolve the number of parallel sequence slots first; the batch sizing
	// below derives n_batch from it.
	if cfg.NSeqMax() <= 0 {
		cfg.PtrNSeqMax = new(defNSeqMax)
	}
	cfg = adjustIMCSessionCapacity(cfg, pooled)

	// Default the scheduler's text contribution independently of native media
	// capacity. Generation sizing adds the image floor and per-slot reserve.
	if cfg.PrefillBatchSize() <= 0 {
		cfg.PtrPrefillBatchSize = new(DefaultPrefillBatchSize)
	}

	// Logical batch size (n_batch) is the shared "tray" the batch engine fills.
	// Generation models share one text prefill budget across slots. Only the
	// per-slot generation reserve is multiplied by NSeqMax. Non-MTP
	// leaves n_ubatch at the prefill capacity and may split the logical tray.
	// MTP sizing is finalized after model loading, when MTP availability is
	// known. Pooled embedding and reranking evaluation use n_ubatch directly
	// because they do not mix generation and prefill rows.
	if pooled {
		cfg.nBatch = cfg.PrefillBatchSize()
		cfg.nUBatch = cfg.PrefillBatchSize()
	} else {
		cfg = adjustGenerationBatch(cfg, 1, false)
	}

	cfg = adjustThreads(cfg)

	// IMC is enabled by default.
	if cfg.PtrIncrementalCache == nil {
		cfg.PtrIncrementalCache = new(true)
	}

	// Default minimum tokens for caching.
	if cfg.IncrementalCache() && cfg.CacheMinTokens() <= 0 {
		cfg.PtrCacheMinTokens = new(defMinCacheTokens)
	}
	if cfg.PtrCacheMinTokens == nil {
		cfg.PtrCacheMinTokens = new(0)
	}

	if cfg.PtrDraftModel != nil && cfg.PtrDraftModel.NDraft <= 0 {
		draft := *cfg.PtrDraftModel
		cfg.PtrDraftModel = &draft
		// Separate-GGUF drafts default to defNDraft; MTP nDraft overrides
		// (no model files) default to defMTPNDraft.
		if cfg.PtrDraftModel.IsSeparate() {
			cfg.PtrDraftModel.NDraft = defNDraft
		} else {
			cfg.PtrDraftModel.NDraft = defMTPNDraft
		}
	}

	// Ensure remaining pointer fields are non-nil after adjustment.
	if cfg.PtrInsecureLogging == nil {
		cfg.PtrInsecureLogging = new(false)
	}
	return cfg
}

// adjustGenerationBatch derives llama.cpp's logical and physical generation
// batch capacities from the user-facing prefill size and generation reserve.
func adjustGenerationBatch(cfg Config, generationRowsPerSlot int, singlePhysicalBatch bool) Config {
	cfg.nBatch, cfg.nUBatch = cfg.GenerationBatchSizes(generationRowsPerSlot, singlePhysicalBatch)
	return cfg
}

// GenerationBatchSizes derives native batch capacities for both memory planning
// and runtime configuration. Requests do not change the logical generation reserve.
// MTP defaults to one physical batch including rollback rows unless a physical
// capacity is requested. A zero row count selects the configured/default MTP
// reserve when singlePhysicalBatch is true. Unrepresentable capacities return
// zero for both sizes.
func (cfg Config) GenerationBatchSizes(generationRowsPerSlot int, singlePhysicalBatch bool) (int, int) {
	base := cfg.BatchBaseSize()
	if isEmbedOrRerankConfig(cfg) || !cfg.DecisionProtocol.IsZero() {
		return base, base
	}
	rows := max(generationRowsPerSlot, 1)
	if singlePhysicalBatch && generationRowsPerSlot <= 0 {
		rows = speculation.ProposalRows(mtpNDraft(cfg))
	}
	nBatch := generationBatchSize(base, cfg.NSeqMax(), rows)
	if nBatch == 0 {
		return 0, 0
	}
	nUBatch := base
	if cfg.PtrPhysicalBatchSize != nil {
		nUBatch = min(nBatch, max(cfg.PhysicalBatchSize(), cfg.ImageBatchTokenCapacity(), cfg.ImageTokenBudget()))
	}
	if singlePhysicalBatch && cfg.PtrPhysicalBatchSize == nil {
		nUBatch = nBatch
	}
	return nBatch, nUBatch
}

// Native batch token counts and row indices are signed 32-bit even though
// context capacities are uint32. Check before multiplying or adding in Go.
func generationBatchSize(base, slots, rows int) int {
	slots = max(slots, 1)
	if rows <= 0 || rows > (math.MaxInt32-base)/slots {
		return 0
	}
	return base + slots*rows
}

func isEmbedOrRerankConfig(cfg Config) bool {
	if !cfg.DecisionProtocol.IsZero() || len(cfg.ModelFiles) == 0 {
		return false
	}
	purpose := arch.ResolveForModel(nil, modelIDFromFiles(cfg.ModelFiles)).Purpose
	return purpose == modelprofile.PurposeEmbedding || purpose == modelprofile.PurposeRerank
}

func batchSeqTokenLimit(nBatch, nUBatch int) int {
	switch {
	case nBatch <= 0:
		return max(nUBatch, 0)
	case nUBatch <= 0:
		return nBatch
	default:
		return min(nBatch, nUBatch)
	}
}

func adjustContextWindow(cfg Config, model llama.Model) Config {

	// User explicitly set the context window — honor it as-is.
	if cfg.ContextWindow() > 0 {
		return cfg
	}

	// Discover the model's max trained context window from GGUF metadata.
	// Fall back to the package default if the key is missing or malformed.
	modelCW := defContextWindow
	v, found := searchModelMeta(model, "context_length")
	if found {
		ctxLen, err := strconv.Atoi(v)
		if err == nil {
			modelCW = ctxLen
		}
	}

	// Cap the auto-picked context window at defContextWindow (8K). Many
	// modern models advertise 128K–1M context in their GGUF metadata, but
	// allocating that much KV by default tanks TPS as the conversation
	// grows and bloats first-token latency. Users who actually want a
	// large context can opt in via WithContextWindow.
	pickedCW := min(modelCW, defContextWindow)

	cfg.PtrContextWindow = &pickedCW

	if cfg.Log != nil {
		cfg.Log(context.Background(), "adjust-context-window",
			"model-max", modelCW,
			"default-cap", defContextWindow,
			"picked", pickedCW,
			"note", "auto-selected; override with WithContextWindow",
		)
	}

	return cfg
}

func modelCtxParams(cfg Config, mi ModelInfo) llama.ContextParams {
	ctxParams := llama.ContextDefaultParams()
	ctxParams.TypeAct = llama.GGMLTypeF32
	if cfg.ActivationType() == ActivationTypeBF16 {
		ctxParams.TypeAct = llama.GGMLTypeBF16
	}

	if mi.profile.MoE.IsMoE && cfg.MoECacheSize() > 0 {
		ctxParams.MoeCacheSize = uint64(cfg.MoECacheSize())
		ctxParams.MoeCacheHostSize = uint64(cfg.MoECacheHostSize())
		ctxParams.MoeCacheCpuShare = cfg.MoECacheCPUShare()
	}

	if mi.IsEmbedModel || mi.IsRerankModel {
		ctxParams.Embeddings = 1
	}

	if mi.IsRerankModel {
		ctxParams.PoolingType = llama.PoolingTypeRank
	}

	// IMC externalizes KV state after cache build, so it does not
	// need extra sequences beyond the configured NSeqMax.
	nSeqMax := max(cfg.NSeqMax(), 1)
	ctxParams = contextTopologyParams(ctxParams, cfg.ContextWindow(), nSeqMax, cfg.KVCacheMode())

	if cfg.ContextWindow() > 0 {
		ctxParams.NBatch = uint32(cfg.EffectiveNBatch())
		ctxParams.NUbatch = uint32(cfg.EffectiveNUBatch())
		if cfg.NThreads() > 0 {
			ctxParams.NThreads = int32(cfg.NThreads())
		}
		if cfg.NThreadsBatch() > 0 {
			ctxParams.NThreadsBatch = int32(cfg.NThreadsBatch())
		}
	}

	if !cfg.CacheTypeK.Equal(GGMLTypeAuto) {
		ctxParams.TypeK = cfg.CacheTypeK.ToYZMAType()
	}

	if !cfg.CacheTypeV.Equal(GGMLTypeAuto) {
		ctxParams.TypeV = cfg.CacheTypeV.ToYZMAType()
	}

	ctxParams.FlashAttentionType = cfg.FlashAttention().toYZMAType()

	// NOutputsMax caps how many logits-flagged rows llama.cpp reserves
	// per ubatch. NOutputsMaxPerSeq gives graph reservation the matching
	// per-sequence bound instead of letting one sequence claim the total.
	// The defaults reserve n_batch rows, which is wasteful for server-style
	// decoding where only a handful of tokens per slot ever need logits.
	// Capping at the actual upper bound frees significant VRAM at large
	// -ub / MTP. See ggml-org/llama.cpp PR 23861 (1.2 GB saved at -ub 2048
	// with MTP).
	//
	// Embed / rerank models pool logits across the whole prompt, so leave
	// both limits at 0 (= n_batch) to avoid clipping the pooled outputs.
	if !mi.IsEmbedModel && !mi.IsRerankModel {
		// Plain decode and IMC prefill mark logits on at most one token
		// per slot per ubatch (last prompt token during prefill, sampled
		// token during decode).
		perSlot := 1
		rollbackDepth := 0

		if cfg.speculationPlan.Active() {
			perSlot = cfg.speculationPlan.RowsPerSequence()
			rollbackDepth = cfg.speculationPlan.NDraft
		}

		ctxParams.NOutputsMax = uint32(nSeqMax * perSlot)
		ctxParams.NOutputsMaxPerSeq = uint32(perSlot)
		if mi.profile.MemorySemantics == modelprofile.MemoryRecurrent {
			ctxParams.NRsSeq = uint32(rollbackDepth)
		}
	}

	// Offload KQV cache to CPU.
	// llama.cpp has this as default set to true
	ctxParams.Offload_kqv = 1
	if cfg.PtrOffloadKQV != nil &&
		!*cfg.PtrOffloadKQV {
		ctxParams.Offload_kqv = 0
	}

	// Offload host tensor operations to device.
	// llama.cpp has this as default set to true
	ctxParams.OpOffload = 1
	if cfg.PtrOpOffload != nil && !*cfg.PtrOpOffload {
		ctxParams.OpOffload = 0
	}

	// Compact SWA is Kronk's default, regardless of the native default.
	ctxParams.SwaFull = 0
	if cfg.SWAFull() {
		ctxParams.SwaFull = 1
	}

	// YaRN RoPE scaling for extended context windows.
	// Only set parameters when explicitly configured (non-nil).
	// llama.cpp uses special values (0, -1) to mean "use model defaults".
	if !cfg.RopeScaling.Equal(RopeScalingNone) {
		ctxParams.RopeScalingType = cfg.RopeScaling.ToYZMAType()
	}
	if cfg.PtrRopeFreqBase != nil {
		ctxParams.RopeFreqBase = *cfg.PtrRopeFreqBase
	}
	if cfg.PtrRopeFreqScale != nil {
		ctxParams.RopeFreqScale = *cfg.PtrRopeFreqScale
	}
	if cfg.PtrYarnExtFactor != nil {
		ctxParams.YarnExtFactor = *cfg.PtrYarnExtFactor
	}
	if cfg.PtrYarnAttnFactor != nil {
		ctxParams.YarnAttnFactor = *cfg.PtrYarnAttnFactor
	}
	if cfg.PtrYarnBetaFast != nil {
		ctxParams.YarnBetaFast = *cfg.PtrYarnBetaFast
	}
	if cfg.PtrYarnBetaSlow != nil {
		ctxParams.YarnBetaSlow = *cfg.PtrYarnBetaSlow
	}
	if cfg.PtrYarnOrigCtx != nil {
		ctxParams.YarnOrigCtx = uint32(*cfg.PtrYarnOrigCtx)
	}

	return ctxParams
}

func contextTopologyParams(params llama.ContextParams, contextWindow, nSeqMax int, mode KVCacheMode) llama.ContextParams {
	if contextWindow > 0 {
		params.NCtx = uint32(contextWindow * nSeqMax)
	}

	params.NSeqMax = uint32(nSeqMax)
	params.KVUnified = 0
	if mode == KVCacheShared {
		params.KVUnified = 1
	}

	return params
}

func searchModelMeta(model llama.Model, find string) (string, bool) {
	count := llama.ModelMetaCount(model)

	for i := range count {
		key, ok := llama.ModelMetaKeyByIndex(model, i)
		if !ok {
			continue
		}

		if strings.Contains(key, find) {
			value, ok := llama.ModelMetaValStrByIndex(model, i)
			if !ok {
				continue
			}

			return value, true
		}
	}

	return "", false
}
