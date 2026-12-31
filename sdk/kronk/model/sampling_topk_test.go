package model

import (
	"math"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestTopKSamplingMatchesNative(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	m := newSequenceTestModel(t, grammarTestModelPath(t))
	decodeTestToken(t, m.lctx, 42, 0, 0)
	logits, err := llama.GetLogitsIth(m.lctx, 0, int(llama.VocabNTokens(m.vocab)))
	if err != nil || len(logits) == 0 {
		t.Fatalf("get logits: got %d values, err %v", len(logits), err)
	}

	// XTC drops the first candidate and advances the native data pointer.
	clear(logits)
	logits[7], logits[13], logits[83], logits[105] = 4, 4, 3, 3
	p := Params{TopK: 4, TopP: 1, Temperature: 1, XtcProbability: 1, XtcThreshold: 0.2, XtcMinKeep: 1}
	seeds := samplingSeeds{targetDist: 42, targetXTC: 11}
	chain, filter := m.toSampler(t.Context(), p, seeds)
	defer llama.SamplerFree(chain)
	reference, _ := m.toSampler(t.Context(), p, seeds)
	defer llama.SamplerFree(reference)
	for i := range 32 {
		want := llama.SamplerSample(reference, m.lctx, 0)
		got, err := filter.sample(chain, m.lctx, 0)
		if err != nil || got != want {
			t.Fatalf("draw %d: got %d, err %v, want %d", i, got, err, want)
		}
	}

	// A NaN makes yzma return an empty slice backed by the previous draw's
	// storage. Use the full vocabulary even when the slice is non-nil.
	logits[115] = float32(math.NaN())
	want := llama.SamplerSample(reference, m.lctx, 0)
	if got, err := filter.sample(chain, m.lctx, 0); err != nil || got != want {
		t.Fatalf("NaN fallback: got %d, err %v, want %d", got, err, want)
	}
	logits[115] = 0

	// With suppression before top-k, prefiltering raw logits would discard
	// token 13 before the native chain could suppress token 7.
	logits[7] = 5
	m.suppressTokens = []llama.Token{7}
	suppressed, fallback := m.toSampler(t.Context(), Params{TopK: 1, TopP: 1}, seeds)
	defer llama.SamplerFree(suppressed)
	if got, err := fallback.sample(suppressed, m.lctx, 0); err != nil || got != 13 {
		t.Fatalf("suppression before top-k: got %d, err %v, want 13", got, err)
	}
}
