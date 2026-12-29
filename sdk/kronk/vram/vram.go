// Package vram provides VRAM requirement calculation for GGUF models.
// Calculate combines weight placement, cache/state memory, and compute
// buffers. Model-specific formulas stay separate from hardware fitting
// and the local/HuggingFace input helpers.
package vram

import (
	"math"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
)

// Context window size constants (in tokens).
const (
	ContextWindow1K   int64 = 1024
	ContextWindow2K   int64 = 2048
	ContextWindow4K   int64 = 4096
	ContextWindow8K   int64 = 8192
	ContextWindow16K  int64 = 16384
	ContextWindow32K  int64 = 32768
	ContextWindow64K  int64 = 65536
	ContextWindow128K int64 = 131072
	ContextWindow256K int64 = 262144
)

// DefaultNUBatch is the physical batch capacity used when a caller does not
// provide an effective NUBatch.
const DefaultNUBatch int64 = 2 * 1024

// Bytes per element constants for KV cache types. Re-exported from
// sdk/kronk/gguf so callers don't need a second import.
const (
	BytesPerElementF32    = gguf.BytesPerElementF32
	BytesPerElementF16    = gguf.BytesPerElementF16
	BytesPerElementBF16   = gguf.BytesPerElementBF16
	BytesPerElementF8E4M3 = gguf.BytesPerElementF8E4M3
	BytesPerElementQ8_0   = gguf.BytesPerElementQ8_0
	BytesPerElementQ4_0   = gguf.BytesPerElementQ4_0
	BytesPerElementQ4_1   = gguf.BytesPerElementQ4_1
	BytesPerElementQ5_0   = gguf.BytesPerElementQ5_0
	BytesPerElementQ5_1   = gguf.BytesPerElementQ5_1
)

// Slot count constants.
const (
	Slots1 int64 = 1
	Slots2 int64 = 2
	Slots3 int64 = 3
	Slots4 int64 = 4
	Slots5 int64 = 5
)

// Config contains the user-provided parameters for VRAM calculation
// that cannot be extracted from the model file.
type Config struct {
	WeightLoading          WeightLoading // Native loading policy and verified mmap support.
	ComputeBackend         string        // Selected backend (e.g. "metal"); empty uses generic workspace rules.
	ContextWindow          int64         // n_ctx - context window size (e.g., 8192, 131072)
	BytesPerElement        int64         // Depends on cache type: q8_0=1, f16=2
	TypeK                  int32         // Kronk GGML cache type ID (0 = use BytesPerElement).
	TypeV                  int32         // Kronk GGML cache type ID (0 = use BytesPerElement).
	Slots                  int64         // n_seq_max - number of concurrent sequences
	NBatch                 int64         // Logical batch capacity; 0 falls back to NUBatch.
	NUBatch                int64         // Effective physical batch size.
	Speech                 *SpeechConfig // Resolved speech limits; nil uses defaults for detected speech artifacts.
	GPULayers              int64         // Native offload count: output first, then blocks (0 = all, -1 = none).
	ExpertLayersOnGPU      int64         // 0 = all experts on CPU.
	MoECacheSize           int64         // GPU expert-cache budget in bytes per context; ignored for dense models.
	MoECacheHostSize       int64         // Host RAM budget in bytes for the target's GPU expert cache.
	KVCacheOnCPU           bool          // Move KV cache off the GPU (offload-kqv: false).
	KVCacheOffload         bool          // Map eligible target sparse attention K/V in a host file.
	KVUnified              bool          // Share aggregate KV capacity across sequences.
	SWAFull                bool          // Size SWA layers against the full context window.
	VTransposed            bool          // Size V using the model-wide transposed layout.
	RecurrentStateCopies   int64         // One plus rollback depth for separate-model or companion-MTP speculation.
	EmbeddedMTPStateCopies int64         // One plus rollback depth when the GGUF contains an embedded MTP layer.
	ComputeContexts        int64         // Native contexts that reserve independent compute buffers.
	OutputRows             int64         // Supported architectures' logits cap; 0 infers slots × current/rollback copies.
	MTPContext             bool          // Size only the appended layers of an own-KV MTP context.
}

