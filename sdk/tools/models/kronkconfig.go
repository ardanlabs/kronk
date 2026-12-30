package models

import (
	"fmt"
	"math"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

// Duration is a YAML duration represented using time.ParseDuration syntax.
type Duration time.Duration

// UnmarshalYAML parses a duration string such as "3m".
func (d *Duration) UnmarshalYAML(unmarshal func(any) error) error {
	var value string
	if err := unmarshal(&value); err != nil {
		return err
	}

	duration, err := time.ParseDuration(value)
	if err != nil {
		return fmt.Errorf("parse duration %q: %w", value, err)
	}

	*d = Duration(duration)
	return nil
}

// MarshalYAML formats the duration using time.Duration.String.
func (d Duration) MarshalYAML() (any, error) {
	return time.Duration(d).String(), nil
}

// SamplingConfig represents sampling parameters for model inference.
type SamplingConfig struct {
	Temperature        float32 `yaml:"temperature,omitempty"`
	TopK               int32   `yaml:"top_k,omitempty"`
	TopP               float32 `yaml:"top_p,omitempty"`
	MinP               float32 `yaml:"min_p,omitempty"`
	Seed               *uint32 `yaml:"seed,omitempty"`
	MaxTokens          int     `yaml:"max_tokens,omitempty"`
	MaxReasoningTokens int     `yaml:"max_reasoning_tokens,omitempty"`
	RepeatPenalty      float32 `yaml:"repeat_penalty,omitempty"`
	RepeatLastN        int32   `yaml:"repeat_last_n,omitempty"`
	DryMultiplier      float32 `yaml:"dry_multiplier,omitempty"`
	DryBase            float32 `yaml:"dry_base,omitempty"`
	DryAllowedLen      int32   `yaml:"dry_allowed_length,omitempty"`
	DryPenaltyLast     int32   `yaml:"dry_penalty_last_n,omitempty"`
	XtcProbability     float32 `yaml:"xtc_probability,omitempty"`
	XtcThreshold       float32 `yaml:"xtc_threshold,omitempty"`
	XtcMinKeep         uint32  `yaml:"xtc_min_keep,omitempty"`
	FrequencyPenalty   float32 `yaml:"frequency_penalty,omitempty"`
	PresencePenalty    float32 `yaml:"presence_penalty,omitempty"`
	EnableThinking     string  `yaml:"enable_thinking,omitempty"`
	ReasoningEffort    string  `yaml:"reasoning_effort,omitempty"`
	Grammar            string  `yaml:"grammar,omitempty"`
}

// ChatTemplateKwargs contains model-specific Jinja template defaults.
type ChatTemplateKwargs map[string]any

// UnmarshalYAML normalizes YAML containers into JSON-compatible maps and
// slices so model configuration can own and clone them safely.
func (ctk *ChatTemplateKwargs) UnmarshalYAML(unmarshal func(any) error) error {
	var raw map[any]any
	if err := unmarshal(&raw); err != nil {
		return err
	}

	normalized, err := normalizeChatTemplateMap(raw)
	if err != nil {
		return err
	}

	*ctk = ChatTemplateKwargs(normalized)
	return nil
}

func normalizeChatTemplateMap(raw map[any]any) (map[string]any, error) {
	normalized := make(map[string]any, len(raw))
	for key, value := range raw {
		name, ok := key.(string)
		if !ok {
			return nil, fmt.Errorf("chat-template-kwargs key must be a string: %v", key)
		}

		item, err := normalizeChatTemplateValue(value)
		if err != nil {
			return nil, err
		}
		normalized[name] = item
	}

	return normalized, nil
}

func normalizeChatTemplateValue(value any) (any, error) {
	switch value := value.(type) {
	case map[any]any:
		return normalizeChatTemplateMap(value)
	case []any:
		normalized := make([]any, len(value))
		for i, item := range value {
			var err error
			normalized[i], err = normalizeChatTemplateValue(item)
			if err != nil {
				return nil, err
			}
		}
		return normalized, nil
	default:
		return value, nil
	}
}

// WithDefaults returns a new SamplingConfig with default values applied
// for any zero-valued fields.
func (s SamplingConfig) WithDefaults() SamplingConfig {
	defaults := SamplingConfig{
		Temperature:    model.DefTemp,
		TopK:           model.DefTopK,
		TopP:           model.DefTopP,
		MinP:           model.DefMinP,
		RepeatPenalty:  model.DefRepeatPenalty,
		RepeatLastN:    model.DefRepeatLastN,
		DryMultiplier:  model.DefDryMultiplier,
		DryBase:        model.DefDryBase,
		DryAllowedLen:  model.DefDryAllowedLen,
		DryPenaltyLast: model.DefDryPenaltyLast,
		XtcProbability: model.DefXtcProbability,
		XtcThreshold:   model.DefXtcThreshold,
		XtcMinKeep:     model.DefXtcMinKeep,
	}

	if s.Temperature == 0 {
		s.Temperature = defaults.Temperature
	}
	if s.TopK == 0 {
		s.TopK = defaults.TopK
	}
	if s.TopP == 0 {
		s.TopP = defaults.TopP
	}
	if s.MinP == 0 {
		s.MinP = defaults.MinP
	}
	if s.RepeatPenalty == 0 {
		s.RepeatPenalty = defaults.RepeatPenalty
	}
	if s.RepeatLastN == 0 {
		s.RepeatLastN = defaults.RepeatLastN
	}
	if s.DryMultiplier == 0 {
		s.DryMultiplier = defaults.DryMultiplier
	}
	if s.DryBase == 0 {
		s.DryBase = defaults.DryBase
	}
	if s.DryAllowedLen == 0 {
		s.DryAllowedLen = defaults.DryAllowedLen
	}
	if s.DryPenaltyLast == 0 {
		s.DryPenaltyLast = defaults.DryPenaltyLast
	}
	if s.XtcProbability == 0 {
		s.XtcProbability = defaults.XtcProbability
	}
	if s.XtcThreshold == 0 {
		s.XtcThreshold = defaults.XtcThreshold
	}
	if s.XtcMinKeep == 0 {
		s.XtcMinKeep = defaults.XtcMinKeep
	}
	return s
}

// WithMetadataDefaults returns a new SamplingConfig with unset values resolved
// from GGUF sampling recommendations before applying Kronk defaults.
func (s SamplingConfig) WithMetadataDefaults(metadata map[string]string) SamplingConfig {
	if s.Temperature == 0 {
		s.Temperature = samplingMetadataFloat32(metadata, "general.sampling.temp", model.DefTemp)
	}
	if s.TopK == 0 {
		s.TopK = samplingMetadataInt32(metadata, "general.sampling.top_k", model.DefTopK)
	}
	if s.TopP == 0 {
		s.TopP = samplingMetadataFloat32(metadata, "general.sampling.top_p", model.DefTopP)
	}
	if s.MinP == 0 {
		s.MinP = samplingMetadataFloat32(metadata, "general.sampling.min_p", model.DefMinP)
	}
	if s.RepeatPenalty == 0 {
		s.RepeatPenalty = samplingMetadataFloat32(metadata, "general.sampling.penalty_repeat", model.DefRepeatPenalty)
	}
	if s.RepeatLastN == 0 {
		s.RepeatLastN = samplingMetadataInt32(metadata, "general.sampling.penalty_last_n", model.DefRepeatLastN)
	}
	if s.DryBase == 0 {
		s.DryBase = model.DefDryBase
	}
	if s.DryAllowedLen == 0 {
		s.DryAllowedLen = model.DefDryAllowedLen
	}
	if s.DryPenaltyLast == 0 {
		s.DryPenaltyLast = model.DefDryPenaltyLast
	}
	if s.XtcProbability == 0 {
		s.XtcProbability = samplingMetadataFloat32(metadata, "general.sampling.xtc.probability", model.DefXtcProbability)
	}
	if s.XtcThreshold == 0 {
		s.XtcThreshold = samplingMetadataFloat32(metadata, "general.sampling.xtc.threshold", model.DefXtcThreshold)
	}
	if s.XtcMinKeep == 0 {
		s.XtcMinKeep = model.DefXtcMinKeep
	}
	return s
}

func samplingMetadataFloat32(metadata map[string]string, key string, fallback float32) float32 {
	value, err := gguf.ParseFloat64(metadata, key)
	if err != nil {
		return fallback
	}

	parsed := float32(value)
	if math.IsNaN(float64(parsed)) || math.IsInf(float64(parsed), 0) {
		return fallback
	}

	return parsed
}

func samplingMetadataInt32(metadata map[string]string, key string, fallback int32) int32 {
	value, err := gguf.ParseInt64(metadata, key)
	if err != nil || value < -1 || value > int64(^uint32(0)>>1) {
		return fallback
	}

	return int32(value)
}

// mergeSampling merges the override sampling config on top of the base,
// keeping base values for any zero-valued fields in the override.
func mergeSampling(base SamplingConfig, override SamplingConfig) SamplingConfig {
	if override.Temperature != 0 {
		base.Temperature = override.Temperature
	}
	if override.TopK != 0 {
		base.TopK = override.TopK
	}
	if override.TopP != 0 {
		base.TopP = override.TopP
	}
	if override.MinP != 0 {
		base.MinP = override.MinP
	}
	if override.Seed != nil {
		base.Seed = override.Seed
	}
	if override.MaxTokens != 0 {
		base.MaxTokens = override.MaxTokens
	}
	if override.MaxReasoningTokens != 0 {
		base.MaxReasoningTokens = override.MaxReasoningTokens
	}
	if override.RepeatPenalty != 0 {
		base.RepeatPenalty = override.RepeatPenalty
	}
	if override.RepeatLastN != 0 {
		base.RepeatLastN = override.RepeatLastN
	}
	if override.DryMultiplier != 0 {
		base.DryMultiplier = override.DryMultiplier
	}
	if override.DryBase != 0 {
		base.DryBase = override.DryBase
	}
	if override.DryAllowedLen != 0 {
		base.DryAllowedLen = override.DryAllowedLen
	}
	if override.DryPenaltyLast != 0 {
		base.DryPenaltyLast = override.DryPenaltyLast
	}
	if override.XtcProbability != 0 {
		base.XtcProbability = override.XtcProbability
	}
	if override.XtcThreshold != 0 {
		base.XtcThreshold = override.XtcThreshold
	}
	if override.XtcMinKeep != 0 {
		base.XtcMinKeep = override.XtcMinKeep
	}
	if override.FrequencyPenalty != 0 {
		base.FrequencyPenalty = override.FrequencyPenalty
	}
	if override.PresencePenalty != 0 {
		base.PresencePenalty = override.PresencePenalty
	}
	if override.EnableThinking != "" {
		base.EnableThinking = override.EnableThinking
	}
	if override.ReasoningEffort != "" {
		base.ReasoningEffort = override.ReasoningEffort
	}
	if override.Grammar != "" {
		base.Grammar = override.Grammar
	}

	return base
}

func (s SamplingConfig) toParams() model.Params {
	return model.Params{
		Temperature:        s.Temperature,
		TopK:               s.TopK,
		TopP:               s.TopP,
		MinP:               s.MinP,
		Seed:               s.Seed,
		MaxTokens:          s.MaxTokens,
		MaxReasoningTokens: s.MaxReasoningTokens,
		RepeatPenalty:      s.RepeatPenalty,
		RepeatLastN:        s.RepeatLastN,
		DryMultiplier:      s.DryMultiplier,
		DryBase:            s.DryBase,
		DryAllowedLen:      s.DryAllowedLen,
		DryPenaltyLast:     s.DryPenaltyLast,
		FrequencyPenalty:   s.FrequencyPenalty,
		PresencePenalty:    s.PresencePenalty,
		XtcProbability:     s.XtcProbability,
		XtcThreshold:       s.XtcThreshold,
		XtcMinKeep:         s.XtcMinKeep,
		Thinking:           s.EnableThinking,
		ReasoningEffort:    s.ReasoningEffort,
		Grammar:            s.Grammar,
	}
}

// ModelConfig represents default model config settings.
type ModelConfig struct {
	PtrActivationType                  *model.ActivationType     `yaml:"activation-type,omitempty"`
	Adapters                           []AdapterConfig           `yaml:"adapters,omitempty"`
	PtrAdmissionTimeout                *Duration                 `yaml:"admission-timeout,omitempty"`
	PtrCacheMinTokens                  *int                      `yaml:"cache-min-tokens,omitempty"`
	CacheTypeK                         model.GGMLType            `yaml:"cache-type-k,omitempty"`
	CacheTypeV                         model.GGMLType            `yaml:"cache-type-v,omitempty"`
	ChatTemplateKwargs                 ChatTemplateKwargs        `yaml:"chat-template-kwargs,omitempty"`
	PtrContextWindow                   *int                      `yaml:"context-window,omitempty"`
	Devices                            []string                  `yaml:"devices,omitempty"`
	DraftModel                         *DraftModelConfig         `yaml:"draft-model,omitempty"`
	FlashAttention                     *model.FlashAttentionType `yaml:"flash-attention,omitempty"`
	PtrIMCRAMCopy                      *bool                     `yaml:"imc-ram-copy,omitempty"`
	PtrIMCSessionCapacity              *int                      `yaml:"imc-session-capacity,omitempty"`
	PtrImageBatchTokenCapacity         *int                      `yaml:"image-batch-token-capacity,omitempty"`
	PtrImageTokenBudget                *int                      `yaml:"image-token-budget,omitempty"`
	PtrIncrementalCache                *bool                     `yaml:"incremental-cache,omitempty"`
	PtrInsecureLogging                 *bool                     `yaml:"insecure-logging,omitempty"`
	PtrKVCacheMode                     *model.KVCacheMode        `yaml:"kv-cache-mode,omitempty"`
	PtrKVCacheOffload                  *model.KVCacheOffload     `yaml:"kv-cache-offload,omitempty"`
	PtrLazyMode                        *model.LazyMode           `yaml:"lazy-mode,omitempty"`
	PtrLoadMode                        *model.LoadMode           `yaml:"load-mode,omitempty"`
	PtrMainGPU                         *int                      `yaml:"main-gpu,omitempty"`
	MoE                                *model.MoEConfig          `yaml:"moe,omitempty"`
	PtrNGpuLayers                      *int                      `yaml:"ngpu-layers,omitempty"`
	PtrNSeqMax                         *int                      `yaml:"nseq-max,omitempty"`
	PtrNThreads                        *int                      `yaml:"nthreads,omitempty"`
	PtrNThreadsBatch                   *int                      `yaml:"nthreads-batch,omitempty"`
	PtrPrefillBatchSize                *int                      `yaml:"prefill-batch-size,omitempty"`
	PtrPrefillBatchSizeWhileGenerating *int                      `yaml:"prefill-batch-size-while-generating,omitempty"`
	PtrPhysicalBatchSize               *int                      `yaml:"physical-batch-size,omitempty"`
	NUMA                               model.NUMAStrategy        `yaml:"numa,omitempty"`
	PtrOffloadKQV                      *bool                     `yaml:"offload-kqv,omitempty"`
	PtrOpOffload                       *bool                     `yaml:"op-offload,omitempty"`
	PtrProjOnCPU                       *bool                     `yaml:"proj-on-cpu,omitempty"`
	ProjDevice                         string                    `yaml:"proj-device,omitempty"`
	PtrQueueDepth                      *int                      `yaml:"queue-depth,omitempty"`
	PtrRopeFreqBase                    *float32                  `yaml:"rope-freq-base,omitempty"`
	PtrRopeFreqScale                   *float32                  `yaml:"rope-freq-scale,omitempty"`
	RopeScaling                        model.RopeScalingType     `yaml:"rope-scaling-type,omitempty"`
	Sampling                           SamplingConfig            `yaml:"sampling-parameters,omitempty"`
	Speculation                        model.SpeculationMode     `yaml:"speculation,omitempty"`
	PtrSplitMode                       *model.SplitMode          `yaml:"split-mode,omitempty"`
	PtrSWAFull                         *bool                     `yaml:"swa-full,omitempty"`
	TensorBuftOverrides                []string                  `yaml:"tensor-buft-overrides,omitempty"`
	TensorSplit                        []float32                 `yaml:"tensor-split,omitempty"`
	Template                           string                    `yaml:"template,omitempty"`
	PtrYarnAttnFactor                  *float32                  `yaml:"yarn-attn-factor,omitempty"`
	PtrYarnBetaFast                    *float32                  `yaml:"yarn-beta-fast,omitempty"`
	PtrYarnBetaSlow                    *float32                  `yaml:"yarn-beta-slow,omitempty"`
	PtrYarnExtFactor                   *float32                  `yaml:"yarn-ext-factor,omitempty"`
	PtrYarnOrigCtx                     *int                      `yaml:"yarn-orig-ctx,omitempty"`
}

// AdapterConfig identifies a local llama.cpp-compatible LoRA adapter GGUF.
// Set exactly one of ID or Path. An ID resolves beneath the Kronk lora folder;
// Path names an absolute file elsewhere on disk.
type AdapterConfig struct {
	ID       string   `yaml:"id,omitempty"`
	Path     string   `yaml:"path,omitempty"`
	PtrScale *float32 `yaml:"scale,omitempty"`
}

// DraftModelConfig configures speculative decoding for a target model.
//
// Set model-id to use a separate draft GGUF (classic speculative decoding;
// requires nseq-max: 1). Omit model-id and set only ndraft to override the
// draft-token count for an automatically selected MTP, DFlash2, or DSpark
// drafter (defaults to 3 when unset).
type DraftModelConfig struct {
	Devices       []string  `yaml:"devices,omitempty"`
	PtrMainGPU    *int      `yaml:"main-gpu,omitempty"`
	ModelID       string    `yaml:"model-id,omitempty"`
	NDraft        int       `yaml:"ndraft,omitempty"`
	PtrNGpuLayers *int      `yaml:"ngpu-layers,omitempty"`
	TensorSplit   []float32 `yaml:"tensor-split,omitempty"`
}

// ToKronkConfig converts a ModelConfig to a model.Config.
func (mc ModelConfig) ToKronkConfig() model.Config {
	cfg := model.Config{
		PtrActivationType:                  mc.PtrActivationType,
		PtrCacheMinTokens:                  mc.PtrCacheMinTokens,
		CacheTypeK:                         mc.CacheTypeK,
		CacheTypeV:                         mc.CacheTypeV,
		ChatTemplateKwargs:                 model.D(mc.ChatTemplateKwargs).Clone(),
		PtrContextWindow:                   mc.PtrContextWindow,
		DefaultParams:                      mc.Sampling.toParams(),
		Devices:                            mc.Devices,
		PtrFlashAttention:                  mc.FlashAttention,
		PtrIMCRAMCopy:                      mc.PtrIMCRAMCopy,
		PtrIMCSessionCapacity:              mc.PtrIMCSessionCapacity,
		PtrImageBatchTokenCapacity:         mc.PtrImageBatchTokenCapacity,
		PtrImageTokenBudget:                mc.PtrImageTokenBudget,
		PtrIncrementalCache:                mc.PtrIncrementalCache,
		PtrInsecureLogging:                 mc.PtrInsecureLogging,
		JinjaFile:                          mc.Template,
		PtrKVCacheMode:                     mc.PtrKVCacheMode,
		PtrKVCacheOffload:                  mc.PtrKVCacheOffload,
		LazyMode:                           model.DerefLazyMode(mc.PtrLazyMode),
		LoadMode:                           model.DerefLoadMode(mc.PtrLoadMode),
		PtrMainGPU:                         mc.PtrMainGPU,
		PtrMoE:                             mc.MoE,
		PtrNGpuLayers:                      mc.PtrNGpuLayers,
		PtrNSeqMax:                         mc.PtrNSeqMax,
		PtrNThreads:                        mc.PtrNThreads,
		PtrNThreadsBatch:                   mc.PtrNThreadsBatch,
		PtrPrefillBatchSize:                mc.PtrPrefillBatchSize,
		PtrPrefillBatchSizeWhileGenerating: mc.PtrPrefillBatchSizeWhileGenerating,
		PtrPhysicalBatchSize:               mc.PtrPhysicalBatchSize,
		NUMA:                               mc.NUMA,
		PtrOffloadKQV:                      mc.PtrOffloadKQV,
		PtrOpOffload:                       mc.PtrOpOffload,
		PtrProjOnCPU:                       mc.PtrProjOnCPU,
		ProjDevice:                         mc.ProjDevice,
		PtrQueueDepth:                      mc.PtrQueueDepth,
		PtrRopeFreqBase:                    mc.PtrRopeFreqBase,
		PtrRopeFreqScale:                   mc.PtrRopeFreqScale,
		RopeScaling:                        mc.RopeScaling,
		Speculation:                        mc.Speculation,
		PtrSplitMode:                       mc.PtrSplitMode,
		PtrSWAFull:                         mc.PtrSWAFull,
		TensorBuftOverrides:                mc.TensorBuftOverrides,
		TensorSplit:                        mc.TensorSplit,
		PtrYarnAttnFactor:                  mc.PtrYarnAttnFactor,
		PtrYarnBetaFast:                    mc.PtrYarnBetaFast,
		PtrYarnBetaSlow:                    mc.PtrYarnBetaSlow,
		PtrYarnExtFactor:                   mc.PtrYarnExtFactor,
		PtrYarnOrigCtx:                     mc.PtrYarnOrigCtx,
	}
	if mc.PtrAdmissionTimeout != nil {
		cfg.PtrAdmissionTimeout = new(time.Duration(*mc.PtrAdmissionTimeout))
	}
	if mc.DraftModel != nil {
		cfg.PtrDraftModel = &model.DraftModelConfig{
			Devices:       mc.DraftModel.Devices,
			PtrMainGPU:    mc.DraftModel.PtrMainGPU,
			NDraft:        mc.DraftModel.NDraft,
			PtrNGpuLayers: mc.DraftModel.PtrNGpuLayers,
			TensorSplit:   mc.DraftModel.TensorSplit,
		}
	}

	return cfg
}
