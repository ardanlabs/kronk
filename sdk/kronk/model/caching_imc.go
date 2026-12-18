package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/imc"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/otel"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.opentelemetry.io/otel/attribute"
)

// IMCSessionDetail is a scalar snapshot of one allocated IMC cache entry.
type IMCSessionDetail struct {
	ID             int
	State          IMCSessionState
	Context        int
	Allocated      int
	TotalAllocated int
	SnapshotBytes  int
	PeakContext    int
	Messages       int
	InputMessages  int
	InputTokens    int
	OutputTokens   int
	ContextWindow  int
	LastUsed       time.Time
	HasMedia       bool
}

// IMCSessions returns the current state of the model's allocated IMC cache
// entries. It does not retain history or expose the cached content.
func (m *Model) IMCSessions() []IMCSessionDetail {
	m.cacheMu.RLock()
	defer m.cacheMu.RUnlock()

	details := make([]IMCSessionDetail, 0, len(m.imcSessions))
	for _, session := range m.imcSessions {
		if session == nil {
			continue
		}

		cache := session.cache
		context := cache.totalTokensCached
		allocated := max(session.allocatedContext, context)
		peakContext := max(session.peakContext, session.highWaterContext, allocated)

		state := IMCSessionStateEmpty
		switch {
		case session.reserved:
			state = IMCSessionStateActive
		case context > 0:
			state = IMCSessionStateIdle
		}

		details = append(details, IMCSessionDetail{
			ID:             session.id,
			State:          state,
			Context:        context,
			Allocated:      allocated,
			TotalAllocated: peakContext,
			SnapshotBytes:  session.snapshotBytes,
			PeakContext:    peakContext,
			Messages:       cache.cachedMsgCount,
			InputMessages:  session.inputMessages,
			InputTokens:    session.inputTokens,
			OutputTokens:   session.outputTokens,
			ContextWindow:  m.cfg.ContextWindow(),
			LastUsed:       session.lastUsed,
			HasMedia:       cache.hasMedia,
		})
	}

	return details
}

func imcSnapshotBytes(targetStore, draftStore *imcCheckpoint, pendingH []float32) int {
	bytes := cap(pendingH) * 4
	if targetStore != nil {
		bytes += targetStore.Cap()
	}
	if draftStore != nil {
		bytes += draftStore.Cap()
	}

	return bytes
}

func prepareSessionSnapshot(ctx context.Context, store *imcCheckpoint, size uint64) ([]byte, error) {
	n := int(size)
	if n < 0 || uint64(n) != size {
		return nil, fmt.Errorf("snapshot size %d exceeds platform limit", size)
	}

	return store.Prepare(ctx, n)
}

func (m *Model) imcBeginRequestUsage(session *imcSession) uint64 {
	if session == nil {
		return 0
	}

	m.cacheMu.Lock()
	session.usageVersion++
	session.completedHistory = nil
	version := session.usageVersion
	m.cacheMu.Unlock()

	return version
}

func (m *Model) imcRecordRequestUsage(session *imcSession, version uint64, inputMessages, inputTokens, outputTokens, context int) {
	if session == nil {
		return
	}

	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	session.peakContext = max(session.peakContext, context, inputTokens+outputTokens)
	if version == 0 || session.usageVersion != version {
		return
	}
	session.inputMessages = inputMessages
	session.inputTokens = inputTokens
	session.outputTokens = outputTokens
}

// prepareIMCCompletedHistory consumes the job-owned request and detaches the
// finalized assistant message before response delivery exposes it to the caller.
// The history includes output, but never changes the checkpoint's token prefix.
func prepareIMCCompletedHistory(request D, message ResponseMessage) (D, error) {
	if request == nil {
		return nil, nil
	}

	data, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode completed assistant message: %w", err)
	}
	var assistant map[string]any
	if err := json.Unmarshal(data, &assistant); err != nil {
		return nil, fmt.Errorf("decode completed assistant message: %w", err)
	}

	messages := request["messages"].([]D)
	request["messages"] = append(messages, MapToModelD(assistant))
	return request, nil
}

func (m *Model) imcRecordCompletedHistory(session *imcSession, version uint64, history D) {
	if session == nil || history == nil {
		return
	}

	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	// A newer request can already own this resident, or a failed snapshot may
	// have invalidated its prefix. Never attach an old response to either state.
	if version == 0 || session.usageVersion != version || session.cache.totalTokensCached == 0 {
		return
	}
	session.completedHistory = history
}

