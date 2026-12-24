package model

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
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
)

const (
	// The model will perform thinking. This is the default setting.
	ThinkingEnabled = "true"

	// The model will not perform thinking.
	ThinkingDisabled = "false"
)

const (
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
)

type Params struct {
	// AdaptivePDecay controls how quickly the Adaptive-P sampler adjusts.
	// Default is 0.0.
	AdaptivePDecay float32 `json:"adaptive_p_decay"`

	// AdaptivePTarget is the target probability threshold for Adaptive-P
	// sampling. When > 0, enables adaptive sampling that dynamically adjusts
	// based on the probability distribution to prevent predictable patterns.
	// Default is 0.0 (disabled).
	AdaptivePTarget float32 `json:"adaptive_p_target"`

	// DryAllowedLen is the minimum n-gram length before DRY applies. Default is 2.
	DryAllowedLen int32 `json:"dry_allowed_length"`

	// DryBase is the base for exponential penalty growth in DRY. Default is 1.75.
	DryBase float32 `json:"dry_base"`

	// DryMultiplier controls the DRY (Don't Repeat Yourself) sampler which
	// penalizes n-gram pattern repetition. 0.8 - Light repetition penalty,
	// 1.0–1.5 - Moderate (typical starting point), 2.0–3.0 - Aggressive.
	// Default is 0 (disabled). A nonpositive request uses the configured default.
	DryMultiplier float32 `json:"dry_multiplier"`

	// DryPenaltyLast limits how many recent tokens DRY considers. A value of 0
	// disables DRY and -1 uses the full context.
	DryPenaltyLast int32 `json:"dry_penalty_last_n"`

	// FrequencyPenalty penalizes tokens proportionally to how often they have
	// appeared in the output. Higher values more strongly discourage frequent
	// repetition. Default is 0.0 (disabled).
	FrequencyPenalty float32 `json:"frequency_penalty"`

	// Grammar constrains output to match a GBNF grammar specification.
	// When set, the model output will be forced to conform to this grammar.
	// Use preset grammars like GrammarJSON or generate from JSON Schema.
	Grammar string `json:"grammar"`

	// IMCIgnore bypasses IMC lookup, resident reuse, checkpoint publication,
	// and persistence for this request. It takes precedence over IMCReadOnly.
	IMCIgnore bool `json:"imc_ignore,omitempty"`

	// IMCReadOnly lets a text request reuse a RAM IMC checkpoint without
	// changing or replacing it. On a miss the request prefills normally
	// without creating or importing a session.
	IMCReadOnly bool `json:"imc_readonly,omitempty"`

	// IncludeUsage determines whether to include token usage information in
	// streaming responses. Default is false.
	IncludeUsage bool `json:"include_usage"`

	// Logprobs determines whether to return log probabilities of output tokens.
	// When enabled, the response includes probability data for each generated
	// token. Default is false.
	Logprobs bool `json:"logprobs"`

	// MaxTokens is the maximum tokens for generation when not derived from the
	// model's context window the default is 4096.
	MaxTokens int `json:"max_tokens"`

	// MaxReasoningTokens limits reasoning tokens across the entire response.
	// Zero leaves reasoning unlimited within the overall generation limit.
	MaxReasoningTokens int `json:"max_reasoning_tokens"`

	// MinP is a dynamic sampling threshold that helps balance the coherence
	// (quality) and diversity (creativity) of the generated text. Default is 0.0.
	MinP float32 `json:"min_p"`

	// PresencePenalty applies a flat penalty to any token that has already
	// appeared in the output, regardless of frequency. Higher values encourage
	// the model to introduce new topics. Default is 0.0 (disabled).
	PresencePenalty float32 `json:"presence_penalty"`

	// ReasoningEffort requests a model-specific reasoning level. When empty, the
	// chat template determines its default.
	ReasoningEffort string `json:"reasoning_effort"`

	// RepeatLastN limits the history for repeat, frequency and presence penalties.
	// A request of 0 disables them and -1 uses the full context. Default is 64.
	RepeatLastN int32 `json:"repeat_last_n"`

	// RepeatPenalty applies a penalty to tokens that have already appeared in
	// the output, reducing repetitive text. A value of 1.0 means no penalty.
	// Values above 1.0 reduce repetition (e.g., 1.1 is a mild penalty, 1.5 is
	// strong). Default is 1.0 which turns it off.
	RepeatPenalty float32 `json:"repeat_penalty"`

	// Seed initializes sampling randomness. An explicit request seed, including
	// zero, takes precedence over a matched IMC session's seed, then the configured
	// seed, then a generated seed. Only an attached session retains the selected
	// seed. A read-only fork never changes the original session's seed.
	Seed *uint32 `json:"seed,omitempty"`

	// Stop contains sequences that terminate generation.
	Stop []string `json:"stop,omitempty"`

	// Stream determines whether to stream the response.
	Stream bool `json:"stream"`

	// Temperature controls the randomness of the output. It rescales the
	// probability distribution of possible next tokens. Default is 1.0.
	Temperature float32 `json:"temperature"`

	// Thinking requests ThinkingEnabled or ThinkingDisabled. An empty value
	// leaves the choice to the chat template unless a grammar disables thinking.
	Thinking string `json:"enable_thinking"`

	// TopK keeps the K most probable tokens before temperature scaling.
	// Default is 20.
	TopK int32 `json:"top_k"`

	// TopLogprobs specifies how many of the most likely tokens to return at
	// each position, along with their log probabilities. Integer requests are
	// clamped to 0–5. Positive values implicitly enable logprobs. Default is 0.
	TopLogprobs int `json:"top_logprobs"`

	// TopP, also known as nucleus sampling, works differently than top_k by
	// selecting a dynamic pool of tokens whose cumulative probability exceeds a
	// threshold P. Instead of a fixed number of tokens (K), it selects the
	// minimum number of most probable tokens required to reach the cumulative
	// probability P. Default is 0.95.
	TopP float32 `json:"top_p"`

	// XtcMinKeep is the minimum tokens to keep after XTC culling. Default is 1.
	XtcMinKeep uint32 `json:"xtc_min_keep"`

	// XtcProbability controls XTC (eXtreme Token Culling) which randomly removes
	// tokens close to top probability. Must be > 0 to activate. Default is 0.0
	// (disabled).
	XtcProbability float32 `json:"xtc_probability"`

	// XtcThreshold is the probability threshold for XTC culling. Default is 0.1.
	XtcThreshold float32 `json:"xtc_threshold"`
}

