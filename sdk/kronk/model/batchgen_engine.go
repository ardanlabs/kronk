package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// batchEngine manages parallel generation inference slots.
type batchEngine struct {
	model            *Model
	nSlots           int
	slots            []*slot
	reasoningClosers map[string][]llama.Token
	batch            *extendedBatch
	requestQ         chan *chatJob
	wakeCh           chan struct{}
	admissionCh      chan struct{}
	shutdownCh       chan struct{}
	admissionMu      sync.RWMutex
	loopDone         chan struct{}
	cleanupOnce      sync.Once
	stopped          atomic.Bool

	// pendingJobs holds jobs that were dequeued from requestQ but couldn't
	// be assigned to a slot yet (e.g., all slots busy, media slot occupied).
	// Checked before reading requestQ in fillSlots.
	pendingJobs []*chatJob

	// batchReleased quarantines slots released after the current shared batch
	// starts assembling. Their staged rows remain in batch until decode, so the
	// slot's stable seqID must not be reassigned in the same iteration. After
	// decode, those sequences are cleared again to remove any staged rows that
	// were written after finishSlot's initial clear.
	batchReleased        []bool
	batchAssembling      bool
	consumingSpecOutputs bool
	batchIteration       uint64
	imcPrepNext          int
	prefillNext          int
	mediaNext            int
	diagnostics          atomic.Pointer[BatchEngineSnapshot]
	speculation          speculation.Controller
	targetDecode         time.Duration     // Shared generation batch, including native synchronization.
	decodedPrefill       *extendedBatch    // Borrowed only during AfterPrefill, under decodeMu.
	specTargetRollbacks  map[string]uint64 // Successful target recoveries over this engine's lifetime

	// Diagnostics below are owned by processLoop and copied into diagnostics
	// at batch-loop boundaries for concurrent observers.
	diagnosticPrefillStart    int
	diagnosticPrefillSelected int
	diagnosticIMCStart        int
	diagnosticIMCSelected     int
	diagnosticGenerationRows  int
	diagnosticGeneration      []BatchGenerationContribution
	diagnosticLastPublished   time.Time

	// Reused across iterations; ordinary progress is applied only after a
	// successful submission, before speculative synchronization and sampling.
	stagedGeneration []stagedSlotProgress
	stagedText       []stagedTextPrefill
	textBatch        llama.Batch // Lazily allocated for output-free text prefill.

	// Isolated media and IMC replay with draft handoff share this batch.
	// Neither stages rows in the shared generation batch.
	mropeBatch *extendedBatch
}

// newBatchEngine creates a new batch engine for parallel inference.
func newBatchEngine(m *Model, nSlots int) (*batchEngine, error) {
	batch, err := newExtendedBatch(m.lctx)
	if err != nil {
		return nil, fmt.Errorf("new batch engine: %w", err)
	}

	mropeBatch, err := newExtendedBatch(m.lctx)
	if err != nil {
		_ = batch.free()
		return nil, fmt.Errorf("new batch engine M-RoPE batch: %w", err)
	}

	// Initialize slots. Each slot owns a state machine instance produced
	// by the model's parser plugin. State machines are stateful
	// per-slot — never share one across slots.
	slots := make([]*slot, nSlots)
	for i := range slots {
		seqID := llama.SeqId(i)
		slots[i] = &slot{
			id:           i,
			seqID:        seqID,
			seqIDs:       []llama.SeqId{seqID}, // Pre-allocate for batch entries.
			stateMachine: m.parser.NewStateMachine(),
		}
		slots[i].classic.Reset()
	}

	e := batchEngine{
		model:                     m,
		nSlots:                    nSlots,
		slots:                     slots,
		reasoningClosers:          m.resolveReasoningClosers(slots[0].stateMachine),
		batch:                     batch,
		mropeBatch:                mropeBatch,
		requestQ:                  make(chan *chatJob, nSlots*m.cfg.QueueDepth()),
		wakeCh:                    make(chan struct{}, 1),
		admissionCh:               make(chan struct{}),
		shutdownCh:                make(chan struct{}),
		loopDone:                  make(chan struct{}),
		batchReleased:             make([]bool, nSlots),
		diagnosticPrefillSelected: -1,
		diagnosticIMCSelected:     -1,
	}
	e.speculation = newSpeculationController(&e)
	e.publishDiagnostics(true)

	m.log(context.Background(), "batch-engine", "status", "mrope-batch-alloc", "nbatch", m.cfg.EffectiveNBatch())

	return &e, nil
}