// decodeTokensIntoCache decodes tokens into a cache sequence starting at startPos.
// Unlike addTokensToCache, this does NOT clear the sequence first — the caller
// is responsible for clearing if needed (e.g., rebuild from scratch).
func (m *Model) decodeTokensIntoCache(ctx context.Context, tokens []llama.Token, seqID llama.SeqId, startPos int, afterDecode func(*extendedBatch) error) error {
	ctx, decodeSpan := otel.AddSpan(ctx, "cache-decode",
		attribute.Int("tokens", len(tokens)),
	)
	defer decodeSpan.End()

	nBatch := int(m.ctxParams.NBatch)
	nTokens := len(tokens)

	if nBatch <= 0 {
		nBatch = m.cfg.EffectiveNBatch()
	}

	m.log(ctx, "cache", "status", "decoding tokens into cache", "seq", seqID, "tokens", nTokens, "start_pos", startPos, "nbatch", nBatch)

	m.decodeMu.Lock()
	defer m.decodeMu.Unlock()

	batch, err := newExtendedBatchCapacity(m.lctx, min(nBatch, nTokens))
	if err != nil {
		return fmt.Errorf("imc: create replay batch: %w", err)
	}
	defer batch.free()

	seqIDs := []llama.SeqId{seqID}

	for i := 0; i < nTokens; i += nBatch {
		batch.clear()

		end := min(i+nBatch, nTokens)

		for j := i; j < end; j++ {
			pos := llama.Pos(startPos + j)
			if _, err := batch.addToken(tokens[j], pos, seqIDs, extendedBatchOutputNone); err != nil {
				return fmt.Errorf("imc: add extension token at pos %d: %w", pos, err)
			}
		}

		m.pendingDecode = true
		ret, err := batch.process(llama.ProcessTypeDecode)
		if err != nil || ret != 0 || m.draft != nil {
			err = errors.Join(err, m.synchronizeDecode())
		}
		if err != nil || ret != 0 {
			return fmt.Errorf("imc: failed to decode extension tokens at pos %d: %w", startPos+i, decodeError(ret, err))
		}
		if afterDecode != nil {
			if err := afterDecode(batch); err != nil {
				return err
			}
		}
		// The engine may call this with just one chunk per iteration. Leave
		// output-free text in flight across calls, not only within this loop.
	}

	m.log(ctx, "cache", "status", "finished (decoding tokens into cache)", "seq", seqID, "tokens", nTokens, "nbatch", nBatch)

	return nil
}

func resetCurrentSessionMetadata(s *imcSession) {
	if s == nil {
		return
	}

	cache := s.cache
	*cache = imcPrefix{}
	s.rollbackPosition = 0
	s.updatePrefixHash()
	s.completedHistory = nil
	clear(s.rollbackPendingH[:cap(s.rollbackPendingH)])
	s.rollbackPendingH = s.rollbackPendingH[:0]
	clear(s.pendingH[:cap(s.pendingH)])
	s.pendingH = s.pendingH[:0]
	s.snapshotBytes = imcSnapshotBytes(s.kvState, s.draftKVState, s.pendingH) + s.rollbackBytes()
}

func resetSessionStores(ctx context.Context, s *imcSession) error {
	if s == nil {
		return nil
	}

	var errs []error
	if err := s.rollbackState.Reset(ctx); err != nil {
		errs = append(errs, fmt.Errorf("reset rollback store: %w", err))
	}
	if err := s.rollbackDraftState.Reset(ctx); err != nil {
		errs = append(errs, fmt.Errorf("reset draft rollback store: %w", err))
	}

	if s.kvState != nil {
		if err := s.kvState.Reset(ctx); err != nil {
			errs = append(errs, fmt.Errorf("reset target store: %w", err))
		}
	}

	if s.draftKVState != nil {
		if err := s.draftKVState.Reset(ctx); err != nil {
			errs = append(errs, fmt.Errorf("reset draft store: %w", err))
		}
	}

	return errors.Join(errs...)
}

