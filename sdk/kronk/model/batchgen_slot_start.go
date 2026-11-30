package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/otel"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
	"go.opentelemetry.io/otel/attribute"
)

// startSlot initializes a generation slot with a new request.
func (e *batchEngine) startSlot(s *slot, job *chatJob, buf []byte) {
	s.reset()
	e.slotUseCounter++
	s.lastUsed = e.slotUseCounter
	s.active = true
	s.job = job
	s.stopGate = newStopGate(job.params.Stop)
	job.imcUsageVersion = e.model.imcBeginRequestUsage(job.imcSession)
	s.reusedPromptTokens = job.reusedPromptTokens
	s.suppressTools = job.d["tool_choice"] == "none"
	if stateMachine, ok := s.stateMachine.(ToolAwareStateMachine); ok {
		tools, _ := job.d["tools"].([]D)
		stateMachine.SetTools(tools)
	}

	// If the rendered prompt ends with a reasoning opener followed by any
	// trailing whitespace, the template has already opened a reasoning block.
	// Prime the parser and slot so generated tokens are correctly classified
	// until the corresponding closer. Setting reasonFlag ensures grammar
	// sampling is skipped during the thinking phase.
	//
	// Templates differ in their opener and trailing whitespace: Kimi uses
	// <|open|>think<|sep|>, while templates using <think> may add whitespace.
	// Qwen emits exactly "<think>\n", Nemotron emits "<think>\n\n", and
	// some custom templates may emit "<think>" with no newline. Accept
	// any of these by trimming trailing ASCII whitespace before checking.
	//
	// Skip reasoning mode when grammar is specified — grammar constrains
	// the output format, so free-form thinking is counterproductive and
	// would consume max_tokens before producing any constrained content.
	trimmedPrompt := strings.TrimRight(job.prompt, " \t\r\n")
	if (strings.HasSuffix(trimmedPrompt, "<think>") ||
		strings.HasSuffix(trimmedPrompt, "<|open|>think<|sep|>")) && job.params.Grammar == "" {
		// Drive the state machine into reasoning mode by feeding the same
		// marker the model would have emitted. Parsers that recognize
		// <think> (fallback, qwen, mistral, glm) flip to ChannelReasoning;
		// Kimi recognizes its <|open|>think<|sep|> marker. Parsers that don't
		// (gemma, gpt) treat the marker as content — but
		// those parsers do not produce a "<think>\n" suffix in the
		// prompt, so this branch never runs for them.
		marker := "<think>"
		if strings.HasSuffix(trimmedPrompt, "<|open|>think<|sep|>") {
			marker = "<|open|>think<|sep|>"
		}
		s.stateMachine.Classify(marker)
		s.reasonFlag = 1
	}

	// End the queue-wait span now that the job has been picked up.
	var queueWait time.Duration
	if job.queueWaitSpan != nil {
		job.queueWaitSpan.End()
	}
	if !job.queuedAt.IsZero() {
		queueWait = time.Since(job.queuedAt)
		metrics.ObserveChatQueueWait(e.model.modelInfo.ID, queueWait)
	}
	e.model.log(job.ctx, "request-lifecycle",
		"stage", 3,
		"stage_name", "schedule-job",
		"status", "complete",
		"id", job.id,
		"slot", s.id,
		"queue_wait", queueWait.String(),
	)

	// Start span for this chat request. Store the span context so child
	// spans (prefill, token-generation) are nested under process-request.
	var processCtx context.Context
	processCtx, s.span = otel.AddSpan(job.ctx, "process-request",
		attribute.String("id", job.id),
		attribute.Int("slot", s.id),
	)
	job.ctx = processCtx

	// Start prefill span and record start time for TTFT.
	_, s.prefillSpan = otel.AddSpan(processCtx, "prefill",
		attribute.Int("slot", s.id),
	)
	s.prefillStart = time.Now()

	// Admission can restore or clear target sequences. Drain outstanding
	// prefill before changing context state, even when admitting another slot.
	if err := e.model.waitForPendingDecode(); err != nil {
		e.finishSlot(s, err)
		return
	}
	s.reuseReason = e.residentBypassReason(job)
	switch {
	case s.reuseReason == "":
		s.reuseOutcome = "miss"
		s.reuseReason = "preparation-incomplete"
		if job.imcTokenPlan {
			// Retain successful builds and restores too: a later request may
			// reuse their input without reading the authoritative checkpoint.
			s.residentInput = job.samplerPromptTokens
			if !job.imcCacheHit || job.imcClearSeq {
				s.reuseOutcome = "bypass"
				s.reuseReason = "imc-no-boundary"
				if err := e.clearResidentSequence(s); err != nil {
					e.finishSlot(s, err)
					return
				}
			}
		}
	case len(s.residentTokens) > 0:
		// Unsupported and read-only paths must see the empty destination
		// they previously inherited from completion cleanup.
		if err := e.clearResidentSequence(s); err != nil {
			e.finishSlot(s, err)
			return
		}
	}
	if err := e.speculation.StartRequest(s.id); err != nil {
		e.finishSlot(s, fmt.Errorf("start-slot: reset draft sequence: %w", err))
		return
	}

	// Token-v2 planning already computed the complete prompt size. Reject an
	// oversized prompt before restoring or extending its cached KV state.
	if job.imcTokenPlan {
		s.nPrompt = job.imcNewTotalCached + len(job.tailTokens)
		if !e.applyContextTokenBudget(s, "start-slot") {
			return
		}
	}

	// Resolve one concrete master seed for every request. A matched IMC
	// session retains its seed across conversation turns; a new or reused
	// session gets a fresh seed when the caller does not provide one.
	_, seedProvided := job.d["seed"]
	seeds, specRNG, seedSource, err := e.model.resolveRequestSamplingSeeds(job.params.Seed, seedProvided, job.imcSession)
	if err != nil {
		e.finishSlot(s, fmt.Errorf("start-slot: %w", err))
		return
	}
	e.model.log(job.ctx, "request-lifecycle",
		"stage", 4,
		"stage_name", "execute-in-slot",
		"status", "started",
		"id", job.id,
		"slot", s.id,
		"seq", s.seqID,
		"seed", seeds.master,
		"seed_source", seedSource,
	)

	// Create sampler and speculative RNG state for this request.
	s.samplingSeeds = seeds
	s.specRNG = specRNG
	s.sampler = e.model.toSampler(job.ctx, job.params, seeds)

	// Answer grammars do not constrain function-call syntax or arguments.
	// Required and explicitly selected tools produce calls, not answer text.
	// Tool choice has already been validated before the job reaches the slot.
	toolMode, _, _ := parseToolChoice(job.d["tool_choice"])
	if job.params.Grammar != "" && toolMode != "required" && toolMode != "function" {
		s.grammarSampler, err = newGrammarSampler(e.model.vocab, job.params.Grammar)
		if err != nil {
			e.finishSlot(s, fmt.Errorf("start-slot: %w", err))
			return
		}
	}

	// Create a fresh per-request mtmd context for any request that touches
	// the mtmd pipeline (media-bearing requests, or IMC media cache builds
	// for media-using sessions). Per-request lifetime keeps any internal
	// mtmd state (image_tokens, output buffer, bitmap registry, vision
	// support flags) bounded to a single request. The context is freed in
	// freeSlotResources, which finishSlot calls on every exit path.
	needsMTMD := e.model.projFile != "" && (job.imcMediaBuild || job.imcMediaAppend ||
		(job.object == ObjectChatMedia && len(job.media) > 0))
	if needsMTMD {
		mtmdCtx, err := mtmd.InitFromFile(e.model.projFile, e.model.model, mtmdContextParams(e.model.cfg, e.model.projDevice))
		if err != nil {
			// For IMC media builds token-v2 planner already reserved the
			// session with reserved=true. We failed before reaching the
			// commit/publish/reset block in the IMC switch below, so
			// the session would otherwise stay reserved forever and become
			// unavailable. finishSlot releases the held reservation.
			e.finishSlot(s, fmt.Errorf("start-slot: init per-request mtmd context: %w", err))
			return
		}
		s.mtmdCtx = mtmdCtx
		e.queueMediaSetup(s)
		return
	}

	e.continueStartSlot(s, job, buf)
}