// start begins the batch processing loop.
func (e *batchEngine) start(ctx context.Context) {
	go e.processLoop(ctx)
	e.model.log(ctx, "batch-engine", "status", "started", "slots", e.nSlots)
}

// stop closes admission, signals shutdown, and waits for completion.
func (e *batchEngine) stop(ctx context.Context) error {
	if !e.stopped.CompareAndSwap(false, true) {
		select {
		case <-e.loopDone:
			e.cleanupSamplers()
			return nil

		case <-ctx.Done():
			return fmt.Errorf("stop batch engine: %w", ctx.Err())
		}
	}

	// Prevent new submissions, then wait for submissions that were already in
	// progress to commit or observe admissionCh. Only after that barrier is it
	// safe to let processLoop drain the request queue.
	close(e.admissionCh)
	e.admissionMu.Lock()
	close(e.shutdownCh)
	e.admissionMu.Unlock()

	select {
	case <-e.loopDone:
		e.cleanupSamplers()

	case <-ctx.Done():
		return fmt.Errorf("stop batch engine: %w", ctx.Err())
	}

	e.model.log(ctx, "batch-engine", "status", "stopped")
	return nil
}

func (e *batchEngine) cleanupSamplers() {
	e.cleanupOnce.Do(func() {
		// Free samplers - batch is freed separately in Unload.
		for _, s := range e.slots {
			if s.sampler != 0 {
				llama.SamplerFree(s.sampler)
				s.sampler = 0
			}
		}
	})
}

// freeBatch frees the batch buffer. Called from Model.Unload.
func (e *batchEngine) freeBatch() {
	if e.textBatch.Token != nil {
		if err := llama.BatchFree(e.textBatch); err != nil {
			e.model.log(context.Background(), "batch-engine", "status", "free-text-batch", "err", err)
		}
		e.textBatch = llama.Batch{}
	}
	_ = e.batch.free()
	_ = e.mropeBatch.free()
}

// submit adds a job to the processing queue.
func (e *batchEngine) submit(job *chatJob) error {
	e.admissionMu.RLock()
	defer e.admissionMu.RUnlock()

	if e.stopped.Load() {
		return fmt.Errorf("submit: engine shutting down")
	}

	select {
	case e.requestQ <- job:
		e.wake()
		return nil

	case <-e.admissionCh:
		return fmt.Errorf("submit: engine shutting down")

	case <-job.ctx.Done():
		return job.ctx.Err()
	}
}

func (e *batchEngine) wake() {
	select {
	case e.wakeCh <- struct{}{}:
	default:
	}
}

// processLoop is the main batch processing goroutine. Active work continues
// immediately; when idle, the loop sleeps until submit signals new work.
func (e *batchEngine) processLoop(ctx context.Context) {
	defer close(e.loopDone)

	buf := make([]byte, 32*1024)

	for {
		select {
		case <-e.shutdownCh:
			e.drainSlots()
			return

		default:
		}

		if e.hasRunnableSlots() || len(e.requestQ) > 0 {
			e.processBatch(ctx, buf)
			continue
		}

		// If every slot is parked, queued cancellations must still release
		// their stream and IMC reservation without waiting for a reader.
		var stops []func() bool
		for _, job := range e.pendingJobs {
			stops = append(stops, context.AfterFunc(job.ctx, e.wake))
		}
		select {
		case <-e.shutdownCh:
		case job := <-e.requestQ:
			e.enqueuePendingJob(job)
		case <-e.wakeCh:
		}
		for _, stop := range stops {
			stop()
		}
	}
}

// Pending prefill decisions belong to one tray. The engine reuses the
// generation and text progress buffers across trays.
type batchPrefill struct {
	next          int
	media         *stagedMediaContribution
	mediaIdx      int
	isolated      *slot
	logIMC        bool
	contributions string
}

func (e *batchEngine) processBatch(ctx context.Context, buf []byte) {
	defer func() { e.publishDiagnostics(!e.hasActiveSlots()) }()
	e.beginBatch()
	trackIMC := e.admitBatch(buf)
	e.speculation.Prepare()
	e.stageGeneration()
	var pending batchPrefill
	e.stageTextPrefill(&pending, trackIMC)
	e.stageMediaPrefill(&pending)

	if e.batch.len() == 0 {
		e.batchAssembling = false
	} else {
		started, err := e.decodeBatch(ctx, pending.media)
		if err != nil {
			for _, s := range e.slots {
				e.finishSlot(s, err)
			}
			e.batchAssembling = false
			return
		}
		e.commitBatch(ctx, &pending, started)
		e.consumeTargetOutputs(ctx, buf)
	}
	if pending.isolated != nil {
		e.processIsolatedMediaSlot(pending.isolated, pending.mediaIdx, buf)
	}
}

