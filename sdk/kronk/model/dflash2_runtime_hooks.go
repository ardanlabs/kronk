package model

import (
	"fmt"
	"slices"

	dflash2engine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dflash2"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// DFlash2GenerationInput adapts slot limits without interpreting selector rows.
func (e *batchEngine) DFlash2GenerationInput(slotID int) dflash2engine.GenerationInput {
	s := e.slots[slotID]
	d := e.model.draft.(*dflash2Drafter)
	return dflash2engine.GenerationInput{
		Temperature: s.job.params.Temperature, SamplingCompatible: independentDraftSamplingSupported(s.job.params),
		HasMedia: len(s.job.media) > 0 || s.job.imcSessionMedia,
		MaxDraft: e.maxDraftForSlot(s, d.c.nDraft),
		Generate: func(count int) (dflash2engine.Proposal, error) {
			proposal, err := d.r.Generate(s.seqID, s.sampled, s.nPast, count, s.job.params.Temperature, s.specRNG.Float64)
			if err == nil {
				s.specDraftedTotal += len(proposal.Candidates)
			}
			return proposal, err
		},
	}
}

// WithDFlash2Target supplies stable target rows to the algorithm. Decode locking
// and slot-to-sequence adaptation remain owned by the batch engine.
func (e *batchEngine) WithDFlash2Target(consume func(dflash2engine.SyncInput)) {
	batch := e.decodedPrefill
	if batch == nil {
		e.model.decodeMu.Lock()
		defer e.model.decodeMu.Unlock()
		batch = e.batch
	}
	d := e.model.draft.(*dflash2Drafter)
	input := dflash2engine.SyncInput{Resources: d.r, RowCount: batch.len()}
	if e.decodedPrefill == nil {
		input.TargetDecode = e.targetDecode
	}
	for _, s := range e.slots {
		if !s.active || e.decodedPrefill == nil && e.speculation.DisableReason(s.id) != "" {
			continue
		}
		rows, err := dflash2FeatureRows(batch.entries, s.seqID)
		input.Sequences = append(input.Sequences, dflash2engine.SequenceInput{
			Slot: s.id, Sequence: s.seqID, Rows: rows, RowError: err,
		})
	}
	consume(input)
}

// LogDFlash2Sync reports the underlying failure without changing the request's fallback reason.
func (e *batchEngine) LogDFlash2Sync(phase string, result dflash2engine.SyncResult) {
	s := e.slots[result.Slot]
	e.model.log(s.job.ctx, "draft-model-dflash2", "status", "feature-sync-disabled", "phase", phase,
		"slot", s.id, "seq", result.Sequence, "rows", result.Rows, "next_position", result.NextPosition,
		"reason", "accepted-prefix-unavailable", "err", result.Err)
}

func dflash2FeatureRows(entries []extendedBatchEntry, seq llama.SeqId) ([]dflash2engine.FeatureRow, error) {
	var rows []dflash2engine.FeatureRow
	for i, entry := range entries {
		if entry.sequenceID != seq && !slices.Contains(entry.extraSequenceIDs, seq) {
			continue
		}
		if !entry.hasToken || len(entry.embedding) != 0 || entry.positionCount != 1 {
			return nil, fmt.Errorf("DFlash2 supports only text rows with one position (row %d)", i)
		}
		rows = append(rows, dflash2engine.FeatureRow{Row: i, Sequence: seq, Position: entry.positions[0]})
	}
	return rows, nil
}

var _ dflash2engine.Host = (*batchEngine)(nil)
