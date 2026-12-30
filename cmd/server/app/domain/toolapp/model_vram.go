package toolapp

import (
	"encoding/json"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// MoEInfo contains Mixture of Experts metadata.
type MoEInfo struct {
	IsMoE            bool  `json:"is_moe"`
	ExpertCount      int64 `json:"expert_count"`
	ExpertUsedCount  int64 `json:"expert_used_count"`
	HasSharedExperts bool  `json:"has_shared_experts"`
}

func toAppMoEInfo(m *gguf.MoEInfo) *MoEInfo {
	if m == nil {
		return nil
	}

	return &MoEInfo{
		IsMoE:            m.IsMoE,
		ExpertCount:      m.ExpertCount,
		ExpertUsedCount:  m.ExpertUsedCount,
		HasSharedExperts: m.HasSharedExperts,
	}
}

// WeightBreakdown provides per-category weight size information.
type WeightBreakdown struct {
	TotalBytes         int64   `json:"total_bytes"`
	AlwaysActiveBytes  int64   `json:"always_active_bytes"`
	ExpertBytesTotal   int64   `json:"expert_bytes_total"`
	ExpertBytesByLayer []int64 `json:"expert_bytes_by_layer"`
}

func toAppWeightBreakdown(w *gguf.WeightBreakdown) *WeightBreakdown {
	if w == nil {
		return nil
	}

	return &WeightBreakdown{
		TotalBytes:         w.TotalBytes,
		AlwaysActiveBytes:  w.AlwaysActiveBytes,
		ExpertBytesTotal:   w.ExpertBytesTotal,
		ExpertBytesByLayer: w.ExpertBytesByLayer,
	}
}

// VRAMInput contains the input parameters used for VRAM calculation.
type VRAMInput struct {
	ModelSizeBytes      int64             `json:"model_size_bytes"`
	ContextWindow       int64             `json:"context_window"`
	BlockCount          int64             `json:"block_count"`
	HeadCountKV         int64             `json:"head_count_kv"`
	KeyLength           int64             `json:"key_length"`
	ValueLength         int64             `json:"value_length"`
	BytesPerElement     int64             `json:"bytes_per_element"`
	Slots               int64             `json:"slots"`
	SlidingWindow       int64             `json:"sliding_window,omitempty"`
	SlidingWindowLayers int64             `json:"sliding_window_layers,omitempty"`
	EmbeddingLength     int64             `json:"embedding_length,omitempty"`
	MoE                 *MoEInfo          `json:"moe,omitempty"`
	Weights             *WeightBreakdown  `json:"weights,omitempty"`
	GPULayers           int64             `json:"gpu_layers"`
	ExpertLayersOnGPU   int64             `json:"expert_layers_on_gpu"`
	MoECacheSize        int64             `json:"moe_cache_size"`
	MoECacheHostSize    int64             `json:"moe_cache_host_size,omitempty"`
	MoECacheCPUShare    float32           `json:"moe_cache_cpu_share"`
	KVCacheOnCPU        bool              `json:"kv_cache_on_cpu,omitempty"`
	SWAFull             bool              `json:"swa_full"`
	KVCacheMode         model.KVCacheMode `json:"kv_cache_mode"`

	KVCacheOffload model.KVCacheOffload `json:"kv_cache_offload"`
}

// PerDeviceVRAM is the per-GPU VRAM split used when tensor_split /
// device_count are specified.
type PerDeviceVRAM struct {
	Label         string `json:"label"`
	WeightsBytes  int64  `json:"weights_bytes"`
	KVBytes       int64  `json:"kv_bytes"`
	ComputeBytes  int64  `json:"compute_bytes"`
	MoECacheBytes int64  `json:"moe_cache_bytes"`
	TotalBytes    int64  `json:"total_bytes"`
}

// SamplingConfig represents sampling parameters for model inference.
type SamplingConfig struct {
	Temperature        float32 `json:"temperature"`
	TopK               int32   `json:"top_k"`
	TopP               float32 `json:"top_p"`
	MinP               float32 `json:"min_p"`
	MaxTokens          int     `json:"max_tokens"`
	MaxReasoningTokens int     `json:"max_reasoning_tokens"`
	RepeatPenalty      float32 `json:"repeat_penalty"`
	RepeatLastN        int32   `json:"repeat_last_n"`
	DryMultiplier      float32 `json:"dry_multiplier"`
	DryBase            float32 `json:"dry_base"`
	DryAllowedLen      int32   `json:"dry_allowed_length"`
	DryPenaltyLast     int32   `json:"dry_penalty_last_n"`
	XtcProbability     float32 `json:"xtc_probability"`
	XtcThreshold       float32 `json:"xtc_threshold"`
	XtcMinKeep         uint32  `json:"xtc_min_keep"`
	FrequencyPenalty   float32 `json:"frequency_penalty"`
	PresencePenalty    float32 `json:"presence_penalty"`
	EnableThinking     string  `json:"enable_thinking"`
	ReasoningEffort    string  `json:"reasoning_effort"`
	Grammar            string  `json:"grammar"`
}

func toAppSamplingConfig(s models.SamplingConfig) SamplingConfig {
	return SamplingConfig{
		Temperature:        s.Temperature,
		TopK:               s.TopK,
		TopP:               s.TopP,
		MinP:               s.MinP,
		MaxTokens:          s.MaxTokens,
		MaxReasoningTokens: s.MaxReasoningTokens,
		RepeatPenalty:      s.RepeatPenalty,
		RepeatLastN:        s.RepeatLastN,
		DryMultiplier:      s.DryMultiplier,
		DryBase:            s.DryBase,
		DryAllowedLen:      s.DryAllowedLen,
		DryPenaltyLast:     s.DryPenaltyLast,
		XtcProbability:     s.XtcProbability,
		XtcThreshold:       s.XtcThreshold,
		XtcMinKeep:         s.XtcMinKeep,
		FrequencyPenalty:   s.FrequencyPenalty,
		PresencePenalty:    s.PresencePenalty,
		EnableThinking:     s.EnableThinking,
		ReasoningEffort:    s.ReasoningEffort,
		Grammar:            s.Grammar,
	}
}

// MoEConfig configures Mixture of Experts tensor placement.
type MoEConfig struct {
	Mode                             model.MoEMode `json:"mode,omitzero"`
	PtrKeepExpertsOnGPUForTopNLayers *int          `json:"keep_experts_top_n,omitempty"`
	PtrCacheSize                     *int64        `json:"cache-size,omitempty"`
	PtrCacheCPUShare                 *float32      `json:"cache-cpu-share,omitempty"`
}

func toAppMoEConfig(m *model.MoEConfig) *MoEConfig {
	if m == nil {
		return nil
	}

	return &MoEConfig{
		Mode:                             m.Mode,
		PtrKeepExpertsOnGPUForTopNLayers: m.PtrKeepExpertsOnGPUForTopNLayers,
		PtrCacheSize:                     m.PtrCacheSize,
		PtrCacheCPUShare:                 m.PtrCacheCPUShare,
	}
}

// ModelConfig represents the model configuration the model will use by default.
type ModelConfig struct {
	PtrContextWindow                   *int                     `json:"context-window"`
	PtrPrefillBatchSize                *int                     `json:"prefill-batch-size"`
	PtrPrefillBatchSizeWhileGenerating *int                     `json:"prefill-batch-size-while-generating"`
	PtrPhysicalBatchSize               *int                     `json:"physical-batch-size"`
	PtrImageBatchTokenCapacity         *int                     `json:"image-batch-token-capacity"`
	PtrImageTokenBudget                *int                     `json:"image-token-budget"`
	PtrNThreads                        *int                     `json:"nthreads"`
	PtrNThreadsBatch                   *int                     `json:"nthreads-batch"`
	ActivationType                     model.ActivationType     `json:"activation-type"`
	CacheTypeK                         model.GGMLType           `json:"cache-type-k"`
	CacheTypeV                         model.GGMLType           `json:"cache-type-v"`
	KVCacheMode                        model.KVCacheMode        `json:"kv-cache-mode"`
	KVCacheOffload                     model.KVCacheOffload     `json:"kv-cache-offload"`
	LoadMode                           model.LoadMode           `json:"load-mode"`
	NUMA                               model.NUMAStrategy       `json:"numa,omitzero"`
	FlashAttention                     model.FlashAttentionType `json:"flash-attention"`
	PtrNSeqMax                         *int                     `json:"nseq-max"`
	QueueDepth                         int                      `json:"queue-depth"`
	AdmissionCapacity                  int                      `json:"admission-capacity"`
	PtrIMCSessionCapacity              *int                     `json:"imc-session-capacity"`
	PtrOffloadKQV                      *bool                    `json:"offload-kqv"`
	PtrOpOffload                       *bool                    `json:"op-offload"`
	PtrProjOnCPU                       *bool                    `json:"proj-on-cpu"`
	ProjDevice                         string                   `json:"proj-device,omitempty"`
	PtrNGpuLayers                      *int                     `json:"ngpu-layers"`
	PtrSplitMode                       *model.SplitMode         `json:"split-mode"`
	TensorSplit                        []float32                `json:"tensor-split"`
	TensorBuftOverrides                []string                 `json:"tensor-buft-overrides"`
	PtrMainGPU                         *int                     `json:"main-gpu"`
	Devices                            []string                 `json:"devices"`
	MoE                                *MoEConfig               `json:"moe,omitempty"`
	PtrSWAFull                         *bool                    `json:"swa-full"`
	PtrIncrementalCache                *bool                    `json:"incremental-cache"`
	PtrIMCRAMCopy                      *bool                    `json:"imc-ram-copy,omitempty"`
	PtrCacheMinTokens                  *int                     `json:"cache-min-tokens"`
	Sampling                           SamplingConfig           `json:"sampling-parameters"`
	RopeScaling                        model.RopeScalingType    `json:"rope-scaling-type"`
	PtrRopeFreqBase                    *float32                 `json:"rope-freq-base"`
	PtrRopeFreqScale                   *float32                 `json:"rope-freq-scale"`
	PtrYarnExtFactor                   *float32                 `json:"yarn-ext-factor"`
	PtrYarnAttnFactor                  *float32                 `json:"yarn-attn-factor"`
	PtrYarnBetaFast                    *float32                 `json:"yarn-beta-fast"`
	PtrYarnBetaSlow                    *float32                 `json:"yarn-beta-slow"`
	PtrYarnOrigCtx                     *int                     `json:"yarn-orig-ctx"`
}

// =============================================================================

// VRAMRequest represents the input for VRAM calculation.
//
// ModelURL (a HuggingFace URL or owner/repo path), ModelURLs (resolved
// split-model files), or ModelID (a local model id known to the server) must
// be supplied. When AutoFit is true the server runs the layer/expert-offload
// search using the supplied hardware constraints (GPUFreeBytes,
// SystemRAMBytes, DeviceCount, TensorSplit) and returns the best-fitting
// configuration.
type VRAMRequest struct {
	ModelURL          string             `json:"model_url"`
	ModelURLs         []string           `json:"model_urls,omitempty"`
	ModelID           string             `json:"model_id,omitempty"`
	ContextWindow     int64              `json:"context_window"`
	BytesPerElement   int64              `json:"bytes_per_element"`
	Slots             int64              `json:"slots"`
	GPULayers         int64              `json:"gpu_layers,omitempty"`
	ExpertLayersOnGPU int64              `json:"expert_layers_on_gpu,omitempty"`
	MoECacheSize      int64              `json:"moe_cache_size,omitempty"`
	MoECacheHostSize  *int64             `json:"moe_cache_host_size,omitempty"`
	MoECacheCPUShare  float32            `json:"moe_cache_cpu_share,omitempty"`
	KVCacheOnCPU      bool               `json:"kv_cache_on_cpu,omitempty"`
	SWAFull           *bool              `json:"swa_full,omitempty"`
	KVCacheMode       *model.KVCacheMode `json:"kv_cache_mode,omitempty"`
	DeviceCount       int64              `json:"device_count,omitempty"`
	TensorSplit       []float64          `json:"tensor_split,omitempty"`

	KVCacheOffload *model.KVCacheOffload `json:"kv_cache_offload,omitempty"`

	AutoFit        bool    `json:"auto_fit,omitempty"`
	GPUFreeBytes   []int64 `json:"gpu_free_bytes,omitempty"`
	GPUCapacity    int64   `json:"gpu_capacity_bytes,omitempty"`
	SystemRAMBytes int64   `json:"system_ram_bytes,omitempty"`
	UnifiedMemory  bool    `json:"unified_memory,omitempty"`
}

// Decode implements the decoder interface.
func (app *VRAMRequest) Decode(data []byte) error {
	return json.Unmarshal(data, app)
}

// AutoTuneRequest identifies a local or catalog model to analyze. Exactly one
// identifier must be provided.
type AutoTuneRequest struct {
	ModelID   string `json:"model_id,omitempty"`
	CatalogID string `json:"catalog_id,omitempty"`
}

// Decode implements the decoder interface.
func (app *AutoTuneRequest) Decode(data []byte) error {
	return json.Unmarshal(data, app)
}

// AutoTuneResponse contains hardware-aware model analysis and runtime
// recommendations produced without loading the model.
type AutoTuneResponse struct {
	models.Analysis
}

// Encode implements the encoder interface.
func (app AutoTuneResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

// VRAMResponse represents the VRAM calculation results.
type VRAMResponse struct {
	Input              VRAMInput        `json:"input"`
	KVPerTokenPerLayer int64            `json:"kv_per_token_per_layer"`
	KVPerSlot          int64            `json:"kv_per_slot"`
	SlotMemory         int64            `json:"slot_memory"`
	TotalVRAM          int64            `json:"total_vram"`
	MoE                *MoEInfo         `json:"moe,omitempty"`
	Weights            *WeightBreakdown `json:"weights,omitempty"`
	ModelWeightsGPU    int64            `json:"model_weights_gpu"`
	ModelWeightsCPU    int64            `json:"model_weights_cpu"`
	ComputeBufferEst   int64            `json:"compute_buffer_est"`
	MoECacheBytes      int64            `json:"moe_cache_bytes"`
	MoECacheHostBytes  int64            `json:"moe_cache_host_bytes,omitempty"`

	// MoE / dense breakdown for UI display.
	AlwaysActiveGPUBytes int64 `json:"always_active_gpu_bytes,omitempty"`
	AlwaysActiveCPUBytes int64 `json:"always_active_cpu_bytes,omitempty"`
	ExpertGPUBytes       int64 `json:"expert_gpu_bytes,omitempty"`
	ExpertCPUBytes       int64 `json:"expert_cpu_bytes,omitempty"`

	// KV cache placement and total system RAM estimate.
	KVVRAMBytes         int64          `json:"kv_vram_bytes"`
	KVCPUBytes          int64          `json:"kv_cpu_bytes"`
	KVCacheOffloadBytes int64          `json:"kv_cache_offload_bytes"`
	TotalSystemRAMEst   int64          `json:"total_system_ram_est"`
	UnifiedFootprint    int64          `json:"unified_footprint"`
	AutoFitSucceeded    *bool          `json:"auto_fit_succeeded,omitempty"`
	FitAssessment       *FitAssessment `json:"fit_assessment,omitempty"`

	// Per-device split (only populated when DeviceCount/TensorSplit
	// were supplied on the request).
	PerDevice []PerDeviceVRAM `json:"per_device,omitempty"`
	RepoFiles []HFRepoFile    `json:"repo_files,omitempty"`
}

// CapacityAssessment describes the server-calculated status of one memory pool.
type CapacityAssessment struct {
	RequiredBytes int64          `json:"required_bytes"`
	CapacityBytes int64          `json:"capacity_bytes"`
	HeadroomBytes int64          `json:"headroom_bytes"`
	Status        vram.FitStatus `json:"status"`
}

// FitAssessment describes the server-calculated hardware fit verdict.
type FitAssessment struct {
	Fits      bool               `json:"fits"`
	Status    vram.FitStatus     `json:"status"`
	GPU       CapacityAssessment `json:"gpu"`
	SystemRAM CapacityAssessment `json:"system_ram"`
	Unified   CapacityAssessment `json:"unified"`
}

func toFitAssessment(assessment vram.FitAssessment) FitAssessment {
	convert := func(capacity vram.CapacityAssessment) CapacityAssessment {
		return CapacityAssessment{
			RequiredBytes: capacity.RequiredBytes,
			CapacityBytes: capacity.CapacityBytes,
			HeadroomBytes: capacity.HeadroomBytes,
			Status:        capacity.Status,
		}
	}

	return FitAssessment{
		Fits:      assessment.Fits,
		Status:    assessment.Status,
		GPU:       convert(assessment.GPU),
		SystemRAM: convert(assessment.SystemRAM),
		Unified:   convert(assessment.Unified),
	}
}

// Encode implements the encoder interface.
func (app VRAMResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toVRAMResponse(v vram.Result, repoFiles []HFRepoFile) VRAMResponse {
	mode := model.KVCachePartitioned
	if v.Input.KVUnified {
		mode = model.KVCacheShared
	}
	resp := VRAMResponse{
		Input: VRAMInput{
			KVCacheMode:         mode,
			KVCacheOffload:      model.KVCacheOffload{Enabled: v.Input.KVCacheOffload},
			ModelSizeBytes:      v.Input.ModelSizeBytes,
			ContextWindow:       v.Input.ContextWindow,
			BlockCount:          v.Input.BlockCount,
			HeadCountKV:         v.Input.HeadCountKV,
			KeyLength:           v.Input.KeyLength,
			ValueLength:         v.Input.ValueLength,
			BytesPerElement:     v.Input.BytesPerElement,
			Slots:               v.Input.Slots,
			SlidingWindow:       v.Input.SlidingWindow,
			SlidingWindowLayers: v.Input.SlidingWindowLayers,
			EmbeddingLength:     v.Input.EmbeddingLength,
			MoE:                 toAppMoEInfo(v.Input.MoE),
			Weights:             toAppWeightBreakdown(v.Input.Weights),
			GPULayers:           v.Input.GPULayers,
			ExpertLayersOnGPU:   v.Input.ExpertLayersOnGPU,
			MoECacheSize:        v.Input.MoECacheSize,
			MoECacheHostSize:    v.Input.MoECacheHostSize,
			KVCacheOnCPU:        v.Input.KVCacheOnCPU,
			SWAFull:             v.Input.SWAFull,
		},
		KVPerTokenPerLayer:   v.KVPerTokenPerLayer,
		KVPerSlot:            v.KVPerSlot,
		SlotMemory:           v.SlotMemory,
		TotalVRAM:            v.TotalVRAM,
		MoE:                  toAppMoEInfo(v.MoE),
		Weights:              toAppWeightBreakdown(v.Weights),
		ModelWeightsGPU:      v.ModelWeightsGPU,
		ModelWeightsCPU:      v.ModelWeightsCPU,
		ComputeBufferEst:     v.ComputeBufferEst,
		MoECacheBytes:        v.MoECacheBytes,
		MoECacheHostBytes:    v.MoECacheHostBytes,
		AlwaysActiveGPUBytes: v.AlwaysActiveGPUBytes,
		AlwaysActiveCPUBytes: v.AlwaysActiveCPUBytes,
		ExpertGPUBytes:       v.ExpertGPUBytes,
		ExpertCPUBytes:       v.ExpertCPUBytes,
		KVVRAMBytes:          v.KVVRAMBytes,
		KVCPUBytes:           v.KVCPUBytes,
		KVCacheOffloadBytes:  v.KVCacheOffloadBytes,
		TotalSystemRAMEst:    v.TotalSystemRAMEst,
		UnifiedFootprint:     v.UnifiedFootprint(),
		RepoFiles:            repoFiles,
	}

	if len(v.PerDevice) > 0 {
		// Shared compressed caches can require extra device-local mirrors.
		// Keep aggregate fields consistent with the selected device split.
		resp.TotalVRAM = 0
		resp.KVVRAMBytes = 0
		resp.PerDevice = make([]PerDeviceVRAM, len(v.PerDevice))
		for i, d := range v.PerDevice {
			resp.TotalVRAM += d.TotalBytes
			resp.KVVRAMBytes += d.KVBytes
			resp.PerDevice[i] = PerDeviceVRAM{
				Label:         d.Label,
				WeightsBytes:  d.WeightsBytes,
				KVBytes:       d.KVBytes,
				ComputeBytes:  d.ComputeBytes,
				MoECacheBytes: d.MoECacheBytes,
				TotalBytes:    d.TotalBytes,
			}
		}
		resp.SlotMemory = resp.KVVRAMBytes + resp.KVCPUBytes
		resp.KVPerSlot = resp.SlotMemory / max(v.Input.Slots, 1)
		resp.UnifiedFootprint += resp.SlotMemory - v.SlotMemory
	}

	return resp
}

// vramConfigFromRMC builds a vram.Config using the model's resolved
// configuration so the model detail screen can render an initial
// VRAM estimate without requiring user input.
func vramConfigFromRMC(rmc models.ModelConfig) vram.Config {
	contextWindow := int64(8192)
	if rmc.PtrContextWindow != nil && *rmc.PtrContextWindow > 0 {
		contextWindow = int64(*rmc.PtrContextWindow)
	}

	slots := int64(1)
	if rmc.PtrNSeqMax != nil && *rmc.PtrNSeqMax > 0 {
		slots = int64(*rmc.PtrNSeqMax)
	}

	bpe := int64(1)
	switch rmc.CacheTypeK {
	case model.GGMLTypeF32:
		bpe = vram.BytesPerElementF32
	case model.GGMLTypeF16, model.GGMLTypeBF16, model.GGMLTypeAuto:
		bpe = vram.BytesPerElementF16
	}

	kronkConfig := rmc.ToKronkConfig()
	_, physicalBatchSize := kronkConfig.GenerationBatchSizes(1, false)

	return vram.Config{
		WeightLoading:     kronkConfig.VRAMWeightLoading(devices.List(devices.WithIncludeMemory(false))),
		ComputeBackend:    devices.Backend(),
		ContextWindow:     contextWindow,
		BytesPerElement:   bpe,
		Slots:             slots,
		NUBatch:           int64(physicalBatchSize),
		GPULayers:         int64(kronkConfig.NGpuLayers()),
		ExpertLayersOnGPU: kronkConfig.ExpertLayersOnGPU(),
		MoECacheSize:      kronkConfig.MoECacheSize(),
		MoECacheHostSize:  kronkConfig.MoECacheHostSize(),
		KVUnified:         kronkConfig.KVCacheMode() == model.KVCacheShared,
		KVCacheOffload:    kronkConfig.KVCacheOffload().Enabled,
		SWAFull:           resolveSWAFull(nil, kronkConfig.PtrSWAFull),
	}
}

const llamaDefaultSWAFull = true

// resolveSWAFull applies the same precedence used by the runtime: a request
// override wins, followed by the per-model setting. Unset values use the
// llama.cpp default shipped with this Kronk version. Keeping this fallback in
// Go allows the catalog and calculator to work while the native library is in
// degraded mode.
func resolveSWAFull(requested *bool, configured *bool) bool {
	if requested != nil {
		return *requested
	}
	if configured != nil {
		return *configured
	}

	return llamaDefaultSWAFull
}
