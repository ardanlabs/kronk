package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestParseParamsUsesChatTemplateKwargs(t *testing.T) {
	m := Model{log: noopLog}
	d := D{
		"messages": []D{{"role": "user", "content": "hello"}},
		"chat_template_kwargs": D{
			"enable_thinking": false,
		},
	}

	params, normalized, err := m.validateOwnedDocument(context.Background(), d)
	if err != nil {
		t.Fatalf("validateOwnedDocument: %v", err)
	}
	if params.Thinking != ThinkingDisabled {
		t.Errorf("Thinking: got %q, want %q", params.Thinking, ThinkingDisabled)
	}
	if got := normalized["enable_thinking"]; got != false {
		t.Errorf("normalized enable_thinking: got %v, want false", got)
	}
	if _, exists := normalized["reasoning_effort"]; exists {
		t.Error("normalized reasoning_effort: got framework default, want template default")
	}
}

func TestThinkingTemplateDefault(t *testing.T) {
	for _, tt := range []struct {
		name       string
		configured string
		request    D
		want       any
	}{
		{"template decides", "", D{}, nil},
		{"effort alone", "", D{"reasoning_effort": "off"}, nil},
		{"configured", ThinkingEnabled, D{}, true},
		{"request overrides config", ThinkingEnabled, D{"enable_thinking": false}, false},
		{"schema", ThinkingEnabled, D{"response_format": D{"type": "json_object"}}, false},
		{"explicit with grammar", "", D{"grammar": `root ::= "a"`, "enable_thinking": true}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{log: noopLog, paramsResolved: true}
			m.cfg.DefaultParams = resolveSamplingDefaults(Params{Thinking: tt.configured}, nil, 4096)
			tt.request["messages"] = []D{{"role": "user", "content": "hello"}}
			_, d, err := m.validateOwnedDocument(t.Context(), tt.request)
			if err != nil {
				t.Fatal(err)
			}
			if got, exists := d["enable_thinking"]; exists != (tt.want != nil) || got != tt.want {
				t.Errorf("enable_thinking: got %v (present %t), want %v", got, exists, tt.want)
			}
		})
	}
}

func TestParseParamsAcceptsModelSpecificReasoningEffort(t *testing.T) {
	m := Model{log: noopLog}
	d := D{
		"messages":         []D{{"role": "user", "content": "hello"}},
		"reasoning_effort": "xhigh",
	}

	params, normalized, err := m.validateOwnedDocument(context.Background(), d)
	if err != nil {
		t.Fatalf("validateOwnedDocument: %v", err)
	}
	if params.ReasoningEffort != "xhigh" {
		t.Errorf("ReasoningEffort: got %q, want %q", params.ReasoningEffort, "xhigh")
	}
	if normalized["reasoning_effort"] != "xhigh" {
		t.Errorf("normalized reasoning_effort: got %v, want %q", normalized["reasoning_effort"], "xhigh")
	}
}

func TestNemoChonkReasoningEffort(t *testing.T) {
	withCleanRegistry(t)
	fp := Fingerprint{Architecture: "nemochonk", ChatTemplate: "[THINK] [TOOL_CALLS]name[ARGS]"}
	m := Model{log: noopLog, parser: selectParser(fp)}
	if got := m.parser.Name(); got != "nemochonk" {
		t.Fatalf("parser: got %q, want nemochonk", got)
	}

	for _, tc := range []struct{ input, want string }{
		{"", ""}, {"low", "low"}, {"high", "high"}, {"max", "max"},
		{"none", "low"}, {"minimal", "low"}, {"medium", "high"},
		{"xhigh", "max"}, {"unknown", "high"},
	} {
		d := D{"messages": []D{{"role": "user", "content": "hello"}}}
		if tc.input != "" {
			d["reasoning_effort"] = tc.input
		}

		_, normalized, err := m.validateOwnedDocument(t.Context(), d)
		if err != nil {
			t.Fatalf("effort %q: %v", tc.input, err)
		}
		got, exists := normalized["reasoning_effort"]
		if exists != (tc.want != "") || (exists && got != tc.want) {
			t.Errorf("effort %q: got %v, want %q", tc.input, got, tc.want)
		}
	}
}