// Input contains all parameters needed to calculate VRAM requirements.
type Input struct {
	WeightLoading               WeightLoading            // Native loading policy and verified mmap support.
	LazyTable                   LazyTable                // Optional eligible encoded embedding table.
	Architecture                string                   // GGUF architecture for uncalibrated architecture-specific policies.
	NoPersistentCache           bool                     // Graph evaluates a whole batch without retaining attention or recurrent state.
	ComputeBackend              string                   // Selected backend; empty uses generic workspace rules.
	ComputeKind                 modelprofile.ComputeKind // Normalized workspace allocation family.
	VocabularySize              int64                    // Vocabulary rows in the output projection.
	ModelSizeBytes              int64                    // Size of model weights in bytes
	ContextWindow               int64                    // n_ctx - context window size (e.g., 8192, 131072)
	BlockCount                  int64                    // n_layers - number of transformer layers
	HeadCount                   int64                    // Query heads for non-flash attention workspaces.
	HeadCountKV                 int64                    // Number of KV attention heads
	KeyLength                   int64                    // K dimension per head (typically 128)
	ValueLength                 int64                    // V dimension per head (typically 128)
	SWAHeadCountKV              int64                    // Number of KV heads in SWA layers (0 = HeadCountKV)
	SWAKeyLength                int64                    // K dimension in SWA layers (0 = KeyLength)
	SWAValueLength              int64                    // V dimension in SWA layers (0 = ValueLength)
	HeadCountKVByLayer          []int64                  // Exact per-layer KV head counts when available.
	BytesPerElement             int64                    // Depends on cache type: q8_0=1, f16=2
	TypeK                       int32                    // Kronk GGML cache type ID (0 = use BytesPerElement).
	TypeV                       int32                    // Kronk GGML cache type ID (0 = use BytesPerElement).
	Slots                       int64                    // n_seq_max - number of concurrent sequences
	SlidingWindow               int64                    // Sliding-window size in tokens (0 = no SWA layers).
	SlidingWindowLayers         int64                    // Layer count using SWA (0 = treat all BlockCount as full attention).
	SharedKVLayers              int64                    // Trailing layers that reuse another layer's KV tensors.
	LayerReuse                  []int64                  `json:"-"` // Physical block for each appended cache slot with independent state.
	SWAPattern                  []bool                   // Per-layer SWA classification when available.
	RecurrentPattern            []bool                   // Per-layer recurrent classification when available.
	NextNPredictLayers          int64                    // Appended MTP layers excluded from target context memory.
	MTPContext                  bool                     // Allocate only appended MTP layers.
	IndexerKeyLength            int64                    // Stored raw + pooled indexer key width.
	IndexerCompression          int64                    // Tokens per scored pool.
	IndexerTopK                 int64                    // Selected token budget.
	CompressRatios              []int64                  `json:"-"` // Per-block compressed cache ratios.
	KVSources                   []int64                  `json:"-"` // Resolved compressed KV source per block; -1 is raw-only.
	IndexerSources              []int64                  `json:"-"` // Resolved top-k source per block.
	CandidateSourceLayer        int64                    `json:"-"` // Candidate block selector; -1 is absent.
	CandidateTopKBlocks         int64                    `json:"-"` // Selected candidate block count.
	CandidateBlockSize          int64                    `json:"-"` // Tokens per candidate block.
	HyperConnections            int64                    `json:"-"` // Internal hidden-state streams.
	QueryRank                   int64                    `json:"-"` // Low-rank query projection width.
	OutputRank                  int64                    `json:"-"` // Low-rank attention output width per group.
	OutputGroups                int64                    `json:"-"` // Attention output projection groups.
	IndexerHeads                int64                    `json:"-"` // Query heads in the attention indexer.
	LayerEmbeddingLength        int64                    `json:"-"` // Width of gathered per-layer embedding rows.
	LayerEmbeddingRows          int64                    `json:"-"` // Gathered per-layer embedding rows per token.
	PLEConvKernel               int64                    `json:"-"` // Active target PLE convolution width.
	RecurrentStateBytes         int64                    // State bytes per recurrent layer, sequence, and copy.
	RecurrentStateCopies        int64                    // One plus rollback depth; also the pending-column count for replay.
	RecurrentStateBytesByLayer  []int64                  `json:"-"` // Per-layer base state, including PLE history.
	RecurrentReplayBytesByLayer []int64                  `json:"-"` // Additional bytes per pending token on replay layers.
	NBatch                      int64                    // Logical batch capacity; 0 falls back to NUBatch.
	NUBatch                     int64                    // Effective physical batch size.
	Speech                      *SpeechConfig            // Limits for the selected speech allocation family; nil uses its defaults.
	OutputRows                  int64                    // Maximum logits rows; 0 conservatively uses the full physical batch.
	KVUnified                   bool                     // Whether all sequence slots share one KV pool.
	EmbeddingLength             int64                    // needed for compute buffer estimate
	OutputEmbeddingLength       int64                    // Hidden-state width, including hyper connections.
	ComputeContexts             int64                    // Native contexts that reserve independent compute buffers.
	MoE                         *gguf.MoEInfo            //
	Weights                     *gguf.WeightBreakdown    //
	TiedOutputFallback          bool                     // Architecture duplicates token embeddings for missing output weights.
	GPULayers                   int64                    // Native offload count: output first, then blocks (0 = all, -1 = none).
	ExpertLayersOnGPU           int64                    // 0 = all experts on CPU
	MoECacheSize                int64                    // GPU expert-cache budget in bytes per context.
	MoECacheHostSize            int64                    // Host expert-cache budget in bytes; requires a GPU cache.
	KVCacheOnCPU                bool                     // Move KV cache off the GPU (offload-kqv: false)
	KVCacheOffload              bool                     // Map eligible target sparse attention K/V in a host file.
	SWAFull                     bool                     // Size SWA layers against the full context window.
	VTransposed                 bool                     // Size V using the model-wide transposed layout.
	cacheLayerDevices           []int                    // Internal placement for shared compressed-cache mirrors.
	clefOmniExpertFFNLength     int64                    // Largest routed expert intermediate width in the thinker.
	lfm2Omni                    bool                     // Decision head returns embeddings instead of vocabulary logits.
	nemoChonkFFNBytes           int64                    // Peak feed-forward scratch per token.

	// Named values keep estimator-specific facts together without sharing
	// mutable configuration or changing the exported input contract.
	speech   speechInput
	kokoro   kokoroInput
	tinyVoca tinyVocaInput
	dspark   dsparkInput
	dflash2  dflash2Input
}

