package model

import (
	"maps"
	"time"
)

const diagnosticsPublishInterval = 100 * time.Millisecond

// logReuseDiagnostics records completed request work, not selection intent.
// Failed/incomplete and media input counts remain unknown rather than
// presenting accepted submissions or physical media cells as decoded tokens.
func (e *batchEngine) logReuseDiagnostics(s *slot, err error) {
	decodedInput, reusedInput := -1, -1
	countsValid := err == nil && s.job.ctx.Err() == nil &&
		s.job.object == ObjectChatText && !s.useMRoPE && !s.job.imcSessionMedia &&
		s.inputTokensSubmitted+s.reusedPromptTokens == s.nPrompt
	if countsValid {
		decodedInput = s.inputTokensSubmitted
		reusedInput = s.reusedPromptTokens
	}

	e.model.log(s.job.ctx, "resident-reuse",
		"id", s.job.id, "slot", s.id, "seq", s.seqID,
		"outcome", s.reuseOutcome, "reason", s.reuseReason,
		"request_status", lifecycleStatus(err), "cancelled", s.job.ctx.Err() != nil,
		"imc_enabled", e.model.cfg.IncrementalCache(), "cache_read_only", s.job.params.CacheReadOnly,
		"match_kind", s.job.imcMatchKind,
		"input_counts_valid", countsValid,
		"decoded_input_tokens", decodedInput, "reused_input_tokens", reusedInput,
		"submitted_text_input_tokens", s.inputTokensSubmitted,
		"restore_bytes", s.cacheRestoreBytes,
		"restore_ms", s.cacheRestoreDuration.Seconds()*1000,
		"snapshot_bytes", s.cacheSnapshotBytes,
		"checkpoint_ms", s.cacheSnapshotDuration.Seconds()*1000,
		"extraction_ms", s.cacheExtractionDuration.Seconds()*1000)
}

// BatchGenerationContribution describes one slot's generation rows in the
// latest logical batch.
type BatchGenerationContribution struct {
	SlotID int
	Rows   int
	Mode   string
}

// BatchSlotSnapshot describes one generation slot at a batch-loop boundary.
type BatchSlotSnapshot struct {
	ID                      int
	Phase                   string
	RequestID               string
	RequestAge              time.Duration
	PrefillOwner            bool
	PromptTokens            int
	PrefilledTokens         int
	PrefillRemaining        int
	GeneratedTokens         int
	PastTokens              int
	GenerationMode          string
	GenerationRows          int
	IMCPreparedTokens       int
	IMCTotalTokens          int
	IMCPreparationRemaining int
	SpeculativeRollbacks    map[string]uint64
}

// BatchEngineSnapshot describes the latest immutable scheduler state published
// by a model's generation batch engine.
type BatchEngineSnapshot struct {
	Iteration               uint64
	PrefillBatchSize        int
	NBatch                  int
	NUBatch                 int
	MTP                     bool
	NDraft                  int
	QueuedRequests          int
	PendingRequests         int
	PrefillSelectorStart    int
	PrefillSelectorSelected int
	PrefillSelectorNext     int
	EligiblePrefillSlots    []int
	IMCSelectorStart        int
	IMCSelectorSelected     int
	IMCSelectorNext         int
	EligibleIMCSlots        []int
	GenerationRows          int
	PrefillRows             int
	TotalRows               int
	GenerationContributions []BatchGenerationContribution
	Slots                   []BatchSlotSnapshot
	SpeculativeRollbacks    map[string]uint64
}

func (e *batchEngine) publishDiagnostics(force bool) {
	now := time.Now()
	if !force && now.Sub(e.diagnosticLastPublished) < diagnosticsPublishInterval {
		return
	}

	snapshot := BatchEngineSnapshot{
		Iteration:               e.batchIteration,
		PrefillBatchSize:        e.model.cfg.PrefillBatchSize(),
		NBatch:                  e.model.cfg.EffectiveNBatch(),
		NUBatch:                 e.model.cfg.EffectiveNUBatch(),
		QueuedRequests:          len(e.requestQ),
		PendingRequests:         len(e.pendingJobs),
		PrefillSelectorStart:    e.diagnosticPrefillStart,
		PrefillSelectorSelected: e.diagnosticPrefillSelected,
		PrefillSelectorNext:     e.prefillNext,
		EligiblePrefillSlots:    e.prefillSlotIDs(),
		IMCSelectorStart:        e.diagnosticIMCStart,
		IMCSelectorSelected:     e.diagnosticIMCSelected,
		IMCSelectorNext:         e.imcPrepNext,
		EligibleIMCSlots:        e.imcPreparationSlotIDs(),
		GenerationRows:          e.diagnosticGenerationRows,
		TotalRows:               e.batch.len(),
		GenerationContributions: append([]BatchGenerationContribution(nil), e.diagnosticGeneration...),
		Slots:                   make([]BatchSlotSnapshot, len(e.slots)),
		SpeculativeRollbacks:    maps.Clone(e.specTargetRollbacks),
	}
	snapshot.PrefillRows = max(snapshot.TotalRows-snapshot.GenerationRows, 0)

	if e.model.draft != nil {
		snapshot.MTP = e.model.draft.mtp()
		snapshot.NDraft = e.model.draft.core().nDraft
	}

	for i, s := range e.slots {
		snapshot.Slots[i] = e.slotSnapshot(now, s)
	}

	e.diagnosticLastPublished = now
	e.diagnostics.Store(&snapshot)
}

