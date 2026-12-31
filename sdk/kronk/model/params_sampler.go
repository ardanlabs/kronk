package model

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"slices"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func (m *Model) toSampler(ctx context.Context, p Params, seeds samplingSeeds) (llama.Sampler, topKPrefilter) {
	sampler := llama.SamplerChainInit(llama.SamplerChainDefaultParams())

	var order int
	if len(m.suppressTokens) > 0 {
		order++
		addSuppressTokenSampler(sampler, m.vocab, m.suppressTokens)
		m.log(ctx, "sampler-chain", "order", order, "sampler", "suppress-token-bias", "tokens", len(m.suppressTokens))
	}

	// NOTE: Grammar is NOT added to the sampler chain. The grammar sampler's
	// accept() function crashes in llama.cpp when llama_sampler_chain_accept
	// iterates through all samplers. Grammar is handled separately in the
	// batch engine via GrammarSampler.SampleWithGrammar().

	// The sampler order below matches llama.cpp's common_sampler_init default
	// pipeline: model suppress-token bias → Penalties → DRY → top-k → top-p →
	// min-p → XTC → Temperature → Adaptive-P or dist. Adaptive-P must be the
	// final selector so its history tracks the token actually accepted.

	if penaltiesEnabled(p) {
		order++
		// Native penalties clamp negative windows to zero (disabled).
		if p.RepeatLastN == -1 {
			p.RepeatLastN = int32(m.cfg.ContextWindow())
		}
		llama.SamplerChainAdd(sampler, llama.SamplerInitPenalties(llama.VocabNTokens(m.vocab), p.RepeatLastN, p.RepeatPenalty, p.FrequencyPenalty, p.PresencePenalty))
		m.log(ctx, "sampler-chain", "order", order, "sampler", "penalties", "repeat_last_n", p.RepeatLastN, "repeat_penalty", fmt.Sprintf("%.2f", p.RepeatPenalty), "frequency_penalty", fmt.Sprintf("%.2f", p.FrequencyPenalty), "presence_penalty", fmt.Sprintf("%.2f", p.PresencePenalty))
	}

	if dryEnabled(p) {
		order++
		dryPenaltyLast := p.DryPenaltyLast
		if dryPenaltyLast < 0 {
			dryPenaltyLast = int32(m.cfg.ContextWindow())
		}
		llama.SamplerChainAdd(sampler, llama.SamplerInitDry(m.vocab, p.DryMultiplier, p.DryBase, p.DryAllowedLen, dryPenaltyLast, []string{"\n", ":", "\"", "*"}))
		m.log(ctx, "sampler-chain", "order", order, "sampler", "dry", "multiplier", fmt.Sprintf("%.2f", p.DryMultiplier), "base", fmt.Sprintf("%.2f", p.DryBase), "allowed_len", p.DryAllowedLen, "penalty_last_n", p.DryPenaltyLast)
	}

	// Raw logits can only be filtered when top-k is first in the chain.
	var filter topKPrefilter
	if order == 0 && p.TopK > 0 && p.TopK <= llama.MaxTopKLogits {
		if n := llama.VocabNTokens(m.vocab); p.TopK < n {
			filter = topKPrefilter{k: int(p.TopK), nVocab: int(n)}
		}
	}

	order++
	llama.SamplerChainAdd(sampler, llama.SamplerInitTopK(p.TopK))
	m.log(ctx, "sampler-chain", "order", order, "sampler", "top-k", "k", p.TopK)

	order++
	llama.SamplerChainAdd(sampler, llama.SamplerInitTopP(p.TopP, 0))
	m.log(ctx, "sampler-chain", "order", order, "sampler", "top-p", "p", fmt.Sprintf("%.2f", p.TopP))

	order++
	llama.SamplerChainAdd(sampler, llama.SamplerInitMinP(p.MinP, 0))
	m.log(ctx, "sampler-chain", "order", order, "sampler", "min-p", "p", fmt.Sprintf("%.2f", p.MinP))

	if p.XtcProbability > 0 {
		order++
		llama.SamplerChainAdd(sampler, llama.SamplerInitXTC(p.XtcProbability, p.XtcThreshold, p.XtcMinKeep, seeds.targetXTC))
		m.log(ctx, "sampler-chain", "order", order, "sampler", "xtc", "probability", fmt.Sprintf("%.2f", p.XtcProbability), "threshold", fmt.Sprintf("%.2f", p.XtcThreshold), "min_keep", p.XtcMinKeep)
	}

	order++
	llama.SamplerChainAdd(sampler, llama.SamplerInitTempExt(p.Temperature, 0, 1.0))
	m.log(ctx, "sampler-chain", "order", order, "sampler", "temperature", "temp", fmt.Sprintf("%.2f", p.Temperature))

	order++
	if p.AdaptivePTarget > 0 {
		llama.SamplerChainAdd(sampler, llama.SamplerInitAdaptiveP(p.AdaptivePTarget, p.AdaptivePDecay, seeds.targetAdaptiveP))
		m.log(ctx, "sampler-chain", "order", order, "sampler", "adaptive-p", "target", fmt.Sprintf("%.2f", p.AdaptivePTarget), "decay", fmt.Sprintf("%.2f", p.AdaptivePDecay))
		return sampler, filter
	}

	llama.SamplerChainAdd(sampler, llama.SamplerInitDist(seeds.targetDist))
	m.log(ctx, "sampler-chain", "order", order, "sampler", "dist")

	return sampler, filter
}

func penaltiesEnabled(p Params) bool {
	return (p.RepeatLastN > 0 || p.RepeatLastN == -1) && (p.RepeatPenalty != 1.0 || p.FrequencyPenalty != 0 || p.PresencePenalty != 0)
}

func dryEnabled(p Params) bool {
	return p.DryPenaltyLast != 0 && p.DryMultiplier > 0
}

func samplerPromptRequired(p Params) bool {
	return penaltiesEnabled(p) || dryEnabled(p)
}

func copySuppressTokens(vocab llama.Vocab) []llama.Token {
	return slices.Clone(llama.VocabGetSuppressTokens(vocab))
}

func suppressTokenLogitBiases(tokens []llama.Token) []llama.LogitBias {
	biases := make([]llama.LogitBias, len(tokens))
	for i, token := range tokens {
		biases[i] = llama.LogitBias{Token: token, Bias: float32(math.Inf(-1))}
	}

	return biases
}

func addSuppressTokenSampler(chain llama.Sampler, vocab llama.Vocab, tokens []llama.Token) {
	if len(tokens) == 0 {
		return
	}

	biases := suppressTokenLogitBiases(tokens)
	biasSampler := llama.SamplerInitLogitBias(llama.VocabNTokens(vocab), int32(len(biases)), &biases[0])
	runtime.KeepAlive(biases)
	llama.SamplerChainAdd(chain, biasSampler)
}

func maskSuppressTokenLogits(logits []float32, tokens []llama.Token) {
	for _, token := range tokens {
		if token >= 0 && int(token) < len(logits) {
			logits[token] = float32(math.Inf(-1))
		}
	}
}

func isSuppressedToken(tokens []llama.Token, token llama.Token) bool {
	return slices.Contains(tokens, token)
}