// continueStartSlot consumes CPU-prepared media before restoring or mutating
// shared model state. Text-only requests reach this directly.
func (e *batchEngine) continueStartSlot(s *slot, job *chatJob, buf []byte) {
	defer job.releaseIMCSystemCache(e.model)
	if err := e.model.waitForPendingDecode(); err != nil {
		e.finishSlot(s, err)
		return
	}

	// IMC: validate the authoritative checkpoint, then reuse a resident
	// boundary or restore it before decoding the unchanged extension and tail.
	//
	// Read cache state from the MATCHED session (job.imcSession). The IMC
	// session pool is at least as large as generation admission capacity, so
	// there is no
	// fixed slot-to-session correspondence: the session is bound to this
	// slot's KV sequence here and unbound in finishSlot.
	var cacheIdx llama.Pos
	var sessionUpdateDisabled bool

	// sessionWasCommitted records whether we called imcCommitSession in
	// the cache-build / cache-extend branches below. When true, the
	// session's metadata is up to date but its reserved flag is still set;
	// the snapshot block must finalize publication (imcPublishSession on
	// snapshot success, or invalidation on snapshot failure) so a
	// concurrent token-v2 planner scanner never sees the new metadata against
	// stale/empty kvState bytes.
	var sessionWasCommitted bool
	var restoredPhysicalKVCells int

	switch {
	case job.imcReadTarget > 0:
		var err error
		cacheIdx, err = e.restoreReadOnlyIMC(s, job)
		if err != nil {
			e.finishSlot(s, err)
			return
		}
		if cacheIdx > 0 {
			job.imcCacheHit = true
			job.imcSnapshotReused = true
			job.imcPhysicalCached = int(cacheIdx)
			job.reusedPromptTokens = int(cacheIdx)
			s.reusedPromptTokens = int(cacheIdx)
			job.tailTokens = job.samplerPromptTokens[cacheIdx:]
			job.imcMatchKind = "read-only-hit"
		} else {
			job.imcMatchKind = "read-only-miss"
		}
		e.model.log(job.ctx, "imc", "status", "plan-ready", "read_only", true,
			"match_kind", job.imcMatchKind, "imc_cache_entry", job.imcSessionID,
			"slot", s.id, "seq", s.seqID, "reusable_tokens", cacheIdx)

	case e.model.cfg.IncrementalCache() && job.imcCacheHit:
		// Snapshot the session's store reference and committed length under
		// lock. The reservation prevents another request from modifying that
		// store while Bytes performs any backing I/O outside the lock.
		//
		// For pure hits and eligible resident appends we additionally validate
		// that the live session still matches the version token-v2 planner
		// observed. A concurrent extend/rebuild between token-v2 planner and
		// startSlot would change cachedMsgsHash / cachedMsgCount /
		// totalTokensCached / cachedRenderInputHash; restoring that newer
		// state against a suffix prompt rendered for the older boundary
		// would corrupt the request. On mismatch we fail with a retryable
		// error so the caller re-runs token-v2 planner against the new boundary.
		var restoreStore *imcCheckpoint
		var restoreLength int
		var restoreTokens []llama.Token
		if job.imcSession != nil {
			session := job.imcSession

			e.model.cacheMu.Lock()
			var sessionVersionOK bool
			switch {
			case job.imcSystemCache != nil:
				cacheIdx = llama.Pos(len(job.imcSystemCache.cachedTokens))
				restoreTokens = job.imcSystemCache.cachedTokens
				restoredPhysicalKVCells = len(job.imcSystemCache.cachedTokens)
				restoreStore = job.imcSystemCache.kvState
				if restoreStore != nil {
					restoreLength = restoreStore.Len()
				}
				sessionVersionOK = session.reserved && restoreLength > 0
			default:
				cacheIdx = llama.Pos(session.cache.logicalPosition())
				restoreTokens = session.cache.cachedTokens
				restoredPhysicalKVCells = session.cache.totalTokensCached
				restoreStore = session.kvState
				if restoreStore != nil {
					restoreLength = restoreStore.Len()
				}
				sessionVersionOK = !(job.imcReadOnlyReservation || job.imcMediaAnchorAdvance ||
					(s.residentInput != nil && !job.imcClearSeq)) ||
					(session.cache.cachedMsgsHash == job.imcExpectedHash &&
						session.cache.cachedMsgCount == job.imcExpectedCachedMsgs &&
						session.cache.totalTokensCached == job.imcExpectedTokens &&
						session.cache.logicalPosition() == job.imcExpectedPosition &&
						(!job.imcReadOnlyReservation ||
							(job.imcExpectedRenderHash != "" && session.cache.cachedRenderInputHash == job.imcExpectedRenderHash)) &&
						(!session.cache.hasMedia || session.cache.promptPlan.equal(job.imcExpectedPromptPlan)) &&
						session.reserved &&
						restoreLength > 0)
			}
			// Bind the session to this slot's KV sequence id. Sessions
			// have no static "home" seq with the multi-session pool:
			// the seqID is set here and reset to imcSeqIDUnbound in
			// finishSlot even if the slot retains its own idle state. This keeps
			// the defensive KV-pressure eviction path (which calls
			// MemorySeqRm with the session's seqID) consistent with
			// the slot the session is currently resident on.
			if sessionVersionOK {
				session.seqID = s.seqID
			}
			e.model.cacheMu.Unlock()

			if !sessionVersionOK {
				metrics.AddIMCPureHitStaleSession(e.model.modelInfo.ID)
				e.model.log(job.ctx, "start-slot", "status", "imc-pure-hit-stale",
					"slot", s.id, "imc_cache_entry", job.imcSessionID,
					"expected_msgs", job.imcExpectedCachedMsgs,
					"expected_tokens", job.imcExpectedTokens)

				e.finishSlot(s, fmt.Errorf("start-slot: imc pure hit stale, server busy processing other requests, try again shortly"))
				return
			}
		}

		// Validate extension slicing before choosing resident state or restore.
		if !job.imcClearSeq && len(job.imcNewCacheTokens) > 0 {
			expectedStart := llama.Pos(job.imcNewTotalCached - len(job.imcNewCacheTokens))
			if job.imcMediaAnchorAdvance {
				// M-RoPE media uses logical positions, not physical KV-cell counts.
				expectedStart = llama.Pos(job.imcNewLogicalPosition - len(job.imcNewCacheTokens))
			}
			if cacheIdx != expectedStart {
				e.model.log(job.ctx, "start-slot", "status", "imc-extend-stale", "slot", s.id, "seq", s.seqID,
					"cache_idx", cacheIdx, "expected_start", expectedStart,
					"new_total_cached", job.imcNewTotalCached)
				e.finishSlot(s, fmt.Errorf("start-slot: imc extend stale (cache moved from %d to %d), retry request", expectedStart, cacheIdx))
				return
			}
		}

		residentReady := false
		if s.residentInput != nil && !job.imcClearSeq && cacheIdx > 0 {
			var err error
			residentReady, err = e.prepareResidentIMC(s, int(cacheIdx), restoreTokens)
			if err != nil {
				e.finishSlot(s, err)
				return
			}
		}
		var kvState []byte
		if restoreStore != nil && !residentReady {
			var err error
			kvState, err = restoreStore.Bytes(job.ctx)
			if err != nil {
				invalidateErr := e.model.imcInvalidateReservedSession(job.ctx, job.imcSession)
				e.finishSlot(s, errors.Join(fmt.Errorf("start-slot: read imc snapshot: %w", err), invalidateErr))
				return
			}
			if len(kvState) != restoreLength {
				invalidateErr := e.model.imcInvalidateReservedSession(job.ctx, job.imcSession)
				e.finishSlot(s, errors.Join(fmt.Errorf("start-slot: read imc snapshot: got %d bytes, want %d", len(kvState), restoreLength), invalidateErr))
				return
			}
		}

		// A resident miss uses the same externalized checkpoint as before.
		if cacheIdx > 0 && len(kvState) == 0 && !job.imcClearSeq && !residentReady {
			invalidateErr := e.model.imcInvalidateReservedSession(job.ctx, job.imcSession)
			e.finishSlot(s, errors.Join(fmt.Errorf("start-slot: imc externalized state is empty for seq %d", s.seqID), invalidateErr))
			return
		}

		if len(kvState) > 0 && !job.imcClearSeq {
			e.model.log(job.ctx, "start-slot", "status", "imc-restore-start",
				"slot", s.id, "seq", s.seqID, "next_logical_position", cacheIdx,
				"physical_kv_cells", restoredPhysicalKVCells,
				"snapshot_bytes", fmtBytes(uint64(len(kvState))))

			s.imcRestoring = true
			e.publishDiagnostics(true)
			restoreStart := time.Now()

			e.model.decodeMu.Lock()
			nRead := llama.StateSeqSetData(e.model.lctx, kvState, s.seqID)
			e.model.decodeMu.Unlock()
			s.cacheRestoreBytes += nRead
			s.cacheRestoreDuration += time.Since(restoreStart)

			expectedBytes := uint64(len(kvState))
			if nRead != expectedBytes {
				e.model.decodeMu.Lock()
				llama.MemorySeqRm(e.model.mem, s.seqID, -1, -1)
				e.model.decodeMu.Unlock()
				invalidateErr := e.model.imcInvalidateReservedSession(job.ctx, job.imcSession)
				e.finishSlot(s, errors.Join(fmt.Errorf("start-slot: imc restore for seq %d read %d bytes, expected %d", s.seqID, nRead, expectedBytes), invalidateErr))
				return
			}
			job.imcSnapshotReused = true

			e.model.log(job.ctx, "start-slot", "status", "imc-restore-done",
				"slot", s.id, "seq", s.seqID, "next_logical_position", cacheIdx,
				"physical_kv_cells", restoredPhysicalKVCells,
				"restored_bytes", fmtBytes(nRead), "elapsed", fmtDur(time.Since(restoreStart)))

			// Restore independent draft KV and its algorithm-owned state at
			// the same boundary. Read store references under cacheMu; blocking
			// backing I/O runs outside it under the session reservation.
			if ext, ok := e.model.draft.(draftKVExternalizer); ok && job.imcSession != nil {
				var draftStore *imcCheckpoint
				var draftLength int
				var savedState []float32
				e.model.cacheMu.RLock()
				switch {
				case job.imcSystemCache != nil:
					draftStore = job.imcSystemCache.draftKVState
					if draftStore != nil {
						draftLength = draftStore.Len()
					}
					savedState = append(savedState, job.imcSystemCache.pendingH...)
				default:
					draftStore = job.imcSession.draftKVState
					if draftStore != nil {
						draftLength = draftStore.Len()
					}
					savedState = append(savedState, job.imcSession.pendingH...)
				}
				e.model.cacheMu.RUnlock()

				if err := e.restoreDraftCheckpoint(job.ctx, ext, s, draftStore, draftLength, savedState, cacheIdx); err != nil {
					e.finishSlot(s, err)
					return
				}
			}
			s.imcRestoring = false
		}

		// Decode new cache extension tokens into the slot's sequence if any.
		switch {
		case job.imcMediaBuild || job.imcMediaAnchorAdvance:
			if err := e.queueIMCMediaPreparation(s, cacheIdx, sessionUpdateDisabled); err != nil {
				e.finishSlot(s, fmt.Errorf("start-slot: prepare IMC media: %w", err))
			}
			return

		case len(job.imcNewCacheTokens) > 0:
			switch {
			case job.imcClearSeq:
				// Rebuilding from scratch (prefix mismatch). Clear the old
				// sequence first so we don't append on top of stale tokens.
				e.model.log(job.ctx, "start-slot", "status", "imc-clear-seq", "slot", s.id, "seq", s.seqID,
					"old_cached_tokens", cacheIdx)

				e.model.decodeMu.Lock()
				_, targetClearErr := llama.MemorySeqRm(e.model.mem, s.seqID, -1, -1)
				if targetClearErr == nil {
					var maxPos llama.Pos
					maxPos, targetClearErr = llama.MemorySeqPosMax(e.model.mem, s.seqID)
					if targetClearErr == nil && maxPos >= 0 {
						targetClearErr = fmt.Errorf("sequence still contains position %d after clear", maxPos)
					}
				}
				// MTP: the prior imc-restore (or a previous decode in
				// this slot) populated the draft seq KV at positions
				// [0..N). The forthcoming prefill handoff
				// rewrites draft positions starting at 0; without
				// clearing the draft seq first, the mirror decode
				// collides with the surviving positions and fails
				// with "the input could not be processed".
				var draftClearErr error
				clear(s.mtp.PendingHidden[:cap(s.mtp.PendingHidden)])
				s.mtp.PendingHidden = s.mtp.PendingHidden[:0]
				if e.model.draft != nil && e.model.draft.mtp() {
					_, draftClearErr = llama.MemorySeqRm(e.model.draft.core().mem, s.seqID, -1, -1)
					if draftClearErr == nil {
						var maxPos llama.Pos
						maxPos, draftClearErr = llama.MemorySeqPosMax(e.model.draft.core().mem, s.seqID)
						if draftClearErr == nil && maxPos >= 0 {
							draftClearErr = fmt.Errorf("sequence still contains position %d after clear", maxPos)
						}
					}
					s.draftNPast = 0
				}
				e.model.decodeMu.Unlock()
				if targetClearErr != nil {
					e.finishSlot(s, fmt.Errorf("start-slot: clear reused target sequence: %w", targetClearErr))
					return
				}
				if draftClearErr != nil {
					e.finishSlot(s, fmt.Errorf("start-slot: clear reused draft sequence: %w", draftClearErr))
					return
				}

				cacheIdx = 0

				e.model.log(job.ctx, "start-slot", "status", "imc-build", "slot", s.id, "seq", s.seqID,
					"tokens", len(job.imcNewCacheTokens))

			default:
				e.model.log(job.ctx, "start-slot", "status", "imc-extend", "slot", s.id, "seq", s.seqID,
					"cached_tokens", cacheIdx, "new_cache_tokens", len(job.imcNewCacheTokens))
			}

			// Large text IMC builds and extensions are prepared incrementally by
			// processBatch. Returning here lets fillSlots bind the remaining jobs
			// before any one request monopolizes the model context.
			s.imcPrep = &imcPreparation{
				cacheIdx:              cacheIdx,
				position:              int(cacheIdx),
				sessionUpdateDisabled: sessionUpdateDisabled,
			}
			e.model.log(job.ctx, "start-slot", "status", "imc-preparation-queued",
				"slot", s.id, "seq", s.seqID, "tokens", len(job.imcNewCacheTokens),
				"start_position", cacheIdx, "chunk_tokens", e.prefillChunkSize(s))
			return

		case cacheIdx > 0:
			e.model.log(job.ctx, "start-slot", "status", "imc-reuse", "slot", s.id, "seq", s.seqID,
				"cached_tokens", cacheIdx)
		}
		s.mediaPrefilling = false

	}

	if !job.imcCacheHit && s.reuseOutcome == "bypass" {
		// Ineligible non-IMC requests still clear the slot's sequence.
		// Eligible text validates/trims or clears in startSlotText instead.
		// Held under decodeMu to serialize with target decoding and other
		// target-context KV mutations.
		e.model.decodeMu.Lock()
		llama.MemorySeqRm(e.model.mem, s.seqID, -1, -1)
		e.model.decodeMu.Unlock()
	}

	e.finishStartSlot(s, job, cacheIdx, sessionUpdateDisabled, sessionWasCommitted, buf)
}

