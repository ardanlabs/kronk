package models

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
)

// =============================================================================
// Analysis types

// Analysis is the result of analyzing a local GGUF model file. It contains
// parsed model facts, system hardware information, memory estimates, and
// recommended runtime settings.
type Analysis struct {
	Model       ModelFacts              `json:"model"`
	System      SystemFacts             `json:"system"`
	Memory      MemoryEstimate          `json:"memory"`
	Recommended RuntimeRecommendation   `json:"recommended"`
	Profiles    []RuntimeRecommendation `json:"profiles,omitempty"`
	Warnings    []string                `json:"warnings,omitempty"`
}

// ModelFacts contains information extracted from the GGUF metadata.
type ModelFacts struct {
	ID              string           `json:"id"`
	Name            string           `json:"name,omitempty"`
	Architecture    string           `json:"architecture"`
	Class           string           `json:"class"`
	Quantization    string           `json:"quantization,omitempty"`
	FileType        int64            `json:"file_type,omitempty"`
	SizeBytes       int64            `json:"size_bytes"`
	TrainingContext int64            `json:"training_context,omitempty"`
	BlockCount      int64            `json:"block_count"`
	HeadCount       int64            `json:"head_count,omitempty"`
	HeadCountKV     int64            `json:"head_count_kv,omitempty"`
	KeyLength       int64            `json:"key_length,omitempty"`
	ValueLength     int64            `json:"value_length,omitempty"`
	EmbeddingLength int64            `json:"embedding_length,omitempty"`
	FeedForward     int64            `json:"feed_forward_length,omitempty"`
	VocabSize       int64            `json:"vocab_size,omitempty"`
	HasProjection   bool             `json:"has_projection"`
	MoE             *MoEInfo         `json:"moe,omitempty"`
	Weights         *WeightBreakdown `json:"weights,omitempty"`
	Rope            RopeFacts        `json:"rope"`
	Attention       AttentionFacts   `json:"attention"`
}

// RopeFacts contains RoPE (Rotary Position Embedding) configuration.
type RopeFacts struct {
	FreqBase    float64 `json:"freq_base,omitempty"`
	FreqScale   float64 `json:"freq_scale,omitempty"`
	ScalingType string  `json:"scaling_type,omitempty"`
	OriginalCtx int64   `json:"original_context,omitempty"`
	DimCount    int64   `json:"dimension_count,omitempty"`
}

// AttentionFacts contains attention-specific metadata.
type AttentionFacts struct {
	SlidingWindow       int64   `json:"sliding_window,omitempty"`
	SlidingWindowLayers int64   `json:"sliding_window_layers,omitempty"`
	FullAttentionLayers int64   `json:"full_attention_layers,omitempty"`
	RecurrentLayers     int64   `json:"recurrent_layers,omitempty"`
	NextNPredictLayers  int64   `json:"nextn_predict_layers,omitempty"`
	SharedKVLayers      int64   `json:"shared_kv_layers,omitempty"`
	SWAPattern          []bool  `json:"-"`
	RecurrentPattern    []bool  `json:"-"`
	HeadCountKVByLayer  []int64 `json:"-"`
	FullHeadCountKV     int64   `json:"full_head_count_kv,omitempty"`
	SWAHeadCountKV      int64   `json:"swa_head_count_kv,omitempty"`
	FullKeyLength       int64   `json:"full_key_length,omitempty"`
	FullValueLength     int64   `json:"full_value_length,omitempty"`
	SWAKeyLength        int64   `json:"swa_key_length,omitempty"`
	SWAValueLength      int64   `json:"swa_value_length,omitempty"`
	RecurrentStateBytes int64   `json:"recurrent_state_bytes,omitempty"`
	LogitSoftcapping    float64 `json:"logit_softcapping,omitempty"`
}

// SystemFacts contains information about the host system hardware.
type SystemFacts struct {
	GPUName            string `json:"gpu_name,omitempty"`
	GPUType            string `json:"gpu_type,omitempty"`
	GPUFreeBytes       uint64 `json:"gpu_free_bytes"`
	GPUTotalBytes      uint64 `json:"gpu_total_bytes"`
	SystemRAMBytes     uint64 `json:"system_ram_bytes"`
	SupportsGPUOffload bool   `json:"supports_gpu_offload"`
}

// AutoTuneBudgetPercent is the percentage of available memory AutoTune uses
// when selecting a runtime profile.
const AutoTuneBudgetPercent = 85

// AutoTuneBudget provides stable memory limits for an AutoTune analysis.
// Pool callers use the resource manager's empty-pool budgets so resident
// models do not change the recommendation for an incoming model.
type AutoTuneBudget struct {
	// Devices is the immutable hardware snapshot used for the analysis.
	Devices devices.Devices
	// GPUBytes is the effective empty-pool capacity for the configured GPU
	// placement. Multi-GPU split modes account for every participating device.
	GPUBytes int64
	// SystemRAMBytes is the empty-pool system RAM budget.
	SystemRAMBytes int64
}