// String returns a string representation of all resolved Params values in the
// format key[value]\nkey[value]\n ... Grammar contents are intentionally
// redacted; only whether a grammar is active is reported.
func (p Params) String() string {
	var b strings.Builder

	fmt.Fprintln(&b)
	fmt.Fprintf(&b, "adaptive_p_decay[%v]\n", p.AdaptivePDecay)
	fmt.Fprintf(&b, "adaptive_p_target[%v]\n", p.AdaptivePTarget)
	fmt.Fprintf(&b, "dry_allowed_length[%v]\n", p.DryAllowedLen)
	fmt.Fprintf(&b, "dry_base[%v]\n", p.DryBase)
	fmt.Fprintf(&b, "dry_multiplier[%v]\n", p.DryMultiplier)
	fmt.Fprintf(&b, "dry_penalty_last_n[%v]\n", p.DryPenaltyLast)
	fmt.Fprintf(&b, "frequency_penalty[%v]\n", p.FrequencyPenalty)
	fmt.Fprintf(&b, "grammar[%v]\n", p.Grammar != "")
	fmt.Fprintf(&b, "include_usage[%v]\n", p.IncludeUsage)
	fmt.Fprintf(&b, "logprobs[%v]\n", p.Logprobs)
	fmt.Fprintf(&b, "max_tokens[%v]\n", p.MaxTokens)
	fmt.Fprintf(&b, "max_reasoning_tokens[%v]\n", p.MaxReasoningTokens)
	fmt.Fprintf(&b, "min_p[%v]\n", p.MinP)
	fmt.Fprintf(&b, "presence_penalty[%v]\n", p.PresencePenalty)
	fmt.Fprintf(&b, "reasoning_effort[%v]\n", p.ReasoningEffort)
	fmt.Fprintf(&b, "repeat_last_n[%v]\n", p.RepeatLastN)
	fmt.Fprintf(&b, "repeat_penalty[%v]\n", p.RepeatPenalty)
	if p.Seed == nil {
		fmt.Fprintln(&b, "seed[random]")
	} else {
		fmt.Fprintf(&b, "seed[%d]\n", *p.Seed)
	}
	fmt.Fprintf(&b, "stream[%v]\n", p.Stream)
	fmt.Fprintf(&b, "temperature[%v]\n", p.Temperature)
	fmt.Fprintf(&b, "enable_thinking[%v]\n", p.Thinking)
	fmt.Fprintf(&b, "top_k[%v]\n", p.TopK)
	fmt.Fprintf(&b, "top_logprobs[%v]\n", p.TopLogprobs)
	fmt.Fprintf(&b, "top_p[%v]\n", p.TopP)
	fmt.Fprintf(&b, "xtc_min_keep[%v]\n", p.XtcMinKeep)
	fmt.Fprintf(&b, "xtc_probability[%v]\n", p.XtcProbability)
	fmt.Fprintf(&b, "xtc_threshold[%v]\n", p.XtcThreshold)

	return strings.TrimSuffix(b.String(), " ")
}