// restoreReadOnlyIMC never binds the source to the job or invalidates it on
// failure. The guard is released before the caller starts prefill or cleanup.
func (e *batchEngine) restoreReadOnlyIMC(s *slot, job *chatJob) (llama.Pos, error) {
	job.imcSessionID = -1
	source := e.model.borrowIMCTextCheckpoint(job.samplerPromptTokens[:job.imcReadTarget], job.imcExpectedRenderHash)
	if source == nil {
		return 0, nil
	}
	defer e.model.releaseIMCTextCheckpoint(source)

	pos := llama.Pos(source.prefixLen)
	data, err := source.kvState.Bytes(job.ctx)
	if err != nil {
		return 0, fmt.Errorf("start-slot: read IMC checkpoint: %w", err)
	}
	s.imcRestoring = true
	defer func() { s.imcRestoring = false }()
	e.publishDiagnostics(true)
	restoreStart := time.Now()
	e.model.decodeMu.Lock()
	n := llama.StateSeqSetData(e.model.lctx, data, s.seqID)
	e.model.decodeMu.Unlock()
	s.cacheRestoreBytes += n
	s.cacheRestoreDuration += time.Since(restoreStart)
	if n != uint64(len(data)) {
		return 0, fmt.Errorf("start-slot: read-only IMC restore for seq %d consumed %d of %d bytes", s.seqID, n, len(data))
	}
	if ext, ok := e.model.draft.(draftKVExternalizer); ok {
		var length int
		if source.draftKVState != nil {
			length = source.draftKVState.Len()
		}
		if err := e.restoreDraftCheckpoint(job.ctx, ext, s, source.draftKVState, length, source.pendingH, pos); err != nil {
			return 0, err
		}
	}
	if err := job.ctx.Err(); err != nil {
		return 0, err
	}
	job.imcSessionID = source.id
	return pos, nil
}