// MemoryEstimate contains memory sizing information independent of any
// particular runtime configuration.
type MemoryEstimate struct {
	KVBytesPerTokenF16 int64 `json:"kv_bytes_per_token_f16"`
	KVBytesPerTokenQ8  int64 `json:"kv_bytes_per_token_q8_0"`
	FullGPUFit         bool  `json:"full_gpu_fit"`
}

// RuntimeRecommendation is a recommended set of runtime parameters.
type RuntimeRecommendation struct {
	Name               string `json:"name"`
	ContextWindow      int64  `json:"context_window"`
	NSeqMax            int64  `json:"nseq_max"`
	CacheTypeK         string `json:"cache_type_k"`
	CacheTypeV         string `json:"cache_type_v"`
	FlashAttention     string `json:"flash_attention"`
	SplitMode          string `json:"split_mode"`
	NGPULayers         int64  `json:"ngpu_layers"`
	PhysicalBatchSize  int64  `json:"physical_batch_size,omitempty"`
	EstimatedVRAMBytes int64  `json:"estimated_vram_bytes"`
	Fits               bool   `json:"fits"`
	Reason             string `json:"reason,omitempty"`
}

// =============================================================================
// Public API

// Analyze produces a hardware-aware analysis with recommended runtime settings
// from already-gathered model facts and device information. It is the pure entry
// point (no disk or hardware I/O) shared by the catalog-based ModelAnalysis and
// path-based callers such as the SDK auto-tune flow in kronk.New.
func Analyze(info ModelInfo, devs devices.Devices) (Analysis, error) {
	return AnalyzeWithConfig(info, devs, ModelConfig{})
}

// AnalyzeWithConfig is Analyze with explicitly configured sizing values
// treated as fixed constraints. devs may describe a machine other than this
// one, for example when writing a config for another server.
func AnalyzeWithConfig(info ModelInfo, devs devices.Devices, constraints ModelConfig) (Analysis, error) {
	return analyzeModelWithConfigAndBudget(info, devs, constraints, nil)
}

// =============================================================================
// Core analysis (pure, testable)

// analyzeModel performs the analysis given parsed model info and hardware.
func analyzeModel(info ModelInfo, devs devices.Devices) (Analysis, error) {
	return AnalyzeWithConfig(info, devs, ModelConfig{})
}