func (e *batchEngine) consumeTargetOutputs(ctx context.Context, buf []byte) {
	e.consumingSpecOutputs = e.speculation.Enabled()
	e.speculation.AfterTargetDecode(buf)
	if e.consumingSpecOutputs && slices.Contains(e.batchReleased, true) {
		e.model.decodeMu.Lock()
		e.clearReleasedRows(ctx)
		e.model.decodeMu.Unlock()
	}
	e.consumingSpecOutputs = false
	for _, s := range e.slots {
		if s.finishPending {
			s.finishPending = false
			e.finishSlotNow(s, s.finishErr)
			continue
		}
		if s.recoveryRequested {
			s.recoveryRequested = false
			e.captureResidentRecovery(s)
		}
	}
}

func (e *batchEngine) beginBatch() {
	e.batchIteration++
	e.diagnosticPrefillStart = e.prefillNext
	e.diagnosticPrefillSelected = -1
	e.diagnosticIMCStart = e.imcPrepNext
	e.diagnosticIMCSelected = -1
	e.diagnosticGenerationRows = 0
	e.diagnosticGeneration = e.diagnosticGeneration[:0]

	// Clear the batch.
	e.batch.clear()
	clear(e.stagedGeneration)
	e.stagedGeneration = e.stagedGeneration[:0]
	clear(e.batchReleased)

	e.speculation.BeginBatch()

	e.releaseCanceledSlots()
}

func (e *batchEngine) admitBatch(buf []byte) bool {
	// A slot released after this point is quarantined until the next iteration
	// so two requests can never contribute rows for the same stable seqID to
	// one llama.Decode.
	e.batchAssembling = true

	// Bind queued jobs to every available slot before advancing IMC
	// preparation. Text/media builds and extensions return from startSlot without
	// staging shared rows, so requests arriving while another prompt is being
	// prepared can still claim free slots immediately. If another start path did
	// stage rows during admission, defer direct IMC decoding until the next
	// iteration rather than mutating context behind an assembled batch.
	e.resumeMediaSetup(buf)
	e.fillSlots(buf)
	trackIMCSchedule := e.hasIMCPreparation()
	if e.batch.len() == 0 && trackIMCSchedule {
		e.advanceIMCPreparation(buf)
	}

	return trackIMCSchedule
}

func (e *batchEngine) stageGeneration() {
	// Add generation tokens first. An ordinary slot contributes one row, while
	// a speculative slot can contribute the sampled token plus its draft rows.
	// Adding these before prefill keeps output responsive and lets prefill use
	// only the tray capacity that remains.
	batchRowsBeforeGeneration := e.batch.len()
	for _, s := range e.slots {
		if !s.active || !s.prefillDone {
			continue
		}

		// Check if client cancelled.
		if s.job.ctx.Err() != nil {
			e.finishSlot(s, s.job.ctx.Err())
			continue
		}

		if int(s.nPast) >= e.model.cfg.ContextWindow() {
			e.finishSlot(s, fmt.Errorf("generation reached context window of %d tokens", e.model.cfg.ContextWindow()))
			continue
		}

		// A newly admitted request may have filled the logical batch during
		// startSlot. Defer existing generation rows to the next iteration rather
		// than overflowing the batch; the new request's prefill is decoded first.
		if e.batch.len() >= e.model.cfg.EffectiveNBatch() {
			s.iBatch = -1
			e.diagnosticGeneration = append(e.diagnosticGeneration, BatchGenerationContribution{
				SlotID: s.id,
				Mode:   "deferred-nbatch",
			})
			continue
		}

		// llama.cpp expands a token's linear position into its M-RoPE text
		// position, including MTP proposal and verification rows. Classic
		// drafts still cannot reconstruct a media prefix.
		if s.useMRoPE && (e.model.draft == nil || !e.model.draft.mtp()) {
			e.stageSingleToken(s, "mrope-shared")
			continue
		}

		generation, err := e.speculation.PlanGeneration(s.id)
		if err != nil {
			e.finishSlot(s, err)
			continue
		}
		if len(generation.Candidates) > 0 {
			e.stageSpeculativeTokens(s, generation)
			continue
		}
		e.stageSingleToken(s, "ordinary")
	}
	e.diagnosticGenerationRows = e.batch.len() - batchRowsBeforeGeneration
}