// finishStartSlot snapshots and publishes any prepared IMC prefix, then stages
// the request's ordinary suffix prefill. IMC preparation calls this only
// after its final resumable chunk has completed.
func (e *batchEngine) finishStartSlot(s *slot, job *chatJob, cacheIdx llama.Pos, sessionUpdateDisabled, sessionWasCommitted bool, buf []byte) {

	// IMC text preparation may have submitted its final chunk asynchronously.
	// Complete it before snapshot publication or suffix initialization.
	if err := e.model.waitForPendingDecode(); err != nil {
		e.finishSlot(s, err)
		return
	}
	s.nPast = cacheIdx

	// Snapshot the cached prefix KV state into session.kvState. This
	// externalized state is used to restore the cache into any available slot
	// on the next request. The snapshot is taken AFTER cache build/extend but
	// BEFORE suffix tokens are decoded, capturing exactly the cached
	// conversation prefix.
	//
	// StateSeqGetData captures raw KV bytes regardless of whether they were
	// produced by text tokens or media embeddings (image/audio). For Hybrid
	// models it also captures recurrent state (DeltaNet/SSM).
	if e.model.cfg.IncrementalCache() && job.imcCacheHit && !sessionUpdateDisabled && cacheIdx > 0 && job.imcSession != nil {
		var snapshotPhysicalKVCells int
		switch {
		case job.imcMediaAnchorAdvance:
			snapshotPhysicalKVCells = job.imcNewTotalCached
		default:
			e.model.cacheMu.RLock()
			snapshotPhysicalKVCells = job.imcSession.cache.totalTokensCached
			e.model.cacheMu.RUnlock()
		}

		// Pure-hit snapshot skip: when token-v2 planner marked this job as an
		// exact pure hit AND no cached-prefix mutation happened in this
		// startSlot (no extension tokens, media build, or clear), the
		// session's externalized kvState already contains
		// the prefix just restored or validated in resident KV. Re-snapshotting
		// would be a byte-for-byte round trip. We re-validate the live session
		// version under cacheMu (a concurrent extend could have moved it
		// forward between the restore above and here) and confirm MTP
		// draft state was restored successfully before skipping.
		//
		// llama_state_seq_get_data is a host-side serializer (writes only
		// to its dst buffer); skipping it cannot leave KV state in a bad
		// shape. See yzma pkg/llama/state.go for the FFI contract.
		skipSnapshot := false
		if job.imcReadOnlyReservation &&
			len(job.imcNewCacheTokens) == 0 &&
			!job.imcMediaBuild &&
			len(job.imcMediaKVCounts) == 0 &&
			!job.imcClearSeq &&
			cacheIdx == llama.Pos(job.imcExpectedPosition) {

			e.model.cacheMu.RLock()
			session := job.imcSession
			versionOK := session != nil &&
				session.cache.cachedMsgsHash == job.imcExpectedHash &&
				session.cache.cachedMsgCount == job.imcExpectedCachedMsgs &&
				session.cache.totalTokensCached == job.imcExpectedTokens &&
				session.cache.logicalPosition() == job.imcExpectedPosition &&
				job.imcExpectedRenderHash != "" &&
				session.cache.cachedRenderInputHash == job.imcExpectedRenderHash &&
				(!session.cache.hasMedia || session.cache.promptPlan.equal(job.imcExpectedPromptPlan)) &&
				session.kvState.Len() > 0 &&
				session.reserved
			e.model.cacheMu.RUnlock()

			skipSnapshot = versionOK
		}

		if skipSnapshot {
			metrics.AddIMCSnapshotSkipped(e.model.modelInfo.ID)
			e.model.log(job.ctx, "start-slot", "status", "imc-snapshot-skip-read-only", "snapshot_action", "skip-read-only",
				"slot", s.id, "seq", s.seqID, "next_logical_position", cacheIdx,
				"physical_kv_cells", snapshotPhysicalKVCells,
				"imc_cache_entry", job.imcSessionID)

			// Fall through to suffix decode; session.kvState,
			// draftKVState, and pendingH all remain valid because the
			// slot was restored or trimmed to the validated prefix and no
			// cached-prefix decode happened afterward. Pending decode was
			// drained before either preparation path.

		} else {
			e.model.log(job.ctx, "start-slot", "status", "imc-snapshot-start",
				"slot", s.id, "seq", s.seqID, "next_logical_position", cacheIdx,
				"physical_kv_cells", snapshotPhysicalKVCells)

			snapshotStart := time.Now()

			// Reuse the session's RAM store in place. Prepare returns its
			// writable staging slice.
			// Per-session serialization (the reserved flag and the imcSessions
			// ownership model) guarantees no concurrent reader holds a reference
			// to this buffer while we fill it.
			//
			// capBefore lets us report whether the backend's staging capacity
			// grew while preparing this snapshot.
			snapshotStore := job.imcSession.kvState
			if job.imcMediaAnchorAdvance {
				snapshotStore = &imcCheckpoint{}
			}
			capBefore := snapshotStore.Cap()

			e.model.decodeMu.Lock()
			llama.Synchronize(e.model.lctx)
			kvSize := llama.StateSeqGetSize(e.model.lctx, s.seqID)
			e.model.decodeMu.Unlock()

			kvBuf, snapshotErr := prepareSessionSnapshot(job.ctx, snapshotStore, kvSize)
			var nExtracted uint64
			if snapshotErr == nil {
				e.model.decodeMu.Lock()
				extractionStart := time.Now()
				nExtracted = llama.StateSeqGetData(e.model.lctx, kvBuf, s.seqID)
				s.cacheExtractionDuration += time.Since(extractionStart)
				e.model.decodeMu.Unlock()
			}
			s.cacheSnapshotBytes += nExtracted

			capAfter := snapshotStore.Cap()

			snapshotOK := snapshotErr == nil && kvSize > 0 && nExtracted == kvSize
			if snapshotErr == nil && !snapshotOK {
				snapshotErr = fmt.Errorf("extract snapshot: got %d bytes, want a non-zero %d", nExtracted, kvSize)
			}

			// Commit only a complete state transfer. A partial serialized state
			// cannot safely represent the cached logical position, especially for
			// hybrid models where it includes both attention KV and recurrent
			// state. Reset it instead so no future request can restore it.
			if snapshotOK {
				if err := snapshotStore.Commit(job.ctx, int(nExtracted)); err != nil {
					snapshotErr = fmt.Errorf("commit snapshot: %w", err)
					snapshotOK = false
				}
			} else {
				if err := snapshotStore.Reset(job.ctx); err != nil {
					snapshotErr = errors.Join(snapshotErr, fmt.Errorf("reset failed snapshot: %w", err))
				}
			}
			storedSnapshotBytes := snapshotStore.Len()
			snapshotOK = snapshotOK && storedSnapshotBytes == int(kvSize)
			s.cacheSnapshotDuration += time.Since(snapshotStart)

			if snapshotOK {
				e.model.log(job.ctx, "start-slot", "status", "imc-snapshot-done",
					"slot", s.id, "seq", s.seqID, "next_logical_position", cacheIdx,
					"physical_kv_cells", snapshotPhysicalKVCells,
					"snapshot_bytes", fmtBytes(nExtracted), "kv_alloc", fmtBytes(kvSize),
					"buf_cap_before", fmtBytes(uint64(capBefore)),
					"buf_cap_after", fmtBytes(uint64(capAfter)),
					"elapsed", fmtDur(time.Since(snapshotStart)))
			} else {
				e.model.log(job.ctx, "start-slot", "status", "imc-snapshot-failed",
					"slot", s.id, "seq", s.seqID, "next_logical_position", cacheIdx,
					"physical_kv_cells", snapshotPhysicalKVCells,
					"extracted_bytes", fmtBytes(nExtracted), "stored_bytes", fmtBytes(uint64(storedSnapshotBytes)),
					"kv_alloc", fmtBytes(kvSize),
					"buf_cap_before", fmtBytes(uint64(capBefore)),
					"buf_cap_after", fmtBytes(uint64(capAfter)),
					"err", snapshotErr,
					"elapsed", fmtDur(time.Since(snapshotStart)))
			}

			// Pair independent draft KV and algorithm state with this exact
			// target boundary. Never publish an old draft against a new prefix.
			draftSnapshotOK := false
			if ext, ok := e.model.draft.(draftKVExternalizer); ok && snapshotOK && job.imcSession.draftKVState != nil {
				draftCapBefore := job.imcSession.draftKVState.Cap()
				state, draftSnapshotErr := e.snapshotDraftCheckpoint(job.ctx, ext, s, job.imcSession.draftKVState, cacheIdx)
				draftCapAfter := job.imcSession.draftKVState.Cap()
				draftSnapshotOK = draftSnapshotErr == nil
				e.model.cacheMu.Lock()
				job.imcSession.pendingH = job.imcSession.pendingH[:0]
				if draftSnapshotOK {
					job.imcSession.pendingH = append(job.imcSession.pendingH, state...)
				}
				e.model.cacheMu.Unlock()

				switch {
				case draftSnapshotOK:
					e.model.log(job.ctx, "start-slot", "status", "imc-draft-snapshot-done",
						"slot", s.id, "seq", s.seqID, "cached_tokens", cacheIdx,
						"snapshot_bytes", fmtBytes(uint64(job.imcSession.draftKVState.Len())),
						"buf_cap_before", fmtBytes(uint64(draftCapBefore)),
						"buf_cap_after", fmtBytes(uint64(draftCapAfter)),
						"state_values", len(state))
				default:
					e.model.log(job.ctx, "start-slot", "status", "imc-draft-snapshot-failed",
						"slot", s.id, "seq", s.seqID, "cached_tokens", cacheIdx,
						"buf_cap_before", fmtBytes(uint64(draftCapBefore)),
						"buf_cap_after", fmtBytes(uint64(draftCapAfter)),
						"err", draftSnapshotErr)
				}
			}

			// Finalize publication for sessions whose metadata was
			// committed above. Sessions still carry reserved=true at
			// this point; publishing makes the new metadata + kvState
			// pair visible to token-v2 planner atomically with respect to
			// concurrent scanners. If the target snapshot failed
			// (nExtracted == 0) the externalized kvState is empty —
			// reset the session so its metadata doesn't advertise N
			// cached tokens backed by zero bytes.
			if job.imcMediaAnchorAdvance {
				if !snapshotOK {
					closeErr := snapshotStore.Close()
					e.finishSlot(s, errors.Join(errors.New("start-slot: staged media snapshot failed"), snapshotErr, closeErr))
					return
				}

				useNonCausal := job.imcSession.cache.useNonCausal
				if job.imcMediaAppend && s.mtmdCtx != 0 {
					useNonCausal = mtmd.DecodeUseNonCausal(s.mtmdCtx, 0)
				}
				oldStore := e.model.imcCommitMediaAdvance(job.ctx, job.imcSession, snapshotStore,
					job.imcNewMsgsHash, job.imcNewTotalCached, job.imcNewCachedMsgCount,
					job.imcNewLogicalPosition, job.imcPromptPlan, job.imcMediaSamplerTokens, job.imcMediaKVCounts, job.imcMediaNativeChunks,
					job.imcSessionUseMRoPE, useNonCausal, job.imcExpectedRenderHash, draftSnapshotOK)
				if oldStore != nil {
					if err := oldStore.Close(); err != nil {
						e.model.log(job.ctx, "start-slot", "status", "imc-media-anchor-old-store-close-failed", "err", err)
					}
				}
				// Keep the reservation through suffix setup and generation. Those
				// paths still read media/M-RoPE accounting from the session, so
				// publishing here would allow an LRU reset to race those reads.
				// finishSlot is the single release/publication point.
				e.model.log(job.ctx, "start-slot", "status", "imc-media-anchor-committed",
					"slot", s.id, "seq", s.seqID, "physical_kv_cells", job.imcNewTotalCached,
					"next_logical_position", job.imcNewLogicalPosition, "replay_text_tokens", len(job.imcNewCacheTokens))
			} else if sessionWasCommitted {
				switch {
				case snapshotOK:
					e.model.imcPublishSession(job.imcSession)
					job.imcReservationHeld = e.model.imcStorageEnabled()
				default:
					if err := e.model.imcInvalidateReservedSession(job.ctx, job.imcSession); err != nil {
						e.model.log(job.ctx, "start-slot", "status", "imc-session-invalidate-failed", "err", err)
					}
				}
			}
		}
	}

	// Branch based on request type: media vs text-only.
	// Use len(job.media) to distinguish: after an IMC media cache build the
	// suffix is text-only (images are already in KV cache), so route to
	// startSlotText even though job.object may be ObjectChatMedia.
	//
	// Special case: if the IMC media cache was built using M-RoPE positions,
	// the suffix text must also use M-RoPE 4D positions to maintain consistent
	// positional encoding. Route through startSlotTextMRoPE which decodes via
	// the M-RoPE text helper instead of the shared batch.
	switch {
	case job.object == ObjectChatMedia && len(job.media) > 0:
		if !e.startSlotMedia(s, job, cacheIdx, buf) {
			return
		}

	case e.slotNeedsMRoPE(s, job):
		if !e.startSlotTextMRoPE(s, job, cacheIdx, buf) {
			return
		}

	default:
		if !e.startSlotText(s, job, cacheIdx) {
			return
		}
	}

	// Calculate current KV usage for diagnostics.
	var kvUsed llama.Pos
	for _, slot := range e.slots {
		if slot.active || len(slot.residentTokens) > 0 {
			if posMax, err := llama.MemorySeqPosMax(e.model.mem, slot.seqID); err == nil && posMax >= 0 {
				kvUsed += posMax + 1
			}
		}
	}

	e.model.log(job.ctx, "batch-engine", "status", "slot-started", "slot", s.id, "seq", s.seqID, "id", job.id,
		"total_prompt", s.nPrompt, "imc_active", job.imcCacheHit, "imc_cache_hit", job.imcSnapshotReused,
		"imc_cache_entry", job.imcSessionID, "kv_logical_positions", kvUsed)
}

