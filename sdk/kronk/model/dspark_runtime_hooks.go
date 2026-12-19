package model

import (
	"fmt"

	dsparkengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dspark"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// WithDSparkTarget supplies a stable target batch to the internal controller.
// Slot bookkeeping and decode locking remain owned by the batch engine.
func (e *batchEngine) WithDSparkTarget(consume func(dsparkengine.SyncInput)) {
	batch := e.decodedPrefill
	if batch == nil {
		e.model.decodeMu.Lock()
		defer e.model.decodeMu.Unlock()
		batch = e.batch
	}
	d := e.model.draft.(*dsparkDrafter)
	// The controller consumes these mappings through finalization, before
	// the next target batch. Reuse each contribution's row capacity.
	if d.mapping == nil {
		d.mapping = make([]dsparkengine.SequenceInput, len(e.slots))
		d.active = make([]dsparkengine.SequenceInput, 0, len(e.slots))
	}
	d.active = d.active[:0]
	for _, s := range e.slots {
		seq := &d.mapping[s.seqID]
		*seq = dsparkengine.SequenceInput{Slot: -1, Sequence: s.seqID, Rows: seq.Rows[:0]}
		if s.active && dsparkengine.NeedsTargetRows(s.prefillDone, e.speculation.DisableReason(s.id)) {
			seq.Slot = s.id
		}
	}
	dsparkFeatureRows(d.mapping, batch.entries)
	for _, seq := range d.mapping {
		if len(seq.Rows) > 0 || seq.RowError != nil {
			d.active = append(d.active, seq)
		}
	}
	consume(dsparkengine.SyncInput{Resources: d.r, RowCount: batch.len(), Sequences: d.active})
}

// DSparkGenerationInput adapts request parameters and target capacity without
// interpreting DSpark's block or accepted-prefix policy.
func (e *batchEngine) DSparkGenerationInput(slotID int) dsparkengine.GenerationInput {
	s := e.slots[slotID]
	d := e.model.draft.(*dsparkDrafter)
	return dsparkengine.GenerationInput{
		Temperature:        s.job.params.Temperature,
		SamplingCompatible: independentDraftSamplingSupported(s.job.params),
		HasMedia:           len(s.job.media) > 0 || s.job.imcSessionMedia,
		MaxDraft:           e.maxDraftForSlot(s, d.c.nDraft),
		Generate: func(count int) (dsparkengine.Proposal, error) {
			proposal, err := d.r.Generate(s.seqID, s.sampled, s.nPast, count, s.job.params.Temperature, s.specRNG.Float32)
			if err == nil {
				s.specDraftedTotal += len(proposal.Candidates)
			}
			return proposal, err
		},
	}
}

// LogDSparkSync reports the native cause even if the request already fell back.
func (e *batchEngine) LogDSparkSync(phase string, result dsparkengine.SyncResult) {
	s := e.slots[result.Slot]
	e.model.log(s.job.ctx, "draft-model-dspark", "status", "feature-sync-disabled", "phase", phase,
		"slot", s.id, "seq", result.Sequence, "rows", result.Rows, "next_position", result.NextPosition,
		"reason", "accepted-prefix-unavailable", "err", result.Err)
}

func dsparkFeatureRows(mapping []dsparkengine.SequenceInput, entries []extendedBatchEntry) {
	for i := range entries {
		entry := &entries[i]
		add := func(id llama.SeqId) {
			if id < 0 || int(id) >= len(mapping) {
				return
			}
			seq := &mapping[id]
			if seq.Slot < 0 || seq.RowError != nil {
				return
			}
			if !entry.hasToken || len(entry.embedding) != 0 || entry.positionCount != 1 {
				seq.Rows = seq.Rows[:0]
				seq.RowError = fmt.Errorf("DSpark supports only text rows with one position (row %d)", i)
				return
			}
			seq.Rows = append(seq.Rows, dsparkengine.FeatureRow{Row: i, Sequence: id, Position: entry.positions[0]})
		}
		add(entry.sequenceID)
		for _, id := range entry.extraSequenceIDs {
			add(id)
		}
	}
}

var _ dsparkengine.Host = (*batchEngine)(nil)
