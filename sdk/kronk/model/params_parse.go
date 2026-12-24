package model

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

func (m *Model) parseParams(ctx context.Context, d D) (Params, error) {
	m.log(ctx, "parse-params", "request", d.String())

	p := m.cfg.DefaultParams

	if val, exists := d["adaptive_p_decay"]; exists {
		adaptivePDecay, err := parseFloat32("adaptive_p_decay", val)
		if err != nil {
			return Params{}, err
		}
		p.AdaptivePDecay = adaptivePDecay
	}

	if val, exists := d["adaptive_p_target"]; exists {
		adaptivePTarget, err := parseFloat32("adaptive_p_target", val)
		if err != nil {
			return Params{}, err
		}
		p.AdaptivePTarget = adaptivePTarget
	}

	if val, exists := d["dry_allowed_length"]; exists {
		dryAllowedLen, err := parseInt[int32]("dry_allowed_length", val)
		if err != nil {
			return Params{}, err
		}
		p.DryAllowedLen = dryAllowedLen
	}

	if val, exists := d["dry_base"]; exists {
		dryBase, err := parseFloat32("dry_base", val)
		if err != nil {
			return Params{}, err
		}
		p.DryBase = dryBase
	}

	if val, exists := d["dry_multiplier"]; exists {
		dryMultiplier, err := parseFloat32("dry_multiplier", val)
		if err != nil {
			return Params{}, err
		}
		p.DryMultiplier = dryMultiplier
	}

	if val, exists := d["dry_penalty_last_n"]; exists {
		dryPenaltyLast, err := parseInt[int32]("dry_penalty_last_n", val)
		if err != nil {
			return Params{}, err
		}
		p.DryPenaltyLast = dryPenaltyLast
	}

	if val, exists := d["frequency_penalty"]; exists {
		fp, err := parseFloat32("frequency_penalty", val)
		if err != nil {
			return Params{}, err
		}
		p.FrequencyPenalty = fp
	}

	if val, exists := d["imc_readonly"]; exists {
		readOnly, err := parseBool("imc_readonly", val)
		if err != nil {
			return Params{}, err
		}
		p.IMCReadOnly = readOnly
	}
	if val, exists := d["imc_ignore"]; exists {
		ignore, err := parseBool("imc_ignore", val)
		if err != nil {
			return Params{}, err
		}
		p.IMCIgnore = ignore
	}

	if val, exists := d["enable_thinking"]; exists {
		enableThinking, err := parseBool("enable_thinking", val)
		if err != nil {
			return Params{}, err
		}
		p.Thinking = strconv.FormatBool(enableThinking)
	}

	schema, hasSchema := d["json_schema"]
	rawGrammar, hasGrammar := d["grammar"]
	switch {
	case hasSchema:
		grammar, err := fromJSONSchema(schema)
		if err != nil {
			return Params{}, fmt.Errorf("to-params: %w", err)
		}
		p.Grammar = grammar
	case hasGrammar:
		grammar, ok := rawGrammar.(string)
		if !ok {
			return Params{}, fmt.Errorf("%w: grammar must be a string", ErrInvalidRequest)
		}
		p.Grammar = grammar
	}

	// An empty grammar clears the configured constraint so response_format
	// can apply. A nonempty grammar or schema takes precedence.
	if val, exists := d["response_format"]; exists && p.Grammar == "" {
		grammar, err := fromResponseFormat(val)
		if err != nil {
			return Params{}, fmt.Errorf("to-params: %w", err)
		}
		if grammar != "" {
			p.Grammar = grammar
		}
	}

	if val, exists := d["logprobs"]; exists {
		logprobs, err := parseBool("logprobs", val)
		if err != nil {
			return Params{}, err
		}
		p.Logprobs = logprobs
	}

	if val, exists := d["max_tokens"]; exists {
		maxTokens, err := parseInt[int]("max_tokens", val)
		if err != nil {
			return Params{}, err
		}
		p.MaxTokens = maxTokens
	}

	if val, exists := d["max_completion_tokens"]; exists {
		maxTokens, err := parseInt[int]("max_completion_tokens", val)
		if err != nil {
			return Params{}, err
		}
		p.MaxTokens = maxTokens
	}

	if val, exists := d["max_reasoning_tokens"]; exists {
		maxReasoningTokens, err := parseInt[int]("max_reasoning_tokens", val)
		if err != nil {
			return Params{}, err
		}
		p.MaxReasoningTokens = maxReasoningTokens
	}
	if p.MaxReasoningTokens < 0 {
		return Params{}, fmt.Errorf("%w: max_reasoning_tokens must be nonnegative", ErrInvalidRequest)
	}

	if val, exists := d["min_p"]; exists {
		minP, err := parseFloat32("min_p", val)
		if err != nil {
			return Params{}, err
		}
		p.MinP = minP
	}

	if val, exists := d["presence_penalty"]; exists {
		pp, err := parseFloat32("presence_penalty", val)
		if err != nil {
			return Params{}, err
		}
		p.PresencePenalty = pp
	}

	if val, exists := d["reasoning_effort"]; exists {
		reasoningEffort, err := parseReasoningString("reasoning_effort", val)
		if err != nil {
			return Params{}, err
		}
		p.ReasoningEffort = reasoningEffort
	}

	if val, exists := d["repeat_last_n"]; exists {
		repeatLastN, err := parseInt[int32]("repeat_last_n", val)
		if err != nil {
			return Params{}, err
		}
		p.RepeatLastN = repeatLastN
	}

	if val, exists := d["repeat_penalty"]; exists {
		repeatPenalty, err := parseFloat32("repeat_penalty", val)
		if err != nil {
			return Params{}, err
		}
		p.RepeatPenalty = repeatPenalty
	}

	if val, exists := d["seed"]; exists {
		seed, err := parseSeed(val)
		if err != nil {
			return Params{}, err
		}
		p.Seed = new(seed)
	}

	if val, exists := d["stream"]; exists {
		stream, err := parseBool("stream", val)
		if err != nil {
			return Params{}, err
		}
		p.Stream = stream
	}

	if val, exists := d["stop"]; exists {
		stop, err := parseStop(val)
		if err != nil {
			return Params{}, err
		}
		p.Stop = stop
	}

	if val, exists := streamOptions(d)["include_usage"]; exists {
		includeUsage, err := parseBool("stream_options.include_usage", val)
		if err != nil {
			return Params{}, err
		}
		p.IncludeUsage = includeUsage
	}

	if val, exists := d["temperature"]; exists {
		temp, err := parseFloat32("temperature", val)
		if err != nil {
			return Params{}, err
		}
		p.Temperature = temp
	}

	if val, exists := d["top_k"]; exists {
		topK, err := parseInt[int32]("top_k", val)
		if err != nil {
			return Params{}, err
		}
		p.TopK = topK
	}

	if val, exists := d["top_logprobs"]; exists {
		topLogprobs, err := parseInt[int]("top_logprobs", val)
		if err != nil {
			return Params{}, err
		}

		// Clamp to the supported logprob range.
		if topLogprobs < 0 {
			topLogprobs = DefTopLogprobs
		}

		if topLogprobs > DefMaxTopLogprobs {
			topLogprobs = DefMaxTopLogprobs
		}

		p.TopLogprobs = topLogprobs

		// If top_logprobs is set, implicitly enable logprobs
		if topLogprobs > 0 {
			p.Logprobs = true
		}
	}

	if val, exists := d["top_p"]; exists {
		topP, err := parseFloat32("top_p", val)
		if err != nil {
			return Params{}, err
		}
		p.TopP = topP
	}

	if val, exists := d["xtc_min_keep"]; exists {
		xtcMinKeep, err := parseInt[uint32]("xtc_min_keep", val)
		if err != nil {
			return Params{}, err
		}
		p.XtcMinKeep = xtcMinKeep
	}

	if val, exists := d["xtc_probability"]; exists {
		xtcProbability, err := parseFloat32("xtc_probability", val)
		if err != nil {
			return Params{}, err
		}
		p.XtcProbability = xtcProbability
	}

	if val, exists := d["xtc_threshold"]; exists {
		xtcThreshold, err := parseFloat32("xtc_threshold", val)
		if err != nil {
			return Params{}, err
		}
		p.XtcThreshold = xtcThreshold
	}

	// Grammar/JSON-schema constrained output is incompatible with a thinking
	// prelude because the first emitted token must satisfy the grammar — a
	// <think> token would violate it. When grammar is set and the user did
	// not explicitly provide enable_thinking, force it off.
	if p.Grammar != "" {
		if _, set := d["enable_thinking"]; !set {
			p.Thinking = ThinkingDisabled
		}
	}

	p = m.adjustParams(p, d)

	// Templates distinguish an undefined enable_thinking from both boolean values.
	if p.Thinking != "" {
		d["enable_thinking"] = p.Thinking == ThinkingEnabled
	}

	// Mirror an explicitly configured reasoning_effort back into d so any
	// parser-level coercion is visible to the Jinja template, which reads
	// d["reasoning_effort"] directly. Leave an omitted value undefined so the
	// template can apply its native default.
	if p.ReasoningEffort != "" {
		d["reasoning_effort"] = p.ReasoningEffort
	}

	return p, nil
}