// startSlotText initializes a text-only slot. Returns true on success.
func (e *batchEngine) startSlotText(s *slot, job *chatJob, cacheIdx llama.Pos) bool {
	// Token-v2 plans supply the exact complete-render tail. Other text requests
	// normally carry tokens from synchronous preparation; retain tokenization as
	// a fallback for internal jobs constructed without that preparation.
	addBOS := cacheIdx == 0 && e.model.addBOSToken

	// Guard against passing a prompt that still carries an unresolved media
	// marker into libllama's tokenizer. That happens when a media-bearing
	// request is mis-routed to the text path (e.g. media bytes failed to
	// extract, template rendered the marker but the bitmap list is empty).
	// Tokenizing a marker with parseSpecial=true can NULL-deref deep inside
	// libllama, which is an uncatchable cgo SIGSEGV. Fail the slot cleanly
	// instead so the caller gets an error and the process stays up.
	if marker := mtmd.DefaultMarker(); !job.imcTokenPlan && marker != "" && strings.Contains(job.prompt, marker) {
		err := fmt.Errorf("start-slot: prompt routed to text path still contains media marker %q (object=%s, media_count=%d) — refusing to tokenize to avoid libllama SIGSEGV", marker, job.object, len(job.media))
		e.finishSlot(s, err)
		return false
	}

	var tokens []llama.Token
	if job.imcTokenPlan {
		tokens = job.tailTokens
	} else if job.textTokens != nil {
		tokens = job.textTokens
	} else {
		tokens = llama.Tokenize(e.model.vocab, job.prompt, addBOS, true)
	}

	// suffixTokens is the number of new tokens to process (not cached).
	// totalPrompt is the full context size including cached tokens.
	suffixTokens := len(tokens)
	totalPrompt := suffixTokens + int(cacheIdx)
	s.nPrompt = totalPrompt

	// Log token counts for debugging batch overflow.
	e.model.log(job.ctx, "start-slot", "status", "tokenized",
		"slot", s.id,
		"cache_mode", func() string {
			if job.imcTokenPlan {
				return "token-v2"
			}
			return "none"
		}(),
		"match_kind", job.imcMatchKind,
		"suffix_tokens", suffixTokens,
		"cached_tokens", cacheIdx,
		"total_prompt", totalPrompt,
		"nbatch", e.model.cfg.EffectiveNBatch(),
		"batch_current", e.batch.len())

	if !e.applyContextTokenBudget(s, "start-slot") {
		return false
	}

	// Prime penalties and DRY with the complete logical prompt, including any
	// restored or resident prefix. The fresh sampler needs the full history.
	samplerTokens := tokens
	if job.imcTokenPlan {
		samplerTokens = job.samplerPromptTokens
	}
	if !job.imcTokenPlan && s.reuseOutcome == "miss" {
		var err error
		tokens, err = e.prepareResidentText(s, tokens)
		if err != nil {
			e.finishSlot(s, err)
			return false
		}
	}
	primeSampler(s.sampler, samplerTokens, job.params)

	// Store full prompt tokens for draft model prefill if speculative decoding
	// is enabled. The draft model needs all tokens (cached + new suffix) to
	// build its KV cache after the target's prefill completes.
	// Skip when the slot has media cached — cachedTokens can't represent
	// image/audio embeddings, so the draft model can't reconstruct the prompt.
	draftSlotHasMedia := job.imcCacheHit && job.imcSessionMedia
	// MTP draft: skip the separate draft-prefill path. MTP populates the
	// draft KV by mirroring the TARGET's prefill chunks (each target
	// decode emits a pre-norm hidden buffer that we replay into the
	// draft with batch.embd populated — see batchgen_mtp.go). The mirror
	// step also advances draft.draftNPast in lock-step with the target,
	// so the draftPrefillNeeded / draftPromptTokens scaffolding used by
	// the separate-GGUF path would only cause a redundant (and broken,
	// because it can't supply embd) re-prefill.
	if e.model.draft != nil && e.model.draft.mtp() {
		// Clear any stale draftPromptTokens from a previous non-MTP slot
		// reuse; mtpHasBatch / pendingH are reset in slot.reset().
		s.draftPromptTokens = nil
		s.draftPrefillNeeded = false

		// Gemma4's assistant shares the target KV. Restoring the target
		// therefore restores the assistant's resume point as well; the
		// guaranteed token-v2 tail captures pendingH before drafting.
		if mtpUsesSharedKV(e.model.draft) && job.imcCacheHit {
			s.draftNPast = cacheIdx
			s.draftResumeSource = "shared-target-kv"
			e.model.log(job.ctx, "speculative", "status", "mtp-resume", "slot", s.id,
				"resume_source", "shared-target-kv", "cached_tokens", cacheIdx,
				"tail_tokens", len(tokens))
		}

		// Disable MTP for this request only when IMC restored the
		// target prefix but the draft seq state did NOT come along —
		// the IMC restore block above attempts to restore the draft
		// seq KV + pendingH alongside the target. If that succeeded,
		// s.draftNPast is advanced to cacheIdx and pendingH carries
		// the cached prefix's last pre-norm row, so MTP can keep
		// running. If it failed (build-time draft snapshot was
		// missing, restore returned 0 bytes, etc.), s.draftNPast
		// stays at 0 and we fall back to target-only decoding for
		// the remainder of the request. Running MTP with stale /
		// empty draft KV produces near-zero acceptance for the remainder
		// of the request.
		if job.imcCacheHit && s.draftNPast < cacheIdx {
			s.mtp.Disable("imc-hit")
			e.model.log(job.ctx, "speculative", "status", "mtp-disabled-imc-hit",
				"slot", s.id, "id", job.id, "cached_tokens", cacheIdx,
				"draft_n_past", s.draftNPast)
		}
	}
	if _, classic := e.model.draft.(*classicDrafter); classic && !draftSlotHasMedia {
		// The draft prefills later, after other slots may have started.
		s.draftPromptTokens = samplerTokens

		e.model.log(job.ctx, "speculative", "status", "draft-prompt-assembled",
			"slot", s.id, "imc_cached", cacheIdx, "new_suffix", len(tokens),
			"total_draft_tokens", len(s.draftPromptTokens))

		s.draftPrefillNeeded = true
	}

	// Store tokens for chunked prefill.
	s.prefillTokens = tokens
	s.nPrefilled = 0

	// processBatch selects the current prefill owner after all generation rows
	// have been staged. Do not let admission bypass that ordering or cursor.
	return true
}

