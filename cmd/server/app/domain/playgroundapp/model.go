package playgroundapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

// =============================================================================

// SessionRequest represents the request to create a playground session.
type SessionRequest struct {
	ModelID        string        `json:"model_id"`
	TemplateMode   string        `json:"template_mode"`
	TemplateName   string        `json:"template_name"`
	TemplateScript string        `json:"template_script"`
	Config         SessionConfig `json:"config"`
}

// Decode implements the decoder interface.
func (s *SessionRequest) Decode(data []byte) error {
	return json.Unmarshal(data, s)
}

// Validate checks the request.
func (s *SessionRequest) Validate() error {
	if s.ModelID == "" {
		return errors.New("model_id is required")
	}

	switch s.TemplateMode {
	case "builtin", "custom":
	case "":
		s.TemplateMode = "builtin"
	default:
		return fmt.Errorf("invalid template_mode: %s", s.TemplateMode)
	}

	if s.TemplateMode == "custom" && s.TemplateScript == "" {
		return errors.New("template_script is required when template_mode is custom")
	}

	if s.TemplateName != "" {
		if err := validateTemplateName(s.TemplateName); err != nil {
			return err
		}
	}

	return s.Config.Validate()
}

// SessionConfig represents model configuration overrides. Pointer fields allow
// distinguishing "not set by user" (nil) from an explicit value, so that only
// user-provided overrides are merged on top of the catalog-resolved base config.
type SessionConfig struct {
	ContextWindow                   *int                      `json:"context_window"`
	PrefillBatchSize                *int                      `json:"prefill_batch_size"`
	PrefillBatchSizeWhileGenerating *int                      `json:"prefill_batch_size_while_generating"`
	PhysicalBatchSize               *int                      `json:"physical_batch_size"`
	ImageBatchTokenCapacity         *int                      `json:"image_batch_token_capacity"`
	ImageTokenBudget                *int                      `json:"image_token_budget"`
	NSeqMax                         *int                      `json:"nseq_max"`
	FlashAttention                  *model.FlashAttentionType `json:"flash_attention"`
	ActivationType                  *model.ActivationType     `json:"activation_type"`
	CacheTypeK                      *model.GGMLType           `json:"cache_type_k"`
	CacheTypeV                      *model.GGMLType           `json:"cache_type_v"`
	KVCacheMode                     *model.KVCacheMode        `json:"kv_cache_mode"`
	KVCacheOffload                  *model.KVCacheOffload     `json:"kv_cache_offload"`
	LoadMode                        *model.LoadMode           `json:"load_mode"`
	NGpuLayers                      *int                      `json:"ngpu_layers"`
	IncrementalCache                *bool                     `json:"incremental_cache"`
	RopeScaling                     *model.RopeScalingType    `json:"rope_scaling_type"`
	RopeFreqBase                    *float32                  `json:"rope_freq_base"`
	RopeFreqScale                   *float32                  `json:"rope_freq_scale"`
	YarnExtFactor                   *float32                  `json:"yarn_ext_factor"`
	YarnAttnFactor                  *float32                  `json:"yarn_attn_factor"`
	YarnBetaFast                    *float32                  `json:"yarn_beta_fast"`
	YarnBetaSlow                    *float32                  `json:"yarn_beta_slow"`
	YarnOrigCtx                     *int                      `json:"yarn_orig_ctx"`
	SplitMode                       *model.SplitMode          `json:"split_mode"`
	Devices                         []string                  `json:"devices"`
	MainGPU                         *int                      `json:"main_gpu"`
	TensorSplit                     []float32                 `json:"tensor_split"`
	TensorBuftOverrides             []string                  `json:"tensor_buft_overrides"`
	DraftModelID                    *string                   `json:"draft_model_id"`
	DraftNDraft                     *int                      `json:"draft_ndraft"`
}

