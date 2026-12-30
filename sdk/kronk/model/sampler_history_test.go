package model

import (
	"reflect"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestPrimeSamplerAcceptsPromptTokensOnce(t *testing.T) {
	const sampler llama.Sampler = 7
	tokens := []llama.Token{10, llama.TokenNull, 20, 30}

	var accepted []llama.Token
	primeSamplerWith(sampler, tokens, true, func(gotSampler llama.Sampler, token llama.Token) {
		if gotSampler != sampler {
			t.Fatalf("sampler = %d, want %d", gotSampler, sampler)
		}
		accepted = append(accepted, token)
	})

	if want := []llama.Token{10, 20, 30}; !reflect.DeepEqual(accepted, want) {
		t.Fatalf("accepted tokens = %v, want %v", accepted, want)
	}
}

func TestPrimeSamplerEmptyPrompt(t *testing.T) {
	primeSamplerWith(1, nil, true, func(llama.Sampler, llama.Token) {
		t.Fatal("accepted a token from an empty prompt")
	})
}

func TestPrimeSamplerSkipsUnusedHistory(t *testing.T) {
	primeSamplerWith(1, []llama.Token{10, 20, 30}, false, func(llama.Sampler, llama.Token) {
		t.Fatal("accepted a token without a history-sensitive sampler")
	})
}

func TestSamplerPromptRequired(t *testing.T) {
	tests := []struct {
		name   string
		params Params
		want   int
	}{
		{name: "disabled strengths", params: Params{RepeatPenalty: 1, RepeatLastN: 64, DryPenaltyLast: -1}},
		{name: "disabled windows", params: Params{RepeatPenalty: 1.1, FrequencyPenalty: 0.1, PresencePenalty: 0.1, DryMultiplier: 0.8}},
		{name: "repeat penalty", params: Params{RepeatPenalty: 1.1, RepeatLastN: 64, DryMultiplier: 0.8}, want: 2},
		{name: "frequency penalty", params: Params{RepeatPenalty: 1, FrequencyPenalty: 0.1, RepeatLastN: 64}, want: 2},
		{name: "presence penalty full context", params: Params{RepeatPenalty: 1, PresencePenalty: 0.1, RepeatLastN: -1}, want: 2},
		{name: "dry", params: Params{RepeatPenalty: 1.1, DryMultiplier: 0.8, DryPenaltyLast: 64}, want: 2},
		{name: "dry full context", params: Params{RepeatPenalty: 1, DryMultiplier: 0.8, DryPenaltyLast: -1}, want: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var accepted int
			primeSamplerWith(1, []llama.Token{10, llama.TokenNull, 20}, samplerPromptRequired(tt.params), func(llama.Sampler, llama.Token) {
				accepted++
			})
			if accepted != tt.want {
				t.Errorf("accepted tokens: got %d, want %d", accepted, tt.want)
			}
		})
	}
}

func TestNativeRepeatWindow(t *testing.T) {
	m := Model{log: noopLog, vocab: grammarTestVocab(t), cfg: Config{PtrContextWindow: new(4)}}
	for _, tt := range []struct {
		name   string
		window int32
		prompt []llama.Token
		want   llama.Token
	}{
		{"full", -1, []llama.Token{0}, 1},
		{"disabled", 0, []llama.Token{0}, 0},
		{"restored prefix", -1, []llama.Token{0, 2, 2, 2}, 1},
		{"outside context", -1, []llama.Token{0, 2, 2, 2, 2}, 0},
		{"short window", 1, []llama.Token{0, 2}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := Params{RepeatLastN: tt.window, RepeatPenalty: 1, PresencePenalty: 1, TopK: 1, TopP: 1, Temperature: 1}
			chain, _ := m.toSampler(t.Context(), p, samplingSeeds{})
			defer llama.SamplerFree(chain)
			primeSampler(chain, tt.prompt, p)
			if got := drawSamplerToken(t, chain); got != tt.want {
				t.Errorf("selected token: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestNativeAdaptivePSelector(t *testing.T) {
	loadNativeSamplerLibrary(t)
	m := Model{log: noopLog}
	p := Params{RepeatPenalty: 1, TopK: 2, TopP: 1, Temperature: 0.7, AdaptivePTarget: 0.55, AdaptivePDecay: 0.9}
	seeds := samplingSeeds{targetAdaptiveP: 42, targetDist: 11}
	reference := llama.SamplerChainInit(llama.SamplerChainDefaultParams())
	defer llama.SamplerFree(reference)
	llama.SamplerChainAdd(reference, llama.SamplerInitTempExt(p.Temperature, 0, 1))
	llama.SamplerChainAdd(reference, llama.SamplerInitAdaptiveP(p.AdaptivePTarget, p.AdaptivePDecay, seeds.targetAdaptiveP))

	first, _ := m.toSampler(t.Context(), p, seeds)
	defer llama.SamplerFree(first)
	seeds.targetDist = 99
	second, _ := m.toSampler(t.Context(), p, seeds)
	defer llama.SamplerFree(second)
	for i := range 64 {
		want := drawSamplerToken(t, reference)
		a, b := drawSamplerToken(t, first), drawSamplerToken(t, second)
		if a != want || b != want {
			t.Fatalf("draw %d with different dist seeds: got %d and %d, want %d", i, a, b, want)
		}
	}
}

func drawSamplerToken(t *testing.T, chain llama.Sampler) llama.Token {
	t.Helper()
	candidates := []llama.TokenData{{Id: 0, Logit: 2}, {Id: 1, Logit: 1.5}}
	data := llama.TokenDataArray{Data: &candidates[0], Size: uint64(len(candidates)), Selected: -1}
	llama.SamplerApply(chain, &data)
	if data.Selected < 0 || uint64(data.Selected) >= data.Size {
		t.Fatalf("selected index: got %d, want [0,%d)", data.Selected, data.Size)
	}
	token := candidates[data.Selected].Id
	llama.SamplerAccept(chain, token)
	return token
}