// slotNeedsMRoPE returns true if the slot has cached media that was built with
// M-RoPE 4D positions, meaning the suffix text must also use M-RoPE decoding.
func (e *batchEngine) slotNeedsMRoPE(s *slot, job *chatJob) bool {
	if !job.imcCacheHit {
		return false
	}

	// For the initial media build, check the mtmdCtx directly.
	if job.imcMediaBuild && s.mtmdCtx != 0 {
		return mtmd.DecodeUseMRope(s.mtmdCtx)
	}

	return job.imcSessionUseMRoPE
}

// startSlotTextMRoPE initializes a text-only slot that must use M-RoPE 4D
// positioning. This is used when the IMC media cache was built with M-RoPE
// positions (e.g., Qwen vision models) and the suffix text must use the same
// positional encoding scheme. Decodes the suffix outside the shared batch,
// then samples the first token. Returns true on success.
func (e *batchEngine) startSlotTextMRoPE(s *slot, job *chatJob, cacheIdx llama.Pos, buf []byte) bool {
	addBOS := cacheIdx == 0 && e.model.addBOSToken
	var tokens []llama.Token
	if job.imcTokenPlan {
		tokens = job.tailTokens
	} else {
		tokens = llama.Tokenize(e.model.vocab, job.prompt, addBOS, true)
	}

	suffixTokens := len(tokens)
	cachedPromptTokens := job.imcPhysicalCached
	if cachedPromptTokens == 0 {
		cachedPromptTokens = int(cacheIdx)
	}
	totalPrompt := suffixTokens + cachedPromptTokens
	s.nPrompt = totalPrompt

	e.model.log(job.ctx, "start-slot", "status", "tokenized-mrope-suffix",
		"slot", s.id,
		"suffix_tokens", suffixTokens,
		"cached_kv_cells", cachedPromptTokens,
		"next_logical_position", cacheIdx,
		"total_prompt", totalPrompt)

	if !e.applyContextTokenBudget(s, "start-slot") {
		return false
	}

	primeSampler(s.sampler, job.samplerPromptTokens, job.params)

	s.useMRoPE = true

	nBatch := e.model.cfg.EffectiveNBatch()
	for start := 0; start < len(tokens); start += nBatch {
		end := min(start+nBatch, len(tokens))
		if err := e.decodeTextIsolated(s, tokens[start:end]); err != nil {
			e.finishSlot(s, fmt.Errorf("decode cached-media suffix (M-RoPE) failed: %w", err))
			return false
		}
	}

	return e.sampleFirstToken(s, buf)
}

