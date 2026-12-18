package model

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/otel"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
	"go.opentelemetry.io/otel/attribute"
)

// imcPreparation is the slot-owned continuation for an IMC build or
// extension. position advances only after both target and MTP draft state have
// decoded successfully.
type imcPreparation struct {
	cacheIdx   llama.Pos
	resident   bool // Execution resumed from the verified live sequence.
	baseTokens int
	tokens     []llama.Token // Execution suffix, independent of the planner's fallback extension.
	nextToken  int
	position   int
	media      *imcMediaPreparation
}

// queueIMCMediaPreparation leaves all target prefill to subsequent preparation
// turns. Text-only media-anchor advances use the existing text continuation.
func (e *batchEngine) queueIMCMediaPreparation(s *slot, cacheIdx llama.Pos) error {
	job := s.job
	prep := imcPreparation{cacheIdx: cacheIdx, position: int(cacheIdx)}
	s.imcPrep = &prep
	if !job.imcMediaBuild && !job.imcMediaAppend {
		prep.tokens = job.imcNewCacheTokens
		job.imcMediaNativeChunks = job.imcSession.cache.mediaNativeChunks
		if len(job.imcMediaNativeChunks) > 0 {
			// Stage the text extension with the snapshot without changing the
			// published prefix. Separate text chunks also match a coalesced
			// native text chunk on the next media append. Leave missing native
			// metadata absent so that append still takes the rebuild path.
			job.imcMediaNativeChunks = append(slices.Clone(job.imcMediaNativeChunks), imcMediaChunk{
				kind:   imcMediaChunkText,
				tokens: slices.Clone(job.imcNewCacheTokens),
			})
		}
		return nil
	}

	var prefix []imcMediaChunk
	if job.imcSystemCache != nil {
		prefix = []imcMediaChunk{{kind: imcMediaChunkText, tokens: slices.Clone(job.imcSystemCache.cachedTokens)}}
		prep.baseTokens = int(cacheIdx)
	} else if !job.imcMediaBuild {
		prep.baseTokens = job.imcExpectedTokens
		prefix = job.imcSession.cache.mediaNativeChunks
		if !job.imcSession.cache.hasMedia {
			prefix = []imcMediaChunk{{kind: imcMediaChunkText, tokens: slices.Clone(job.imcSession.cache.cachedTokens)}}
		}
	}
	if job.imcSystemCache == nil && (job.imcMediaBuild || (!job.imcSession.cache.hasMedia && mtmd.DecodeUseNonCausal(s.mtmdCtx, 0))) {
		if err := e.resetIMCMediaPreparation(s); err != nil {
			return err
		}
		prefix = nil
	}
	media := s.mediaSetup.media
	s.mediaSetup.media = nil
	media.prefixCursor = imcMediaPrefixCursor{chunks: prefix}
	media.position = prep.position
	media.systemBoundaryTokens = job.imcSystemBoundaryTokens
	prep.media = media
	s.mediaPrefilling = true
	e.model.log(job.ctx, "start-slot", "status", "imc-media-preparation-queued",
		"iteration", e.batchIteration, "slot", s.id, "seq", s.seqID,
		"build", job.imcMediaBuild, "append", job.imcMediaAppend,
		"total_chunks", mtmd.InputChunksSize(media.inputChunks), "total_tokens", media.totalPhysicalTokens,
		"start_logical_position", prep.position,
		"prefill_batch_size", e.model.cfg.PrefillBatchSize(),
		"nbatch", e.model.cfg.EffectiveNBatch(), "nubatch", e.model.cfg.EffectiveNUBatch())
	return nil
}

func (e *batchEngine) resetIMCMediaPreparation(s *slot) error {
	s.resetIMCMediaReuse()
	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()
	if err := clearNativeSequence(e.model.mem, s.seqID); err != nil {
		return fmt.Errorf("clear IMC media sequence: %w", err)
	}
	return e.resetMTPMediaPrefix(s)
}

// A full replay abandons the planned prefix, not the staged advance's
// obligation to preserve the original checkpoint until publication.
func (s *slot) resetIMCMediaReuse() {
	s.imcPrep.cacheIdx = 0
	s.imcPrep.baseTokens = 0
	s.imcPrep.position = 0
	s.nPast = 0
	s.reusedPromptTokens = 0
	s.imcReuseSource = ""
	s.job.imcPhysicalCached = 0
	s.job.imcMatchKind = "rebuild"
}