// resetSessionForRequest is the only reset that may release oversized arrays.
// The planner owns the reservation and has not yet cleared the outgoing prefix.
func resetSessionForRequest(ctx context.Context, s *imcSession, incomingMessages int) error {
	if err := resetSessionStores(ctx, s); err != nil {
		return err
	}
	s.kvState.reuse(incomingMessages, s.cache.cachedMsgCount)
	s.draftKVState.reuse(incomingMessages, s.cache.cachedMsgCount)
	return nil
}

// resetSessionMetadata clears all metadata on an IMC session, returning it to
// an empty state. The session's pool index (id) is preserved; seqID is
// reset to imcSeqIDUnbound because a reset session is no longer bound
// to any execution slot's KV sequence. The caller must hold m.cacheMu
// (write lock).
func resetSessionMetadata(s *imcSession) {
	s.seqID = imcSeqIDUnbound
	s.usageVersion++
	resetCurrentSessionMetadata(s)
	s.inputMessages = 0
	s.inputTokens = 0
	s.outputTokens = 0
	s.samplingSeed = 0
	s.hasSamplingSeed = false
	s.stored = imc.Summary{}
	s.storageConflict = false
	s.lastUsed = time.Time{}
	s.reserved = false
}

// imcReleaseReservation clears a session's reserved flag.
// Safe to call even if the session wasn't reserved. sessionID is the
// session-pool index (imcSession.id), not an execution slot id; the
// negative-index guard catches stray callers that pass a slot id by
// mistake on jobs that never reserved an IMC session.
func (m *Model) imcReleaseReservation(sessionID int) {
	m.cacheMu.Lock()
	if sessionID >= 0 && sessionID < len(m.imcSessions) {
		m.imcSessions[sessionID].reserved = false
	}
	m.cacheMu.Unlock()
}

// imcInvalidateReservedSession removes corrupt Current state while retaining
// this request's reservation.
func (m *Model) imcInvalidateReservedSession(ctx context.Context, session *imcSession) error {
	if session == nil {
		return nil
	}

	resetErr := resetSessionStores(ctx, session)

	m.cacheMu.Lock()
	resetCurrentSessionMetadata(session)
	session.seqID = imcSeqIDUnbound
	session.reserved = true
	m.cacheMu.Unlock()

	return resetErr
}

// imcCommitSession updates a session's metadata after a successful cache
// build/extend/rebuild. The reserved flag is intentionally LEFT SET so that
// concurrent token-v2 planners continue to skip this session until the
// caller has also externalized the KV state (via StateSeqGetData) into
// session.kvState. Use imcPublishSession to clear reserved AFTER the snapshot
// has been committed; that pairing closes
// the publication race in which a reader would otherwise see fresh
// metadata (totalTokensCached etc.) but stale/empty kvState bytes and
// restore garbage into a new slot.
//
// When hasMedia is true, cachedTokens is cleared since token-level
// operations (prefix matching, speculative decoding) are not valid for
// media-cached sessions. mediaKVCounts records the KV positions consumed
// per media chunk for text-only extend math.
//
// The session parameter is the matched session (job.imcSession), not a
// slot-indexed lookup. With externalized KV, any slot can serve any session.
//
// renderInputHash is the imcRenderFingerprint of the inputs that produced
// the just-cached prefix; pass "" when no fingerprint was computed (the
// session simply will not qualify for the pure-hit snapshot-skip path).
func (m *Model) imcCommitSession(ctx context.Context, session *imcSession, hash string, totalCached int, cachedMsgCount int, cachedTokens []llama.Token, hasMedia bool, mediaKVCounts []int, renderInputHash string) {
	if session == nil {
		return
	}

	if hasMedia && session.draftKVState != nil {
		if err := session.draftKVState.Reset(ctx); err != nil {
			m.log(ctx, "imc", "status", "draft-store-reset-failed", "err", err)
		}
	}

	m.cacheMu.Lock()
	cache := session.cache
	// The old digest must not advertise the new metadata if startup aborts
	// before publishing the corresponding checkpoint. Slot-start readers may
	// inspect a reserved session on a subsequent batch iteration.
	session.prefixLen = 0
	session.prefixHash = [32]byte{}
	cache.cachedMsgsHash = hash
	cache.totalTokensCached = totalCached
	cache.cachedMsgCount = cachedMsgCount
	session.lastUsed = time.Now()
	cache.hasMedia = hasMedia
	cache.mediaKVCounts = mediaKVCounts
	cache.cachedRenderInputHash = renderInputHash
	cache.samplerPromptTokens = nil
	if !hasMedia {
		cache.useMRoPE = false
		cache.useNonCausal = false
		cache.mediaNativeChunks = nil
		cache.nextLogicalPos = 0
	}
	switch {
	case hasMedia:
		cache.cachedTokens = nil
		// Invalidate the previous draft snapshot. Admission snapshots the
		// newly synchronized draft prefix before publishing this build.
		clear(session.pendingH[:cap(session.pendingH)])
		session.pendingH = session.pendingH[:0]
	case len(cachedTokens) > 0:
		cache.cachedTokens = cachedTokens
	}
	m.cacheMu.Unlock()
}