// startSlotMedia initializes a media (vision/audio) slot. Returns true on success.
func (e *batchEngine) startSlotMedia(s *slot, job *chatJob, cacheIdx llama.Pos, buf []byte) bool {
	// Transfer the worker's prepared native resources to ordinary prefill.
	setup := s.mediaSetup
	s.bitmaps, setup.bitmaps = setup.bitmaps, nil
	s.inputChunks, setup.inputChunks = setup.inputChunks, 0

	// Set model-specific flags for positioning and attention.
	s.useMRoPE = mtmd.DecodeUseMRope(s.mtmdCtx)
	s.useNonCausal = mtmd.DecodeUseNonCausal(s.mtmdCtx, 0)

	numChunks := mtmd.InputChunksSize(s.inputChunks)
	s.nPrompt = setup.totalTokens + int(cacheIdx)
	s.chunkIdx = 0

	e.model.log(job.ctx, "start-slot-media", "status", "tokenized",
		"slot", s.id,
		"num_chunks", numChunks,
		"total_tokens", setup.totalTokens,
		"cached_tokens", cacheIdx,
		"use_mrope", s.useMRoPE,
		"use_noncausal", s.useNonCausal)

	if !e.applyContextTokenBudget(s, "start-slot-media") {
		return false
	}

	// mtmd text chunks contain vocabulary tokens; image and audio chunks
	// represent embeddings and must never be accepted into the sampler.
	for i := range numChunks {
		chunk := mtmd.InputChunksGet(s.inputChunks, i)
		if mtmd.InputChunkGetType(chunk) == mtmd.InputChunkTypeText {
			primeSampler(s.sampler, mtmd.InputChunkGetTokensText(chunk), job.params)
		}
	}

	// Media prefill starts in processBatch after ready generation work has
	// received priority. Admission only initializes and tokenizes the request.
	return true
}