func analyzeModelWithConfigAndBudget(info ModelInfo, devs devices.Devices, cfg ModelConfig, budget *AutoTuneBudget) (Analysis, error) {
	md := info.Metadata
	devs = analysisDevices(devs, cfg.Devices)

	profile := arch.ResolveForModel(md, info.ID)
	arch := profile.Architecture
	if err := profile.ValidateForAnalysis(); err != nil {
		return Analysis{}, fmt.Errorf("model-analysis: %w", err)
	}

	// -------------------------------------------------------------------------
	// Parse model facts.

	dimensions := profile.Dimensions
	blockCount := dimensions.BlockCount
	headCount := dimensions.HeadCount
	headCountKV := dimensions.HeadCountKV
	keyLength := dimensions.KeyLength
	valueLength := dimensions.ValueLength
	embeddingLength := dimensions.EmbeddingLength
	feedForward := dimensions.FeedForwardLength
	trainingCtx := dimensions.ContextLength
	vocabSize := dimensions.VocabularySize
	if vocabSize <= 0 {
		vocabSize = info.vocabularySize
	}
	fileType := profile.FileType
	quantName := gguf.FileTypeName(fileType)

	moeInfo := moeInfoFromGGUF(profile.MoE)
	class := classifyModel(info, moeInfo, profile)
	cfg = normalizeAnalysisConfig(cfg, trainingCtx)
	runtimeCfg := cfg.ToKronkConfig()

	// Evaluation engines ignore generation's physical batch request. Carry
	// their actual prefill capacity through the entire candidate search.
	var evaluationBatch int
	switch {
	case profile.Decision.Type != "":
		evaluationBatch = runtimeCfg.BatchBaseSize()
	case profile.Purpose == modelprofile.PurposeEmbedding, profile.Purpose == modelprofile.PurposeRerank,
		info.IsEmbedModel, info.IsRerankModel:
		evaluationBatch = runtimeCfg.PrefillBatchSize()
		if evaluationBatch <= 0 {
			evaluationBatch = model.DefaultPrefillBatchSize
		}
	}
	if evaluationBatch > 0 {
		runtimeCfg.PtrPhysicalBatchSize = nil
	}

	kvCacheOffload := runtimeCfg.KVCacheOffload().Enabled
	if kvCacheOffload {
		vram.PrepareKVCacheOffload(&profile, md)
	}
	rope := ropeFactsFromGGUF(profile.Rope)
	attn := attentionFactsFromGGUF(profile.Attention)

	mode := runtimeCfg.SpeculationMode()
	separateDraft := mode != model.SpeculationDisabled && cfg.DraftModel != nil && cfg.DraftModel.ModelID != ""
	singlePhysicalBatch := (mode == model.SpeculationAuto || mode == model.SpeculationMTP) && !separateDraft &&
		(info.HasMTP || profile.Speculation.SupportsEmbeddedMTP())
	// DFlash companions need speculative logits, not MTP's physical batch policy.
	dflash := mode == model.SpeculationDFlash2 || mode == model.SpeculationDSpark || mode == model.SpeculationAuto && info.hasDFlash
	// Multi-GPU generation starts at 512 regardless of architecture or split
	// mode. Explicit requests, evaluation, and active speculation retain their
	// own policies; image floors are applied by GenerationBatchSizes.
	if runtimeCfg.PtrPhysicalBatchSize == nil && devs.SupportsGPUOffload && devs.GPUCount > 1 &&
		evaluationBatch == 0 && !singlePhysicalBatch && !separateDraft &&
		(cfg.PtrNGpuLayers == nil || *cfg.PtrNGpuLayers != -1) {
		runtimeCfg.PtrPhysicalBatchSize = new(512)
	}
	rowsPerSlot := 1
	if singlePhysicalBatch {
		rowsPerSlot = 0 // Resolve the MTP reserve through the runtime sizing policy.
	}
	physical := evaluationBatch
	if physical == 0 {
		_, physical = runtimeCfg.GenerationBatchSizes(rowsPerSlot, singlePhysicalBatch)
	}

	mf := ModelFacts{
		ID:              info.ID,
		Name:            info.Desc,
		Architecture:    arch,
		Class:           class,
		Quantization:    quantName,
		FileType:        fileType,
		SizeBytes:       int64(info.Size),
		TrainingContext: trainingCtx,
		BlockCount:      blockCount,
		HeadCount:       headCount,
		HeadCountKV:     headCountKV,
		KeyLength:       keyLength,
		ValueLength:     valueLength,
		EmbeddingLength: embeddingLength,
		FeedForward:     feedForward,
		VocabSize:       vocabSize,
		HasProjection:   info.HasProjection,
		Rope:            rope,
		Attention:       attn,
	}

	if moeInfo.IsMoE {
		mf.MoE = &moeInfo
	}

	// -------------------------------------------------------------------------
	// System facts.

	sf := buildSystemFacts(devs, runtimeCfg)

	// -------------------------------------------------------------------------
	// Memory estimates.

	kvWidth := headCountKV * (keyLength + valueLength)
	if len(profile.Attention.LayerReuse) > 0 {
		// GLM Loop views V inside K. Indexers and second-pass windows are
		// separate allocations included in each profile's total below.
		kvWidth = headCountKV * keyLength
	}

	// Use 85% of free GPU as the budget.
	gpuBudget := int64(float64(sf.GPUFreeBytes) * AutoTuneBudgetPercent / 100)
	ramBudget := int64(float64(sf.SystemRAMBytes) * AutoTuneBudgetPercent / 100)
	if budget != nil {
		gpuBudget = budget.GPUBytes
		ramBudget = budget.SystemRAMBytes
		if devs.UnifiedMemory {
			gpuBudget = budget.SystemRAMBytes
		}
	}

	modelSize := int64(info.Size)
	computeBuf := vram.EstimateComputeBuffer(vram.Input{
		ModelSizeBytes:  modelSize,
		NUBatch:         int64(physical),
		EmbeddingLength: embeddingLength,
	})

	fullGPUFit := sf.SupportsGPUOffload && (modelSize+computeBuf) < gpuBudget

	mem := MemoryEstimate{
		KVBytesPerTokenF16: kvWidth * vram.BytesPerElementF16,
		KVBytesPerTokenQ8:  kvWidth * vram.BytesPerElementQ8_0,
		FullGPUFit:         fullGPUFit,
	}

	// -------------------------------------------------------------------------
	// Build profiles.
	profileInput := profileInput{
		profile:             profile,
		metadata:            md,
		weightLoading:       runtimeCfg.VRAMWeightLoading(devs),
		lazyTable:           info.lazyTable,
		architecture:        profile.Architecture,
		noPersistentCache:   profile.NoPersistentCache,
		decisionExecution:   modelprofile.DecisionContractFor(profile.Decision.Type).Execution,
		computeKind:         profile.ComputeKind,
		pleConvKernel:       profile.PLEConvKernel,
		attention:           profile.Attention,
		vocabSize:           vocabSize,
		headCount:           headCount,
		outputEmbLen:        dimensions.OutputEmbeddingLength,
		modelSize:           modelSize,
		weights:             info.Weights,
		moe:                 &profile.MoE,
		tiedOutput:          profile.TiedOutputFallback,
		expertLayers:        runtimeCfg.ExpertLayersOnGPU(),
		moeCacheBytes:       runtimeCfg.MoECacheSize(),
		moeCacheHostBytes:   runtimeCfg.MoECacheHostSize(),
		blockCount:          blockCount,
		headCountKV:         headCountKV,
		keyLength:           keyLength,
		valueLength:         valueLength,
		embLen:              embeddingLength,
		trainingCtx:         trainingCtx,
		evaluationBatch:     evaluationBatch,
		gpuBudget:           gpuBudget,
		ramBudget:           ramBudget,
		hasGPU:              sf.SupportsGPUOffload,
		unifiedMemory:       devs.UnifiedMemory,
		gpuCount:            devs.GPUCount,
		tensorParallel:      autoTensorParallel(profile, devs, runtimeCfg),
		attn:                attn,
		contextWindow:       cfg.PtrContextWindow,
		nSeqMax:             cfg.PtrNSeqMax,
		cacheTypeK:          cfg.CacheTypeK,
		cacheTypeV:          cfg.CacheTypeV,
		flashAttention:      cfg.FlashAttention,
		splitMode:           cfg.PtrSplitMode,
		nGpuLayers:          cfg.PtrNGpuLayers,
		physicalBatchSize:   int64(runtimeCfg.PhysicalBatchSize()),
		preferredBatchSize:  profile.PreferredPhysicalBatchSize,
		batchConfig:         runtimeCfg,
		generationRows:      rowsPerSlot,
		singlePhysicalBatch: singlePhysicalBatch,
		separateDraft:       separateDraft,
		dflash:              dflash,
		kvCacheOnCPU:        cfg.PtrOffloadKQV != nil && !*cfg.PtrOffloadKQV,
		kvUnified:           runtimeCfg.KVCacheMode() == model.KVCacheShared,
		kvCacheOffload:      kvCacheOffload,
		swaFull:             runtimeCfg.SWAFull(),
	}
	for _, device := range devs.Devices {
		if backend, ok := strings.CutPrefix(device.Type, "gpu_"); ok {
			profileInput.computeBackend = backend
			break
		}
	}
	archInput := vram.Input{ComputeBackend: profileInput.computeBackend}
	if err := archInput.ApplyArchitectureMetadata(profile, md); err != nil {
		return Analysis{}, fmt.Errorf("model-analysis: %w", err)
	}
	balanced := buildProfile("balanced", profileInput, 0, 0)
	maxCtx := buildProfile("max_context", profileInput, 1, 0)
	maxConc := buildProfile("max_concurrency", profileInput, 0, 1)

	profiles := []RuntimeRecommendation{balanced, maxCtx, maxConc}

	// -------------------------------------------------------------------------
	// Warnings.

	warnings := slices.Clone(profile.Warnings)

	if !sf.SupportsGPUOffload && runtimeCfg.NGpuLayers() != -1 {
		warnings = append(warnings, "No GPU offload support detected; set ngpu-layers: -1 to explicitly use CPU only")
	}

	if !fullGPUFit && sf.SupportsGPUOffload {
		warnings = append(warnings, fmt.Sprintf("Model weights (%.1f GiB) may not fully fit in the target GPU (%.1f GiB free); partial offload may be needed",
			float64(modelSize)/(1024*1024*1024), float64(sf.GPUFreeBytes)/(1024*1024*1024)))
	}

	if trainingCtx > 0 && balanced.ContextWindow < trainingCtx {
		warnings = append(warnings, fmt.Sprintf("Context window capped to %d (training context: %d); use max_context profile or YaRN for full range",
			balanced.ContextWindow, trainingCtx))
	}

	return Analysis{
		Model:       mf,
		System:      sf,
		Memory:      mem,
		Recommended: balanced,
		Profiles:    profiles,
		Warnings:    warnings,
	}, nil
}