// AddParams adds the values from the Params struct into the provided D map.
// Only non-zero values are added.
func AddParams(params Params, d D) {
	if params.AdaptivePDecay != 0 {
		d["adaptive_p_decay"] = params.AdaptivePDecay
	}
	if params.AdaptivePTarget != 0 {
		d["adaptive_p_target"] = params.AdaptivePTarget
	}
	if params.DryAllowedLen != 0 {
		d["dry_allowed_length"] = params.DryAllowedLen
	}
	if params.DryBase != 0 {
		d["dry_base"] = params.DryBase
	}
	if params.DryMultiplier != 0 {
		d["dry_multiplier"] = params.DryMultiplier
	}
	if params.DryPenaltyLast != 0 {
		d["dry_penalty_last_n"] = params.DryPenaltyLast
	}
	if params.FrequencyPenalty != 0 {
		d["frequency_penalty"] = params.FrequencyPenalty
	}
	if params.IMCIgnore {
		d["imc_ignore"] = true
	}
	if params.IMCReadOnly {
		d["imc_readonly"] = true
	}
	if params.Grammar != "" {
		d["grammar"] = params.Grammar
	}
	if params.IncludeUsage {
		opts := D{}
		maps.Copy(opts, streamOptions(d))
		opts["include_usage"] = true
		d["stream_options"] = opts
	}
	if params.Logprobs {
		d["logprobs"] = params.Logprobs
	}
	if params.MaxTokens != 0 {
		d["max_tokens"] = params.MaxTokens
	}
	if params.MaxReasoningTokens != 0 {
		d["max_reasoning_tokens"] = params.MaxReasoningTokens
	}
	if params.MinP != 0 {
		d["min_p"] = params.MinP
	}
	if params.PresencePenalty != 0 {
		d["presence_penalty"] = params.PresencePenalty
	}
	if params.ReasoningEffort != "" {
		d["reasoning_effort"] = params.ReasoningEffort
	}
	if params.RepeatLastN != 0 {
		d["repeat_last_n"] = params.RepeatLastN
	}
	if params.RepeatPenalty != 0 {
		d["repeat_penalty"] = params.RepeatPenalty
	}
	if params.Seed != nil {
		d["seed"] = *params.Seed
	}
	if params.Stream {
		d["stream"] = params.Stream
	}
	if len(params.Stop) > 0 {
		d["stop"] = slices.Clone(params.Stop)
	}
	if params.Temperature != 0 {
		d["temperature"] = params.Temperature
	}
	if params.Thinking != "" {
		d["enable_thinking"] = params.Thinking == "true"
	}
	if params.TopK != 0 {
		d["top_k"] = params.TopK
	}
	if params.TopLogprobs != 0 {
		d["top_logprobs"] = params.TopLogprobs
	}
	if params.TopP != 0 {
		d["top_p"] = params.TopP
	}
	if params.XtcMinKeep != 0 {
		d["xtc_min_keep"] = params.XtcMinKeep
	}
	if params.XtcProbability != 0 {
		d["xtc_probability"] = params.XtcProbability
	}
	if params.XtcThreshold != 0 {
		d["xtc_threshold"] = params.XtcThreshold
	}
}