func (e *batchEngine) stageSpeculativeTokens(s *slot, generation speculation.Generation) {
	batchStart := e.batch.len()
	if _, err := e.batch.addToken(s.sampled, s.nPast, s.seqIDs, extendedBatchOutputLogits); err != nil {
		e.finishSlot(s, fmt.Errorf("add speculative base token: %w", err))
		return
	}
	for i, tok := range generation.Candidates {
		if _, err := e.batch.addToken(tok, s.nPast+llama.Pos(1+i), s.seqIDs, extendedBatchOutputLogits); err != nil {
			rollbackErr := e.batch.truncate(batchStart)
			e.finishSlot(s, fmt.Errorf("add speculative draft token %d: %w", i, errors.Join(err, rollbackErr)))
			return
		}
	}

	targetRange := speculation.TargetRange{
		Start:   int32(batchStart),
		Count:   int32(1 + len(generation.Candidates)),
		BasePos: s.nPast,
	}
	if err := e.speculation.CommitGeneration(s.id, generation.Candidates, targetRange); err != nil {
		rollbackErr := e.batch.truncate(batchStart)
		e.finishSlot(s, errors.Join(err, rollbackErr))
		return
	}
	e.diagnosticGeneration = append(e.diagnosticGeneration, BatchGenerationContribution{
		SlotID: s.id,
		Rows:   int(targetRange.Count),
		Mode:   generation.Mode,
	})
	s.iBatch = -1
}

func (e *batchEngine) stageSingleToken(s *slot, mode string) {
	idx, err := e.batch.addToken(s.sampled, s.nPast, s.seqIDs, extendedBatchOutputLogits)
	if err != nil {
		prefix := "add generation token"
		if mode == "mrope-shared" {
			prefix = "add M-RoPE generation token"
		}
		e.finishSlot(s, fmt.Errorf("%s: %w", prefix, err))
		return
	}
	e.stagedGeneration = append(e.stagedGeneration, stagedSlotProgress{
		slot: s, nextPast: s.nPast + 1, outputIndex: idx,
	})
	e.speculation.TargetRowsStaged(s.id, speculation.TargetRange{
		Start:   idx,
		Count:   1,
		BasePos: s.nPast,
	})
	e.diagnosticGeneration = append(e.diagnosticGeneration, BatchGenerationContribution{
		SlotID: s.id,
		Rows:   1,
		Mode:   mode,
	})
}

func (e *batchEngine) stageTextPrefill(p *batchPrefill, trackIMCSchedule bool) {
	iteration := e.batchIteration
	generationRows := e.batch.len()
	e.stagedText = e.stagedText[:0]
	selectorStart := e.prefillNext
	s, first := e.nextPrefillSlot()
	logPrefill := s != nil && e.model.cfg.Log != nil
	logIMC := trackIMCSchedule && e.diagnosticGenerationRows > 0 && e.model.cfg.Log != nil
	var generationContributions string
	if logPrefill || logIMC {
		generationContributions = formatGenerationContributions(e.diagnosticGeneration)
	}
	p.logIMC, p.contributions = logIMC, generationContributions
	p.next = selectorStart
	e.diagnosticPrefillStart = selectorStart
	if logPrefill && e.batch.len() >= e.model.cfg.EffectiveNBatch() {
		e.model.log(s.job.ctx, "batch-engine", "status", "prefill-deferred",
			"iteration", iteration,
			"slot", s.id,
			"prefill_slots", fmt.Sprint(e.prefillSlotIDs()),
			"generation_contributions", generationContributions,
			"selector_start", selectorStart,
			"selector_selected", first,
			"selector_next", e.prefillNext,
			"generation_rows", generationRows,
			"tray_tokens", e.batch.len(),
			"nbatch", e.model.cfg.EffectiveNBatch(),
			"nubatch", e.model.cfg.EffectiveNUBatch())
	}
	if s == nil || generationRows >= e.model.cfg.EffectiveNBatch() {
		return
	}

	// Share one budget in cursor order. Completed prompts remain eligible
	// until commit, so visit each slot at most once, even after wrapping.
	decision := e.prefillDecision(s)
	decision.capAt(e.model.cfg.EffectiveNBatch()-generationRows, "batch-capacity")
	for offset := range e.slots {
		idx := (first + offset) % len(e.slots)
		s := e.slots[idx]
		if !s.active || s.prefillTokens == nil {
			continue
		}
		beforeSlot := e.batch.len()
		s.recordPrefillSelection()
		stagedPrefill, ok := e.addPrefillChunk(s, decision.limit)
		if !ok {
			if s.job != nil {
				e.finishSlot(s, e.slotCancelError(s))
			}
			continue
		}
		if stagedPrefill.slot == nil {
			continue
		}
		e.stagedText = append(e.stagedText, stagedPrefill)
		e.diagnosticPrefillSelected = idx
		p.next = idx
		if stagedPrefill.complete {
			p.next = (idx + 1) % len(e.slots)
		}
		if logPrefill {
			e.model.log(s.job.ctx, "batch-engine", "status", "prefill-scheduled",
				"iteration", iteration,
				"id", s.job.id,
				"slot", s.id,
				"configured_chunk_limit", decision.configured, "effective_chunk_limit", decision.limit,
				"chunk_limit_reason", decision.reason, "available_slots", decision.available,
				"generating_slots", decision.generating, "preparing_slots", decision.preparing,
				"prefill_slots", fmt.Sprint(e.prefillSlotIDs()),
				"generation_contributions", generationContributions,
				"chunk_tokens", e.batch.len()-beforeSlot,
				"prefill_remaining", len(s.prefillTokens)-stagedPrefill.nextPrefilled,
				"prefill_complete", stagedPrefill.complete,
				"selector_start", selectorStart,
				"selector_selected", idx,
				"selector_next", p.next,
				"next_slot", p.next,
				"generation_rows", generationRows,
				"tray_tokens", e.batch.len(),
				"nbatch", e.model.cfg.EffectiveNBatch(),
				"nubatch", e.model.cfg.EffectiveNUBatch())
		}
		remaining := decision.limit - (e.batch.len() - beforeSlot)
		if !stagedPrefill.complete || remaining == 0 {
			break
		}
		decision.capAt(remaining, "remaining-budget")
	}
}