// normalizeAnalysisConfig resolves non-positive explicit sizing values using
// the same effective defaults as the runtime before memory is calculated.
func normalizeAnalysisConfig(cfg ModelConfig, trainingCtx int64) ModelConfig {
	if cfg.PtrContextWindow != nil && *cfg.PtrContextWindow <= 0 {
		contextWindow := int64(vram.ContextWindow8K)
		if trainingCtx > 0 {
			contextWindow = min(trainingCtx, contextWindow)
		}
		cfg.PtrContextWindow = new(int(contextWindow))
	}

	if cfg.PtrNSeqMax != nil && *cfg.PtrNSeqMax <= 0 {
		cfg.PtrNSeqMax = new(1)
	}

	return cfg
}

// =============================================================================
// Profile building

type profileInput struct {
	profile             modelprofile.Profile
	metadata            map[string]string
	weightLoading       vram.WeightLoading
	lazyTable           vram.LazyTable
	architecture        string
	computeKind         modelprofile.ComputeKind
	pleConvKernel       int64
	attention           gguf.AttentionFacts
	computeBackend      string
	vocabSize           int64
	headCount           int64
	outputEmbLen        int64
	modelSize           int64
	weights             *gguf.WeightBreakdown
	moe                 *gguf.MoEInfo
	tiedOutput          bool
	expertLayers        int64
	moeCacheBytes       int64
	moeCacheHostBytes   int64
	blockCount          int64
	headCountKV         int64
	keyLength           int64
	valueLength         int64
	embLen              int64
	trainingCtx         int64
	evaluationBatch     int
	gpuBudget           int64
	ramBudget           int64
	hasGPU              bool
	unifiedMemory       bool
	gpuCount            int
	tensorParallel      bool
	attn                AttentionFacts
	contextWindow       *int
	nSeqMax             *int
	cacheTypeK          model.GGMLType
	cacheTypeV          model.GGMLType
	flashAttention      *model.FlashAttentionType
	splitMode           *model.SplitMode
	nGpuLayers          *int
	physicalBatchSize   int64
	preferredBatchSize  int64
	batchConfig         model.Config
	generationRows      int
	singlePhysicalBatch bool
	separateDraft       bool
	dflash              bool
	noPersistentCache   bool
	decisionExecution   modelprofile.DecisionExecution
	kvCacheOnCPU        bool
	kvUnified           bool
	kvCacheOffload      bool
	swaFull             bool
}

