package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const diagnosticsPublishInterval = 100 * time.Millisecond

// BatchGenerationContribution describes one slot's generation rows in the
// latest logical batch.
type BatchGenerationContribution struct {
	SlotID int
	Rows   int
	Mode   string
}

func formatGenerationContributions(rows []BatchGenerationContribution) string {
	if len(rows) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.Grow(2 + len(rows)*len("slot=0,rows=1,mode=ordinary "))
	b.WriteByte('[')
	for i, row := range rows {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "slot=%d,rows=%d,mode=%s", row.SlotID, row.Rows, row.Mode)
	}
	b.WriteByte(']')
	return b.String()
}

// BatchRequestPerformance reports queue-inclusive first-token latency, uncached
// prompt tokens per second in the slot, and output tokens per second after the
// first token. Zero indicates a measurement is not yet available.
type BatchRequestPerformance struct {
	TTFT       time.Duration
	PrefillTPS float64
	TPS        float64
}

// BatchCompletedRequest describes a successfully delivered generation request.
type BatchCompletedRequest struct {
	SlotID          int
	RequestID       string
	CompletedAt     time.Time
	Duration        time.Duration
	UncachedTokens  int
	GeneratedTokens int
	BatchRequestPerformance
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
	BatchRequestPerformance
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
	RecentRequests          []BatchCompletedRequest // Last 10 successful requests, newest first.
	SpeculativeRollbacks    map[string]uint64
}

func (s *slot) requestPerformance(tps float64) BatchRequestPerformance {
	var perf BatchRequestPerformance
	if s.startTime.IsZero() {
		return perf
	}
	if !s.job.requestStart.IsZero() {
		perf.TTFT = s.startTime.Sub(s.job.requestStart)
	}
	if s.ttft > 0 {
		perf.PrefillTPS = float64(max(s.nPrompt-s.reusedPromptTokens, 0)) / s.ttft.Seconds()
	}
	perf.TPS = tps
	return perf
}

func (e *batchEngine) recordCompletedRequest(s *slot, usage Usage, now time.Time) {
	// Published snapshots share this immutable slice until the next completion.
	const limit = 10
	recent := make([]BatchCompletedRequest, min(len(e.diagnosticRecent)+1, limit))
	recent[0] = BatchCompletedRequest{
		SlotID:                  s.id,
		RequestID:               s.job.id,
		CompletedAt:             now,
		Duration:                now.Sub(s.job.requestStart),
		UncachedTokens:          max(s.nPrompt-s.reusedPromptTokens, 0),
		GeneratedTokens:         usage.CompletionTokens,
		BatchRequestPerformance: s.requestPerformance(usage.TokensPerSecond),
	}
	copy(recent[1:], e.diagnosticRecent)
	e.diagnosticRecent = recent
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
		RecentRequests:          e.diagnosticRecent,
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

	if !s.active && s.delivery == nil {
		return snapshot
	}

	snapshot.RequestID = s.job.id
	snapshot.SpeculativeRollbacks = maps.Clone(s.specTargetRollbacks)
	if !s.job.requestStart.IsZero() {
		snapshot.RequestAge = now.Sub(s.job.requestStart)
	}
	snapshot.BatchRequestPerformance = s.requestPerformance(generationTPS(snapshot.GeneratedTokens, now.Sub(s.startTime)))

	switch {
	case s.delivery != nil:
		snapshot.Phase = "delivery"

	case s.mediaSetup != nil && !s.mediaSetup.ready:
		snapshot.Phase = "media-prepare"

	case s.imcRestoring:
		snapshot.Phase = "imc-restore"

	case s.imcPrep != nil:
		snapshot.Phase = "prefill-imc"
		snapshot.IMCPreparedTokens = s.imcPrep.nextToken
		snapshot.IMCTotalTokens = len(s.imcPrep.tokens)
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
	result.RecentRequests = slices.Clone(snapshot.RecentRequests)
	result.SpeculativeRollbacks = maps.Clone(snapshot.SpeculativeRollbacks)

	for i := range result.Slots {
		result.Slots[i].SpeculativeRollbacks = maps.Clone(snapshot.Slots[i].SpeculativeRollbacks)
	}

	return result, true
}
