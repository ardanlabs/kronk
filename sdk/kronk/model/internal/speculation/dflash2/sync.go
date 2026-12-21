package dflash2

import (
	"errors"
	"time"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// SyncInput borrows a completed target batch's mapping and resource owner.
type SyncInput struct {
	Resources    *Resources
	RowCount     int
	Sequences    []SequenceInput
	TargetDecode time.Duration
}

// SequenceInput describes one active slot's accepted contribution to the batch.
type SequenceInput struct {
	Slot     int
	Sequence llama.SeqId
	Rows     []FeatureRow
	RowError error
}

// SyncResult describes the failed handoff that disabled drafting for a sequence.
type SyncResult struct {
	Slot         int
	Sequence     llama.SeqId
	Rows         int
	NextPosition llama.Pos
	Err          error
}

// SynchronizeTarget captures target features once, then synchronizes accepted
// sequences. It returns only failures, disabling each affected sequence until Reset.
func SynchronizeTarget(input SyncInput) []SyncResult {
	if input.RowCount == 0 {
		return nil
	}
	return synchronizeCaptured(input, input.capture())
}

// An active slot may have no rows in this decode. Mapping failures still
// need reporting, but only usable contributions need native layer outputs.
func (input SyncInput) capture() error {
	r := input.Resources
	for _, seq := range input.Sequences {
		if len(seq.Rows) > 0 && seq.RowError == nil && !r.sequences[seq.Sequence].disabled {
			return r.Capture(input.RowCount)
		}
	}
	r.rows = 0
	return nil
}

func synchronizeCaptured(input SyncInput, captureErr error) []SyncResult {
	r := input.Resources
	var results []SyncResult
	for _, seq := range input.Sequences {
		if r.sequences[seq.Sequence].disabled || len(seq.Rows) == 0 && seq.RowError == nil {
			continue
		}
		err := errors.Join(captureErr, seq.RowError)
		if err == nil {
			err = r.Synchronize(seq.Rows)
		}
		if err == nil {
			continue
		}
		r.sequences[seq.Sequence].disabled = true
		results = append(results, SyncResult{Slot: seq.Slot, Sequence: seq.Sequence,
			Rows: len(seq.Rows), NextPosition: r.NextPosition(seq.Sequence), Err: err})
	}
	return results
}
