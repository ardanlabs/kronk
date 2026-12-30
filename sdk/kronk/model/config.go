package model

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/imc"
	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
)

/*
Batch sizing defaults (applied in adjustConfig when left unset):

	Prefill = 2048
	Base    = max(Prefill, ImageBatchTokenCapacity, ImageTokenBudget)
	NBatch  = Base + generation reserve
	NUBatch = Base (non-MTP) or NBatch (MTP)

Non-causal image chunks need every row in one physical ubatch. Image capacity
and preprocessing budgets are explicit opt-ins; projector defaults are unchanged.

One slot owns ordinary prefill until it finishes. Generation rows from all
ready slots are staged first. Non-MTP reserves one row; MTP reserves 1 + nDraft
rows per configured slot. Non-MTP can split the logical tray into physical
ubatches. MTP defaults to one physical batch, but an explicit physical
capacity overrides that default independently of the logical reserve.

Key principles:
- NUBatch ≤ NBatch always (enforced in adjustConfig)
- NUBatch primarily affects prompt processing speed and compute-buffer VRAM
*/

const (
	defContextWindow        = 8 * 1024
	defMinCacheTokens       = 100
	defNThreads             = 4
	defNSeqMax              = 1
	defNDraft               = 5
	defaultAdmissionTimeout = 3 * time.Minute
)

// DefaultPrefillBatchSize is the prompt-token capacity used when prefill batch
// size is not explicitly configured.
const DefaultPrefillBatchSize = int(vram.DefaultNUBatch)

// DefaultQueueDepth is the number of admitted request layers used when queue
// depth is not explicitly configured.
const DefaultQueueDepth = 2

// =============================================================================