func (e *batchEngine) stageMediaPrefill(p *batchPrefill) {
	iteration := e.batchIteration
	// Process at most one media contribution per iteration. The planner admits
	// compatible causal text or embedding rows to the shared tray and leaves
	// unsupported, unknown, non-causal, or capacity-constrained work on the
	// existing isolated path.
	mediaSlot, mediaIdx := e.nextMediaSlot()
	var stagedMedia *stagedMediaContribution
	if mediaSlot != nil {
		plan := e.planMediaSlot(mediaSlot)
		e.model.log(mediaSlot.job.ctx, "batch-engine", "status", "media-plan",
			"iteration", iteration,
			"slot", mediaSlot.id,
			"mode", plan.mode.String(),
			"rows", plan.rows,
			"input-mixing", e.model.modelInfo.profile.Batch.InputMixing,
			"mrope", mediaSlot.useMRoPE,
			"non-causal", mediaSlot.useNonCausal)
		switch plan.mode {
		case batchExecutionShared:
			var err error
			stagedMedia, err = e.stageMediaSlot(mediaSlot, plan)
			if err != nil {
				e.finishSlot(mediaSlot, err)
				e.mediaNext = (mediaIdx + 1) % len(e.slots)
			}
			mediaSlot = nil

		case batchExecutionDeferred:
			mediaSlot = nil
		}
	}

	p.isolated, p.mediaIdx, p.media = mediaSlot, mediaIdx, stagedMedia
}