func streamOptions(d D) D {
	switch opts := d["stream_options"].(type) {
	case D:
		return opts
	case map[string]any:
		return D(opts)
	default:
		return nil
	}
}

func parseFloat32(fieldName string, val any) (float32, error) {
	var result float32

	switch v := val.(type) {
	case string:
		temp32, err := strconv.ParseFloat(v, 32)
		if err != nil {
			return 0, fmt.Errorf("%w: parse-float32: field-name[%s] is not valid: %w", ErrInvalidRequest, fieldName, err)
		}
		result = float32(temp32)

	case float32:
		result = v

	case float64:
		result = float32(v)

	case json.Number:
		temp64, err := v.Float64()
		if err != nil {
			return 0, fmt.Errorf("%w: parse-float32: field-name[%s] is not valid: %w", ErrInvalidRequest, fieldName, err)
		}
		result = float32(temp64)

	case int:
		result = float32(v)

	case int32:
		result = float32(v)

	case int64:
		result = float32(v)

	default:
		return 0, fmt.Errorf("%w: parse-float32: field-name[%s] is not a valid type", ErrInvalidRequest, fieldName)
	}

	if math.IsNaN(float64(result)) || math.IsInf(float64(result), 0) {
		return 0, fmt.Errorf("%w: %s must be a finite float32", ErrInvalidRequest, fieldName)
	}

	return result, nil
}

