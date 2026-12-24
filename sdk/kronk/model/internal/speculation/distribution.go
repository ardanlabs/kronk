package speculation

import (
	"cmp"
	"slices"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// Sampling describes the target controls that affect whether an independent
// drafter can reproduce the target law during verification.
type Sampling struct {
	Grammar          bool
	AdaptivePTarget  float32
	DryMultiplier    float32
	FrequencyPenalty float32
	PresencePenalty  float32
	RepeatPenalty    float32
	XtcProbability   float32
}

// SupportsIndependentDraft reports whether the shared verifier implements
// every active control. A repeat penalty of one leaves logits unchanged.
func (s Sampling) SupportsIndependentDraft() bool {
	return s == (Sampling{RepeatPenalty: 1})
}

// DistributionTarget contains the target model's decision for one verification row.
type DistributionTarget struct {
	Token         llama.Token
	Probabilities []float32
	// Survivors optionally lists all retained indices. Sampling may reorder
	// this borrowed scratch slice into token-ID order before the next row.
	Survivors       []int
	SamplerAccepted bool
}

// DistributionInput contains a proposal and callbacks into target/output plumbing.
// Probabilities are normalized, vocabulary-indexed target laws. Each sparse draft
// row is normalized and contains unique, valid vocabulary tokens. Masked
// entries with zero proposal probability are equivalent to omitted tokens.
// Candidates must be sampled from these same draft laws. Random returns
// independent draws in [0, 1); a nil callback uses zero.
// Target is called in order through the first rejection, or through the bonus row
// at len(Candidates). Accept handles accepted candidates only; returning false
// stops verification without requesting another row or producing a bonus token.
type DistributionInput struct {
	Candidates    []llama.Token
	Distributions [][]llama.DraftCandidate
	Greedy        bool
	Target        func(index int) DistributionTarget
	Accept        func(index int, token llama.Token, samplerAccepted bool) bool
	Random        func() float64
}

// DistributionResult describes the accepted prefix and target replacement/bonus.
// Complete means Bonus is ready. SamplerAccepted accompanies target-selected
// tokens; it is false for a replacement drawn from the adjusted distribution.
type DistributionResult struct {
	Accepted        int
	Drafted         int
	Bonus           llama.Token
	SamplerAccepted bool
	Complete        bool
}

// VerifyDistribution applies greedy matching or speculative rejection sampling.
// A candidate is accepted with probability min(1, p(candidate)/q(candidate));
// rejection draws from normalized max(0, p-q), including outside sparse q support.
// Missing draft/target probabilities or zero candidate proposal mass fall back
// to a target draw rather than accepting an unverifiable candidate. Nil Target
// or Accept callbacks leave the result incomplete without invoking callbacks.
// Callers consume all slots' verification outputs before mutating native state.
func VerifyDistribution(input DistributionInput) DistributionResult {
	result := DistributionResult{Drafted: len(input.Candidates)}
	if input.Target == nil || input.Accept == nil {
		return result
	}

	useSparse := !input.Greedy && input.Distributions != nil
	for i, candidate := range input.Candidates {
		target := input.Target(i)
		if input.Greedy {
			if candidate != target.Token {
				result.Bonus = target.Token
				result.SamplerAccepted = target.SamplerAccepted
				result.Complete = true
				return result
			}
		} else {
			if !useSparse || i >= len(input.Distributions) || len(input.Distributions[i]) == 0 || len(target.Probabilities) == 0 {
				result.Bonus = chooseTarget(input, target)
				result.SamplerAccepted = target.SamplerAccepted
				result.Complete = true
				return result
			}
			qDraft := lookupProbability(input.Distributions[i], candidate)
			if qDraft <= 0 {
				result.Bonus = chooseTarget(input, target)
				result.SamplerAccepted = target.SamplerAccepted
				result.Complete = true
				return result
			}
			pTarget := target.Probabilities[candidate]
			ratio := float64(pTarget) / float64(qDraft)
			if ratio < 1 && random(input) >= ratio {
				result.Bonus = sampleProbabilities(input, target, input.Distributions[i])
				result.Complete = true
				return result
			}
		}

		result.Accepted++
		if !input.Accept(i, candidate, target.SamplerAccepted) {
			return result
		}
	}

	target := input.Target(len(input.Candidates))
	result.Bonus = chooseTarget(input, target)
	result.SamplerAccepted = target.SamplerAccepted
	result.Complete = true
	return result
}

func chooseTarget(input DistributionInput, target DistributionTarget) llama.Token {
	if input.Greedy || len(target.Probabilities) == 0 {
		return target.Token
	}
	return sampleProbabilities(input, target, nil)
}

func random(input DistributionInput) float64 {
	if input.Random == nil {
		return 0
	}
	return input.Random()
}

func lookupProbability(entries []llama.DraftCandidate, token llama.Token) float32 {
	for _, entry := range entries {
		if entry.Tok == token {
			return entry.Prob
		}
	}
	return 0
}

// weights preserves draft order for positive residuals inside q, followed
// by token-ID order outside q. With no draft this yields the target law.
func (target DistributionTarget) weights(draft []llama.DraftCandidate, yield func(llama.Token, float64) bool) {
	p := target.Probabilities
	indices := target.Survivors
	for _, entry := range draft {
		// Masked entries belong only to the outside-support pass below.
		if entry.Prob == 0 {
			continue
		}
		delta := float64(p[entry.Tok]) - float64(entry.Prob)
		if delta > 0 && !yield(entry.Tok, delta) {
			return
		}
	}
	// With token-ordered proposals, walk the gaps between draft IDs instead
	// of searching the draft for every token in a dense target. Never reorder
	// an unordered proposal: its residuals must retain their original order.
	if indices == nil && slices.IsSortedFunc(draft, func(a, b llama.DraftCandidate) int { return cmp.Compare(a.Tok, b.Tok) }) {
		start := 0
		for gap := range len(draft) + 1 {
			end := len(p)
			if gap < len(draft) {
				if draft[gap].Prob == 0 {
					continue
				}
				end = int(draft[gap].Tok)
			}
			for i := start; i < end; i++ {
				if p[i] > 0 && !yield(llama.Token(i), float64(p[i])) {
					return
				}
			}
			start = end + 1
		}
		return
	}
	n := len(p)
	if indices != nil {
		n = len(indices)
	}
	for i := range n {
		if indices != nil {
			i = indices[i]
		}
		if p[i] > 0 && lookupProbability(draft, llama.Token(i)) == 0 && !yield(llama.Token(i), float64(p[i])) {
			return
		}
	}
}

func sampleProbabilities(input DistributionInput, target DistributionTarget, draft []llama.DraftCandidate) llama.Token {
	// Avoid sorting a broad top-P prefix when a dense scan is cheaper.
	if len(target.Survivors) > len(target.Probabilities)/2 {
		target.Survivors = nil
	}
	slices.Sort(target.Survivors)
	// Rounded probabilities need not sum to one. Measure and sample exactly
	// the same weights, especially when p and q are nearly identical.
	var total float64
	target.weights(draft, func(_ llama.Token, weight float64) bool {
		total += weight
		return true
	})
	if total == 0 && len(draft) > 0 {
		return sampleProbabilities(input, target, nil)
	}
	r := random(input) * total
	var cumulative float64
	var last llama.Token
	target.weights(draft, func(token llama.Token, weight float64) bool {
		last = token
		cumulative += weight
		return r >= cumulative
	})
	return last
}
