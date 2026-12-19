package model

import (
	"fmt"
	"slices"
	"time"

	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// residentRecovery depends on the live attention KV of exactly one slot.
// Only delivered tool calls and length stops transfer it to the resident.
type residentRecovery struct {
	position int
	target   imcCheckpoint
	draft    imcCheckpoint
	hidden   []float32
}

// nearReasoningEnd runs before charging the current token. A client may trim
// the last reasoning token when rendering a forced close. Leave room for a
// whole verification round plus that token, without changing draft length.
func (e *batchEngine) nearReasoningEnd(s *slot, content string) bool {
	if content == "</think>" {
		return true
	}
	if s.reasoning == nil || s.reasoning.marker != "</think>" {
		return false
	}
	margin := 2
	if d, ok := e.model.draft.(*mtpDrafter); ok {
		margin += d.c.nDraft
	}
	return s.reasoning.remaining == margin
}

// captureResidentRecovery runs after every slot has finished verification.
// Only the reconciled native boundary is reusable, even if a speculative
// round crossed the reasoning closer and accepted some tool tokens too.
func (e *batchEngine) captureResidentRecovery(s *slot) {
	m := e.model
	if !s.active || s.specPendingFinalize || s.specFinishPending || len(s.specDraftTokens) != 0 ||
		len(s.decodedTokens) <= s.nPrompt || llama.Pos(len(s.decodedTokens)) != s.nPast ||
		!e.tracksResidentText(s) || s.job.ctx.Err() != nil || s.suppressTools {
		return
	}
	tools, _ := s.job.d["tools"].([]D)
	d, ownKV := m.draft.(*mtpDrafter)
	if len(tools) == 0 || m.modelInfo.profile.Architecture != "qwen4exp" ||
		(m.draft != nil && !ownKV) || m.cfg.NGpuLayers() == -1 || devices.Backend() != "metal" {
		return
	}

	start := time.Now()
	cp := residentRecovery{position: int(s.nPast)}
	if err := e.snapshotResidentRecovery(s, d, &cp); err != nil {
		m.log(s.job.ctx, "imc", "status", "resident-recovery-skipped", "slot", s.id, "err", err)
		return
	}
	s.recovery = &cp
	m.log(s.job.ctx, "imc", "status", "resident-recovery-captured", "slot", s.id, "seq", s.seqID,
		"position", cp.position, "reasoning_tokens", s.reasonTokens, "prompt_tokens", s.nPrompt,
		"retained_bytes", imcSnapshotBytes(&cp.target, &cp.draft, cp.hidden), "elapsed", time.Since(start))
}

func (e *batchEngine) snapshotResidentRecovery(s *slot, d *mtpDrafter, cp *residentRecovery) error {
	m := e.model
	if err := m.waitForPendingDecode(); err != nil {
		return err
	}
	m.decodeMu.Lock()
	last, err := llama.MemorySeqPosMax(m.mem, s.seqID)
	if err == nil && d != nil && last == s.nPast-1 {
		last, err = llama.MemorySeqPosMax(d.c.mem, s.seqID)
	}
	m.decodeMu.Unlock()
	if err != nil {
		return err
	}
	if last != s.nPast-1 {
		return fmt.Errorf("resident recovery: last position %d, want %d", last, s.nPast-1)
	}
	if d != nil {
		hidden, ready := d.draftCheckpointState(s, s.nPast)
		if !ready {
			return fmt.Errorf("resident recovery: draft state unavailable at %d", s.nPast)
		}
		cp.hidden = slices.Clone(hidden)
	}

	// A fresh store allocates exactly the requested capacity. Reject oversized
	// native snapshots before allocation, including the paired hidden row.
	budget := (96 << 20) - cap(cp.hidden)*4
	if err := e.snapshotIMCPartial(s.job.ctx, m.lctx, s.seqID, &cp.target, budget); err != nil {
		return err
	}
	if d != nil {
		return e.snapshotIMCPartial(s.job.ctx, d.c.lctx, s.seqID, &cp.draft, budget-cp.target.Cap())
	}
	return nil
}

// restoreResidentRecovery holds decodeMu throughout. On any failure startSlot
// clears both sequences before attempting the unmodified session fallback.
func (e *batchEngine) restoreResidentRecovery(s *slot, cp *residentRecovery) error {
	m := e.model
	p := llama.Pos(cp.position)
	d, _ := m.draft.(*mtpDrafter)
	if d != nil {
		last, err := llama.MemorySeqPosMax(d.c.mem, s.seqID)
		if err != nil {
			return err
		}
		if last != s.resident.draftPosition-1 || s.resident.draftPosition != llama.Pos(len(s.resident.tokens)) {
			return fmt.Errorf("resident recovery: draft coverage ends at %d", last)
		}
	}
	if err := restorePartialLocked(s.job.ctx, m.lctx, m.mem, s.seqID, &cp.target, p); err != nil {
		return err
	}
	if d != nil {
		if err := restorePartialLocked(s.job.ctx, d.c.lctx, d.c.mem, s.seqID, &cp.draft, p); err != nil {
			return err
		}
		if !d.restoreDraftCheckpoint(s, p, cp.hidden) {
			return fmt.Errorf("resident recovery: invalid hidden row at %d", p)
		}
		s.draftResumeSource = "resident-recovery"
	}
	return nil
}