func (e *batchEngine) hasIMCPreparation() bool {
	for _, s := range e.slots {
		if s.active && s.imcPrep != nil {
			return true
		}
	}

	return false
}

func (e *batchEngine) nextIMCPreparationSlot() (*slot, int) {
	for offset := range e.slots {
		idx := (e.imcPrepNext + offset) % len(e.slots)
		s := e.slots[idx]
		if s.active && s.imcPrep != nil {
			return s, idx
		}
	}

	return nil, -1
}

func (e *batchEngine) imcPreparationSlotIDs() []int {
	var ids []int
	for _, s := range e.slots {
		if s.active && s.imcPrep != nil {
			ids = append(ids, s.id)
		}
	}

	return ids
}

// advanceIMCPreparation advances at most one preparing slot per batch-loop
// iteration. A selected slot retains ownership until its reusable state is
// fully prepared, then the cursor advances to the next slot.
func (e *batchEngine) advanceIMCPreparation(buf []byte) {
	selectorStart := e.imcPrepNext
	preparationSlots := e.imcPreparationSlotIDs()
	s, idx := e.nextIMCPreparationSlot()
	e.diagnosticIMCStart = selectorStart
	e.diagnosticIMCSelected = idx
	if s == nil {
		return
	}

	if err := s.job.ctx.Err(); err != nil {
		e.imcPrepNext = imcPreparationNext(idx, len(e.slots), true)
		e.diagnosticIMCSelected = -1
		e.finishSlot(s, err)
		return
	}

	e.imcPrepNext = idx
	e.advanceIMCPreparationSlot(s, selectorStart, idx, preparationSlots, buf)
	e.diagnosticIMCSelected = -1
}

func (e *batchEngine) advanceIMCPreparationSlot(s *slot, selectorStart, selectedIndex int, preparationSlots []int, buf []byte) {
	prep := s.imcPrep
	job := s.job
	if prep.media != nil {
		e.advanceIMCMediaPreparation(s, selectorStart, selectedIndex, preparationSlots, buf)
		return
	}

	s.recordPrefillSelection()
	decision := e.prefillDecision(s)
	decision.capAt(e.batch.capacity, "batch-capacity")
	boundary := job.imcSystemBoundaryTokens
	rollbackBoundary := e.model.imcRollbackBoundary(s)
	decision.capAtCheckpoints(prep.position, boundary, job.imcNewTotalCached, rollbackBoundary)

	end := min(prep.nextToken+decision.limit, len(prep.tokens))
	chunk := prep.tokens[prep.nextToken:end]
	e.publishDiagnostics(true)
	started := time.Now()
	// A resident at the stable boundary needs no decode.
	var err error
	if len(chunk) > 0 {
		err = e.decodeTokensIntoCache(s, chunk, prep.position)
	}
	if err != nil {
		e.imcPrepNext = imcPreparationNext(selectedIndex, len(e.slots), true)
		err = errors.Join(err, e.clearFailedIMCPreparation(s))
		e.finishSlot(s, fmt.Errorf("start-slot: imc decode: %w", err))
		return
	}

	elapsed := time.Since(started)
	metrics.AddPrefillTime(e.model.modelInfo.ID, "imc-decode", elapsed)
	prep.nextToken = end
	prep.position += len(chunk)
	prefillComplete := prep.nextToken >= len(prep.tokens)
	e.imcPrepNext = imcPreparationNext(selectedIndex, len(e.slots), prefillComplete)

	e.model.log(job.ctx, "start-slot", "status", "imc-preparation-chunk",
		"iteration", e.batchIteration, "slot", s.id, "seq", s.seqID, "id", job.id,
		"configured_chunk_limit", decision.configured, "effective_chunk_limit", decision.limit,
		"chunk_limit_reason", decision.reason, "available_slots", decision.available,
		"generating_slots", decision.generating, "preparing_slots", decision.preparing,
		"preparation_slots", fmt.Sprintf("%v", preparationSlots),
		"selector_start", selectorStart, "selector_selected", selectedIndex, "selector_next", e.imcPrepNext,
		"chunk_tokens", len(chunk),
		"prepared_tokens", prep.nextToken, "total_tokens", len(prep.tokens),
		"next_position", prep.position, "remaining_tokens", len(prep.tokens)-prep.nextToken,
		"elapsed", fmtDur(elapsed))

	if boundary > int(prep.cacheIdx) && boundary < job.imcNewTotalCached && prep.position == boundary {
		e.snapshotSystemCache(job.ctx, s, job, boundary)
	}

	if rollbackBoundary > 0 && prep.position == rollbackBoundary {
		if err := e.snapshotIMCRollback(s, rollbackBoundary); err != nil {
			e.imcPrepNext = imcPreparationNext(selectedIndex, len(e.slots), true)
			err = errors.Join(err, e.clearFailedIMCPreparation(s))
			e.finishSlot(s, fmt.Errorf("prepare IMC rollback: %w", err))
			return
		}
	}

	if prep.nextToken < len(prep.tokens) {
		return
	}

	job.imcPhysicalCached = job.imcNewTotalCached

	sessionWasCommitted := false
	switch {
	case job.imcMediaAnchorAdvance:
		job.imcNewLogicalPosition = prep.position
	case imcDeferredTokens > 0 && prep.resident && len(e.slots) == 1 &&
		job.imcRestorePosition > 0 && job.imcSystemCache == nil &&
		len(job.imcNewCacheTokens) <= imcDeferredTokens && e.canRewindResident() &&
		!e.model.imcRollbackEligible() && !e.model.imcStorageEnabled():
		// Release without committing metadata or bytes. If the live sequence
		// disappears, the next request restores the last complete checkpoint.
		job.releaseIMCReservation(e.model)
		e.model.log(job.ctx, "start-slot", "status", "imc-snapshot-deferred",
			"checkpoint", job.imcRestorePosition, "resident", prep.cacheIdx, "stable", prep.position)
	default:
		hasMedia := len(job.imcMediaKVCounts) > 0
		e.model.imcCommitSession(job.ctx, job.imcSession, job.imcNewMsgsHash, job.imcNewTotalCached,
			job.imcNewCachedMsgCount, job.imcNewCachedTokens, hasMedia, job.imcMediaKVCounts,
			job.imcExpectedRenderHash)
		e.model.cacheMu.Lock()
		job.imcSession.cache.promptPlan = job.imcPromptPlan
		e.model.cacheMu.Unlock()
		sessionWasCommitted = true
	}

	e.model.log(job.ctx, "start-slot", "status", "imc-cache-ready", "slot", s.id, "seq", s.seqID,
		"total_cached", job.imcNewTotalCached, "resumable", true, "session_committed", sessionWasCommitted)

	s.imcPrep = nil
	e.finishStartSlot(s, job, llama.Pos(prep.position), sessionWasCommitted, buf)
}