func (e *batchEngine) decodeBatch(ctx context.Context, stagedMedia *stagedMediaContribution) (time.Time, error) {
	// Publish the assembled tray before native decode so a slow decode remains
	// visible to diagnostics clients while it is in progress.
	e.publishDiagnostics(false)

	// Defensive check: batch tokens must not exceed NBatch.
	nBatch := e.model.cfg.EffectiveNBatch()
	if e.batch.len() > nBatch {
		e.model.log(ctx, "process-batch", "ERROR", "batch-overflow",
			"batch_tokens", e.batch.len(),
			"nbatch_limit", nBatch,
			"slots", e.nSlots)

		// Log per-slot state for debugging.
		for _, s := range e.slots {
			if s.active {
				e.model.log(ctx, "process-batch", "slot-state",
					"slot", s.id,
					"prefill_remaining", max(0, len(s.prefillTokens)-s.nPrefilled),
					"prefill_done", s.prefillDone,
					"n_past", s.nPast,
					"i_batch", s.iBatch)
			}
		}

		return time.Time{}, fmt.Errorf("process-batch: %d tokens exceeds NBatch limit of %d", e.batch.len(), nBatch)
	}

	// Lock to prevent concurrent decode with cache population.
	decodeStarted := time.Now()
	e.model.decodeMu.Lock()
	var nativeStarted time.Time
	if e.model.draft != nil && e.diagnosticGenerationRows > 0 {
		nativeStarted = time.Now()
	}
	// Only ordinary, output-free text can remain in flight. A loaded projector
	// does not consume target outputs; draft contexts can consume them even
	// when no logits were requested.
	released := slices.Contains(e.batchReleased, true)
	deferCompletion := e.model.draft == nil && e.batch.outputFreeText() && !released
	e.model.pendingDecode = true
	var ret int32
	var err error
	if deferCompletion {
		ret, err = e.decodeTextBatch()
	} else {
		ret, err = e.batch.process(llama.ProcessTypeDecode)
	}
	// A failed decode may also leave earlier submissions or partial work in
	// flight. Complete it before diagnostics and sequence cleanup.
	if err != nil || ret != 0 || !deferCompletion {
		err = errors.Join(err, e.model.synchronizeDecode())
	}
	e.targetDecode = 0
	if !nativeStarted.IsZero() {
		e.targetDecode = time.Since(nativeStarted)
	}
	if err == nil && ret == 0 {
		if stagedMedia != nil && stagedMedia.slot.active {
			// Media is the final contribution in the tray. Consume its dense
			// target states while the projector output and batch rows are valid.
			err = e.afterDraftPrefill(stagedMedia.slot, e.batch, stagedMedia.rowStart, stagedMedia.nextPast)
		}
	}
	// A successful speculative decode still has borrowed outputs. Defer even the
	// second clear of slots released while this batch was being assembled.
	if released && (err != nil || ret != 0 || !e.speculation.Enabled()) {
		e.clearReleasedRows(ctx)
	}
	e.model.decodeMu.Unlock()
	e.batchAssembling = false

	if err != nil || ret != 0 {
		e.logDecodeError(ctx, ret, err)
		return decodeStarted, decodeError(ret, err)
	}
	return decodeStarted, nil
}

// clearReleasedRows runs under decodeMu after the original job has ended.
func (e *batchEngine) clearReleasedRows(ctx context.Context) {
	for i, released := range e.batchReleased {
		if !released {
			continue
		}
		seq := e.slots[i].seqID
		removed, err := llama.MemorySeqRm(e.model.mem, seq, -1, -1)
		if err != nil || !removed {
			e.model.log(ctx, "batch-engine", "status", "released-rows-cleanup-failed", "slot", i, "seq", seq, "removed", removed, "err", err)
		}
	}
}

func (e *batchEngine) commitBatch(ctx context.Context, p *batchPrefill, decodeStarted time.Time) {
	// Submission succeeded. Output-free text may still be in flight; do not
	// add a completion wait here. Released slots cannot be reused in this tray
	// and must not receive pending progress after their state has been reset.
	for _, progress := range e.stagedGeneration {
		if progress.slot.active {
			progress.commit()
		}
	}
	for _, progress := range e.stagedText {
		if progress.slot.active {
			progress.commit()
		}
	}
	if len(e.stagedText) > 0 {
		e.prefillNext = p.next
	}
	if p.logIMC {
		e.model.log(ctx, "batch-engine", "status", "imc-generation-decoded",
			"iteration", e.batchIteration,
			"generation_contributions", p.contributions,
			"generation_rows", e.diagnosticGenerationRows, "tray_tokens", e.batch.len(),
			"elapsed", fmtDur(time.Since(decodeStarted)))
	}
	if p.media != nil && p.media.slot.active {
		p.media.commit()
		e.mediaNext = (p.mediaIdx + 1) % len(e.slots)
	}
}

func needsTargetSpecSnapshot(memory modelprofile.MemorySemantics, rollbackDepth uint32, draftCount int) bool {
	return memory == modelprofile.MemoryRecurrent && int(rollbackDepth) < draftCount
}

func (e *batchEngine) maxDraftForSlot(s *slot, configured int) int {
	maxDraft := min(configured, e.model.cfg.ContextWindow()-int(s.nPast)-2)
	maxDraft = min(maxDraft, e.model.cfg.EffectiveNBatch()-e.batch.len()-1)

	remainingTokens := s.job.params.MaxTokens - (s.reasonTokens + s.completionTokens)
	if remainingTokens > 0 {
		maxDraft = min(maxDraft, remainingTokens-1)
	}

	return max(maxDraft, 0)
}
