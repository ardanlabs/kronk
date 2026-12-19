package mtp

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
)

// VerifyInput contains callbacks into target sampling and output processing.
type VerifyInput = speculation.MatchInput

// VerifyResult contains the accepted prefix and target bonus token.
type VerifyResult = speculation.MatchResult

// Verify uses MTP's target-sample matching policy. MTP has no draft distribution;
// each proposal must match the request sampler at the corresponding target row.
func Verify(input VerifyInput) VerifyResult {
	return speculation.VerifyMatches(input)
}

// CaptureVerifyRows preserves only the accepted contribution. A linked draft
// can replay directly from the target device until the next target decode.
func (s *SlotState) CaptureVerifyRows(resources *Resources, totalRows, accepted int, sharedKV, allowDevice bool) error {
	s.VerifyHidden = s.VerifyHidden[:0]
	count := 1 + accepted
	start := int(s.TargetRange.Start)
	if start < 0 || count > int(s.TargetRange.Count) || start+count > totalRows {
		return fmt.Errorf("verify-prenorm-capture: slot range [%d..%d) out of target batch (size %d)", start, start+count, totalRows)
	}
	start, count = s.verifyCopyRange(start, accepted, sharedKV, allowDevice && resources.DeviceRows())
	if count == 0 {
		return nil
	}

	need := count * resources.EmbeddingSize()
	rows := slices.Grow(s.VerifyHidden, need)[:need]
	copied, err := resources.CopyTargetHidden(totalRows, start, count, rows)
	if err != nil {
		return err
	}
	if !copied {
		return errors.New("verify-prenorm-capture: target pre-norm buffer is nil (SetEmbeddingsNextN may not be enabled)")
	}
	s.VerifyHidden = rows
	return nil
}

// verifyCopyRange excludes the sampled bonus, which has no decoded row yet.
func (s *SlotState) verifyCopyRange(start, accepted int, sharedKV, deviceReplay bool) (int, int) {
	switch {
	case sharedKV || (accepted == 0 && !s.BatchedBase):
		// A retained base needs its pending row now. Batched bases replay
		// even on first rejection, using the same row source as their peers.
		return start + accepted, 1
	case deviceReplay:
		// Device replay reads the pending row after the mirror completes.
		return start, 0
	default:
		return start, 1 + accepted
	}
}
