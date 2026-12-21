package dflash2

import (
	"errors"
	"slices"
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
	return input.synchronize(input.capture(), nil, input.Resources.inject)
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

// Each sequence contributes at most one prefix. Compact valid prefixes in the
// borrowed mapping so a bad or idle slot cannot prevent its peers batching.
func (input SyncInput) synchronize(captureErr error, timings []Timings, inject func([]SequenceInput) error) []SyncResult {
	r := input.Resources
	var results []SyncResult
	fail := func(seq SequenceInput, err error) {
		r.sequences[seq.Sequence].disabled = true
		results = append(results, SyncResult{Slot: seq.Slot, Sequence: seq.Sequence,
			Rows: len(seq.Rows), NextPosition: r.NextPosition(seq.Sequence), Err: err})
	}
	ready := input.Sequences[:0]
	for _, seq := range input.Sequences {
		if r.sequences[seq.Sequence].disabled || len(seq.Rows) == 0 && seq.RowError == nil {
			continue
		}
		err := errors.Join(captureErr, seq.RowError)
		if err == nil {
			err = r.validateRows(seq.Sequence, seq.Rows)
		}
		if err != nil {
			fail(seq, err)
			continue
		}
		ready = append(ready, seq)
	}
	for len(ready) > 0 {
		// Keep accepted blocks intact. Only a long prefill needs splitting.
		n, rows := 1, len(ready[0].Rows)
		for n < len(ready) && rows+len(ready[n].Rows) <= r.chunk {
			rows += len(ready[n].Rows)
			n++
		}
		group := ready[:n]
		ready = ready[n:]
		started := time.Now()
		var err error
		if rows > r.chunk {
			seq := group[0]
			for chunk := range slices.Chunk(seq.Rows, r.chunk) {
				seq.Rows = chunk
				if err = inject([]SequenceInput{seq}); err != nil {
					break
				}
			}
		} else {
			err = inject(group)
		}
		elapsed := time.Since(started)
		for i, seq := range group {
			// A failed decode may have written any subset of the group. Never
			// retry it or certify a partial prefix for a later checkpoint.
			if err != nil {
				fail(seq, err)
				continue
			}
			r.sequences[seq.Sequence].next += llama.Pos(len(seq.Rows))
			if timings == nil {
				continue
			}
			t := &timings[seq.Slot]
			t.Injection += elapsed
			if n > 1 {
				t.BatchedInjections++
				t.BatchedInjectionRows += len(seq.Rows)
				// Only the first slot pays for the shared submission.
				if i > 0 {
					t.InjectionDecodesSaved++
				}
			}
		}
	}
	return results
}
