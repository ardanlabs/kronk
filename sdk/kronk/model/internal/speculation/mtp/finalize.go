package mtp

import (
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// FinalizePlan describes one accepted MTP verification prefix.
type FinalizePlan = speculation.FinalizePlan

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