func (e *batchEngine) slotSnapshot(now time.Time, s *slot) BatchSlotSnapshot {
	snapshot := BatchSlotSnapshot{
		ID:              s.id,
		Phase:           "idle",
		PrefillOwner:    s.id == e.diagnosticPrefillSelected,
		PromptTokens:    s.nPrompt,
		PrefilledTokens: s.nPrefilled,
		GeneratedTokens: s.reasonTokens + s.completionTokens,
		PastTokens:      int(s.nPast),
		GenerationMode:  generationMode(e, s),
	}

	for _, contribution := range e.diagnosticGeneration {
		if contribution.SlotID == s.id {
			snapshot.GenerationRows = contribution.Rows
			break
		}
	}

	if !s.active {
		return snapshot
	}

	snapshot.RequestID = s.job.id
	snapshot.SpeculativeRollbacks = maps.Clone(s.specTargetRollbacks)
	if !s.job.requestStart.IsZero() {
		snapshot.RequestAge = now.Sub(s.job.requestStart)
	}

	switch {
	case s.mediaSetup != nil && !s.mediaSetup.ready:
		snapshot.Phase = "media-prepare"

	case s.imcRestoring:
		snapshot.Phase = "imc-restore"

	case s.imcPrep != nil:
		snapshot.Phase = "prefill-imc"
		snapshot.IMCPreparedTokens = s.imcPrep.nextToken
		snapshot.IMCTotalTokens = len(s.job.imcNewCacheTokens)
		if media := s.imcPrep.media; media != nil {
			snapshot.Phase = "media-prefill"
			snapshot.IMCPreparedTokens = media.physicalKVCells
			if s.imcPrep.cacheIdx > 0 {
				snapshot.IMCPreparedTokens += s.job.imcExpectedTokens
			}
			snapshot.IMCTotalTokens = media.totalPhysicalTokens
		}
		snapshot.IMCPreparationRemaining = max(snapshot.IMCTotalTokens-snapshot.IMCPreparedTokens, 0)

	case s.prefillTokens != nil:
		snapshot.Phase = "prefill"
		snapshot.PrefillRemaining = max(len(s.prefillTokens)-s.nPrefilled, 0)

	case s.mediaPrefilling || s.inputChunks != 0:
		snapshot.Phase = "media-prefill"

	case s.prefillDone:
		snapshot.Phase = "generation"

	default:
		snapshot.Phase = "starting"
	}

	return snapshot
}

func generationMode(e *batchEngine, s *slot) string {
	switch {
	case !s.active || !s.prefillDone:
		return ""
	case s.useMRoPE:
		return "mrope"
	case e.model.draft == nil:
		return "ordinary"
	case !e.model.cfg.speculationPlan.Active():
		return "ordinary-draft-unavailable"
	case e.model.draft.mtp() && s.mtp.Disabled:
		return "ordinary-mtp-disabled"
	case e.model.draft.mtp():
		return "mtp"
	default:
		return "speculative"
	}
}

// BatchEngineSnapshot returns the latest generation scheduler snapshot. Models
// used only for embeddings or reranking do not have a generation batch engine.
func (m *Model) BatchEngineSnapshot() (BatchEngineSnapshot, bool) {
	if m.batch == nil {
		return BatchEngineSnapshot{}, false
	}

	snapshot := m.batch.diagnostics.Load()
	if snapshot == nil {
		return BatchEngineSnapshot{}, false
	}

	result := *snapshot
	result.EligiblePrefillSlots = append([]int(nil), snapshot.EligiblePrefillSlots...)
	result.EligibleIMCSlots = append([]int(nil), snapshot.EligibleIMCSlots...)
	result.GenerationContributions = append([]BatchGenerationContribution(nil), snapshot.GenerationContributions...)
	result.Slots = append([]BatchSlotSnapshot(nil), snapshot.Slots...)
	result.SpeculativeRollbacks = maps.Clone(snapshot.SpeculativeRollbacks)

	for i := range result.Slots {
		result.Slots[i].SpeculativeRollbacks = maps.Clone(snapshot.Slots[i].SpeculativeRollbacks)
	}

	return result, true
}
