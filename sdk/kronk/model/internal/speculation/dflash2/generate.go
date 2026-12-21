package dflash2

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	yzmaspec "github.com/hybridgroup/yzma/exp/speculative"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Proposal contains copied tokens and their conditional sparse sampling laws.
// Distributions are present only for positive-temperature generation.
type Proposal struct {
	Candidates    []llama.Token
	Distributions [][]llama.DraftCandidate
	selectorTime  time.Duration
}

// Generate returns a proposal borrowed until the next Generate for this sequence.
// Accepted KV must end at position-1. The caller serializes native access.
// Provisional KV is removed before return, including on failure. Failed
// sequences require Reset.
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
	count = proposalCount(count, r.proposals, r.chunk, r.nCtxSeq, position)
	if count == 0 {
		return Proposal{}, nil
	}
	if anchor < 0 || int32(anchor) >= r.nVocab {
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
		removed, cleanupErr := llama.MemorySeqRm(r.Memory, seq, position, -1)
		if cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("DFlash2 block cleanup: %w", cleanupErr))
		}
		if !removed {
			err = errors.Join(err, fmt.Errorf("DFlash2 block cleanup: native suffix removal failed"))
		}
	}()
	if err := r.submit("block"); err != nil {
		return Proposal{}, err
	}
	// The native getter synchronizes the proposal before selector timing
	// starts. The loader validates the stride for this unsplit block.
	lattice := yzmaspec.GetEmbeddingsNextN(r.Context, count+1, r.width)
	started := time.Now()
	proposal, err = r.selectLattice(seq, lattice, count, temperature, random)
	proposal.selectorTime = time.Since(started)
	return proposal, err
}

func proposalCount(requested, limit, chunk, context int, position llama.Pos) int {
	// Reserve one anchor row and keep each noncausal block in one microbatch.
	return max(0, min(requested, limit, chunk-1, context-int(position)-1))
}

func (r *Resources) selectLattice(seq llama.SeqId, lattice []float32, count int, temperature float32, random func() float64) (Proposal, error) {
	width, topK := r.width, r.topK
	if count <= 0 || topK <= 0 || topK > width/(topK+1) || width <= 0 || len(lattice) != (count+1)*width {
		return Proposal{}, fmt.Errorf("DFlash2 block: missing or invalid selector lattice")
	}
	// Sequences share softmax scratch, but each proposal must survive until
	// target verification, including while another sequence drafts.
	block := &r.blocks[seq]
	block.Candidates = slices.Grow(block.Candidates[:0], count)
	proposal := Proposal{Candidates: block.Candidates}
	if temperature > 0 {
		block.Distributions = slices.Grow(block.Distributions[:0], count)[:count]
		proposal.Distributions = block.Distributions
	}
	predecessor := 0
	for i := 1; i <= count; i++ {
		row := lattice[i*width : (i+1)*width]
		scores := row[topK+predecessor*topK : topK+(predecessor+1)*topK]
		for k := range topK {
			value := float64(row[k])
			if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value >= float64(r.nVocab) || math.Trunc(value) != value {
				return Proposal{}, fmt.Errorf("DFlash2 selector row %d: invalid token ID %g", i, value)
			}
			for j := range k {
				if row[j] == row[k] {
					return Proposal{}, fmt.Errorf("DFlash2 selector row %d: duplicate token ID %g", i, value)
				}
			}
		}
		var q []llama.DraftCandidate
		if temperature > 0 {
			q = proposal.Distributions[i-1]
		}
		token, q, err := r.selectRow(row[:topK], scores, temperature, random, q)
		if err != nil {
			return Proposal{}, fmt.Errorf("DFlash2 selector row %d: %w", i, err)
		}
		proposal.Candidates = append(proposal.Candidates, token)
		if temperature > 0 {
			proposal.Distributions[i-1] = q
		} else if slices.Contains(r.eog, token) {
			// Verify the greedy EOG itself. Whether accepted or rejected, no
			// later row can contribute. Sampled blocks retain every draw.
			break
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

func (r *Resources) selectRow(tokens, scores []float32, temperature float32, random func() float64, q []llama.DraftCandidate) (llama.Token, []llama.DraftCandidate, error) {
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
	weights := r.weights
	var sum float64
	for k, score := range scores {
		weights[k] = math.Exp((float64(score) - float64(scores[best])) / float64(temperature))
		sum += weights[k]
	}
	q = slices.Grow(q[:0], len(tokens))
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
	// Match the native draw: a shortfall in rounded mass falls back to the
	// original argmax; excess mass is clipped at one. Verification receives
	// the rounded probabilities without adjusting either interval.
	for _, candidate := range q {
		draw -= float64(candidate.Prob)
		if draw < 0 {
			token = candidate.Tok
			break
		}
	}
	return token, q, nil
}