// Result contains the calculated VRAM requirements.
type Result struct {
	Input              Input // Input parameters used for calculation
	KVPerTokenPerLayer int64 // Bytes per token per layer
	KVPerSlot          int64 // Bytes per slot
	SlotMemory         int64 // Total KV cache memory in bytes
	TotalVRAM          int64 // Model size + slot memory in bytes
	MoE                *gguf.MoEInfo
	Weights            *gguf.WeightBreakdown
	ModelWeightsGPU    int64
	ModelWeightsCPU    int64
	LazyTableBytes     int64 // Encoded table size; included in the original model-file size.
	LazyResidentBytes  int64 // Reserved table working set, or full size when laziness is ineffective/unknown.
	ComputeBufferEst   int64
	ComputeBufferCPU   int64         // Host workspaces that coexist with GPU compute buffers.
	ComputeMemory      ComputeMemory // Workspace, runtime allowance, and margin across all compute contexts.
	MoECacheBytes      int64         // Additional GPU expert-cache reservation; original host weights remain.
	MoECacheHostBytes  int64         // Additional host expert-cache reservation shared across devices and slots.

	// Always-active weights include all dense weights; expert fields are MoE-only.
	AlwaysActiveGPUBytes int64
	AlwaysActiveCPUBytes int64
	ExpertGPUBytes       int64
	ExpertCPUBytes       int64

	// KVCPUBytes includes the full mapped file, even before pages are touched.
	// KVVRAMBytes + KVCPUBytes equals SlotMemory.
	KVVRAMBytes         int64
	KVCPUBytes          int64
	KVCacheOffloadBytes int64 // File-backed subset of KVCPUBytes, including page padding.
	TotalSystemRAMEst   int64

	// Per-device breakdown (populated by CalculatePerDevice when
	// tensor_split / device_count are passed by the caller).
	PerDevice []PerDeviceVRAM
}