// imcCommitMediaAdvance atomically swaps a fully staged target snapshot and
// its matching media-prefix metadata. The caller owns the returned old store
// and closes it after the swap. reserved remains set until the caller publishes
// or releases the reservation. draftSnapshotOK certifies that draftKVState and
// pendingH were just committed for the same logical prefix as staged.
func (m *Model) imcCommitMediaAdvance(ctx context.Context, session *imcSession, staged *imcCheckpoint, hash string, totalCached, cachedMsgCount, nextLogicalPos int, plan promptPlan, samplerPromptTokens []llama.Token, mediaKVCounts []int, mediaNativeChunks []imcMediaChunk, useMRoPE, useNonCausal bool, renderInputHash string, draftSnapshotOK bool) *imcCheckpoint {
	if session == nil || staged == nil {
		return nil
	}

	if !draftSnapshotOK && session.draftKVState != nil {
		if err := session.draftKVState.Reset(ctx); err != nil {
			m.log(ctx, "imc", "status", "draft-store-reset-failed", "err", err)
		}
	}

	m.cacheMu.Lock()
	oldStore := session.kvState
	session.kvState = staged
	cache := session.cache
	cache.cachedMsgsHash = hash
	cache.totalTokensCached = totalCached
	cache.nextLogicalPos = nextLogicalPos
	cache.cachedMsgCount = cachedMsgCount
	cache.hasMedia = true
	cache.promptPlan = plan
	cache.samplerPromptTokens = samplerPromptTokens
	cache.mediaKVCounts = mediaKVCounts
	cache.mediaNativeChunks = mediaNativeChunks
	cache.useMRoPE = useMRoPE
	cache.useNonCausal = useNonCausal
	cache.cachedRenderInputHash = renderInputHash
	session.lastUsed = time.Now()
	cache.cachedTokens = nil
	session.allocatedContext = max(session.allocatedContext, totalCached)
	session.highWaterContext = max(session.highWaterContext, totalCached)
	if !draftSnapshotOK {
		clear(session.pendingH[:cap(session.pendingH)])
		session.pendingH = session.pendingH[:0]
	}
	session.updatePrefixHash()
	session.kvState.observe(cachedMsgCount)
	if draftSnapshotOK {
		session.draftKVState.observe(cachedMsgCount)
	}
	session.snapshotBytes = imcSnapshotBytes(session.kvState, session.draftKVState, session.pendingH) + session.rollbackBytes()
	m.cacheMu.Unlock()

	return oldStore
}

// imcPublishSession completes the publication started by imcCommitSession.
// RAM-only sessions become visible to planners immediately. Persistence-enabled
// sessions retain the reservation through completion and Save so borrowed bytes
// cannot change underneath storage. Call this only after the RAM checkpoint and
// metadata have committed for the same prefix.
func (m *Model) imcPublishSession(session *imcSession) {
	if session == nil {
		return
	}

	m.cacheMu.Lock()
	session.updatePrefixHash()
	session.kvState.observe(session.cache.cachedMsgCount)
	session.draftKVState.observe(session.cache.cachedMsgCount)
	session.allocatedContext = max(session.allocatedContext, session.cache.totalTokensCached)
	session.snapshotBytes = imcSnapshotBytes(session.kvState, session.draftKVState, session.pendingH) + session.rollbackBytes()
	session.highWaterContext = max(session.highWaterContext, session.cache.totalTokensCached)
	session.reserved = m.imcStorageEnabled()
	m.cacheMu.Unlock()
}
