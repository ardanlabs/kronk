package model

import (
	"context"
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// llamaStatePartialOnly omits ordinary attention KV, retaining recurrent state
// or sliding-window KV that cannot be recovered by truncating positions alone.
const llamaStatePartialOnly uint32 = 1

// imcRollbackEligible deliberately names the validated architecture families.
// Media, speculative sidecars, and other architectures require separate proof
// before sharing this checkpoint/recovery contract.
func (m *Model) imcRollbackEligible() bool {
	if m.draft != nil || m.modelInfo.profile.NoPersistentCache {
		return false
	}
	switch m.modelInfo.profile.Architecture {
	case "qwen35", "qwen35moe", "qwen4exp", "gemma4":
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
	return p
}

// imcRollbackBoundary retains one earlier checkpoint, with up to 512 trailing
// tokens available for changed questions. An append retains the old checkpoint
// unless it can capture a newer one during this preparation.
func (m *Model) imcRollbackBoundary(s *slot) int {
	j := s.job
	if !m.imcRollbackEligible() || j.object != ObjectChatText || len(j.media) != 0 ||
		j.imcSession == nil || j.imcSessionMedia || s.imcPrep.sessionUpdateDisabled {
		return 0
	}
	boundary := j.imcNewTotalCached - min(512, j.imcNewTotalCached/2)
	if boundary < m.cfg.CacheMinTokens() || boundary <= int(s.imcPrep.cacheIdx) {
		return 0
	}
	return boundary
}

// snapshotIMCRollback runs only on the batch loop while the session is reserved.
// Its prefix becomes visible only when the paired full snapshot is published.
func (e *batchEngine) snapshotIMCRollback(s *slot, position int) error {
	m := e.model
	if err := m.waitForPendingDecode(); err != nil {
		return err
	}
	session := s.job.imcSession
	m.cacheMu.Lock()
	session.rollbackPosition = 0
	m.cacheMu.Unlock()
	m.decodeMu.Lock()
	if err := llama.Synchronize(m.lctx); err != nil {
		m.decodeMu.Unlock()
		return fmt.Errorf("synchronize rollback checkpoint: %w", err)
	}
	size := llama.StateSeqGetSizeExt(m.lctx, s.seqID, llamaStatePartialOnly)
	m.decodeMu.Unlock()
	buf, err := prepareSessionSnapshot(s.job.ctx, &session.rollbackState, size)
	if err != nil {
		return err
	}
	m.decodeMu.Lock()
	n := llama.StateSeqGetDataExt(m.lctx, buf, s.seqID, llamaStatePartialOnly)
	m.decodeMu.Unlock()
	if n == 0 || n != size {
		return fmt.Errorf("extract rollback checkpoint: got %d bytes, want non-zero %d", n, size)
	}
	if err := session.rollbackState.Commit(s.job.ctx, int(n)); err != nil {
		return err
	}
	m.cacheMu.Lock()
	session.rollbackPosition = position
	m.cacheMu.Unlock()
	m.log(s.job.ctx, "imc", "status", "rollback-checkpoint", "imc_cache_entry", session.id,
		"position", position, "partial_bytes", n)
	return nil
}

// restoreIMCRollback modifies only the request's sequence. The caller has
// already restored ordinary KV from the source's full snapshot and holds its
// borrow guard; neither source checkpoint is mutated, even on failure.
func (e *batchEngine) restoreIMCRollback(ctx context.Context, s *slot, source *imcSession, position int) error {
	data, err := source.rollbackState.Bytes(ctx)
	if err != nil {
		return err
	}
	m := e.model
	m.decodeMu.Lock()
	defer m.decodeMu.Unlock()
	n := llama.StateSeqSetDataExt(m.lctx, data, s.seqID, llamaStatePartialOnly)
	if n != uint64(len(data)) {
		return fmt.Errorf("restore rollback checkpoint: read %d of %d bytes", n, len(data))
	}
	removed, err := llama.MemorySeqRm(m.mem, s.seqID, llama.Pos(position), -1)
	if err != nil {
		return fmt.Errorf("truncate rollback sequence: %w", err)
	}
	if !removed {
		return fmt.Errorf("truncate rollback sequence: boundary %d rejected", position)
	}
	last, err := llama.MemorySeqPosMax(m.mem, s.seqID)
	if err != nil {
		return fmt.Errorf("verify rollback sequence: %w", err)
	}
	if last != llama.Pos(position)-1 {
		return fmt.Errorf("verify rollback sequence: last position %d, want %d", last, position-1)
	}
	return nil
}
