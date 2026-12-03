package dflash2

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	yzmaspec "github.com/hybridgroup/yzma/exp/speculative"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Proposal contains copied tokens and their conditional sparse sampling laws.
// Distributions are present only for positive-temperature generation.
type Proposal struct {
	Candidates    []llama.Token
	Distributions [][]llama.DraftCandidate
}

// Generate proposes a block after anchor. Accepted KV must end at
// position-1. The caller serializes native access; provisional KV is removed
// before return, including on failure. Failed sequences require Reset.
// Positive temperature requires request-scoped uniform draws in [0, 1).
func (r *Resources) Generate(seq llama.SeqId, anchor llama.Token, position llama.Pos, count int, temperature float32, random func() float64) (proposal Proposal, err error) {
	if seq < 0 || int(seq) >= len(r.sequences) {
		return Proposal{}, fmt.Errorf("DFlash2 generate: invalid sequence %d", seq)
	}
	s := &r.sequences[seq]
	defer func() {
		if err != nil {
			s.disabled = true
			proposal = Proposal{}
		}
	}()
	if temperature < 0 || math.IsNaN(float64(temperature)) || math.IsInf(float64(temperature), 0) || temperature > 0 && random == nil {
		return Proposal{}, fmt.Errorf("DFlash2 generate: invalid temperature or missing random source")
	}
	if s.disabled || position <= 0 || s.next != position {
		return Proposal{}, fmt.Errorf("DFlash2 generate: unusable accepted prefix for sequence %d at %d", seq, position)
	}
	last, err := llama.MemorySeqPosMax(r.Memory, seq)
	if err != nil {
		return Proposal{}, fmt.Errorf("DFlash2 generate accepted prefix: %w", err)
	}
	if last != position-1 {
		return Proposal{}, fmt.Errorf("DFlash2 generate: native prefix ends at %d, want %d", last, position-1)
	}
	count = proposalCount(count, r.proposals, int(llama.NBatch(r.Context)), int(llama.NUBatch(r.Context)), int(llama.NCtxSeq(r.Context)), position)
	if count == 0 {
		return Proposal{}, nil
	}
	vocabulary := llama.VocabNTokens(llama.ModelGetVocab(r.Model))
	if anchor < 0 || int32(anchor) >= vocabulary {
		return Proposal{}, fmt.Errorf("DFlash2 generate: anchor %d outside vocabulary", anchor)
	}
	if err := llama.BatchExtClear(r.batch); err != nil {
		return Proposal{}, fmt.Errorf("DFlash2 generation batch: %w", err)
	}
	for i := range count + 1 {
		token := r.mask
		if i == 0 {
			token = anchor
		}
		idx, err := llama.BatchExtAddToken(r.batch, seq, token)
		if err != nil {
			return Proposal{}, fmt.Errorf("DFlash2 block row %d: %w", i, err)
		}
		if err := llama.BatchExtSetPos(r.batch, idx, position+llama.Pos(i)); err != nil {
			return Proposal{}, fmt.Errorf("DFlash2 block position %d: %w", i, err)
		}
	}
	// Decode may mutate KV even on failure. Never remove accepted positions.
	defer func() {
		if syncErr := llama.Synchronize(r.Context); syncErr != nil {
			err = errors.Join(err, fmt.Errorf("DFlash2 block synchronize: %w", syncErr))
		}
		removed, cleanupErr := llama.MemorySeqRm(r.Memory, seq, position, -1)
		if cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("DFlash2 block cleanup: %w", cleanupErr))
		}
		if !removed {
			err = errors.Join(err, fmt.Errorf("DFlash2 block cleanup: native suffix removal failed"))
		}
	}()
	code, err := llama.Process(r.Context, llama.ProcessTypeDecode, r.batch)
	if err != nil {
		return Proposal{}, fmt.Errorf("DFlash2 block decode: %w", err)
	}
	if code != 0 {
		return Proposal{}, fmt.Errorf("DFlash2 block decode returned %d", code)
	}
	if err := llama.Synchronize(r.Context); err != nil {
		return Proposal{}, fmt.Errorf("DFlash2 block synchronize: %w", err)
	}
	// The loader validates the native stride, and the unsplit token block has
	// exactly count+1 NextN rows. The borrowed slice cannot certify its size.
	lattice := yzmaspec.GetEmbeddingsNextN(r.Context, count+1, r.width)
	return selectLattice(lattice, count, r.width, r.topK, vocabulary, temperature, random)
}