func (e *batchEngine) advanceIMCMediaPreparation(s *slot, selectorStart, selectedIndex int, preparationSlots []int, buf []byte) {
	prep := s.imcPrep
	p := prep.media
	job := s.job
	chunkIdx := p.chunkIdx
	chunkType := "complete"
	if chunkIdx < mtmd.InputChunksSize(p.inputChunks) {
		switch mtmd.InputChunkGetType(mtmd.InputChunksGet(p.inputChunks, chunkIdx)) {
		case mtmd.InputChunkTypeText:
			chunkType = "text"
		case mtmd.InputChunkTypeImage:
			chunkType = "image"
		case mtmd.InputChunkTypeAudio:
			chunkType = "audio"
		default:
			chunkType = "unknown"
		}
	}
	baseTokens := prep.baseTokens
	e.model.log(job.ctx, "start-slot", "status", "imc-media-preparation-start",
		"iteration", e.batchIteration, "slot", s.id, "seq", s.seqID,
		"chunk", chunkIdx, "chunk_type", chunkType,
		"prepared_tokens", baseTokens+p.physicalKVCells, "total_tokens", p.totalPhysicalTokens,
		"next_logical_position", p.position)
	e.publishDiagnostics(true)
	started := time.Now()
	complete, err := e.advanceIMCMediaChunk(p, s)
	elapsed := time.Since(started)
	metrics.AddPrefillTime(e.model.modelInfo.ID, "imc-decode", elapsed)
	if errors.Is(err, errIMCMediaNativePrefix) {
		// Reuse the tokenized native stream but replay from an empty target
		// and draft sequence. The old externalized anchor stays authoritative.
		e.model.log(job.ctx, "start-slot", "status", "imc-media-native-prefix-rebuild",
			"iteration", e.batchIteration, "slot", s.id, "seq", s.seqID,
			"chunk", chunkIdx, "elapsed", fmtDur(elapsed), "err", err)
		if err = e.resetIMCMediaPreparation(s); err == nil {
			*p = imcMediaPreparation{ctx: p.ctx, span: p.span, bitmaps: p.bitmaps,
				inputChunks: p.inputChunks, totalPhysicalTokens: p.totalPhysicalTokens}
			return
		}
	}
	if err != nil {
		e.model.log(job.ctx, "start-slot", "status", "imc-media-preparation-failed",
			"iteration", e.batchIteration, "slot", s.id, "seq", s.seqID,
			"chunk", chunkIdx, "chunk_type", chunkType, "elapsed", fmtDur(elapsed), "err", err)
		e.imcPrepNext = imcPreparationNext(selectedIndex, len(e.slots), true)
		err = errors.Join(err, e.clearFailedIMCPreparation(s))
		e.finishSlot(s, fmt.Errorf("prepare IMC media: %w", err))
		return
	}
	prep.position = p.position
	s.nPast = llama.Pos(p.position)
	if boundary := p.systemBoundaryTokens; boundary > 0 && p.position == boundary {
		// Validate the native stream as well as the logical plan before
		// publishing text-only state from the multimodal pipeline.
		if p.physicalKVCells == boundary && len(p.mediaKVCounts) == 0 && tokensHavePrefix(p.samplerPromptTokens, job.imcNewCachedTokens[:boundary]) {
			e.snapshotSystemCache(job.ctx, s, job, boundary)
		}
		p.systemBoundaryTokens = 0
	}
	e.model.log(job.ctx, "start-slot", "status", "imc-media-preparation-chunk",
		"iteration", e.batchIteration, "slot", s.id, "seq", s.seqID,
		"preparation_slots", fmt.Sprintf("%v", preparationSlots),
		"selector_start", selectorStart, "selector_selected", selectedIndex,
		"selector_next", imcPreparationNext(selectedIndex, len(e.slots), complete),
		"chunk", chunkIdx, "chunk_type", chunkType, "next_chunk", p.chunkIdx,
		"physical_kv_cells", p.physicalKVCells,
		"prepared_tokens", baseTokens+p.physicalKVCells, "total_tokens", p.totalPhysicalTokens,
		"remaining_tokens", max(p.totalPhysicalTokens-baseTokens-p.physicalKVCells, 0),
		"next_logical_position", p.position, "complete", complete, "elapsed", fmtDur(elapsed))
	if !complete {
		return
	}

	job.imcSessionUseMRoPE = mtmd.DecodeUseMRope(s.mtmdCtx)
	job.imcMediaSamplerTokens = p.samplerPromptTokens
	job.samplerPromptTokens = append(slices.Clone(p.samplerPromptTokens), job.tailTokens...)
	job.imcMediaNativeChunks = p.nativeChunks
	job.imcNewLogicalPosition = p.position
	job.imcNewTotalCached = baseTokens + p.physicalKVCells
	if job.imcMediaAnchorAdvance && prep.cacheIdx > 0 {
		job.imcMediaKVCounts = append(job.imcMediaKVCounts, p.mediaKVCounts...)
	} else {
		job.imcMediaKVCounts = p.mediaKVCounts
	}
	job.imcPhysicalCached = job.imcNewTotalCached
	sessionWasCommitted := false
	if job.imcMediaBuild {
		e.model.imcCommitSession(job.ctx, job.imcSession, job.imcNewMsgsHash, job.imcNewTotalCached,
			job.imcNewCachedMsgCount, nil, true, job.imcMediaKVCounts, job.imcExpectedRenderHash)
		e.model.cacheMu.Lock()
		job.imcSession.cache.promptPlan = job.imcPromptPlan
		job.imcSession.cache.samplerPromptTokens = slices.Clone(p.samplerPromptTokens)
		job.imcSession.cache.mediaNativeChunks = p.nativeChunks
		job.imcSession.cache.nextLogicalPos = p.position
		job.imcSession.cache.useMRoPE = job.imcSessionUseMRoPE
		job.imcSession.cache.useNonCausal = mtmd.DecodeUseNonCausal(s.mtmdCtx, 0)
		e.model.cacheMu.Unlock()
		sessionWasCommitted = true
	}
	e.model.log(job.ctx, "start-slot", "status", "imc-cache-ready",
		"iteration", e.batchIteration, "slot", s.id, "seq", s.seqID,
		"total_cached", job.imcNewTotalCached, "next_logical_position", p.position,
		"media", true, "resumable", true, "session_committed", sessionWasCommitted)
	p.free()
	s.imcPrep = nil
	s.mediaPrefilling = false
	e.imcPrepNext = imcPreparationNext(selectedIndex, len(e.slots), true)
	e.finishStartSlot(s, job, llama.Pos(prep.position), sessionWasCommitted, buf)
}