func (m *Model) adjustParams(p Params, request D) Params {
	requested := func(key string) bool {
		_, exists := request[key]
		return exists
	}

	if p.DryAllowedLen <= 0 {
		p.DryAllowedLen = DefDryAllowedLen
		if m.paramsResolved {
			p.DryAllowedLen = m.cfg.DefaultParams.DryAllowedLen
		}
	}
	if p.DryBase <= 0 {
		p.DryBase = DefDryBase
		if m.paramsResolved {
			p.DryBase = m.cfg.DefaultParams.DryBase
		}
	}
	if p.DryMultiplier <= 0 {
		p.DryMultiplier = DefDryMultiplier
		if m.paramsResolved {
			p.DryMultiplier = m.cfg.DefaultParams.DryMultiplier
		}
	}
	if !requested("dry_penalty_last_n") && !m.paramsResolved && p.DryPenaltyLast == 0 {
		p.DryPenaltyLast = DefDryPenaltyLast
	}
	if p.MaxTokens <= 0 {
		p.MaxTokens = m.cfg.DefaultParams.MaxTokens
		if !m.paramsResolved {
			p.MaxTokens = m.cfg.ContextWindow()
		}
	}
	if p.MinP < 0 || (p.MinP == 0 && !requested("min_p")) {
		p.MinP = DefMinP
		if m.paramsResolved {
			p.MinP = m.cfg.DefaultParams.MinP
		}
	}
	if !requested("repeat_last_n") && !m.paramsResolved && p.RepeatLastN == 0 {
		p.RepeatLastN = DefRepeatLastN
	}
	if p.RepeatPenalty <= 0 {
		p.RepeatPenalty = DefRepeatPenalty
	}
	if p.Temperature < 0 || (p.Temperature == 0 && !requested("temperature")) {
		p.Temperature = DefTemp
		if m.paramsResolved {
			p.Temperature = m.cfg.DefaultParams.Temperature
		}
	}
	if !requested("top_k") && !m.paramsResolved && p.TopK == 0 {
		p.TopK = DefTopK
	}
	if p.TopP < 0 || (p.TopP == 0 && !requested("top_p")) {
		p.TopP = DefTopP
		if m.paramsResolved {
			p.TopP = m.cfg.DefaultParams.TopP
		}
	}
	if p.XtcMinKeep <= 0 {
		p.XtcMinKeep = DefXtcMinKeep
		if m.paramsResolved {
			p.XtcMinKeep = m.cfg.DefaultParams.XtcMinKeep
		}
	}
	if p.XtcProbability <= 0 {
		p.XtcProbability = DefXtcProbability
		if m.paramsResolved {
			p.XtcProbability = m.cfg.DefaultParams.XtcProbability
		}
	}
	if p.XtcThreshold <= 0 {
		p.XtcThreshold = DefXtcThreshold
		if m.paramsResolved {
			p.XtcThreshold = m.cfg.DefaultParams.XtcThreshold
		}
	}

	// Give the selected parser a chance to coerce params into values its
	// chat template will accept (e.g. Mistral Medium 3.5 only allows
	// reasoning_effort in {none, high}).
	if adj, ok := m.parser.(ParamsAdjuster); ok {
		p = adj.AdjustParams(p)
	}

	// Native samplers allocate history based on these windows, even when the
	// request cannot fill them. Keep zero and negative sentinels intact.
	if window := m.cfg.ContextWindow(); window > 0 && window <= math.MaxInt32 {
		p.RepeatLastN = min(p.RepeatLastN, int32(window))
		p.DryPenaltyLast = min(p.DryPenaltyLast, int32(window))
	}

	return p
}