// intOr returns the value pointed to by p, or def if p is nil.
func intOr(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

// boolOr returns the value pointed to by p, or def if p is nil.
func boolOr(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// float32Or returns the value pointed to by p, or def if p is nil.
func float32Or(p *float32, def float32) float32 {
	if p == nil {
		return def
	}
	return *p
}

// =============================================================================

// DraftModelConfig configures speculative decoding for a target model. It
// serves two purposes depending on whether ModelFiles is set:
//
//  1. Separate-GGUF draft (ModelFiles set): a smaller, faster model
//     generates candidate tokens that the target verifies in a single
//     forward pass. Requires NSeqMax == 1 (single-slot mode) and a draft
//     that shares the target's vocabulary (same tokenizer).
//
//  2. Companion/embedded nDraft override (ModelFiles empty): this block sets
//     the proposal count for MTP, DFlash2, or DSpark without supplying a classic
//     draft model. All default to 3; DFlash2 and DSpark cap the count at their
//     trained block size minus the anchor.
//
// A model can have at most one drafter. If ModelFiles is set, the
// separate-GGUF drafter wins even on a target that also has an MTP head.
type DraftModelConfig struct {
	ModelFiles    []string  // Path to classic draft GGUF file(s); empty means companion/embedded nDraft override
	NDraft        int       // Proposal count (classic default 5, MTP/DFlash2/DSpark default 3)
	PtrNGpuLayers *int      // GPU layers for draft model (nil = all layers on GPU)
	Devices       []string  // Devices for draft model (e.g., ["CUDA0"])
	PtrMainGPU    *int      // Primary GPU index for draft model
	TensorSplit   []float32 // Per-device tensor split for draft model
}

func (d DraftModelConfig) NGpuLayers() int { return intOr(d.PtrNGpuLayers, 0) }
func (d DraftModelConfig) MainGPU() int    { return intOr(d.PtrMainGPU, 0) }

// IsSeparate reports whether this config points at a separate draft GGUF.
// When false, the config is a companion/embedded nDraft override that carries
// no classic model files.
func (d DraftModelConfig) IsSeparate() bool { return len(d.ModelFiles) > 0 }

// AdapterConfig configures a local llama.cpp-compatible LoRA adapter GGUF.
// Scale is fixed for the lifetime of the loaded model.
type AdapterConfig struct {
	Path  string
	Scale float32
}

// Config represents model level configuration. These values if configured
// incorrectly can cause the system to panic. The defaults are used when these
// values are set to 0.
//
// Adapters contains local llama.cpp-compatible LoRA adapter GGUF files to load
// with the model. Adapter scales are fixed for the lifetime of the model.
//
// ArtifactIntegrity contains expected artifact verification state keyed by
// model file path. It is used to avoid repeating completed verification work.
//
// Storage optionally persists IMC sessions without replacing their working RAM
// checkpoints. See StorageConfig for isolation, limits, and ownership.
//
// AdmissionTimeout limits how long a request waits for an admission permit.
// The timeout applies only to admission, not request processing after a permit
// is acquired. When unset or set to 0, the default is 3 minutes.
//
// AutoTune, when true, asks kronk.New to run a hardware-aware analysis of the
// model (architecture, size, and available devices) and seed unset settings
// (context window, KV cache type, slots, flash attention, split mode, etc.)
// before loading. It is off by default for backwards compatibility, and any
// option the caller sets explicitly always wins over the analysis. It has no
// effect when using the low-level model package directly (only kronk.New
// applies it).
//
// AutoTuned records that an upstream owner such as the Kronk Model Server has
// already applied AutoTune. When AutoTune and AutoTuned are both true,
// kronk.New preserves the enabled state for diagnostics without repeating the
// hardware analysis.
//
// BasePath sets the root for automatic chat-template discovery in <BasePath>/jinja
// and the default file-backed KV directory in <BasePath>/kv-cache-offload.
// When empty, KRONK_BASE_PATH is used, falling back to ~/.kronk. An explicit
// path takes precedence over the environment and does not search other roots.
// It does not change model-file paths or separately configured library managers.
//
// CacheMinTokens sets the minimum token count required before caching. Messages
// shorter than this threshold are not cached, as the overhead of cache management
// may outweigh the prefill savings. When set to 0, defaults to 100 tokens.
//
// ActivationType requests intermediate precision for target and draft contexts.
// The default is F32. WithActivationType(ActivationTypeBF16) requests BF16
// where supported, with F32 fallback. Weights and KV cache types are unchanged.
//
// CacheTypeK is the data type for the K (key) cache. This controls the precision
// of the key vectors in the KV cache. Lower precision types (like Q8_0 or Q4_0)
// reduce memory usage but may slightly affect quality. When left as the zero
// value (GGMLTypeAuto), the default llama.cpp value is used.
//
// CacheTypeV is the data type for the V (value) cache. This controls the precision
// of the value vectors in the KV cache. When left as the zero value (GGMLTypeAuto),
// the default llama.cpp value is used.
//
// ContextWindow (often referred to as context length) is the maximum number of
// tokens that a large language model can process and consider at one time when
// generating a response. It defines the model's effective "memory" for a single
// conversation or text generation task.
// When set to 0, the default value is 4096.
//
// DefaultParams contains the default sampling parameters for requests.
//
// DecisionProtocol optionally overrides automatic decision-protocol detection.
// It is useful when a decision model has been renamed and its GGUF metadata
// does not identify the protocol.
//
// ChatTemplateKwargs contains model-level defaults passed only to the Jinja
// chat template. Request-level chat_template_kwargs override matching keys.
// Resolved first-class request parameters remain top-level template values.
//
// PtrDraftModel configures a separate speculative-decoding draft model or an
// nDraft override for an auto-detected MTP head.
//
// PtrSpeech optionally overrides speech generation limits. Nil uses speech
// defaults; providing it does not select or enable the speech runtime.
//
// Devices is a list of device names to use for model execution. When multiple
// devices are specified, the model is distributed across them according to the
// SplitMode and TensorSplit configuration. Device names can be obtained from
// the output of llama-bench --list-devices (e.g., "CUDA0", "CUDA1", "Metal").
// When empty, the default device selection is used.
//
// PtrFlashAttention controls Flash Attention mode. Flash Attention reduces
// memory usage and speeds up attention computation, especially for large
// context windows. When nil, FlashAttentionAuto is used so llama.cpp can decide
// whether the active backend supports it. Set to FlashAttentionEnabled to force
// it on, or FlashAttentionDisabled to force it off.
//
// IMCRAMCopy keeps portable IMC checkpoints in host RAM by default. Disable
// it to reuse only compatible text sequences still held by idle slots.
//
// IMCSessionCapacity sets the number of reusable IMC session identities. When
// left unset or set to 0, generation models default to NSeqMax * QueueDepth.
// An explicit value must be at least that large so every admitted generation
// request can reserve a session.
//
// IncrementalCache enables Incremental Message Caching (IMC) for agentic
// workflows. It caches all messages except the last one (which triggers
// generation) and extends the cache incrementally on each turn. This is ideal
// for agents like Cline or OpenCode where conversations grow monotonically.
// The cache is rebuilt from scratch when the message prefix changes (new thread).
//
// InsecureLogging enables logging of potentially sensitive data such as message
// content. This should only be enabled for debugging purposes in non-production
// environments.
//
// JinjaFile is the path to the jinja file. This is not required and can be
// used if you want to override the templated provided by the model metadata.
//
// JinjaScript is an in-memory jinja template override. It takes precedence
// over JinjaFile and is intended for request-scoped model configurations.
//
// LazyMode controls on-demand reading of tensors marked eligible by llama.cpp.
// The default is LazyModeAuto. It applies to target and draft models. Effective
// lazy tables use a working-set allowance in the calculator's reservation.
// On Metal, mmap may bring an eligible table into RAM despite lazy reading;
// LoadModeNone can avoid that overlap.
//
// LoadMode controls how model weights are loaded. The default is LoadModeAuto,
// which uses mmap when every selected device supports it and otherwise uses
// ordinary loading. LoadModeNone disables mmap, which can improve tensor
// placement on multi-socket NUMA systems running MoE models with CPU experts.
// LoadModeMLock requests resident pages without forcing mmap, LoadModeMMapMLock
// combines mmap and mlock, and LoadModeDirectIO bypasses the page cache where
// the platform and filesystem support it.
//
// Log is the logger to use for model operations.
//
// MainGPU is the index of the GPU to use as the primary device when SplitMode
// is SplitModeNone. When nil, the default GPU (usually index 0) is used.
//
// PtrMoE controls expert-tensor placement for Mixture of Experts models.
//
// ModelFiles is the path to the model files. This is mandatory to provide.
//
// PrefillBatchSize limits the total text prompt tokens slots can contribute
// to a decode iteration. The default is 2048. Larger values can
// reduce the number of decode calls needed to reach generation, but each call
// takes longer before already-generating slots can run again and requires
// larger compute buffers. Kronk derives llama.cpp's logical and physical batch
// capacities from this value, the configured slot count, and the generation
// mode, with ImageBatchTokenCapacity providing an independent media floor.
//
// PrefillBatchSizeWhileGenerating limits ordinary text and text-only IMC
// preparation chunks while another slot is generating. When unset, it follows
// PrefillBatchSize. Explicit values must be positive and are capped by
// PrefillBatchSize when scheduling. It does not change native batch capacities,
// media chunk sizes, or IMC snapshot/restore work.
//
// PhysicalBatchSize requests the physical compute capacity independently of
// the prompt contribution. When unset, it follows the legacy prefill capacity
// unless AutoTune selects a value. Image floors can raise it, logical capacity
// caps it, and specialized evaluation retains its sizing policy. Explicit
// requests apply with or without MTP; MTP's generation reserve remains logical.
// EffectiveNUBatch reports the resolved capacity; the request is preserved.
//
// ImageBatchTokenCapacity provides an independent image-capacity floor for
// native batches without increasing the text prefill contribution or changing
// image preprocessing. The default is zero (no extra floor).
// Oversized non-causal image chunks return an error instead of being split.
//
// ImageTokenBudget explicitly sets the preprocessing token budget for supported
// projectors. Lower values can reduce image resolution and detail. When unset,
// the projector's default is preserved. Explicit values must be positive and
// also contribute to native batch capacity. Not all projectors honor the budget,
// and final chunk sizes are still checked before decoding.
//
// NGpuLayers is the number of model layers to offload to the GPU. When set to 0,
// all layers are offloaded (default). Set to -1 to keep all layers on CPU. Any
// positive value specifies the exact number of layers to offload.
//
// NSeqMax controls concurrency behavior based on model type. For text inference
// models (including vision/audio), it sets the maximum number of generation
// slots. For embedding and reranking, it limits admitted requests without a
// QueueDepth multiplier and the number of complete inputs or query-document
// pairs in a sequence batch on one shared context. Requests can span batches,
// and overlapping requests can share a batch. PrefillBatchSize independently
// limits combined batch tokens; each item must fit the context window and
// effective native batch limits. For decision models, it sets the maximum
// number of work items evaluated together on one context. When set to 0,
// a default of 1 is used.
//
// NThreads is the number of threads to use for generation. When unset or set
// to 0, it defaults to the greater of 4 and runtime.GOMAXPROCS(0).
//
// NThreadsBatch is the number of threads to use for batch processing. When
// unset or set to 0, it defaults to the greater of 4 and runtime.GOMAXPROCS(0).
//
// NUMA controls the NUMA (Non-Uniform Memory Access) strategy. This matters
// most when expert tensors are on CPU and the system has multiple NUMA nodes.
// Valid values: "" (disabled), "distribute", "isolate", "numactl", "mirror".
// "distribute" is recommended for multi-socket MoE setups; without it,
// cross-socket memory access can cause significant bandwidth collapse.
//
// OffloadKQV controls whether the KV cache is offloaded to the GPU. When nil or
// true, the KV cache is stored on the GPU (default behavior). Set to false to
// keep the KV cache on the CPU, which reduces VRAM usage but may slow inference.
//
// OpOffload controls whether host tensor operations are offloaded to the device
// (GPU). When nil or true, operations are offloaded (default behavior). Set to
// false to keep operations on the CPU.
//
// ProjFile is the path to the projection files. This is mandatory for media
// based models like vision and audio.
//
// DrafterFile is the path to the selected companion drafter GGUF. Its metadata
// identifies the drafting algorithm; Speculation can require MTP, DFlash2, or
// DSpark.
// Only one companion is selected, and disabled ignores it. Conventional
// separate-model drafting is configured through PtrDraftModel instead.
// DFlash2 and DSpark propose tokens for greedy or sampled text requests. Unsupported
// sampling, media, or unavailable cached prefixes use target-only generation.
//
// ProjOnCPU forces the multimodal projector (mmproj) to run on the CPU. When
// nil or false, the projector runs on whichever device llama.cpp picks by
// default (GPU when available). Set to true to keep the projector on the CPU
// — equivalent to llama-mtmd-cli's --no-mmproj-offload. The LLM itself is
// unaffected and still runs on whatever device WithNGpuLayers selects.
//
// ProjDevice names the backend device used by the multimodal projector
// (mmproj), such as "CUDA1" or "MTL0". When empty, llama.cpp selects the
// projector device automatically. It cannot be combined with ProjOnCPU=true.
// The LLM device selection is unaffected.
//
// QueueDepth sets the number of admitted request layers for generation and
// decision models.
// The admission capacity is NSeqMax * QueueDepth. A depth of 1 admits only the
// requests that can occupy execution slots; the default depth of 2 admits one
// additional waiting layer. QueueDepth also determines the default IMC session
// capacity for text inference models.
//
// RopeFreqBase overrides the RoPE base frequency. When nil, uses model default.
// Common values: 10000 (Llama), 1000000 (Qwen3).
//
// RopeFreqScale overrides the raw RoPE frequency multiplier. When nil, uses
// the value from model metadata. Kronk does not derive this value from
// ContextWindow; an N-times extension generally uses 1/N when the model's
// documentation requires explicit scaling.
//
// RecordArtifactVerification persists updated verification state after Kronk
// verifies a model artifact. When nil, verification state is not persisted.
//
// RopeScaling controls the RoPE scaling method for extended context support.
// Set to RopeScalingYaRN only when the model supports YaRN and configure the
// frequency scale required by that model.
//
// SplitMode controls how the model is split across multiple GPUs:
//   - SplitModeNone (0): single GPU
//   - SplitModeLayer (1): split layers and KV across GPUs
//   - SplitModeRow (2): legacy row-split parallelism
//   - SplitModeTensor (3): tensor parallelism
//
// When nil (not set), the default is SplitModeLayer, matching llama.cpp. Layer
// mode distributes a single GGUF across multiple GPUs without requiring the
// backend-specific support used by row and tensor modes.
//
// SWAFull controls whether models with sliding window attention (SWA) use a
// full-size KV cache for SWA layers instead of the memory-efficient small
// cache. When nil or false (default), SWA uses the compact cache, saving
// significant VRAM but limiting context caching and shifting. When true,
// SWA layers allocate their KV cache against the full context window.
//
// TensorBuftOverrides is a list of tensor buffer type override patterns that
// force matching tensors to execute on CPU instead of GPU. This is an expert-level
// configuration useful for MoE models where certain FFN expert tensors don't fit
// in VRAM. Supported values:
//   - "all-ffn": offload all FFN expression tensors to CPU
//   - "block:N": offload FFN tensors for block N to CPU (e.g., "block:12")
//   - Any regex pattern matching tensor names (e.g., `blk\.12\.ffn_(up|down|gate)`)
//
// TensorSplit controls how model layers are proportionally distributed across
// multiple GPUs. Each element represents the fraction of the model assigned to
// the corresponding device. For example, [0.6, 0.4] splits 60%/40% across two
// GPUs. The length must match the number of devices. When empty, the split is
// determined automatically based on available VRAM.
//
// YarnAttnFactor sets the YaRN attention magnitude scaling factor. When nil,
// uses the model or llama.cpp default.
//
// YarnBetaFast sets the YaRN low correction dimension. When nil, uses the
// model or llama.cpp default.
//
// YarnBetaSlow sets the YaRN high correction dimension. When nil, uses the
// model or llama.cpp default.
//
// YarnExtFactor sets the YaRN extrapolation mix factor. When nil, uses the
// model or llama.cpp default. Set to 0 to disable extrapolation.
//
// YarnOrigCtx sets the original training context size for YaRN scaling. When nil
// or 0, uses the model's native training context length from metadata.
type Config struct {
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
	nBatch                             int
	nUBatch                            int
	speculationPlan                    internalspec.Plan
	companionPrepared                  bool
}

func (cfg Config) AdmissionTimeout() time.Duration {
	if cfg.PtrAdmissionTimeout == nil {
		return 0
	}
	return *cfg.PtrAdmissionTimeout
}

// SpeechMaxFrames returns the speech frame limit. An unset or zero limit
// defaults to 512. Model loading rejects limits outside 1 through 512.
func (cfg Config) SpeechMaxFrames() int {
	if cfg.PtrSpeech == nil || cfg.PtrSpeech.MaxFrames == 0 {
		return 512
	}
	return cfg.PtrSpeech.MaxFrames
}

// IMCRAMCopy reports whether IMC can save portable checkpoints.
func (cfg Config) IMCRAMCopy() bool { return boolOr(cfg.PtrIMCRAMCopy, true) }

func (cfg Config) QueueDepth() int         { return intOr(cfg.PtrQueueDepth, 0) }
func (cfg Config) IMCSessionCapacity() int { return intOr(cfg.PtrIMCSessionCapacity, 0) }
func (cfg Config) ContextWindow() int      { return intOr(cfg.PtrContextWindow, 0) }
func (cfg Config) PrefillBatchSize() int   { return intOr(cfg.PtrPrefillBatchSize, 0) }

// PrefillBatchSizeWhileGenerating returns the requested contention limit,
// defaulting to PrefillBatchSize when unset.
func (cfg Config) PrefillBatchSizeWhileGenerating() int {
	return intOr(cfg.PtrPrefillBatchSizeWhileGenerating, cfg.PrefillBatchSize())
}

// PhysicalBatchSize returns the requested physical capacity, or zero when unset.
func (cfg Config) PhysicalBatchSize() int { return intOr(cfg.PtrPhysicalBatchSize, 0) }

// ActivationType returns the requested precision before any native fallback.
func (cfg Config) ActivationType() ActivationType {
	if cfg.PtrActivationType == nil || cfg.PtrActivationType.IsZero() {
		return ActivationTypeF32
	}
	return *cfg.PtrActivationType
}

// KVCacheMode returns the cache layout, defaulting to partitioned.
func (cfg Config) KVCacheMode() KVCacheMode {
	if cfg.PtrKVCacheMode == nil {
		return KVCachePartitioned
	}
	return *cfg.PtrKVCacheMode
}

// KVCacheOffload returns the file-backed cache settings, disabled by default.
func (cfg Config) KVCacheOffload() KVCacheOffload {
	if cfg.PtrKVCacheOffload == nil {
		return KVCacheOffload{}
	}
	return *cfg.PtrKVCacheOffload
}

// ImageBatchTokenCapacity returns the explicit image-capacity floor, or zero.
func (cfg Config) ImageBatchTokenCapacity() int { return intOr(cfg.PtrImageBatchTokenCapacity, 0) }

// ImageTokenBudget returns the explicit preprocessing budget, or zero when unset.
func (cfg Config) ImageTokenBudget() int { return intOr(cfg.PtrImageTokenBudget, 0) }

// BatchBaseSize returns the native capacity base without the generation reserve.
// The text scheduler continues to use PrefillBatchSize independently.
func (cfg Config) BatchBaseSize() int {
	prefill := cfg.PrefillBatchSize()
	if prefill <= 0 {
		prefill = DefaultPrefillBatchSize
	}
	return max(prefill, cfg.ImageBatchTokenCapacity(), cfg.ImageTokenBudget())
}

// EffectiveNBatch returns the derived llama.cpp logical batch capacity.
func (cfg Config) EffectiveNBatch() int { return cfg.nBatch }

// EffectiveNUBatch returns the derived llama.cpp physical batch capacity.
func (cfg Config) EffectiveNUBatch() int { return cfg.nUBatch }

func (cfg Config) NSeqMax() int            { return intOr(cfg.PtrNSeqMax, 0) }
func (cfg Config) NThreads() int           { return intOr(cfg.PtrNThreads, 0) }
func (cfg Config) NThreadsBatch() int      { return intOr(cfg.PtrNThreadsBatch, 0) }
func (cfg Config) CacheMinTokens() int     { return intOr(cfg.PtrCacheMinTokens, 0) }
func (cfg Config) MainGPU() int            { return intOr(cfg.PtrMainGPU, 0) }
func (cfg Config) NGpuLayers() int         { return intOr(cfg.PtrNGpuLayers, 0) }
func (cfg Config) RopeFreqBase() float32   { return float32Or(cfg.PtrRopeFreqBase, 0) }
func (cfg Config) RopeFreqScale() float32  { return float32Or(cfg.PtrRopeFreqScale, 0) }
func (cfg Config) YarnAttnFactor() float32 { return float32Or(cfg.PtrYarnAttnFactor, 0) }
func (cfg Config) YarnBetaFast() float32   { return float32Or(cfg.PtrYarnBetaFast, 0) }
func (cfg Config) YarnBetaSlow() float32   { return float32Or(cfg.PtrYarnBetaSlow, 0) }
func (cfg Config) YarnExtFactor() float32  { return float32Or(cfg.PtrYarnExtFactor, 0) }
func (cfg Config) YarnOrigCtx() int        { return intOr(cfg.PtrYarnOrigCtx, 0) }
func (cfg Config) IncrementalCache() bool  { return boolOr(cfg.PtrIncrementalCache, false) }
func (cfg Config) InsecureLogging() bool   { return boolOr(cfg.PtrInsecureLogging, false) }

// SpeculationMode returns the selected speculative-decoding implementation.
// The zero value preserves automatic selection.
func (cfg Config) SpeculationMode() SpeculationMode {
	if cfg.Speculation.IsZero() {
		return SpeculationAuto
	}
	return cfg.Speculation
}

// FlashAttention returns the configured flash attention mode. An unset value
// defaults to auto so llama.cpp can select the supported mode.
func (cfg Config) FlashAttention() FlashAttentionType {
	return DerefFlashAttention(cfg.PtrFlashAttention)
}

// SWAFull reports whether a full-size sliding-window attention cache is enabled.
// The default is false (compact), independent of the native library's default.
func (cfg Config) SWAFull() bool { return boolOr(cfg.PtrSWAFull, false) }

func (cfg Config) String() string {
	formatBoolPtr := func(p *bool) string {
		if p == nil {
			return "nil"
		}
		return fmt.Sprintf("%t", *p)
	}

	formatFloat32Ptr := func(p *float32) string {
		if p == nil {
			return "nil"
		}
		return fmt.Sprintf("%g", *p)
	}

	formatIntPtr := func(p *int) string {
		if p == nil {
			return "nil"
		}
		return fmt.Sprintf("%d", *p)
	}

	formatDurationPtr := func(p *time.Duration) string {
		if p == nil {
			return "nil"
		}
		return p.String()
	}

	formatSplitModePtr := func(p *SplitMode) string {
		if p == nil {
			return "nil"
		}
		return p.String()
	}

	formatMoEPtr := func(m *MoEConfig) string {
		if m == nil {
			return "nil"
		}
		topN := "nil"
		if m.PtrKeepExpertsOnGPUForTopNLayers != nil {
			topN = fmt.Sprintf("%d", *m.PtrKeepExpertsOnGPUForTopNLayers)
		}
		return fmt.Sprintf("{mode:%s top_n:%s}", m.Mode, topN)
	}

	physicalBatch := formatIntPtr(cfg.PtrPhysicalBatchSize)
	if cfg.PtrPhysicalBatchSize == nil {
		physicalBatch = fmt.Sprintf("%d", cfg.BatchBaseSize())
	}

	return fmt.Sprintf("\nPrefillBatchSizeWhileGenerating[%d]\nPhysicalBatchSize[%s]\nActivationType[%s]", cfg.PrefillBatchSizeWhileGenerating(), physicalBatch, cfg.ActivationType()) + fmt.Sprintf("\nAdapters[%v]\nAdmissionTimeout[%s]\nAutoTune[%t]\nCacheMinTokens[%s]\nCacheTypeK[%s]\nCacheTypeV[%s]\nContextWindow[%s]\nDefaultParams[%s]\nDecisionProtocol[%s]\nChatTemplateKwargs[%s]\nDevices[%v]\nFlashAttention[%s]\nIMCRAMCopy[%t]\nIMCSessionCapacity[%d]\nIncrementalCache[%s]\nInsecureLogging[%s]\nJinjaFile[%s]\nLazyMode[%s]\nLoadMode[%s]\nMainGPU[%s]\nMoE[%s]\nModelFiles[%v]\nNGpuLayers[%s]\nNSeqMax[%s]\nNThreads[%s]\nNThreadsBatch[%s]\nPrefillBatchSize[%s]\nEffectiveNBatch[%d]\nEffectiveNUBatch[%d]\nNUMA[%s]\nOffloadKQV[%s]\nOpOffload[%s]\nProjFile[%s]\nDrafterFile[%s]\nProjOnCPU[%s]\nProjDevice[%s]\nQueueDepth[%d]\nRopeFreqBase[%s]\nRopeFreqScale[%s]\nRopeScaling[%s]\nSpeculation[%s]\nSplitMode[%s]\nSWAFull[%s]\nTensorBuftOverrides[%v]\nTensorSplit[%v]\nYarnAttnFactor[%s]\nYarnBetaFast[%s]\nYarnBetaSlow[%s]\nYarnExtFactor[%s]\nYarnOrigCtx[%s]\nDraftModel[%v]\n",
		cfg.Adapters, formatDurationPtr(cfg.PtrAdmissionTimeout), cfg.AutoTune, formatIntPtr(cfg.PtrCacheMinTokens), cfg.CacheTypeK, cfg.CacheTypeV,
		formatIntPtr(cfg.PtrContextWindow), cfg.DefaultParams.String(), cfg.DecisionProtocol, chatTemplateKwargsSummary(cfg.ChatTemplateKwargs), cfg.Devices, cfg.FlashAttention(),
		cfg.IMCRAMCopy(), cfg.IMCSessionCapacity(), formatBoolPtr(cfg.PtrIncrementalCache), formatBoolPtr(cfg.PtrInsecureLogging), cfg.JinjaFile,
		cfg.LazyMode, cfg.LoadMode, formatIntPtr(cfg.PtrMainGPU), formatMoEPtr(cfg.PtrMoE), cfg.ModelFiles,
		formatIntPtr(cfg.PtrNGpuLayers), formatIntPtr(cfg.PtrNSeqMax), formatIntPtr(cfg.PtrNThreads), formatIntPtr(cfg.PtrNThreadsBatch), formatIntPtr(cfg.PtrPrefillBatchSize), cfg.EffectiveNBatch(), cfg.EffectiveNUBatch(),
		cfg.NUMA,
		formatBoolPtr(cfg.PtrOffloadKQV), formatBoolPtr(cfg.PtrOpOffload), cfg.ProjFile, cfg.DrafterFile, formatBoolPtr(cfg.PtrProjOnCPU), cfg.ProjDevice, cfg.QueueDepth(),
		formatFloat32Ptr(cfg.PtrRopeFreqBase), formatFloat32Ptr(cfg.PtrRopeFreqScale), cfg.RopeScaling,
		cfg.SpeculationMode(),
		formatSplitModePtr(cfg.PtrSplitMode),
		formatBoolPtr(cfg.PtrSWAFull), cfg.TensorBuftOverrides, cfg.TensorSplit,
		formatFloat32Ptr(cfg.PtrYarnAttnFactor),
		formatFloat32Ptr(cfg.PtrYarnBetaFast), formatFloat32Ptr(cfg.PtrYarnBetaSlow), formatFloat32Ptr(cfg.PtrYarnExtFactor), formatIntPtr(cfg.PtrYarnOrigCtx), cfg.PtrDraftModel)
}

func chatTemplateKwargsSummary(kwargs D) string {
	if len(kwargs) == 0 {
		return "none"
	}

	keys := slices.Sorted(maps.Keys(kwargs))
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		value := "configured"
		if boolean, ok := kwargs[key].(bool); ok {
			value = strconv.FormatBool(boolean)
		}
		values = append(values, key+"="+value)
	}

	return strings.Join(values, " ")
}

// =============================================================================

// KVCacheOffload configures temporary file storage for sparse attention KV
// rows on Linux and macOS. An empty directory uses kv-cache-offload under
// the Kronk base directory. The directory is ignored when disabled.
type KVCacheOffload struct {
	Enabled   bool   `yaml:"enabled" json:"enabled"`
	Directory string `yaml:"directory" json:"directory"`
}

// MoEConfig configures Mixture of Experts tensor placement.
// When nil, no MoE-specific behavior is applied.
type MoEConfig struct {
	// Mode controls expert placement strategy.
	Mode MoEMode `yaml:"mode,omitempty"`

	// PtrKeepExpertsOnGPUForTopNLayers keeps routed expert tensors on GPU for the
	// top N layers (highest-index layers). All other expert layers go to CPU.
	// Only used when Mode is MoEModeKeepTopN. 0 means all experts on CPU.
	// llama.cpp convention: "top" means highest-numbered layers.
	PtrKeepExpertsOnGPUForTopNLayers *int `yaml:"keep-experts-top-n,omitempty"`

	// PtrCacheSize sets the experimental GPU expert-cache budget in bytes per
	// context, shared across GPUs. Zero uses llama.cpp's default (disabled).
	// Original host weights remain resident. Ignored for non-MoE models.
	PtrCacheSize *int64 `yaml:"cache-size,omitempty"`

	// PtrCacheHostSize sets the experimental host RAM budget in bytes per
	// context for memory-mapped experts missed by the GPU cache. A positive
	// budget requires a positive PtrCacheSize. Unset or zero disables it.
	PtrCacheHostSize *int64 `yaml:"cache-host-size,omitempty"`

	// PtrCacheCPUShare sets the experimental fraction of GPU expert-cache misses
	// computed on CPU instead of uploaded once the cache is full. Values must be
	// finite and between 0 and 1. Unset or zero uploads all misses. This does not
	// reduce the cache-size budget. Ignored without an active MoE expert cache.
	PtrCacheCPUShare *float32 `yaml:"cache-cpu-share,omitempty"`
}

func (m MoEConfig) KeepExpertsOnGPUForTopNLayers() int {
	return intOr(m.PtrKeepExpertsOnGPUForTopNLayers, 0)
}

// MoECacheSize returns the requested GPU expert-cache budget in bytes.
func (cfg Config) MoECacheSize() int64 {
	if cfg.PtrMoE == nil || cfg.PtrMoE.PtrCacheSize == nil {
		return 0
	}
	return *cfg.PtrMoE.PtrCacheSize
}

// MoECacheHostSize returns the requested host expert-cache budget in bytes.
func (cfg Config) MoECacheHostSize() int64 {
	if cfg.PtrMoE == nil || cfg.PtrMoE.PtrCacheHostSize == nil {
		return 0
	}
	return *cfg.PtrMoE.PtrCacheHostSize
}

// MoECacheCPUShare returns the fraction of expert-cache misses computed on CPU.
// Unset or zero uploads all misses; the cache must be full before sharing starts.
func (cfg Config) MoECacheCPUShare() float32 {
	if cfg.PtrMoE == nil || cfg.PtrMoE.PtrCacheCPUShare == nil {
		return 0
	}
	return *cfg.PtrMoE.PtrCacheCPUShare
}

// ExpertsAllOnGPU is the sentinel value used for vram.Config.ExpertLayersOnGPU
// to request that every routed-expert layer be charged against GPU VRAM.
// The vram package treats any value greater than or equal to the model's
// block count as "all layers on GPU", so a large constant works
// regardless of model depth and avoids a metadata round-trip just to
// discover it.
const ExpertsAllOnGPU = int64(math.MaxInt32)

// ExpertLayersOnGPU translates the model's MoE configuration into the
// value the vram calculator expects so every prediction site (resman
// planner, post-load model logging, BUI display) reflects what
// llama.cpp will actually do at runtime. With no MoE override we mirror
// llama.cpp's default behavior: experts follow the layer they belong to,
// and full GPU offload puts every expert on the GPU. Without this
// resolution the calculator defaults experts to CPU even when the
// runtime puts them on GPU, producing the inverse of the placement
// that's actually loaded and silently under-accounting expert weight
// memory in the BUI VRAM column.
func (cfg Config) ExpertLayersOnGPU() int64 {
	if cfg.PtrMoE == nil {
		return ExpertsAllOnGPU
	}
	switch cfg.PtrMoE.Mode {
	case MoEModeExpertsCPU:
		return 0
	case MoEModeKeepTopN:
		return int64(cfg.PtrMoE.KeepExpertsOnGPUForTopNLayers())
	default:
		// MoEModeExpertsGPU, MoEModeAuto, MoEModeCustom, or zero value.
		return ExpertsAllOnGPU
	}
}

// =============================================================================

// Option represents a functional option for configuring a Config.
type Option func(*Config)

// StorageConfig enables best-effort persistence of IMC sessions. The application
// owns Store and manages its namespacing and access isolation. Storage isolation
// does not partition RAM session matching within a model instance.
// Timeout bounds each save or complete discovery/import attempt (default 5s).
// MaxBytes bounds the combined uncompressed target, draft, and media payloads
// on save and import (default 4 GiB). Zero values select these defaults.
// Calls are synchronous and implementations must honor context cancellation;
// slow saves delay the batch engine. There is no background retry queue.
type StorageConfig struct {
	Store    imc.Store
	Timeout  time.Duration
	MaxBytes int64
}

// WithStorage configures optional IMC persistence. RAM remains authoritative.
// Model unload neither closes Store nor deletes its saved sessions.
func WithStorage(v StorageConfig) Option { return func(c *Config) { c.Storage = v } }

// NewConfig creates a Config with the provided functional options applied.
func NewConfig(opts ...Option) Config {
	var cfg Config
	for _, opt := range opts {
		opt(&cfg)
	}
	return cfg
}

func WithConfig(src Config) Option {
	return func(c *Config) {
		*c = src
	}
}

// WithActivationType sets the requested activation precision independently of the KV cache.
func WithActivationType(v ActivationType) Option {
	return func(c *Config) { c.PtrActivationType = new(v) }
}

func WithAdapters(v []AdapterConfig) Option { return func(c *Config) { c.Adapters = v } }

func WithAdmissionTimeout(v time.Duration) Option {
	return func(c *Config) { c.PtrAdmissionTimeout = new(v) }
}

func WithAutoTune(v bool) Option        { return func(c *Config) { c.AutoTune = v } }
func WithBasePath(v string) Option      { return func(c *Config) { c.BasePath = v } }
func WithCacheMinTokens(v int) Option   { return func(c *Config) { c.PtrCacheMinTokens = new(v) } }
func WithCacheTypeK(v GGMLType) Option  { return func(c *Config) { c.CacheTypeK = v } }
func WithCacheTypeV(v GGMLType) Option  { return func(c *Config) { c.CacheTypeV = v } }
func WithContextWindow(v int) Option    { return func(c *Config) { c.PtrContextWindow = new(v) } }
func WithDefaultParams(v Params) Option { return func(c *Config) { c.DefaultParams = v } }

// WithDecisionProtocol overrides automatic decision-protocol detection.
func WithDecisionProtocol(v DecisionProtocol) Option {
	return func(c *Config) { c.DecisionProtocol = v }
}

func WithChatTemplateKwargs(v D) Option {
	return func(c *Config) { c.ChatTemplateKwargs = v.Clone() }
}

func WithDevices(v []string) Option             { return func(c *Config) { c.Devices = v } }
func WithDraftModel(v *DraftModelConfig) Option { return func(c *Config) { c.PtrDraftModel = v } }

// WithSpeech overrides speech generation limits without selecting a model runtime.
// Nil uses the default limits.
func WithSpeech(v *SpeechConfig) Option { return func(c *Config) { c.PtrSpeech = v } }

func WithFlashAttention(v FlashAttentionType) Option {
	return func(c *Config) { c.PtrFlashAttention = new(v) }
}

// WithIMCRAMCopy controls portable IMC checkpoints (default true). With false,
// a slot miss requires fresh prefill and persistent storage is unavailable.
func WithIMCRAMCopy(v bool) Option { return func(c *Config) { c.PtrIMCRAMCopy = new(v) } }

func WithIMCSessionCapacity(v int) Option {
	return func(c *Config) { c.PtrIMCSessionCapacity = new(v) }
}

// WithImageBatchTokenCapacity sets native image capacity without changing image detail.
func WithImageBatchTokenCapacity(v int) Option {
	return func(c *Config) { c.PtrImageBatchTokenCapacity = new(v) }
}

// WithImageTokenBudget explicitly sets the projector's image preprocessing budget.
func WithImageTokenBudget(v int) Option {
	return func(c *Config) { c.PtrImageTokenBudget = new(v) }
}
func WithIncrementalCache(v bool) Option   { return func(c *Config) { c.PtrIncrementalCache = new(v) } }
func WithInsecureLogging(v bool) Option    { return func(c *Config) { c.PtrInsecureLogging = new(v) } }
func WithJinjaFile(v string) Option        { return func(c *Config) { c.JinjaFile = v } }
func WithJinjaScript(v string) Option      { return func(c *Config) { c.JinjaScript = v } }
func WithKVCacheMode(v KVCacheMode) Option { return func(c *Config) { c.PtrKVCacheMode = new(v) } }

// WithKVCacheOffload configures file-backed KV storage for the target model.
func WithKVCacheOffload(v KVCacheOffload) Option {
	return func(c *Config) { c.PtrKVCacheOffload = new(v) }
}

func WithLazyMode(v LazyMode) Option    { return func(c *Config) { c.LazyMode = v } }
func WithLoadMode(v LoadMode) Option    { return func(c *Config) { c.LoadMode = v } }
func WithLog(v applog.Logger) Option    { return func(c *Config) { c.Log = v } }
func WithMainGPU(v int) Option          { return func(c *Config) { c.PtrMainGPU = new(v) } }
func WithMoE(v *MoEConfig) Option       { return func(c *Config) { c.PtrMoE = v } }
func WithModelFiles(v []string) Option  { return func(c *Config) { c.ModelFiles = v } }
func WithNGpuLayers(v int) Option       { return func(c *Config) { c.PtrNGpuLayers = new(v) } }
func WithNSeqMax(v int) Option          { return func(c *Config) { c.PtrNSeqMax = new(v) } }
func WithNThreads(v int) Option         { return func(c *Config) { c.PtrNThreads = new(v) } }
func WithNThreadsBatch(v int) Option    { return func(c *Config) { c.PtrNThreadsBatch = new(v) } }
func WithPrefillBatchSize(v int) Option { return func(c *Config) { c.PtrPrefillBatchSize = new(v) } }

// WithPrefillBatchSizeWhileGenerating caps text prefill chunks while another
// slot is generating, without changing native batch capacities. Values must be
// positive; the scheduler never exceeds PrefillBatchSize. When unset, the limit
// follows PrefillBatchSize.
func WithPrefillBatchSizeWhileGenerating(v int) Option {
	return func(c *Config) { c.PtrPrefillBatchSizeWhileGenerating = new(v) }
}

func WithPhysicalBatchSize(v int) Option       { return func(c *Config) { c.PtrPhysicalBatchSize = new(v) } }
func WithNUMA(v NUMAStrategy) Option           { return func(c *Config) { c.NUMA = v } }
func WithOffloadKQV(v bool) Option             { return func(c *Config) { c.PtrOffloadKQV = new(v) } }
func WithOpOffload(v bool) Option              { return func(c *Config) { c.PtrOpOffload = new(v) } }
func WithProjFile(v string) Option             { return func(c *Config) { c.ProjFile = v } }
func WithDrafterFile(v string) Option          { return func(c *Config) { c.DrafterFile = v } }
func WithProjOnCPU(v bool) Option              { return func(c *Config) { c.PtrProjOnCPU = new(v) } }
func WithProjDevice(v string) Option           { return func(c *Config) { c.ProjDevice = v } }
func WithRopeFreqBase(v float32) Option        { return func(c *Config) { c.PtrRopeFreqBase = new(v) } }
func WithRopeFreqScale(v float32) Option       { return func(c *Config) { c.PtrRopeFreqScale = new(v) } }
func WithRopeScaling(v RopeScalingType) Option { return func(c *Config) { c.RopeScaling = v } }

func WithSpeculationMode(v SpeculationMode) Option {
	return func(c *Config) { c.Speculation = v }
}

func WithSplitMode(v SplitMode) Option          { return func(c *Config) { c.PtrSplitMode = new(v) } }
func WithSWAFull(v bool) Option                 { return func(c *Config) { c.PtrSWAFull = new(v) } }
func WithTensorBuftOverrides(v []string) Option { return func(c *Config) { c.TensorBuftOverrides = v } }
func WithTensorSplit(v []float32) Option        { return func(c *Config) { c.TensorSplit = v } }
func WithYarnAttnFactor(v float32) Option       { return func(c *Config) { c.PtrYarnAttnFactor = new(v) } }
func WithYarnBetaFast(v float32) Option         { return func(c *Config) { c.PtrYarnBetaFast = new(v) } }
func WithYarnBetaSlow(v float32) Option         { return func(c *Config) { c.PtrYarnBetaSlow = new(v) } }
func WithYarnExtFactor(v float32) Option        { return func(c *Config) { c.PtrYarnExtFactor = new(v) } }
func WithYarnOrigCtx(v int) Option              { return func(c *Config) { c.PtrYarnOrigCtx = new(v) } }

func WithQueueDepth(v int) Option {
	return func(c *Config) {
		c.PtrQueueDepth = new(v)
	}
}