// buildProfile creates a RuntimeRecommendation for a given profile strategy.
//
// overrideSlots > 0 forces a specific slot count (used by max_context).
// overrideConcurrency > 0 signals max-concurrency mode which maximizes slots.
func buildProfile(name string, p profileInput, overrideSlots int64, overrideConcurrency int64) RuntimeRecommendation {
	rec := RuntimeRecommendation{
		Name:              name,
		PhysicalBatchSize: p.physicalBatchSize,
	}

	// Determine flash attention.
	if p.flashAttention != nil {
		rec.FlashAttention = p.flashAttention.String()
	} else if p.hasGPU {
		rec.FlashAttention = "auto"
	} else {
		rec.FlashAttention = "disabled"
	}

	// Use the same layer-split default as the load path and llama.cpp. Explicit
	// user configuration still wins.
	if p.splitMode != nil {
		rec.SplitMode = p.splitMode.String()
	} else if p.tensorParallel {
		rec.SplitMode = model.SplitModeTensor.String()
	} else {
		rec.SplitMode = model.DefaultSplitMode(p.gpuCount).String()
	}

	// Determine target slots. An explicit value is a sizing constraint, not an
	// override to apply after the recommendation has been calculated.
	switch {
	case p.nSeqMax != nil:
		rec.NSeqMax = int64(*p.nSeqMax)
	case overrideSlots > 0:
		rec.NSeqMax = overrideSlots
	case overrideConcurrency > 0:
		rec.NSeqMax = 8
	default:
		rec.NSeqMax = 1
	}

	// Determine context window.
	ctxCap := p.trainingCtx
	if ctxCap <= 0 {
		ctxCap = vram.ContextWindow8K
	}

	switch name {
	case "balanced":
		ctxCap = minInt64(ctxCap, vram.ContextWindow128K)
	case "max_context":
		// Use full training context.
	case "max_concurrency":
		ctxCap = minInt64(ctxCap, vram.ContextWindow8K)
	}
	if p.contextWindow != nil {
		ctxCap = int64(*p.contextWindow)
	}

	// Cache precision is fixed throughout the search. Each unset side uses F16.
	if p.cacheTypeK == model.GGMLTypeAuto {
		p.cacheTypeK = model.GGMLTypeF16
	}
	if p.cacheTypeV == model.GGMLTypeAuto {
		p.cacheTypeV = model.GGMLTypeF16
	}
	rec.CacheTypeK = p.cacheTypeK.String()
	rec.CacheTypeV = p.cacheTypeV.String()

	// An explicit context is the only candidate, even when it cannot fit.
	buckets := []int64{
		vram.ContextWindow4K, vram.ContextWindow8K, vram.ContextWindow16K,
		vram.ContextWindow32K, vram.ContextWindow64K, vram.ContextWindow128K, vram.ContextWindow256K,
	}
	if p.contextWindow != nil || ctxCap < vram.ContextWindow4K {
		buckets = []int64{ctxCap}
	}
	bestCtx := buckets[0]

	// Smaller physical batches trade prefill throughput for workspace without
	// quantizing KV. GenerationBatchSizes retains configured image-capacity
	// floors, including for vision-capable language models. Apply the same
	// search on single- and multi-GPU systems. Do not tune evaluation or
	// speculative rollback graphs.
	batches := []int64{p.physicalBatchSize}
	if p.hasGPU && p.batchConfig.PtrPhysicalBatchSize == nil &&
		p.evaluationBatch == 0 && !p.singlePhysicalBatch && !p.separateDraft {
		preferred := int64(p.batchConfig.BatchBaseSize())
		if p.preferredBatchSize > 0 {
			preferred = min(preferred, p.preferredBatchSize)
			batches = []int64{preferred}
		}
		for batch := preferred; batch > 512; {
			batch = max(batch/2, 512)
			batches = append(batches, batch)
		}
	}

search:
	for _, bucket := range slices.Backward(buckets) {
		if bucket > ctxCap {
			continue
		}

		for _, batch := range batches {
			p.batchConfig.PtrPhysicalBatchSize = nil
			if batch > 0 {
				p.batchConfig.PtrPhysicalBatchSize = new(int(batch))
			}
			rec.PhysicalBatchSize = batch
			if checkProfileFit(p, calculateProfile(p, bucket, rec.NSeqMax)) == nil {
				bestCtx = bucket
				break search
			}
		}
	}

	rec.ContextWindow = bestCtx

	// For max_concurrency, see how many slots we can actually fit unless the
	// user fixed NSeqMax. AutoTune never changes an explicit concurrency.
	if overrideConcurrency > 0 && p.nSeqMax == nil {
		rec.NSeqMax = 1
		for slots := int64(8); slots > 1; slots-- {
			if checkProfileFit(p, calculateProfile(p, bestCtx, slots)) == nil {
				rec.NSeqMax = slots
				break
			}
		}
	}

	// GPU layers: model.Config uses 0 = all on GPU, -1 = all on CPU.
	if p.nGpuLayers != nil {
		rec.NGPULayers = int64(*p.nGpuLayers)
	}

	// Estimate VRAM for the chosen configuration using the same hybrid-SWA,
	// KV-placement, and layer-placement calculator as admission planning.
	result := calculateProfile(p, bestCtx, rec.NSeqMax)
	rec.EstimatedVRAMBytes = result.TotalVRAM
	if err := checkProfileFit(p, result); err != nil {
		rec.Reason = err.Error()
		return rec
	}

	rec.Fits = true
	switch name {
	case "balanced":
		rec.Reason = "Good default for chat and API serving"
	case "max_context":
		rec.Reason = "Maximizes context window with single slot"
	case "max_concurrency":
		rec.Reason = "Maximizes concurrent requests with smaller context"
	}

	return rec
}