// SDK defaults bypass request parsing. Check them once before loading the model.
func validateSamplingDefaults(p Params) error {
	for _, field := range []struct {
		name  string
		value float32
	}{
		{"adaptive_p_decay", p.AdaptivePDecay}, {"adaptive_p_target", p.AdaptivePTarget},
		{"dry_base", p.DryBase}, {"dry_multiplier", p.DryMultiplier},
		{"frequency_penalty", p.FrequencyPenalty}, {"presence_penalty", p.PresencePenalty},
		{"repeat_penalty", p.RepeatPenalty}, {"temperature", p.Temperature},
		{"min_p", p.MinP}, {"top_p", p.TopP},
		{"xtc_probability", p.XtcProbability}, {"xtc_threshold", p.XtcThreshold},
	} {
		if _, err := parseFloat32(field.name, field.value); err != nil {
			return err
		}
	}
	_, err := parseStop(p.Stop)
	return err
}

func resolveSamplingDefaults(p Params, metadata map[string]string, contextWindow int) Params {
	if p.DryAllowedLen <= 0 {
		p.DryAllowedLen = DefDryAllowedLen
	}
	if p.DryBase <= 0 {
		p.DryBase = DefDryBase
	}
	if p.DryPenaltyLast == 0 {
		p.DryPenaltyLast = DefDryPenaltyLast
	}
	if p.MaxTokens <= 0 {
		p.MaxTokens = contextWindow
	}
	if p.MinP == 0 {
		p.MinP = samplingMetadataFloat32(metadata, "general.sampling.min_p", DefMinP)
	}
	if p.RepeatLastN == 0 {
		p.RepeatLastN = samplingMetadataInt32(metadata, "general.sampling.penalty_last_n", DefRepeatLastN)
	}
	if p.RepeatPenalty == 0 {
		p.RepeatPenalty = DefRepeatPenalty
	}
	if p.Temperature == 0 {
		p.Temperature = samplingMetadataFloat32(metadata, "general.sampling.temp", DefTemp)
	}
	if p.TopK == 0 {
		p.TopK = samplingMetadataInt32(metadata, "general.sampling.top_k", DefTopK)
	}
	if p.TopP == 0 {
		p.TopP = samplingMetadataFloat32(metadata, "general.sampling.top_p", DefTopP)
	}
	if p.XtcMinKeep == 0 {
		p.XtcMinKeep = DefXtcMinKeep
	}
	if p.XtcProbability == 0 {
		p.XtcProbability = samplingMetadataFloat32(metadata, "general.sampling.xtc.probability", DefXtcProbability)
	}
	if p.XtcThreshold == 0 {
		p.XtcThreshold = samplingMetadataFloat32(metadata, "general.sampling.xtc.threshold", DefXtcThreshold)
	}

	return p
}

func samplingMetadataFloat32(metadata map[string]string, key string, fallback float32) float32 {
	value, exists := metadata[key]
	if !exists {
		return fallback
	}

	parsed, err := strconv.ParseFloat(value, 32)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return fallback
	}

	return float32(parsed)
}

func samplingMetadataInt32(metadata map[string]string, key string, fallback int32) int32 {
	value, exists := metadata[key]
	if !exists {
		return fallback
	}

	parsed, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return fallback
	}

	return int32(parsed)
}