func TestChatIMCControlParams(t *testing.T) {
	for _, tc := range []struct {
		name     string
		doc      D
		defaults Params
		ignore   bool
		readOnly bool
		wantErr  bool
	}{
		{name: "default", doc: D{}},
		{name: "ignore", doc: D{"imc_ignore": true}, ignore: true},
		{name: "readonly", doc: D{"imc_readonly": true}, readOnly: true},
		{name: "ignore and readonly", doc: D{"imc_ignore": true, "imc_readonly": true}, ignore: true, readOnly: true},
		{name: "boolean strings", doc: D{"imc_ignore": "true", "imc_readonly": "false"}, ignore: true},
		{name: "readonly default", doc: D{}, defaults: Params{IMCReadOnly: true}, readOnly: true},
		{name: "disable default", defaults: Params{IMCIgnore: true, IMCReadOnly: true}, doc: D{"imc_ignore": false, "imc_readonly": false}},
		{name: "invalid ignore", doc: D{"imc_ignore": 1}, wantErr: true},
		{name: "invalid readonly", doc: D{"imc_readonly": nil}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{log: noopLog, cfg: Config{DefaultParams: tc.defaults}}
			params, err := m.parseParams(t.Context(), tc.doc)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("parseParams: got %v, want ErrInvalidRequest", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if params.IMCIgnore != tc.ignore || params.IMCReadOnly != tc.readOnly {
				t.Fatalf("controls: got ignore=%t readonly=%t, want %t/%t",
					params.IMCIgnore, params.IMCReadOnly, tc.ignore, tc.readOnly)
			}
			d := D{}
			AddParams(params, d)
			if (d["imc_ignore"] == true) != tc.ignore || (d["imc_readonly"] == true) != tc.readOnly {
				t.Errorf("AddParams: got %v, want ignore=%t readonly=%t", d, tc.ignore, tc.readOnly)
			}
		})
	}
}

func TestParseParamsUsesDefaultStop(t *testing.T) {
	m := Model{log: noopLog, cfg: Config{DefaultParams: Params{Stop: []string{"default"}}}}
	d := D{"messages": []D{{"role": "user", "content": "hello"}}}

	params, err := m.parseParams(t.Context(), d)
	if err != nil {
		t.Fatalf("parseParams: %v", err)
	}
	if !reflect.DeepEqual(params.Stop, []string{"default"}) {
		t.Errorf("Stop: got %v, want [default]", params.Stop)
	}
}

func TestInvalidSamplingDefaults(t *testing.T) {
	for _, tc := range []struct {
		field  string
		params Params
	}{
		{"stop", Params{Stop: []string{""}}},
		{"temperature", Params{Temperature: float32(math.NaN())}},
		{"presence_penalty", Params{PresencePenalty: float32(math.Inf(-1))}},
	} {
		cfg := NewConfig(WithModelFiles([]string{"model.gguf"}), WithDefaultParams(tc.params))
		if err := validateConfig(t.Context(), cfg, noopLog); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("invalid default %s: got %v, want field-specific error", tc.field, err)
		}
	}
}

func TestChatNonFiniteSampling(t *testing.T) {
	m := Model{log: noopLog}
	for _, tt := range []struct {
		field string
		value any
	}{
		{"temperature", json.Number("1e39")},
		{"temperature", 1e39},
		{"temperature", "NaN"},
		{"temperature", "-Inf"},
		{"temperature", "+Inf"},
		{"top_p", float32(math.NaN())},
		{"presence_penalty", math.Inf(-1)},
		{"adaptive_p_target", float32(math.Inf(1))},
	} {
		d := D{"messages": []D{{"role": "user", "content": "Hello"}}, "stream": true, tt.field: tt.value}
		_, err := m.validateDocument(t.Context(), d)
		if !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), tt.field) {
			t.Errorf("%s=%v: got %v, want ErrInvalidRequest naming the field", tt.field, tt.value, err)
		}
	}
}

func TestChatGrammarSelection(t *testing.T) {
	m := Model{log: noopLog, cfg: Config{DefaultParams: Params{Grammar: `root ::= "default"`}}}
	for _, value := range []any{D{"root": "rule"}, []any{}, true, nil} {
		d := D{"messages": []D{{"role": "user", "content": "Hello"}}, "stream": true, "grammar": value}
		_, err := m.validateDocument(t.Context(), d)
		if !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), "grammar") {
			t.Errorf("grammar=%v: got %v, want ErrInvalidRequest naming grammar", value, err)
		}
	}

	p, err := m.parseParams(t.Context(), D{"grammar": ""})
	if err != nil || p.Grammar != "" {
		t.Errorf("explicit clearing: got grammar %q, error %v, want empty grammar and no error", p.Grammar, err)
	}

	schema := D{"type": "string"}
	want, err := fromJSONSchema(schema)
	if err != nil {
		t.Fatal(err)
	}
	p, err = m.parseParams(t.Context(), D{"grammar": true, "json_schema": schema})
	if err != nil || p.Grammar != want {
		t.Errorf("schema precedence: got grammar %q, error %v, want %q and no error", p.Grammar, err, want)
	}
}