func checkProfileFit(p profileInput, result vram.Result) error {
	usesGPU := p.nGpuLayers == nil || *p.nGpuLayers != -1
	if usesGPU && !p.hasGPU {
		return errors.New("no GPU available for offload")
	}
	if p.unifiedMemory {
		limit := p.gpuBudget
		if !usesGPU {
			limit = p.ramBudget
		}
		if size := result.UnifiedFootprint(); (usesGPU || limit > 0) && size > limit {
			return fmt.Errorf("estimated unified memory[%d bytes] does not fit unified memory budget[%d bytes]", size, limit)
		}
		return nil
	}

	if usesGPU && result.TotalVRAM > p.gpuBudget {
		return fmt.Errorf("estimated VRAM[%d bytes] does not fit VRAM budget[%d bytes]", result.TotalVRAM, p.gpuBudget)
	}

	ram := result.TotalSystemRAMEst
	if !usesGPU {
		ram += result.TotalVRAM
	}
	if p.ramBudget > 0 && ram > p.ramBudget {
		return fmt.Errorf("estimated RAM[%d bytes] does not fit RAM budget[%d bytes]", ram, p.ramBudget)
	}
	return nil
}

func analysisDevices(devs devices.Devices, selected []string) devices.Devices {
	if len(selected) == 0 {
		return devs
	}

	filtered := devices.Devices{
		SystemRAMBytes: devs.SystemRAMBytes,
		MaxDevices:     devs.MaxDevices,
		UnifiedMemory:  devs.UnifiedMemory,
		MMapSupported:  devs.MMapSupported,
	}
	// MainGPU indexes the caller's selection in the order supplied.
	for _, name := range selected {
		idx := slices.IndexFunc(devs.Devices, func(d devices.DeviceInfo) bool { return d.Name == name })
		if idx < 0 {
			continue
		}
		device := devs.Devices[idx]
		filtered.Devices = append(filtered.Devices, device)
		if strings.HasPrefix(device.Type, "gpu_") {
			filtered.GPUCount++
			filtered.GPUTotalBytes += device.TotalBytes
			filtered.SupportsGPUOffload = true
		}
	}
	return filtered
}