func imcPreparationNext(selected, slots int, complete bool) int {
	if complete {
		return (selected + 1) % slots
	}
	return selected
}

func (e *batchEngine) clearFailedIMCPreparation(s *slot) error {
	if err := e.model.waitForPendingDecode(); err != nil {
		return err
	}
	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()
	err := clearNativeSequence(e.model.mem, s.seqID)
	if e.model.draft != nil && e.model.draft.mtp() {
		if _, ownDraftKV := e.model.draft.(draftKVExternalizer); ownDraftKV {
			if draftErr := clearNativeSequence(e.model.draft.core().mem, s.seqID); draftErr != nil {
				err = errors.Join(err, fmt.Errorf("clear IMC draft: %w", draftErr))
			}
		}
		s.draftNPast = 0
		s.mtp.PendingHidden = s.mtp.PendingHidden[:0]
	}
	return err
}

// Both target and draft must reach the exact checkpoint position together.
func (d *prefillDecision) capAtCheckpoints(position, system, final, rollback int) {
	if system > position && system < final {
		d.capAt(system-position, "system-boundary")
	}
	if rollback > position {
		d.capAt(rollback-position, "rollback-boundary")
	}
}

// decodeTokensIntoCache submits one bounded preparation chunk. Admission runs
// before shared rows are staged, so the engine can reuse its own batches.
func (e *batchEngine) decodeTokensIntoCache(s *slot, tokens []llama.Token, start int) error {
	ctx, span := otel.AddSpan(s.job.ctx, "cache-decode", attribute.Int("tokens", len(tokens)))
	defer span.End()
	m := e.model
	m.log(ctx, "cache", "status", "decoding tokens into cache", "seq", s.seqID, "tokens", len(tokens), "start_pos", start, "nbatch", e.batch.capacity)

	var err error
	if m.draft != nil || (s.job.imcMediaAnchorAdvance && s.job.imcSessionUseMRoPE) {
		err = e.decodeIMCExtendedText(s, tokens, start)
	} else {
		err = e.decodeIMCPlainText(s, tokens, start)
	}
	if err != nil {
		return fmt.Errorf("imc: failed to decode extension tokens at pos %d: %w", start, err)
	}
	m.log(ctx, "cache", "status", "finished (decoding tokens into cache)", "seq", s.seqID, "tokens", len(tokens), "nbatch", e.batch.capacity)
	return nil
}