func (e *batchEngine) applyContextTokenBudget(s *slot, operation string) bool {
	contextWindow := e.model.cfg.ContextWindow()
	effectiveMaxTokens, ok := contextOutputBudget(s.nPrompt, s.job.params.MaxTokens, contextWindow)
	if !ok {
		err := fmt.Errorf("%s: %w: input tokens [%d] exceed context window [%d]", operation, ErrInvalidRequest, s.nPrompt, contextWindow)
		e.finishSlot(s, err)
		return false
	}

	requestedMaxTokens := s.job.params.MaxTokens
	s.job.params.MaxTokens = effectiveMaxTokens
	if effectiveMaxTokens < requestedMaxTokens {
		e.model.log(s.job.ctx, operation,
			"status", "max-tokens-clamped",
			"prompt_tokens", s.nPrompt,
			"context_window", contextWindow,
			"requested_max_tokens", requestedMaxTokens,
			"effective_max_tokens", effectiveMaxTokens)
	}

	return true
}

// snapshotSystemCache serializes the live target and independent draft state at
// the verified system-only token boundary. The model publishes it into the
// immutable System preload pool. A missing draft snapshot degrades safely to
// target-only reuse.
func (e *batchEngine) snapshotSystemCache(ctx context.Context, s *slot, job *chatJob, boundary int) bool {
	if err := e.model.waitForPendingDecode(); err != nil {
		e.model.log(ctx, "start-slot", "status", "imc-system-target-sync-failed", "err", err)
		return false
	}
	cache := e.model.imcReserveSystemCache(job.imcNewCachedTokens[:boundary])
	if cache == nil {
		return false
	}

	snapshotStart := time.Now()
	targetStore := e.model.imcSystemCacheStore(cache, false)
	if err := targetStore.Reset(ctx); err != nil {
		s.cacheSnapshotDuration += time.Since(snapshotStart)
		abortErr := e.model.imcAbortSystemCache(ctx, cache)
		e.model.log(ctx, "start-slot", "status", "imc-system-target-reset-failed", "err", errors.Join(err, abortErr))
		return false
	}

	e.model.decodeMu.Lock()
	llama.Synchronize(e.model.lctx)
	targetSize := llama.StateSeqGetSize(e.model.lctx, s.seqID)
	e.model.decodeMu.Unlock()
	targetBuf, targetErr := prepareSessionSnapshot(ctx, targetStore, targetSize)
	var targetExtracted uint64
	if targetErr == nil {
		e.model.decodeMu.Lock()
		extractionStart := time.Now()
		targetExtracted = llama.StateSeqGetData(e.model.lctx, targetBuf, s.seqID)
		s.cacheExtractionDuration += time.Since(extractionStart)
		e.model.decodeMu.Unlock()
	}
	s.cacheSnapshotBytes += targetExtracted
	if targetErr == nil && targetSize > 0 && targetExtracted == targetSize {
		targetErr = targetStore.Commit(ctx, int(targetExtracted))
	}
	s.cacheSnapshotDuration += time.Since(snapshotStart)
	if targetErr != nil || targetSize == 0 || targetExtracted != targetSize {
		abortErr := e.model.imcAbortSystemCache(ctx, cache)
		e.model.log(ctx, "start-slot", "status", "imc-system-target-snapshot-failed",
			"extracted_bytes", targetExtracted, "expected_bytes", targetSize, "err", errors.Join(targetErr, abortErr))
		return false
	}

	var state []float32
	if ext, ok := e.model.draft.(draftKVExternalizer); ok {
		draftStore := e.model.imcSystemCacheStore(cache, true)
		var draftErr error
		state, draftErr = e.snapshotDraftCheckpoint(ctx, ext, s, draftStore, llama.Pos(boundary))
		if draftErr != nil {
			e.model.log(ctx, "start-slot", "status", "imc-system-draft-snapshot-failed", "err", draftErr)
		}
	} else if cache.draftKVState != nil {
		if err := cache.draftKVState.Reset(ctx); err != nil {
			e.model.log(ctx, "start-slot", "status", "imc-system-draft-reset-failed", "err", err)
		}
	}

	return e.model.imcPublishSystemCache(ctx, cache, state)
}

func contextOutputBudget(promptTokens, requestedMaxTokens, contextWindow int) (int, bool) {
	if promptTokens >= contextWindow {
		return 0, false
	}

	return min(requestedMaxTokens, contextWindow-promptTokens), true
}

func primeSampler(sampler llama.Sampler, tokens []llama.Token, params Params) {
	primeSamplerWith(sampler, tokens, samplerPromptRequired(params), llama.SamplerAccept)
}

func primeSamplerWith(sampler llama.Sampler, tokens []llama.Token, required bool, accept func(llama.Sampler, llama.Token)) {
	if !required {
		return
	}

	for _, token := range tokens {
		if token != llama.TokenNull {
			accept(sampler, token)
		}
	}
}