func autoTensorParallel(profile modelprofile.Profile, devs devices.Devices, cfg model.Config) bool {
	if !profile.SupportsTensorParallel || cfg.PtrSplitMode != nil || devs.GPUCount != 2 {
		return false
	}
	// llama.cpp rejects tensor splitting with an expert cache. Dense models
	// ignore the cache setting at load time.
	if profile.MoE.IsMoE && cfg.MoECacheSize() > 0 {
		return false
	}
	// Native GLM5 Next TP mirrors MLA/indexer caches on every device.
	// Do not select it automatically while fit estimates divide that storage.
	if profile.Architecture == "glm5-next" {
		return false
	}
	if cfg.FlashAttention() == model.FlashAttentionDisabled || cfg.NGpuLayers() == -1 {
		return false
	}

	count := 0
	for _, device := range devs.Devices {
		if device.Type == "gpu_rocm" {
			count++
		}
	}

	return count == 2
}

func calculateProfile(p profileInput, contextWindow, slots int64) vram.Result {
	logical, physical := p.evaluationBatch, p.evaluationBatch
	if p.evaluationBatch == 0 {
		batchCfg := p.batchConfig
		batchCfg.PtrNSeqMax = new(int(slots))
		logical, physical = batchCfg.GenerationBatchSizes(p.generationRows, p.singlePhysicalBatch)
	}

	headCountKV := p.attn.FullHeadCountKV
	if headCountKV <= 0 {
		headCountKV = p.headCountKV
	}

	keyLength := p.attn.FullKeyLength
	if keyLength <= 0 {
		keyLength = p.keyLength
	}

	valueLength := p.attn.FullValueLength
	if valueLength <= 0 {
		valueLength = p.valueLength
	}

	gpuLayers := int64(0)
	if p.nGpuLayers != nil {
		gpuLayers = int64(*p.nGpuLayers)
	}

	k, v := p.cacheTypeK.ToVRAMType(), p.cacheTypeV.ToVRAMType()
	input := vram.Input{
		WeightLoading:               p.weightLoading,
		LazyTable:                   p.lazyTable,
		Architecture:                p.architecture,
		NoPersistentCache:           p.noPersistentCache,
		ComputeKind:                 p.computeKind,
		CompressRatios:              p.attention.CompressRatios,
		KVSources:                   p.attention.KVSources,
		IndexerSources:              p.attention.IndexerSources,
		CandidateSourceLayer:        p.attention.CandidateSourceLayer,
		CandidateTopKBlocks:         p.attention.CandidateTopKBlocks,
		CandidateBlockSize:          p.attention.CandidateBlockSize,
		HyperConnections:            p.attention.HyperConnections,
		QueryRank:                   p.attention.QueryRank,
		OutputRank:                  p.attention.OutputRank,
		OutputGroups:                p.attention.OutputGroups,
		IndexerHeads:                p.attention.IndexerHeads,
		LayerEmbeddingLength:        p.attention.LayerEmbeddingLength,
		LayerEmbeddingRows:          p.attention.LayerEmbeddingRows,
		PLEConvKernel:               p.pleConvKernel,
		ComputeBackend:              p.computeBackend,
		VocabularySize:              p.vocabSize,
		HeadCount:                   p.headCount,
		OutputEmbeddingLength:       p.outputEmbLen,
		ModelSizeBytes:              p.modelSize,
		Weights:                     p.weights,
		MoE:                         p.moe,
		TiedOutputFallback:          p.tiedOutput,
		ExpertLayersOnGPU:           p.expertLayers,
		MoECacheSize:                p.moeCacheBytes,
		MoECacheHostSize:            p.moeCacheHostBytes,
		ContextWindow:               contextWindow,
		BlockCount:                  p.blockCount,
		HeadCountKV:                 headCountKV,
		KeyLength:                   keyLength,
		ValueLength:                 valueLength,
		SWAHeadCountKV:              p.attn.SWAHeadCountKV,
		SWAKeyLength:                p.attn.SWAKeyLength,
		SWAValueLength:              p.attn.SWAValueLength,
		HeadCountKVByLayer:          p.attn.HeadCountKVByLayer,
		BytesPerElement:             gguf.MaxBytesPerElement(k, v),
		TypeK:                       k,
		TypeV:                       v,
		Slots:                       slots,
		SlidingWindow:               p.attn.SlidingWindow,
		SlidingWindowLayers:         p.attn.SlidingWindowLayers,
		SharedKVLayers:              p.attn.SharedKVLayers,
		LayerReuse:                  p.attention.LayerReuse,
		SWAPattern:                  p.attn.SWAPattern,
		RecurrentPattern:            p.attn.RecurrentPattern,
		NextNPredictLayers:          p.attn.NextNPredictLayers,
		IndexerKeyLength:            p.attention.IndexerKeyLength,
		IndexerCompression:          p.attention.IndexerCompression,
		IndexerTopK:                 p.attention.IndexerTopK,
		RecurrentStateBytes:         p.attn.RecurrentStateBytes,
		RecurrentStateCopies:        1,
		RecurrentStateBytesByLayer:  p.attention.RecurrentStateBytesByLayer,
		RecurrentReplayBytesByLayer: p.attention.RecurrentReplayBytesByLayer,
		NBatch:                      int64(logical),
		NUBatch:                     int64(physical),
		KVUnified:                   p.kvUnified,
		KVCacheOffload:              p.kvCacheOffload,
		EmbeddingLength:             p.embLen,
		GPULayers:                   gpuLayers,
		KVCacheOnCPU:                p.kvCacheOnCPU,
		SWAFull:                     p.swaFull,
		VTransposed:                 profileVTransposed(p),
	}
	// Pooled outputs and speculative targets without a resolved rollback
	// depth retain the conservative full-batch estimate.
	plainGeneration := p.evaluationBatch == 0 && !p.singlePhysicalBatch && !p.separateDraft && !p.dflash
	if plainGeneration || p.decisionExecution.Batch != modelprofile.DecisionBatchContext {
		input.ApplyDecisionBatch(p.decisionExecution)
	}
	_ = input.ApplyArchitectureMetadata(p.profile, p.metadata)
	return vram.Calculate(input)
}