func proposalCount(requested, limit, batch, ubatch, context int, position llama.Pos) int {
	// Reserve one anchor row and keep each noncausal block in one microbatch.
	return max(0, min(requested, limit, batch-1, ubatch-1, context-int(position)-1))
}

func selectLattice(lattice []float32, count, width, topK int, vocabulary int32, temperature float32, random func() float64) (Proposal, error) {
	if count <= 0 || topK <= 0 || topK > width/(topK+1) || width <= 0 || len(lattice) != (count+1)*width {
		return Proposal{}, fmt.Errorf("DFlash2 block: missing or invalid selector lattice")
	}
	proposal := Proposal{Candidates: make([]llama.Token, 0, count)}
	if temperature > 0 {
		proposal.Distributions = make([][]llama.DraftCandidate, 0, count)
	}
	predecessor := 0
	for i := 1; i <= count; i++ {
		row := lattice[i*width : (i+1)*width]
		scores := row[topK+predecessor*topK : topK+(predecessor+1)*topK]
		for k := range topK {
			value := float64(row[k])
			if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value >= float64(vocabulary) || math.Trunc(value) != value {
				return Proposal{}, fmt.Errorf("DFlash2 selector row %d: invalid token ID %g", i, value)
			}
			for j := range k {
				if row[j] == row[k] {
					return Proposal{}, fmt.Errorf("DFlash2 selector row %d: duplicate token ID %g", i, value)
				}
			}
		}
		token, q, err := selectRow(row[:topK], scores, temperature, random)
		if err != nil {
			return Proposal{}, fmt.Errorf("DFlash2 selector row %d: %w", i, err)
		}
		proposal.Candidates = append(proposal.Candidates, token)
		if temperature > 0 {
			proposal.Distributions = append(proposal.Distributions, q)
		}
		// Token-ID ordering stabilizes sampling, but the next conditional row
		// is indexed by the selected candidate's original lattice position.
		for k := range topK {
			if llama.Token(row[k]) == token {
				predecessor = k
				break
			}
		}
	}
	return proposal, nil
}

func selectRow(tokens, scores []float32, temperature float32, random func() float64) (llama.Token, []llama.DraftCandidate, error) {
	best := 0
	for k, score := range scores {
		if math.IsNaN(float64(score)) || math.IsInf(float64(score), 0) {
			return 0, nil, fmt.Errorf("nonfinite score")
		}
		if score > scores[best] {
			best = k
		}
	}
	token := llama.Token(tokens[best])
	if temperature == 0 {
		return token, nil, nil
	}
	weights := make([]float64, len(scores))
	var sum float64
	for k, score := range scores {
		weights[k] = math.Exp((float64(score) - float64(scores[best])) / float64(temperature))
		sum += weights[k]
	}
	q := make([]llama.DraftCandidate, 0, len(tokens))
	for k, weight := range weights {
		if probability := float32(weight / sum); probability > 0 {
			q = append(q, llama.DraftCandidate{Tok: llama.Token(tokens[k]), Prob: probability})
		}
	}
	slices.SortFunc(q, func(a, b llama.DraftCandidate) int { return cmp.Compare(a.Tok, b.Tok) })
	draw := random()
	if draw < 0 || draw >= 1 || math.IsNaN(draw) {
		return 0, nil, fmt.Errorf("invalid uniform draw %g", draw)
	}
	// Use the same sparse law handed to verification. As in the native
	// reference, a rounding overshoot retains the supported argmax.
	for _, candidate := range q {
		draw -= float64(candidate.Prob)
		if draw < 0 {
			token = candidate.Tok
			break
		}
	}
	// Do not truncate sampled EOG proposals: that would condition the law.
	return token, q, nil
}