// NSeqMax bounds a native batch, not the items retained across batches for
// one embedding or reranking request.
const maxSequenceItems = 2048

func sequenceStrings(field string, value any) ([]string, error) {
	texts, _ := value.([]string)
	items, _ := value.([]any)
	n := len(texts) + len(items)
	if n == 0 {
		return nil, fmt.Errorf("%w: %s requires at least one string", ErrInvalidRequest, field)
	}
	if n > maxSequenceItems {
		return nil, fmt.Errorf("%w: %s exceeds %d items", ErrInvalidRequest, field, maxSequenceItems)
	}
	if texts != nil {
		return texts, nil
	}
	texts = make([]string, n)
	for i, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("%w: %s[%d] is not a string", ErrInvalidRequest, field, i)
		}
		texts[i] = text
	}
	return texts, nil
}

func sequenceCount(d D, field string) (int, error) {
	v, exists := d[field]
	if !exists {
		return 0, nil
	}
	if _, quoted := v.(string); quoted {
		return 0, fmt.Errorf("%w: %s must be a positive integer", ErrInvalidRequest, field)
	}
	n, err := parseInt[int](field, v)
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, fmt.Errorf("%w: %s must be positive", ErrInvalidRequest, field)
	}
	return n, nil
}

func parseInt[T int | int32 | uint32](fieldName string, val any) (T, error) {
	lo, hi := int64(math.MinInt), int64(math.MaxInt)
	switch any(T(0)).(type) {
	case int32:
		lo, hi = math.MinInt32, math.MaxInt32
	case uint32:
		lo, hi = 0, math.MaxUint32
	}

	n, ok := wholeNumber(val)
	if !ok || n < lo || n > hi {
		return 0, fmt.Errorf("%w: parse-int: field-name[%s] must be an integer between %d and %d", ErrInvalidRequest, fieldName, lo, hi)
	}
	return T(n), nil
}