func profileVTransposed(p profileInput) bool {
	if p.flashAttention != nil {
		return *p.flashAttention == model.FlashAttentionDisabled
	}
	return !p.hasGPU
}

// =============================================================================
// Helpers

func classifyModel(info ModelInfo, moe MoEInfo, profile modelprofile.Profile) string {
	if profile.Role == modelprofile.RoleVisionEncoder || info.HasProjection {
		return "vision"
	}

	if info.IsEmbedModel {
		return "embedding"
	}

	if info.IsRerankModel {
		return "rerank"
	}

	if moe.IsMoE {
		return "moe"
	}

	return "dense"
}

// ropeFactsFromGGUF converts a gguf.RopeFacts into the models-side
// RopeFacts so the public API does not leak the gguf type.
func ropeFactsFromGGUF(r gguf.RopeFacts) RopeFacts {
	return RopeFacts{
		FreqBase:    r.FreqBase,
		FreqScale:   r.FreqScale,
		ScalingType: r.ScalingType,
		OriginalCtx: r.OriginalCtx,
		DimCount:    r.DimCount,
	}
}

// attentionFactsFromGGUF converts a gguf.AttentionFacts into the
// models-side AttentionFacts so the public API does not leak the
// gguf type.
func attentionFactsFromGGUF(a gguf.AttentionFacts) AttentionFacts {
	return AttentionFacts{
		SlidingWindow:       a.SlidingWindow,
		SlidingWindowLayers: a.SlidingWindowLayers,
		FullAttentionLayers: a.FullAttentionLayers,
		RecurrentLayers:     a.RecurrentLayers,
		NextNPredictLayers:  a.NextNPredictLayers,
		SharedKVLayers:      a.SharedKVLayers,
		SWAPattern:          a.SWAPattern,
		RecurrentPattern:    a.RecurrentPattern,
		HeadCountKVByLayer:  a.HeadCountKV,
		FullHeadCountKV:     a.FullHeadCountKV,
		SWAHeadCountKV:      a.SWAHeadCountKV,
		FullKeyLength:       a.FullKeyLength,
		FullValueLength:     a.FullValueLength,
		SWAKeyLength:        a.SWAKeyLength,
		SWAValueLength:      a.SWAValueLength,
		RecurrentStateBytes: a.RecurrentStateBytes,
		LogitSoftcapping:    a.LogitSoftcapping,
	}
}

func buildSystemFacts(devs devices.Devices, cfg model.Config) SystemFacts {
	sf := SystemFacts{
		SystemRAMBytes:     devs.SystemRAMBytes,
		SupportsGPUOffload: devs.SupportsGPUOffload,
	}

	// Without splitting, only the main GPU can hold the model.
	single := cfg.PtrSplitMode != nil && *cfg.PtrSplitMode == model.SplitModeNone
	gpu := 0
	for _, d := range devs.Devices {
		if !strings.HasPrefix(d.Type, "gpu_") {
			continue
		}

		gpu++
		if single && gpu-1 != cfg.MainGPU() {
			continue
		}
		if sf.GPUName == "" || d.FreeBytes > sf.GPUFreeBytes {
			sf.GPUName = d.Name
			sf.GPUType = d.Type
			sf.GPUFreeBytes = d.FreeBytes
			sf.GPUTotalBytes = d.TotalBytes
		}
	}

	return sf
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}

	return b
}
