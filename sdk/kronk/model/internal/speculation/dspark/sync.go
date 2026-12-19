package dspark

import (
	"slices"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// SyncInput borrows the completed target batch's row mapping and resource owner.
// The host keeps target outputs and mappings valid until all slots finish injection.
type SyncInput struct {
	Resources *Resources
	RowCount  int
	Sequences []SequenceInput
}

// SequenceInput describes one active slot's actual contribution to the batch.
// RowError reports a mapping, validation, or injection failure.
type SequenceInput struct {
	Slot     int
	Sequence llama.SeqId
	Rows     []FeatureRow
	RowError error
	batched  bool
}

// SyncResult describes the failed handoff that disabled drafting for a sequence.
type SyncResult struct {
	Slot         int
	Sequence     llama.SeqId
	Rows         int
	NextPosition llama.Pos
	Err          error
}

func (c *Controller) syncSequences(phase string, r *Resources, inputs []SequenceInput, captureErr error) {
	if len(inputs) == 0 {
		return
	}
	if captureErr == nil {
		r.Synchronize(inputs)
	}
	for _, seq := range inputs {
		s := &r.sequences[seq.Sequence]
		if s.disabled || len(seq.Rows) == 0 && seq.RowError == nil {
			continue
		}
		err := captureErr
		if err == nil {
			err = seq.RowError
		}
		if err == nil {
			if seq.batched {
				c.batched[seq.Slot].groups++
				c.batched[seq.Slot].rows += len(seq.Rows)
			}
			continue
		}
		s.disabled = true
		if c.reasons[seq.Slot] == "" {
			c.reasons[seq.Slot] = "accepted-prefix-unavailable"
		}
		c.host.LogDSparkSync(phase, SyncResult{Slot: seq.Slot, Sequence: seq.Sequence,
			Rows: len(seq.Rows), NextPosition: s.next, Err: err})
	}
}

// Synchronize injects one accepted prefix per sequence. RowError identifies
// every prefix affected by a failed submission; never replay partially written KV.
func (r *Resources) Synchronize(inputs []SequenceInput) {
	r.synchronize(inputs, r.inject)
}

func (r *Resources) synchronize(inputs []SequenceInput, inject func([]SequenceInput) ([]float32, error)) {
	limit := min(r.nBatch, r.nUBatch)
	for len(inputs) > 0 {
		// Keep complete prefixes together. Invalid mappings never enter a
		// native submission and cannot disable a healthy peer.
		n, count := 0, 0
		for i := range inputs {
			seq := &inputs[i]
			seq.batched = false
			if seq.RowError != nil || len(seq.Rows) == 0 {
				break
			}
			if count+len(seq.Rows) > limit && n > 0 {
				break
			}
			seq.RowError = r.validateRows(seq.Sequence, seq.Rows)
			if seq.RowError != nil || r.sequences[seq.Sequence].disabled {
				break
			}
			count += len(seq.Rows)
			n++
		}
		if n == 0 {
			inputs = inputs[1:]
			continue
		}
		group := inputs[:n]
		inputs = inputs[n:]
		// Only an individual long prefill can exceed the physical batch.
		// Publish its checkpoint only after the last chunk succeeds.
		if count > limit {
			seq := group[0]
			for rows := range slices.Chunk(seq.Rows, limit) {
				seq.Rows = rows
				states, err := inject([]SequenceInput{seq})
				if err != nil {
					group[0].RowError = err
					break
				}
				count -= len(rows)
				if count == 0 {
					r.sequences[seq.Sequence].store(rows[len(rows)-1].Position, states[len(states)-r.width:])
				}
			}
			continue
		}
		states, err := inject(group)
		if err != nil {
			for i := range group {
				group[i].RowError = err
			}
			continue
		}
		end := 0
		for i, seq := range group {
			group[i].batched = len(group) > 1
			end += len(seq.Rows) * r.width
			last := seq.Rows[len(seq.Rows)-1]
			r.sequences[seq.Sequence].store(last.Position, states[end-r.width:end])
		}
	}
}