func (e *batchEngine) decodeIMCPlainText(s *slot, tokens []llama.Token, start int) error {
	if err := e.resetTextBatch(); err != nil {
		return err
	}
	for i, token := range tokens {
		if err := e.textBatch.Add(token, llama.Pos(start+i), s.seqIDs, false); err != nil {
			return fmt.Errorf("add extension token at pos %d: %w", start+i, err)
		}
	}

	// Output-free text may remain in flight until the next state boundary.
	m := e.model
	m.decodeMu.Lock()
	defer m.decodeMu.Unlock()
	m.pendingDecode = true
	ret, err := llama.Decode(m.lctx, e.textBatch)
	if err != nil || ret != 0 {
		return decodeError(ret, errors.Join(err, m.synchronizeDecode()))
	}
	return nil
}

func (e *batchEngine) decodeIMCExtendedText(s *slot, tokens []llama.Token, start int) error {
	if err := stageMRoPEText(e.mropeBatch, tokens, llama.Pos(start), s.seqIDs, extendedBatchOutputNone); err != nil {
		return fmt.Errorf("stage IMC text: %w", err)
	}
	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()
	return e.processIMCReplay(s, llama.Pos(start+len(tokens)))
}

// The caller holds decodeMu through the draft handoff. Another decode can
// invalidate the target's borrowed hidden rows even when logits are disabled.
func (e *batchEngine) processIMCReplay(s *slot, nextPosition llama.Pos) error {
	e.model.pendingDecode = true
	ret, err := e.mropeBatch.process(llama.ProcessTypeDecode)
	err = errors.Join(err, e.model.synchronizeDecode())
	if err != nil || ret != 0 {
		return decodeError(ret, err)
	}
	return e.afterDraftPrefill(s, e.mropeBatch, 0, nextPosition)
}