// ApplyTo merges user overrides onto a base model config. Only fields
// explicitly provided by the user (non-nil pointers) are applied.
func (sc SessionConfig) ApplyTo(cfg model.Config) model.Config {
	if sc.ContextWindow != nil {
		cfg.PtrContextWindow = sc.ContextWindow
	}
	if sc.PrefillBatchSize != nil {
		cfg.PtrPrefillBatchSize = sc.PrefillBatchSize
	}
	if sc.PrefillBatchSizeWhileGenerating != nil {
		cfg.PtrPrefillBatchSizeWhileGenerating = sc.PrefillBatchSizeWhileGenerating
	}
	if sc.PhysicalBatchSize != nil {
		cfg.PtrPhysicalBatchSize = sc.PhysicalBatchSize
	}
	if sc.ImageBatchTokenCapacity != nil {
		cfg.PtrImageBatchTokenCapacity = sc.ImageBatchTokenCapacity
	}
	if sc.ImageTokenBudget != nil {
		cfg.PtrImageTokenBudget = sc.ImageTokenBudget
	}
	if sc.NSeqMax != nil {
		cfg.PtrNSeqMax = sc.NSeqMax
	}
	if sc.FlashAttention != nil {
		cfg.PtrFlashAttention = sc.FlashAttention
	}
	if sc.ActivationType != nil {
		cfg.PtrActivationType = sc.ActivationType
	}
	if sc.CacheTypeK != nil {
		cfg.CacheTypeK = *sc.CacheTypeK
	}
	if sc.CacheTypeV != nil {
		cfg.CacheTypeV = *sc.CacheTypeV
	}
	if sc.KVCacheMode != nil {
		cfg.PtrKVCacheMode = sc.KVCacheMode
	}
	if sc.KVCacheOffload != nil {
		cfg.PtrKVCacheOffload = sc.KVCacheOffload
	}
	if sc.LoadMode != nil {
		cfg.LoadMode = *sc.LoadMode
	}
	if sc.NGpuLayers != nil {
		cfg.PtrNGpuLayers = sc.NGpuLayers
	}
	if sc.IncrementalCache != nil {
		cfg.PtrIncrementalCache = sc.IncrementalCache
	}
	if sc.RopeScaling != nil {
		cfg.RopeScaling = *sc.RopeScaling
	}
	if sc.RopeFreqBase != nil {
		cfg.PtrRopeFreqBase = sc.RopeFreqBase
	}
	if sc.RopeFreqScale != nil {
		cfg.PtrRopeFreqScale = sc.RopeFreqScale
	}
	if sc.YarnExtFactor != nil {
		cfg.PtrYarnExtFactor = sc.YarnExtFactor
	}
	if sc.YarnAttnFactor != nil {
		cfg.PtrYarnAttnFactor = sc.YarnAttnFactor
	}
	if sc.YarnBetaFast != nil {
		cfg.PtrYarnBetaFast = sc.YarnBetaFast
	}
	if sc.YarnBetaSlow != nil {
		cfg.PtrYarnBetaSlow = sc.YarnBetaSlow
	}
	if sc.YarnOrigCtx != nil {
		cfg.PtrYarnOrigCtx = sc.YarnOrigCtx
	}
	if sc.SplitMode != nil {
		cfg.PtrSplitMode = sc.SplitMode
	}
	if len(sc.Devices) > 0 {
		cfg.Devices = sc.Devices
	}
	if sc.MainGPU != nil {
		cfg.PtrMainGPU = sc.MainGPU
	}
	if len(sc.TensorSplit) > 0 {
		cfg.TensorSplit = sc.TensorSplit
	}
	if len(sc.TensorBuftOverrides) > 0 {
		cfg.TensorBuftOverrides = sc.TensorBuftOverrides
	}
	// Draft model overrides. Three shapes are supported:
	//   - draft_model_id set & non-empty → separate-GGUF drafter (file
	//     paths are resolved in the handler, which also forces nseq-max=1).
	//   - draft_model_id set & empty     → clear any drafter.
	//   - draft_ndraft only (no id)      → MTP nDraft override; tunes the
	//     starting draft-token count for the target's auto-detected MTP
	//     head without supplying a separate draft GGUF.
	switch {
	case sc.DraftModelID != nil && *sc.DraftModelID == "":
		cfg.PtrDraftModel = nil
	case sc.DraftModelID != nil || sc.DraftNDraft != nil:
		if cfg.PtrDraftModel == nil {
			cfg.PtrDraftModel = &model.DraftModelConfig{}
		}
	}
	if sc.DraftNDraft != nil && cfg.PtrDraftModel != nil {
		cfg.PtrDraftModel.NDraft = *sc.DraftNDraft
	}
	return cfg
}

// HasOverrides reports whether any configuration field was explicitly
// provided by the user.
func (sc SessionConfig) HasOverrides() bool {
	return sc.ContextWindow != nil ||
		sc.PrefillBatchSize != nil ||
		sc.PrefillBatchSizeWhileGenerating != nil ||
		sc.PhysicalBatchSize != nil ||
		sc.ImageBatchTokenCapacity != nil ||
		sc.ImageTokenBudget != nil ||
		sc.NSeqMax != nil ||
		sc.FlashAttention != nil ||
		sc.ActivationType != nil ||
		sc.CacheTypeK != nil ||
		sc.CacheTypeV != nil ||
		sc.KVCacheMode != nil ||
		sc.KVCacheOffload != nil ||
		sc.LoadMode != nil ||
		sc.NGpuLayers != nil ||
		sc.IncrementalCache != nil ||
		sc.RopeScaling != nil ||
		sc.RopeFreqBase != nil ||
		sc.RopeFreqScale != nil ||
		sc.YarnExtFactor != nil ||
		sc.YarnAttnFactor != nil ||
		sc.YarnBetaFast != nil ||
		sc.YarnBetaSlow != nil ||
		sc.YarnOrigCtx != nil ||
		sc.SplitMode != nil ||
		sc.Devices != nil ||
		sc.MainGPU != nil ||
		sc.TensorSplit != nil ||
		sc.DraftModelID != nil ||
		sc.DraftNDraft != nil ||
		sc.TensorBuftOverrides != nil
}

