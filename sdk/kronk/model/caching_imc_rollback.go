package model

import (
	"context"
	"fmt"
	"math"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// llamaStatePartialOnly omits ordinary attention KV, retaining recurrent state
// or sliding-window KV that cannot be recovered by truncating positions alone.
const llamaStatePartialOnly uint32 = 1

// imcRollbackEligible deliberately names the validated architecture families.
// Media, non-MTP sidecars, and other architectures require separate proof
// before sharing this checkpoint/recovery contract.
func (m *Model) imcRollbackEligible() bool {
	if m.modelInfo.profile.NoPersistentCache {
		return false
	}
	if m.draft != nil {
		if _, ok := m.draft.(mtpBackendDrafter); !ok {
			return false
		}
	}
	switch m.modelInfo.profile.Architecture {
	case "nemochonk":
		_, companion := m.draft.(*separateMTPDrafter)
		return m.draft == nil || companion
	case "qwen35", "qwen35moe", "qwen4exp", "gemma4", "nemotron_h_moe":
		return true
	default:
		return false
	}
}

// imcRollbackMatch must be called under cacheMu, on the batch loop or for an
// unreserved session. A partial state is useful only alongside its published
// full snapshot and an exactly matching token prefix.
func (m *Model) imcRollbackMatch(s *imcSession, target []llama.Token) int {
	p := s.rollbackPosition
	if !m.imcRollbackEligible() || s.replacing || s.cache.hasMedia ||
		p <= 0 || p < m.cfg.CacheMinTokens() || p >= len(s.cache.cachedTokens) ||
		s.prefixLen != len(s.cache.cachedTokens) ||
		s.cache.totalTokensCached != len(s.cache.cachedTokens) ||
		s.kvState == nil || s.kvState.Len() == 0 || s.rollbackState.Len() == 0 ||
		!tokensHavePrefix(target, s.cache.cachedTokens[:p]) {
		return 0
	}
	if m.draft != nil && len(s.rollbackPendingH) == 0 {
		return 0
	}
	if _, ok := m.draft.(draftKVExternalizer); ok {
		if s.draftKVState == nil || s.draftKVState.Len() == 0 ||
			len(s.pendingH) == 0 || s.rollbackDraftState.Len() == 0 {
			return 0
		}
	}
	return p
}

// imcRollbackBoundary retains one earlier checkpoint, with up to 512 trailing
// tokens available for changed questions. An append retains the old checkpoint
// unless it can capture a newer one during this preparation.
func (m *Model) imcRollbackBoundary(s *slot) int {
	j := s.job
	if !m.imcRollbackEligible() || j.object != ObjectChatText || len(j.media) != 0 ||
		j.imcSession == nil || j.imcSessionMedia {
		return 0
	}
	boundary := j.imcNewTotalCached - min(512, j.imcNewTotalCached/2)
	if boundary < m.cfg.CacheMinTokens() || boundary <= int(s.imcPrep.cacheIdx) {
		return 0
	}
	return boundary
}

// imcStageRollback records the boundary whose partial state the job's
// preparation is about to overwrite (position 0) or has just captured. The
// session offers no rollback point from the first overwrite until
// imcPublishSession pairs the staged boundary with its full snapshot, so a
// preparation that never publishes cannot leave its state usable with another
// checkpoint. The job owns the session's reservation.
func (m *Model) imcStageRollback(job *chatJob, position int, hidden []float32) {
	session := job.imcSession
	m.cacheMu.Lock()
	session.rollbackPosition = 0
	session.rollbackPendingH = append(session.rollbackPendingH[:0], hidden...)
	m.cacheMu.Unlock()
	job.imcRollbackPosition = position
}

// snapshotIMCRollback runs only on the batch loop while the session is reserved.
// Its boundary is staged on the job and becomes visible only when the paired
// full snapshot is published.
func (e *batchEngine) snapshotIMCRollback(s *slot, position int) error {
	m := e.model
	if err := m.waitForPendingDecode(); err != nil {
		return err
	}
	session := s.job.imcSession
	m.imcStageRollback(s.job, 0, nil)
	var hidden []float32
	if d, ok := m.draft.(mtpBackendDrafter); ok {
		state, ready := d.draftCheckpointState(s, llama.Pos(position))
		if !ready {
			return nil
		}
		hidden = state
	}
	if err := e.snapshotIMCPartial(s.job.ctx, m.lctx, s.seqID, &session.rollbackState, math.MaxInt); err != nil {
		return err
	}
	if ext, ok := m.draft.(draftKVExternalizer); ok {
		if err := e.snapshotIMCPartial(s.job.ctx, ext.draftKVCtx(), s.seqID, &session.rollbackDraftState, math.MaxInt); err != nil {
			return fmt.Errorf("snapshot draft rollback: %w", err)
		}
	}
	m.imcStageRollback(s.job, position, hidden)
	m.log(s.job.ctx, "imc", "status", "rollback-checkpoint", "imc_cache_entry", session.id,
		"position", position, "partial_bytes", session.rollbackState.Len(),
		"draft_partial_bytes", session.rollbackDraftState.Len(), "state_values", len(hidden))
	return nil
}

// snapshotIMCPartial retains only native state that suffix removal cannot recover.
// Both target and independent MTP contexts use the same native format.
func (e *batchEngine) snapshotIMCPartial(ctx context.Context, lctx llama.Context, seqID llama.SeqId, store *imcCheckpoint, limit int) error {
	m := e.model
	m.decodeMu.Lock()
	if err := llama.Synchronize(lctx); err != nil {
		m.decodeMu.Unlock()
		return fmt.Errorf("synchronize rollback checkpoint: %w", err)
	}
	size := llama.StateSeqGetSizeExt(lctx, seqID, llamaStatePartialOnly)
	m.decodeMu.Unlock()
	if limit < 0 || size > uint64(limit) {
		return fmt.Errorf("partial checkpoint requires %d bytes, budget %d", size, limit)
	}
	buf, err := prepareSessionSnapshot(ctx, store, size)
	if err != nil {
		return err
	}
	m.decodeMu.Lock()
	n := llama.StateSeqGetDataExt(lctx, buf, seqID, llamaStatePartialOnly)
	m.decodeMu.Unlock()
	if n == 0 || n != size {
		return fmt.Errorf("extract rollback checkpoint: got %d bytes, want non-zero %d", n, size)
	}
	return store.Commit(ctx, int(n))
}

// restoreIMCRollback modifies only the request's sequence. The caller has
// already restored ordinary KV from the source's full snapshot and holds its
// borrow guard; neither source checkpoint is mutated, even on failure.
func (e *batchEngine) restoreIMCRollback(ctx context.Context, s *slot, source *imcSession, position int) error {
	return e.restoreIMCPartial(ctx, e.model.lctx, e.model.mem, s.seqID, &source.rollbackState, llama.Pos(position))
}

// restoreIMCPartial overlays the earlier partial state on the latest full KV,
// truncates the request's sequence, and verifies its exact continuation position.
func (e *batchEngine) restoreIMCPartial(ctx context.Context, lctx llama.Context, mem llama.Memory, seqID llama.SeqId, store *imcCheckpoint, position llama.Pos) error {
	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()
	return restorePartialLocked(ctx, lctx, mem, seqID, store, position)
}

// restorePartialLocked requires matching attention KV and decodeMu held.
func restorePartialLocked(ctx context.Context, lctx llama.Context, mem llama.Memory, seqID llama.SeqId, store *imcCheckpoint, position llama.Pos) error {
	data, err := store.Bytes(ctx)
	if err != nil {
		return err
	}
	n := llama.StateSeqSetDataExt(lctx, data, seqID, llamaStatePartialOnly)
	if n != uint64(len(data)) {
		return fmt.Errorf("restore rollback checkpoint: read %d of %d bytes", n, len(data))
	}
	removed, err := llama.MemorySeqRm(mem, seqID, position, -1)
	if err != nil {
		return fmt.Errorf("truncate rollback sequence: %w", err)
	}
	if !removed {
		return fmt.Errorf("truncate rollback sequence: boundary %d rejected", position)
	}
	last, err := llama.MemorySeqPosMax(mem, seqID)
	if err != nil {
		return fmt.Errorf("verify rollback sequence: %w", err)
	}
	if last != position-1 {
		return fmt.Errorf("verify rollback sequence: last position %d, want %d", last, position-1)
	}
	return nil
}

// rollbackBytes counts retained capacity, including the earlier MTP hidden row.
func (s *imcSession) rollbackBytes() int {
	return s.rollbackState.Cap() + s.rollbackDraftState.Cap() + cap(s.rollbackPendingH)*4
}
