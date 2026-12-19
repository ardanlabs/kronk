package mtp

import (
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// FinalizePlan describes one accepted MTP verification prefix.
type FinalizePlan = speculation.FinalizePlan

type finalization struct {
	slot     int
	plan     FinalizePlan
	restored bool
	input    SyncInput
	result   SyncResult
	err      error
}

// mirrorPrefixes packs whole accepted prefixes into the draft context's batch.
// llama.cpp requires a uniform source for all hidden states in a submission.
func mirrorPrefixes(pending []finalization) {
	for len(pending) > 0 {
		p := &pending[0]
		if p.err != nil || p.input.RowCount == 0 {
			pending = pending[1:]
			continue
		}
		n, space := 0, p.input.ChunkSize
		device := p.input.ReadDeviceLastRow != nil
		for i := range pending {
			in := &pending[i].input
			if pending[i].err != nil || in.SharedKV || in.RowCount <= 0 || in.RowCount > space || (in.ReadDeviceLastRow != nil) != device {
				break
			}
			space -= in.RowCount
			n++
		}
		if n < 2 {
			p.result, p.err = Synchronize(p.input)
			pending = pending[1:]
			continue
		}
		mirrorBatch(pending[:n])
		pending = pending[n:]
	}
}

func mirrorBatch(group []finalization) {
	for i := range group {
		p := &group[i]
		hidden, err := p.input.shiftedRows()
		if err == nil {
			err = p.input.StageMirror(0, p.input.RowCount, hidden, i == 0)
		}
		if err != nil {
			// Nothing was submitted. Rebuild unaffected prefixes separately
			// rather than decoding a partially constructed batch.
			p.err = err
			for j := range group {
				if j != i {
					group[j].result, group[j].err = Synchronize(group[j].input)
				}
			}
			return
		}
		p.input.PendingHidden = hidden.pending
	}
	if err := group[0].input.DecodeMirror(); err != nil {
		// Any submitted sequence may have advanced. Never retry this batch.
		for i := range group {
			group[i].err = err
		}
		return
	}
	for i := range group {
		p := &group[i]
		p.result, p.err = p.input.continuation(p.input.PendingHidden)
		p.result.BatchedMirrorRows = p.input.RowCount
		if i > 0 {
			p.result.MirrorDecodesSaved = 1
		}
	}
}

// RollbackDraft removes tentative positions from independent draft KV. The
// first input used the real token and pending target state. Its single-row
// decode matches single-row replay, but batched replay can round differently.
func (s *SlotState) RollbackDraft(plan FinalizePlan, past llama.Pos, remove func(from, to llama.Pos) error) (llama.Pos, error) {
	base := past - llama.Pos(plan.Drafted)
	keepBase := !s.BatchedBase && plan.Accepted == 0 && base == s.TargetRange.BasePos && len(s.VerifyHidden) > 0
	keep := base
	if keepBase {
		keep++
	}
	if keep < past {
		if err := remove(keep, past); err != nil {
			return past, err
		}
	}
	if keepBase {
		// The target base row is the pending state for the replacement token.
		// Consume it now so finalization has no rows left to mirror.
		s.PendingHidden = append(s.PendingHidden[:0], s.VerifyHidden...)
		s.VerifyHidden = s.VerifyHidden[:0]
		s.ClearTargetRange()
		s.MirrorDecodesSkipped++
	}
	return keep, nil
}