// HasOverrides reports whether the request contains any config or template
// overrides that require a separate model instance from the Chat path.
func (s SessionRequest) HasOverrides() bool {
	return s.Config.HasOverrides() ||
		s.TemplateMode == "custom" ||
		s.TemplateName != "" ||
		s.TemplateScript != ""
}

// Validate checks the configuration bounds.
func (sc SessionConfig) Validate() error {
	if sc.ContextWindow != nil && (*sc.ContextWindow < 1 || *sc.ContextWindow > 131072) {
		return fmt.Errorf("context-window must be between 1 and 131072, got %d", *sc.ContextWindow)
	}

	if sc.PrefillBatchSize != nil && (*sc.PrefillBatchSize < 1 || *sc.PrefillBatchSize > 16384) {
		return fmt.Errorf("prefill-batch-size must be between 1 and 16384, got %d", *sc.PrefillBatchSize)
	}

	if sc.PrefillBatchSizeWhileGenerating != nil && *sc.PrefillBatchSizeWhileGenerating < 1 {
		return fmt.Errorf("prefill-batch-size-while-generating must be > 0, got %d", *sc.PrefillBatchSizeWhileGenerating)
	}

	if sc.PhysicalBatchSize != nil && (*sc.PhysicalBatchSize < 1 || *sc.PhysicalBatchSize > 2147483647) {
		return fmt.Errorf("physical-batch-size must be between 1 and 2147483647, got %d", *sc.PhysicalBatchSize)
	}

	if sc.ImageBatchTokenCapacity != nil && *sc.ImageBatchTokenCapacity < 0 {
		return fmt.Errorf("image-batch-token-capacity must be >= 0, got %d", *sc.ImageBatchTokenCapacity)
	}

	if sc.ImageTokenBudget != nil && (*sc.ImageTokenBudget < 1 || *sc.ImageTokenBudget > 2147483647) {
		return fmt.Errorf("image-token-budget must be between 1 and 2147483647, got %d", *sc.ImageTokenBudget)
	}

	if sc.NSeqMax != nil && (*sc.NSeqMax < 1 || *sc.NSeqMax > 64) {
		return fmt.Errorf("nseq-max must be between 1 and 64, got %d", *sc.NSeqMax)
	}

	// draft_ndraft is valid both with a separate draft model (draft_model_id)
	// and on its own as an MTP nDraft override on the target's auto-detected
	// MTP head.
	if sc.DraftNDraft != nil {
		if *sc.DraftNDraft < 1 || *sc.DraftNDraft > 20 {
			return fmt.Errorf("draft_ndraft must be between 1 and 20, got %d", *sc.DraftNDraft)
		}
	}

	return nil
}

// =============================================================================

// SessionResponse represents the response from creating a session.
type SessionResponse struct {
	SessionID         string                  `json:"session_id"`
	CacheKey          string                  `json:"cache_key,omitempty"`
	Status            string                  `json:"status"`
	EffectiveConfig   map[string]any          `json:"effective_config"`
	InputCapabilities model.InputCapabilities `json:"input_capabilities"`
}

// Encode implements the encoder interface.
func (s SessionResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(s)
	return data, "application/json", err
}

// =============================================================================

// SessionDeleteResponse represents the response from deleting a session.
type SessionDeleteResponse struct {
	Status string `json:"status"`
}

// Encode implements the encoder interface.
func (s SessionDeleteResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(s)
	return data, "application/json", err
}

// =============================================================================

func validateTemplateName(name string) error {
	if name == "" {
		return fmt.Errorf("missing template name")
	}
	if len(name) > 255 {
		return fmt.Errorf("template name too long")
	}
	if strings.Contains(name, "..") || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return fmt.Errorf("invalid template name: %s", name)
	}
	if name[0] == '.' {
		return fmt.Errorf("template name must not start with a dot")
	}
	return nil
}

// =============================================================================

// ChatRequest represents a playground chat request.
type ChatRequest struct {
	SessionID string `json:"session_id"`
}

// Decode implements the decoder interface.
func (c *ChatRequest) Decode(data []byte) error {
	return json.Unmarshal(data, c)
}