func TestParseParamsTemperature(t *testing.T) {
	tests := []struct {
		name        string
		temperature any
		include     bool
		want        float32
	}{
		{name: "omitted uses model default", want: 0.6},
		{name: "explicit zero is greedy", temperature: 0, include: true, want: 0},
		{name: "explicit nonzero overrides model default", temperature: 0.2, include: true, want: 0.2},
		{name: "json number overrides model default", temperature: json.Number("0.2"), include: true, want: 0.2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{
				cfg: Config{DefaultParams: Params{Temperature: 0.6}},
				log: noopLog,
			}
			d := D{}
			if tt.include {
				d["temperature"] = tt.temperature
			}

			params, err := m.parseParams(context.Background(), d)
			if err != nil {
				t.Fatalf("parseParams: %v", err)
			}
			if got := params.Temperature; got != tt.want {
				t.Errorf("Temperature: got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseParamsMaxCompletionTokens(t *testing.T) {
	tests := []struct {
		name string
		doc  D
		want int
	}{
		{name: "omitted uses model default", doc: D{}, want: 256},
		{name: "legacy max tokens remains supported", doc: D{"max_tokens": 64}, want: 64},
		{name: "max completion tokens is supported", doc: D{"max_completion_tokens": 32}, want: 32},
		{name: "json number max completion tokens is supported", doc: D{"max_completion_tokens": json.Number("32")}, want: 32},
		{
			name: "max completion tokens takes precedence",
			doc:  D{"max_tokens": 64, "max_completion_tokens": 32},
			want: 32,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{
				cfg: Config{DefaultParams: Params{MaxTokens: 256}},
				log: noopLog,
			}

			params, err := m.parseParams(context.Background(), tt.doc)
			if err != nil {
				t.Fatalf("parseParams: %v", err)
			}
			if got := params.MaxTokens; got != tt.want {
				t.Errorf("MaxTokens: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestParseParamsMaxReasoningTokens(t *testing.T) {
	for _, tt := range []struct {
		name  string
		limit int
		doc   D
		want  int
	}{
		{"unlimited by default", 0, D{}, 0},
		{"inherits model limit", 2048, D{}, 2048},
		{"zero removes model limit", 2048, D{"max_reasoning_tokens": json.Number("0")}, 0},
		{"request replaces model limit", 2048, D{"max_reasoning_tokens": 128, "max_tokens": 256}, 128},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{cfg: Config{DefaultParams: Params{MaxReasoningTokens: tt.limit}}, log: noopLog}
			params, err := m.parseParams(t.Context(), tt.doc)
			if err != nil {
				t.Fatalf("parseParams: %v", err)
			}
			if got := params.MaxReasoningTokens; got != tt.want {
				t.Errorf("MaxReasoningTokens: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestParseParamsTopP(t *testing.T) {
	tests := []struct {
		name    string
		topP    any
		include bool
		want    float32
	}{
		{name: "omitted uses model default", want: 0.95},
		{name: "explicit zero overrides model default", topP: 0.0, include: true, want: 0.0},
		{name: "explicit one overrides model default", topP: 1.0, include: true, want: 1.0},
		{name: "explicit non-default overrides model default", topP: 0.8, include: true, want: 0.8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{
				cfg: Config{DefaultParams: Params{TopP: 0.95}},
				log: noopLog,
			}
			d := D{}
			if tt.include {
				d["top_p"] = tt.topP
			}

			params, err := m.parseParams(context.Background(), d)
			if err != nil {
				t.Fatalf("parseParams: %v", err)
			}
			if got := params.TopP; got != tt.want {
				t.Errorf("TopP: got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAddParamsIncludeUsage(t *testing.T) {
	m := Model{log: noopLog}
	for _, shape := range []string{"absent", "D", "map"} {
		t.Run(shape, func(t *testing.T) {
			shared := D{"include_usage": false, "other": 42}
			d := D{}
			switch shape {
			case "D":
				d["stream_options"] = shared
			case "map":
				d["stream_options"] = map[string]any(shared)
			}

			AddParams(Params{Stream: true, IncludeUsage: true}, d)
			if _, exists := d["include_usage"]; exists {
				t.Error("unexpected top-level include_usage")
			}
			if shared["include_usage"] != false || (shape != "absent" && streamOptions(d)["other"] != 42) {
				t.Errorf("stream options: got shared %v, request %v, want unchanged original and preserved sibling", shared, d)
			}
			p, err := m.parseParams(t.Context(), d)
			if err != nil || !p.Stream || !p.IncludeUsage {
				t.Errorf("round trip: got stream=%t include_usage=%t err=%v, want true, true, nil", p.Stream, p.IncludeUsage, err)
			}
		})
	}
	d := D{}
	AddParams(Params{}, d)
	if _, exists := d["stream_options"]; exists {
		t.Error("zero-value params added stream_options")
	}
}

func TestParseParamsIncludeUsage(t *testing.T) {
	tests := []struct {
		name       string
		streamOpts any
		include    bool
		defaultVal bool
		want       bool
	}{
		{name: "omitted defaults false", want: false},
		{name: "omitted uses configured default", defaultVal: true, want: true},
		{name: "empty options defaults false", streamOpts: D{}, include: true, want: false},
		{name: "empty options uses configured default", streamOpts: D{}, include: true, defaultVal: true, want: true},
		{name: "D true", streamOpts: D{"include_usage": true}, include: true, want: true},
		{name: "D false overrides configured default", streamOpts: D{"include_usage": false}, include: true, defaultVal: true, want: false},
		{name: "map true", streamOpts: map[string]any{"include_usage": true}, include: true, want: true},
		{name: "map false overrides configured default", streamOpts: map[string]any{"include_usage": false}, include: true, defaultVal: true, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{
				cfg: Config{DefaultParams: Params{IncludeUsage: tt.defaultVal}},
				log: noopLog,
			}
			d := D{}
			if tt.include {
				d["stream_options"] = tt.streamOpts
			}

			params, err := m.parseParams(context.Background(), d)
			if err != nil {
				t.Fatalf("parseParams: %v", err)
			}
			if got := params.IncludeUsage; got != tt.want {
				t.Errorf("IncludeUsage: got %t, want %t", got, tt.want)
			}
		})
	}
}

func TestParseParamsMinP(t *testing.T) {
	tests := []struct {
		name    string
		minP    any
		include bool
		want    float32
	}{
		{name: "omitted uses model default", want: 0.05},
		{name: "explicit zero disables min-p", minP: 0.0, include: true, want: 0.0},
		{name: "explicit nonzero overrides model default", minP: 0.1, include: true, want: 0.1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{
				cfg: Config{DefaultParams: Params{MinP: 0.05}},
				log: noopLog,
			}
			d := D{}
			if tt.include {
				d["min_p"] = tt.minP
			}

			params, err := m.parseParams(context.Background(), d)
			if err != nil {
				t.Fatalf("parseParams: %v", err)
			}
			if got := params.MinP; got != tt.want {
				t.Errorf("MinP: got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseParamsRepeatPenalty(t *testing.T) {
	tests := []struct {
		name          string
		repeatPenalty any
		include       bool
		want          float32
	}{
		{name: "omitted uses explicit model default", want: 1.1},
		{name: "explicit zero disables penalty", repeatPenalty: 0.0, include: true, want: 1.0},
		{name: "explicit negative disables penalty", repeatPenalty: -1.0, include: true, want: 1.0},
		{name: "explicit positive overrides model default", repeatPenalty: 1.2, include: true, want: 1.2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{
				cfg: Config{DefaultParams: Params{RepeatPenalty: 1.1}},
				log: noopLog,
			}
			d := D{}
			if tt.include {
				d["repeat_penalty"] = tt.repeatPenalty
			}

			params, err := m.parseParams(context.Background(), d)
			if err != nil {
				t.Fatalf("parseParams: %v", err)
			}
			if got := params.RepeatPenalty; got != tt.want {
				t.Errorf("RepeatPenalty: got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolveSamplingDefaults(t *testing.T) {
	metadata := map[string]string{
		"general.sampling.temp":           "1.0",
		"general.sampling.top_k":          "20",
		"general.sampling.top_p":          "0.95",
		"general.sampling.min_p":          "0.05",
		"general.sampling.penalty_last_n": "-1",
		"general.sampling.penalty_repeat": "1.1",
	}

	params := resolveSamplingDefaults(Params{Temperature: 0.6}, metadata, 4096)

	if got, want := params.Temperature, float32(0.6); got != want {
		t.Errorf("Temperature: got %v, want configured value %v", got, want)
	}
	if got, want := params.TopK, int32(20); got != want {
		t.Errorf("TopK: got %d, want GGUF value %d", got, want)
	}
	if got, want := params.TopP, float32(0.95); got != want {
		t.Errorf("TopP: got %v, want GGUF value %v", got, want)
	}
	if got, want := params.MinP, float32(0.05); got != want {
		t.Errorf("MinP: got %v, want GGUF value %v", got, want)
	}
	if got, want := params.RepeatLastN, int32(-1); got != want {
		t.Errorf("RepeatLastN: got %d, want GGUF value %d", got, want)
	}
	if got, want := params.RepeatPenalty, float32(DefRepeatPenalty); got != want {
		t.Errorf("RepeatPenalty: got %v, want disabled default %v", got, want)
	}
	if params.ReasoningEffort != "" {
		t.Errorf("ReasoningEffort: got %q, want template default", params.ReasoningEffort)
	}
	explicit := resolveSamplingDefaults(Params{ReasoningEffort: ReasoningEffortHigh}, metadata, 4096)
	if explicit.ReasoningEffort != ReasoningEffortHigh {
		t.Errorf("explicit ReasoningEffort: got %q, want %q", explicit.ReasoningEffort, ReasoningEffortHigh)
	}
}

func TestResolveSamplingDefaultsFallback(t *testing.T) {
	metadata := map[string]string{
		"general.sampling.temp":  "NaN",
		"general.sampling.top_k": "invalid",
		"general.sampling.top_p": "+Inf",
	}

	params := resolveSamplingDefaults(Params{}, metadata, 4096)

	if got, want := params.Temperature, float32(DefTemp); got != want {
		t.Errorf("Temperature: got %v, want Kronk fallback %v", got, want)
	}
	if got, want := params.TopK, DefTopK; got != want {
		t.Errorf("TopK: got %d, want Kronk fallback %d", got, want)
	}
	if got, want := params.TopP, float32(DefTopP); got != want {
		t.Errorf("TopP: got %v, want Kronk fallback %v", got, want)
	}
	if params.ReasoningEffort != "" {
		t.Errorf("ReasoningEffort: got %q, want template default", params.ReasoningEffort)
	}
}

func TestParseParamsPreservesResolvedZeroDefaults(t *testing.T) {
	contextWindow := 4096
	defaults := resolveSamplingDefaults(Params{}, map[string]string{
		"general.sampling.temp":            "0",
		"general.sampling.top_p":           "0",
		"general.sampling.penalty_repeat":  "0",
		"general.sampling.xtc.probability": "0",
		"general.sampling.xtc.threshold":   "0",
	}, contextWindow)
	m := Model{
		cfg: Config{
			PtrContextWindow: &contextWindow,
			DefaultParams:    defaults,
		},
		paramsResolved: true,
		log:            noopLog,
	}

	params, err := m.parseParams(context.Background(), D{
		"temperature":     0,
		"top_p":           0,
		"repeat_penalty":  0,
		"xtc_probability": 0,
		"xtc_threshold":   0,
	})
	if err != nil {
		t.Fatalf("parseParams: %v", err)
	}

	if params.Temperature != 0 {
		t.Errorf("Temperature: got %v, want resolved 0", params.Temperature)
	}
	if params.TopP != 0 {
		t.Errorf("TopP: got %v, want resolved 0", params.TopP)
	}
	if params.RepeatPenalty != DefRepeatPenalty {
		t.Errorf("RepeatPenalty: got %v, want disabled default %v", params.RepeatPenalty, DefRepeatPenalty)
	}
	if params.XtcProbability != 0 {
		t.Errorf("XtcProbability: got %v, want resolved 0", params.XtcProbability)
	}
	if params.XtcThreshold != 0 {
		t.Errorf("XtcThreshold: got %v, want resolved 0", params.XtcThreshold)
	}
}

func TestChatIntegerParams(t *testing.T) {
	m := Model{log: noopLog}
	for _, tt := range []struct {
		field string
		value any
	}{
		{"max_tokens", "NaN"},
		{"max_tokens", json.Number("1.9")},
		{"max_tokens", json.Number("9223372036854775808")},
		{"max_tokens", float64(1 << 63)},
		{"max_completion_tokens", math.Inf(1)},
		{"max_reasoning_tokens", -1},
		{"max_reasoning_tokens", json.Number("1.5")},
		{"top_logprobs", float32(1.5)},
		{"top_k", json.Number("4294967297")},
		{"top_k", "4294967297"},
		{"top_k", "1.00000000000000001"},
		{"top_k", uint64(math.MaxUint64)},
		{"repeat_last_n", int64(math.MaxInt32) + 1},
		{"dry_penalty_last_n", int64(math.MinInt32) - 1},
		{"dry_allowed_length", "2147483648"},
		{"xtc_min_keep", -1},
		{"xtc_min_keep", "4294967296"},
	} {
		d := D{"messages": []D{{"role": "user", "content": "Hello"}}, tt.field: tt.value}
		_, err := m.validateDocument(t.Context(), d)
		if !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), tt.field) {
			t.Errorf("%s=%v: got %v, want ErrInvalidRequest naming the field", tt.field, tt.value, err)
		}
	}
}

func TestParseParamsSamplingSentinels(t *testing.T) {
	contextWindow := 4096
	defaults := resolveSamplingDefaults(Params{}, nil, contextWindow)
	m := Model{
		cfg: Config{
			PtrContextWindow: &contextWindow,
			DefaultParams:    defaults,
		},
		paramsResolved: true,
		log:            noopLog,
	}

	tests := []struct {
		name string
		doc  D
		want func(Params) bool
	}{
		{
			name: "whole decimals and exponents",
			doc:  D{"max_tokens": "1.0", "top_k": json.Number("1e3"), "top_logprobs": 21},
			want: func(p Params) bool { return p.MaxTokens == 1 && p.TopK == 1000 && p.TopLogprobs == DefMaxTopLogprobs },
		},
		{
			name: "exact integer limits",
			doc:  D{"max_tokens": json.Number(fmt.Sprint(math.MaxInt)), "top_k": "2147483647", "xtc_min_keep": uint32(math.MaxUint32)},
			want: func(p Params) bool {
				return p.MaxTokens == math.MaxInt && p.TopK == math.MaxInt32 && p.XtcMinKeep == math.MaxUint32
			},
		},
		{
			name: "history cannot exceed context",
			doc:  D{"repeat_last_n": 268435456, "dry_penalty_last_n": 4097},
			want: func(p Params) bool { return p.RepeatLastN == 4096 && p.DryPenaltyLast == 4096 },
		},
		{
			name: "DRY enabled uses full context default",
			doc:  D{"dry_multiplier": 1.0},
			want: func(p Params) bool { return p.DryPenaltyLast == -1 },
		},
		{
			name: "DRY zero disables its window",
			doc:  D{"dry_multiplier": 1.0, "dry_penalty_last_n": 0},
			want: func(p Params) bool { return p.DryPenaltyLast == 0 },
		},
		{
			name: "repeat zero disables its window",
			doc:  D{"repeat_penalty": 1.15, "repeat_last_n": 0},
			want: func(p Params) bool { return p.RepeatLastN == 0 },
		},
		{
			name: "repeat negative one uses full context",
			doc:  D{"repeat_penalty": 1.15, "repeat_last_n": -1},
			want: func(p Params) bool { return p.RepeatLastN == -1 },
		},
		{
			name: "top-k zero disables filtering",
			doc:  D{"top_k": 0},
			want: func(p Params) bool { return p.TopK == 0 },
		},
		{
			name: "negative top-k disables filtering",
			doc:  D{"top_k": -1},
			want: func(p Params) bool { return p.TopK == -1 },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, err := m.parseParams(context.Background(), tt.doc)
			if err != nil {
				t.Fatalf("parseParams: %v", err)
			}
			if !tt.want(params) {
				t.Errorf("Params: got\n%s", params.String())
			}
		})
	}
}

func TestParamsStringIncludesZeroAndFalseValues(t *testing.T) {
	got := (Params{Grammar: "secret grammar"}).String()
	for _, want := range []string{
		"adaptive_p_decay[0]",
		"frequency_penalty[0]",
		"grammar[true]",
		"include_usage[false]",
		"logprobs[false]",
		"min_p[0]",
		"stream[false]",
		"top_logprobs[0]",
		"xtc_probability[0]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Params.String() missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "secret grammar") {
		t.Errorf("Params.String() exposed grammar contents in %q", got)
	}
}