func wholeNumber(val any) (int64, bool) {
	switch v := val.(type) {
	case int:
		return int64(v), true
	case int8:
		return int64(v), true
	case int16:
		return int64(v), true
	case int32:
		return int64(v), true
	case int64:
		return v, true
	case uint:
		return wholeNumber(uint64(v))
	case uint8:
		return int64(v), true
	case uint16:
		return int64(v), true
	case uint32:
		return int64(v), true
	case uint64:
		if v > math.MaxInt64 {
			return 0, false
		}
		return int64(v), true
	case float32:
		return wholeNumber(float64(v))
	case float64:
		// The upper bound is exclusive: float64(math.MaxInt64) rounds to 2^63.
		if v < math.MinInt64 || v >= 1<<63 || math.Trunc(v) != v {
			return 0, false
		}
		return int64(v), true
	case json.Number:
		return wholeDecimal(v.String())
	case string:
		if !strings.ContainsAny(v, "pP_") {
			return wholeDecimal(v)
		}

		// SDK float strings also accept digit separators and hexadecimal
		// literals. Check their syntax, never the rounded float64 value.
		if !strings.ContainsAny(v, ".eEpP") {
			return 0, false
		}
		if _, err := strconv.ParseFloat(v, 64); err != nil {
			return 0, false
		}
		if !strings.ContainsAny(v, "pP") {
			return wholeDecimal(strings.ReplaceAll(v, "_", ""))
		}

		// Only hexadecimal floats reach here. Every int64 fits exactly in
		// 64 binary digits, so reject any loss at either conversion.
		f, _, err := big.ParseFloat(v, 0, 64, big.ToZero)
		if err != nil || f.Acc() != big.Exact {
			return 0, false
		}
		n, acc := f.Int64()
		return n, acc == big.Exact
	default:
		return 0, false
	}
}

// wholeDecimal checks the exact decimal scale before converting at most 19
// digits. Rounding through float64 can turn a fraction into an integer.
func wholeDecimal(s string) (int64, bool) {
	const maxDigits = 19
	if len(s) <= maxDigits+1 && !strings.ContainsAny(s, ".eE") {
		n, err := strconv.ParseInt(s, 10, 64)
		return n, err == nil
	}

	sign, s := decimalSign(s)
	var exp int64
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		expSign, digits := decimalSign(s[i+1:])
		if digits == "" {
			return 0, false
		}
		digits = strings.TrimLeft(digits, "0")
		if len(digits) > maxDigits {
			return 0, false
		}
		n, err := strconv.ParseInt(expSign+"0"+digits, 10, 64)
		if err != nil {
			return 0, false
		}
		exp = n
		s = s[:i]
	}

	whole, fraction, _ := strings.Cut(s, ".")
	if whole == "" && fraction == "" {
		return 0, false
	}

	// Remove only outer zeros. The remaining digits must all land to the
	// left of the shifted decimal point, including the last nonzero digit.
	fracLen := int64(len(fraction))
	whole = strings.TrimLeft(whole, "0")
	fraction = strings.TrimRight(fraction, "0")
	if whole == "" && fraction == "" {
		return 0, true
	}

	// Preserve the previous nonzero decimal scale limit before cancellation.
	if exp < fracLen-1_000_000 {
		return 0, false
	}

	scale := int64(len(fraction))
	switch {
	case whole == "":
		fraction = strings.TrimLeft(fraction, "0")
	case fraction == "":
		trimmed := strings.TrimRight(whole, "0")
		scale = int64(len(trimmed) - len(whole))
		whole = trimmed
	}

	width := len(whole) + len(fraction)
	if width > maxDigits || exp < scale || exp > scale+int64(maxDigits-width) {
		return 0, false
	}
	n, err := strconv.ParseInt(sign+whole+fraction+strings.Repeat("0", int(exp-scale)), 10, 64)
	return n, err == nil
}

func decimalSign(s string) (string, string) {
	if len(s) > 0 && (s[0] == '-' || s[0] == '+') {
		return s[:1], s[1:]
	}
	return "+", s
}

func parseSeed(val any) (uint32, error) {
	// Unlike other sampling parameters, quoted seeds require decimal digits.
	s, ok := val.(string)
	if !ok {
		return parseInt[uint32]("seed", val)
	}
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%w: parse-seed: field-name[seed] must be an integer between 0 and %d", ErrInvalidRequest, uint64(math.MaxUint32))
	}
	return uint32(n), nil
}

func parseBool(fieldName string, val any) (bool, error) {
	switch v := val.(type) {
	case bool:
		return v, nil

	case string:
		if v == "" {
			return true, nil
		}

		b, err := strconv.ParseBool(v)
		if err != nil {
			return false, fmt.Errorf("parse-bool: field-name[%s] is not valid: %w", fieldName, err)
		}

		return b, nil
	}

	return false, fmt.Errorf("%w: parse-bool: field-name[%s] must be a boolean or boolean string", ErrInvalidRequest, fieldName)
}

func parseReasoningString(fieldName string, val any) (string, error) {
	v, ok := val.(string)
	if !ok {
		return "", fmt.Errorf("parse-reasoning-string: field-name[%s] must be a string", fieldName)
	}

	return v, nil
}
