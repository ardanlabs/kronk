package model

import (
	"errors"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	mtpengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/mtp"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// MTPDisableReason exposes the selected request's MTP fallback status.
func (e *batchEngine) MTPDisableReason(slotID int) string {
	return e.slots[slotID].mtp.DisableReason
}

// MTPPrefillInput borrows the completed target rows under the decode lock.
// MTP owns synchronization policy; the engine preserves media positions and
// supplies either copied hidden values or a device row view.
func (e *batchEngine) MTPPrefillInput(slotID int, prefill speculation.Prefill) (mtpengine.SyncInput, error) {
	s := e.slots[slotID]
	if s.mtp.Disabled || prefill.Count == 0 {
		return mtpengine.SyncInput{}, nil
	}
	batch := e.decodedPrefill
	resources := mtpResources(e.model.draft)
	hidden := resources.TargetHidden(batch.len())
	start, end := int(prefill.Start), int(prefill.Start+prefill.Count)
	if hidden != nil {
		hidden = hidden[start*resources.EmbeddingSize() : end*resources.EmbeddingSize()]
	} else if !resources.DeviceRows() {
		return mtpengine.SyncInput{}, fmt.Errorf("target pre-norm rows unavailable for prefill [%d..%d)", start, end)
	}
	return e.mtpSyncInput(s, batch.entries[start:end], hidden, prefill.NextPosition, start)
}

func (e *batchEngine) TrackTargetRange(slotID int, targetRange speculation.TargetRange) {
	s := e.slots[slotID]
	s.mtp.TrackTargetRange(targetRange)
}

func (e *batchEngine) ResetTargetRange(slotID int) {
	s := e.slots[slotID]
	s.mtp.ClearTargetRange()
}

func (e *batchEngine) MTPSyncInput(slotID int, effectiveCount int) (mtpengine.SyncInput, error) {
	s := e.slots[slotID]
	if !s.mtp.HasTargetRows || s.mtp.Disabled {
		return mtpengine.SyncInput{}, nil
	}

	resources := mtpResources(e.model.draft)
	count := int(s.mtp.TargetRange.Count)
	if effectiveCount > 0 {
		count = effectiveCount
	}
	start := int(s.mtp.TargetRange.Start)
	totalRows := e.batch.len()
	if start < 0 || count <= 0 || start+count > totalRows {
		return mtpengine.SyncInput{}, fmt.Errorf("target rows unavailable for range [%d..%d)", start, start+count)
	}
	var hiddenRows []float32
	switch {
	case effectiveCount > 0:
		hiddenRows = s.mtp.VerifyHidden
	case !resources.DeviceRows():
		nEmbd := resources.EmbeddingSize()
		hidden := resources.TargetHidden(totalRows)
		if hidden == nil {
			return mtpengine.SyncInput{}, fmt.Errorf("target pre-norm rows unavailable for range [%d..%d)", start, start+count)
		}
		hiddenRows = hidden[start*nEmbd : (start+count)*nEmbd]
	}
	return e.mtpSyncInput(s, e.batch.entries[start:start+count], hiddenRows, s.mtp.TargetRange.BasePos+llama.Pos(count), start)
}

func (e *batchEngine) CommitMTPSync(slotID int, result mtpengine.SyncResult) {
	if !result.Active {
		return
	}
	s := e.slots[slotID]
	s.mtp.PendingHidden = result.PendingHidden
	s.draftNPast = result.Position
	s.mtp.BatchedMirrorRows += result.BatchedMirrorRows
	s.mtp.MirrorDecodesSaved += result.MirrorDecodesSaved
	s.mtp.VerifyHidden = s.mtp.VerifyHidden[:0]
	s.mtp.ClearTargetRange()
}

// mtpSyncInput is the common live-prefill/verification and cache-replay handoff.
// It borrows existing batch entries rather than rebuilding token-only rows.
// The caller must capture target hidden states before another target decode,
// and keep both buffers valid until synchronization completes.
func (e *batchEngine) mtpSyncInput(s *slot, rows []extendedBatchEntry, hiddenRows []float32, nextPosition llama.Pos, deviceRowStart int) (mtpengine.SyncInput, error) {
	draft := e.model.draft.core()
	resources := mtpResources(e.model.draft)
	nEmbd := resources.EmbeddingSize()
	input := mtpengine.SyncInput{
		RowCount:      len(rows),
		HiddenRows:    hiddenRows,
		PendingHidden: s.mtp.PendingHidden,
		NextPosition:  nextPosition,
		EmbeddingSize: nEmbd,
		ChunkSize:     resources.MirrorCapacity(),
		SharedKV:      mtpUsesSharedKV(e.model.draft),
	}
	if input.SharedKV {
		// Shared-KV handoff updates only the pending hidden state and logical
		// position. It must not write a replay batch through target aliases.
		return input, nil
	}

	device := resources.DeviceRows() && len(hiddenRows) == 0
	if device {
		input.ReadDeviceLastRow = func(out []float32) error {
			return resources.ReadLastRow(deviceRowStart+len(rows)-1, out)
		}
	}

	input.StageMirror = func(start, end int, shiftedHidden mtpengine.ShiftedRows, first bool) error {
		if len(s.seqIDs) == 0 {
			return errors.New("MTP replay: no sequence ID")
		}
		mirror := extendedBatch{native: resources.MirrorBatch}
		if first {
			if err := llama.BatchExtClear(mirror.native); err != nil {
				return fmt.Errorf("clearing MTP mirror batch: %w", err)
			}
		}
		for i, row := range rows[start:end] {
			// Projected input embeddings and MTP hidden states are separate
			// native inputs. Keep the former unshifted, including M-RoPE
			// coordinates; Synchronize shifts only the latter.
			if len(row.embedding) > 0 && row.embdWidth != int(llama.ModelNEmbdInp(draft.model)) {
				return fmt.Errorf("MTP media input width %d does not match draft width %d", row.embdWidth, llama.ModelNEmbdInp(draft.model))
			}
			row.sequenceID, row.extraSequenceIDs = s.seqIDs[0], s.seqIDs[1:]
			row.output = extendedBatchOutputNone
			idx, err := mirror.renderEntry(row)
			if err != nil {
				return fmt.Errorf("adding MTP mirror row: %w", err)
			}
			if err := resources.SetMirrorState(idx, shiftedHidden, start+i, s.seqID, deviceRowStart); err != nil {
				return err
			}
		}
		return nil
	}
	input.DecodeMirror = func() error {
		ret, err := resources.DecodeMirror()
		if err != nil || ret != 0 {
			e.model.log(s.job.ctx, "speculative", "status", "mtp-mirror-decode-error",
				"slot", s.id, "seq", s.seqID, "ret", ret, "err", err)
			return fmt.Errorf("decoding MTP mirror batch: %w", decodeError(ret, err))
		}
		return nil
	}
	return input, nil
}

// resetMTPMediaPrefix pairs a full target media rebuild with an empty draft
// prefix. The caller holds decodeMu; shared-KV memory is cleared only through
// the target, never through its draft alias.
func (e *batchEngine) resetMTPMediaPrefix(s *slot) error {
	if e.model.draft == nil || !e.model.draft.mtp() {
		return nil
	}
	if ext, ok := e.model.draft.(draftKVExternalizer); ok {
		if err := clearNativeSequence(ext.core().mem, s.seqID); err != nil {
			return fmt.Errorf("clearing MTP media prefix: %w", err)
		}
	}
	s.mtp.Reset()
	s.draftNPast = 0
	return nil
}

// MTPDraftInput reports whether generation needs a target row. Ordinary slots
// still reserve their base token even if they have no draft budget.
func (e *batchEngine) MTPDraftInput(slotID int) (mtpengine.DraftInput, bool) {
	s := e.slots[slotID]
	if !s.prefillDone || s.job.ctx.Err() != nil || int(s.nPast) >= e.model.cfg.ContextWindow() {
		return mtpengine.DraftInput{}, false
	}
	if !e.CanSpeculate(slotID) || len(s.mtp.PendingHidden) != mtpResources(e.model.draft).EmbeddingSize() {
		return mtpengine.DraftInput{}, true
	}
	return mtpengine.DraftInput{
		Token:      s.sampled,
		Position:   s.draftNPast,
		Hidden:     s.mtp.PendingHidden,
		SeqIDs:     s.seqIDs,
		Count:      e.maxDraftForSlot(s, e.model.draft.core().nDraft),
		Candidates: s.draftTokensBuf,
		Done:       s.job.ctx.Done(),
	}, true
}

// MTPDraftBatch exposes the remaining target space and the draft context.
func (e *batchEngine) MTPDraftBatch() mtpengine.DraftBatch {
	resources := mtpResources(e.model.draft)
	return mtpengine.DraftBatch{
		TargetSpace:   e.model.cfg.EffectiveNBatch() - e.batch.len(),
		FixedPosition: mtpUsesFixedDraftPosition(e.model.draft),
		Clear:         resources.ClearDraft,
		Add:           resources.AddDraft,
		Sample:        resources.SampleDraft,
		NextHidden:    resources.NextHidden,
		IsEOG: func(token llama.Token) bool {
			return llama.VocabIsEOG(e.model.vocab, token)
		},
		Decode: func() error {
			ret, err := resources.DecodeDraft()
			if err != nil || ret != 0 {
				return fmt.Errorf("MTP draft decode (ret %d): %w", ret, decodeError(ret, err))
			}
			return nil
		},
	}
}

func (e *batchEngine) CommitMTPDraft(slotID int, result mtpengine.DraftResult) {
	s := e.slots[slotID]
	s.draftTokensBuf = result.Candidates
	s.draftNPast = result.Position
	s.mtp.BatchedBase = result.BatchedTokens > 0
	s.mtp.BatchedTokens += result.BatchedTokens
	s.mtp.DecodesSaved += result.DecodesSaved
	s.specDraftedTotal += len(result.Candidates)
}

// HasTargetSnapshot reports whether rejecting a proposal requires target replay.
func (e *batchEngine) HasTargetSnapshot(slotID int) bool {
	return len(e.slots[slotID].specSnapshot) > 0
}

// CaptureMTPRows binds the verified prefix to the current batch's dense rows.
func (e *batchEngine) CaptureMTPRows(slotID int, allowDevice bool) error {
	s := e.slots[slotID]
	if !s.mtp.HasTargetRows || s.mtp.Disabled {
		return nil
	}
	return s.mtp.CaptureVerifyRows(mtpResources(e.model.draft), e.batch.len(), s.specPendingAccepted, mtpUsesSharedKV(e.model.draft), allowDevice)
}

func (e *batchEngine) RollbackMTPDraft(slotID int, plan mtpengine.FinalizePlan) error {
	s := e.slots[slotID]
	// A failed verification capture already cleared the entire draft sequence.
	if s.mtp.Disabled {
		return nil
	}
	ext, ownDraftKV := e.model.draft.(draftKVExternalizer)
	if !ownDraftKV {
		return nil
	}
	past, err := s.mtp.RollbackDraft(plan, s.draftNPast, func(from, to llama.Pos) error {
		removed, err := llama.MemorySeqRm(ext.core().mem, s.seqID, from, to)
		if err != nil {
			return fmt.Errorf("removing MTP draft positions: %w", err)
		}
		if !removed {
			return fmt.Errorf("removing MTP draft positions for seq %d", s.seqID)
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.draftNPast = past
	return nil
}

// DisableMTP discards independent draft state before target-only continuation.
func (e *batchEngine) DisableMTP(slotID int, reason, phase string, accepted int, cause error) error {
	s := e.slots[slotID]
	e.model.log(s.job.ctx, "speculative", "status", "mtp-disabled-"+reason, "slot", s.id, "seq", s.seqID,
		"phase", phase, "accepted", accepted, "err", cause)
	if _, ownDraftKV := e.model.draft.(draftKVExternalizer); ownDraftKV {
		draft := e.model.draft.core()
		removed, err := llama.MemorySeqRm(draft.mem, s.seqID, -1, -1)
		if err != nil {
			return fmt.Errorf("clearing inconsistent MTP draft sequence: %w", err)
		}
		if !removed {
			return fmt.Errorf("clearing inconsistent MTP draft sequence for seq %d", s.seqID)
		}
	}
	s.draftNPast = 0
	if len(s.draftCachedTokens) > 0 {
		s.draftCachedTokens = s.draftCachedTokens[:0]
	}
	s.mtp.Disable(reason)
	return nil
}