// Calculate computes the VRAM requirements for running a model based on
// the provided input parameters. The KV cache portion of the math is
// delegated to sdk/kronk/gguf.CalculateKVCache so the SDK and tools sides
// share a single implementation.
func Calculate(input Input) Result {
	kv := calculateSlotState(input)
	offloadLayers := clampGPULayers(input.GPULayers, cacheBlockCount(input))

	// b11513 offloads output first; it has no attention/recurrent state.
	gpuLayers := max(offloadLayers-1, 0)

	alwaysActiveGPU, alwaysActiveCPU, expertsGPU, expertsCPU := calculateModelResidency(input, offloadLayers)
	lazyResident := lazyResidentBytes(input)
	alwaysActiveCPU -= input.LazyTable.Bytes - lazyResident
	modelWeightsGPU := alwaysActiveGPU + expertsGPU
	modelWeightsCPU := alwaysActiveCPU + expertsCPU

	computeContexts := max(input.ComputeContexts, 1)
	var compute ComputeMemory
	for context := range computeContexts {
		contextInput := input
		if context > 0 && input.ComputeKind == modelprofile.ComputeQwen35 && !input.MTPContext && input.NextNPredictLayers > 0 {
			// Own-KV MTP shares weights, not the target's compute graph.
			contextInput.MTPContext = true
			contextInput.OutputRows = max(input.Slots, 1)
		}
		if context > 0 && input.NextNPredictLayers > 0 {
			// Appended MTP graphs do not execute the target's PLE module.
			contextInput.PLEConvKernel = 0
		}
		memory := estimateComputeMemory(contextInput)
		compute.WorkspaceGPU += memory.WorkspaceGPU
		compute.WorkspaceCPU += memory.WorkspaceCPU
		compute.RuntimeAllowanceGPU += memory.RuntimeAllowanceGPU
		compute.MarginGPU += memory.MarginGPU
		compute.MarginCPU += memory.MarginCPU
	}

	ownKV := input.ComputeKind == modelprofile.ComputeQwen35 || (arch.OwnKVCompanion{}).Claims(input.Architecture)
	if ownKV && (computeContexts > 1 || input.RecurrentStateCopies > 1) && !input.MTPContext && input.NextNPredictLayers <= 1 && offloadLayers > 0 {
		// Eligible own-KV MTP keeps target hidden rows on the output device.
		// Hidden rows cover the logical batch, even across physical batches.
		// Reserve once for the target, including one scratch row per sequence.
		// Older/unsupported native backends may fall back to host extraction;
		// retain the conservative reservation rather than depend on activation.
		// Companion planning sizes the draft graph separately, leaving only
		// one compute context here; rollback copies still identify speculation.
		batch := input.NBatch
		if batch <= 0 {
			batch = input.NUBatch
		}
		if batch <= 0 {
			batch = DefaultNUBatch
		}
		compute.WorkspaceGPU += 4 * max(input.OutputEmbeddingLength, input.EmbeddingLength) * (batch + max(input.Slots, 1))
	}

	// Reserve both budgets once for the target, even if native placement
	// ultimately needs fewer bytes. Neither replaces the host weights.
	if input.MoE == nil || !input.MoE.IsMoE || input.MoECacheSize <= 0 {
		input.MoECacheSize = 0
		input.MoECacheHostSize = 0
	}
	input.MoECacheHostSize = max(input.MoECacheHostSize, 0)
	if input.MoECacheSize > 0 && gpuLayers > max(input.ExpertLayersOnGPU, 0) {
		// The direct-I/O reader can need separate staging buffers even
		// when the host cache is active.
		compute.WorkspaceCPU += max(input.WeightLoading.MoEStagingBytes, 0)
	}

	computeBufferEst, computeBufferCPU := compute.GPUBytes(), compute.CPUBytes()

	kvVRAMBytes, kvCPUBytes, mapped := placeCache(input, kv, gpuLayers)
	if mapped > 0 {
		kv.SlotMemory = kvVRAMBytes + kvCPUBytes
		kv.KVPerSlot = kv.SlotMemory / max(input.Slots, 1)
	}

	totalVRAM := modelWeightsGPU + kvVRAMBytes + computeBufferEst + input.MoECacheSize
	totalSystemRAMEst := withHostCache(modelWeightsCPU+kvCPUBytes+computeBufferCPU, input.MoECacheHostSize)

	return Result{
		Input:                input,
		KVPerTokenPerLayer:   kv.KVPerTokenPerLayer,
		KVPerSlot:            kv.KVPerSlot,
		SlotMemory:           kv.SlotMemory,
		TotalVRAM:            totalVRAM,
		MoE:                  input.MoE,
		Weights:              input.Weights,
		ModelWeightsGPU:      modelWeightsGPU,
		ModelWeightsCPU:      modelWeightsCPU,
		LazyTableBytes:       input.LazyTable.Bytes,
		LazyResidentBytes:    lazyResident,
		ComputeBufferEst:     computeBufferEst,
		ComputeBufferCPU:     computeBufferCPU,
		ComputeMemory:        compute,
		MoECacheBytes:        input.MoECacheSize,
		MoECacheHostBytes:    input.MoECacheHostSize,
		AlwaysActiveGPUBytes: alwaysActiveGPU,
		AlwaysActiveCPUBytes: alwaysActiveCPU,
		ExpertGPUBytes:       expertsGPU,
		ExpertCPUBytes:       expertsCPU,
		KVVRAMBytes:          kvVRAMBytes,
		KVCPUBytes:           kvCPUBytes,
		KVCacheOffloadBytes:  mapped,
		TotalSystemRAMEst:    totalSystemRAMEst,
	}
}

// UnifiedFootprint returns the model's estimated resident unified-memory
// requirement. This is the value the resman
// reserves and the BUI displays on Apple Silicon (and any future
// unified-memory platform), where the MoE-aware GPU/CPU split that
// Calculate produces does not correspond to a real physical separation.
//
// The formula intentionally uses the raw model bytes (Input.ModelSizeBytes)
// rather than ModelWeightsGPU+ModelWeightsCPU so a model whose GGUF
// analyzer is missing the MoE expert breakdown still reserves the full
// file. Only a verified effective lazy table replaces its full encoded size
// with a row working-set allowance. Cache/state memory, GPU and CPU compute
// workspaces, and both expert-cache budgets round out the footprint.
func (r Result) UnifiedFootprint() int64 {
	resident := r.Input.ModelSizeBytes - (r.LazyTableBytes - r.LazyResidentBytes)
	return withHostCache(resident+r.SlotMemory+r.ComputeBufferEst+r.ComputeBufferCPU+r.MoECacheBytes, r.MoECacheHostBytes)
}

// An oversized user budget must not wrap around and pass a fit check.
func withHostCache(bytes, host int64) int64 {
	if bytes > math.MaxInt64-host {
		return math.MaxInt64
	}
	return bytes + host
}
