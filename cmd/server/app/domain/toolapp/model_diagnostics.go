package toolapp

import (
	"encoding/json"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/pool"
)

// IMCSessionDetail provides the current state of one allocated IMC cache
// entry.
type IMCSessionDetail struct {
	ModelID        string    `json:"model_id"`
	ID             int       `json:"id"`
	State          string    `json:"state"`
	Context        int       `json:"context"`
	Allocated      int       `json:"allocated"`
	TotalAllocated int       `json:"total_allocated"`
	SnapshotBytes  int       `json:"snapshot_bytes"`
	PeakContext    int       `json:"peak_context"`
	Messages       int       `json:"messages"`
	InputMessages  int       `json:"input_messages"`
	InputTokens    int       `json:"input_tokens"`
	OutputTokens   int       `json:"output_tokens"`
	ContextWindow  int       `json:"context_window"`
	LastUsed       time.Time `json:"last_used"`
	HasMedia       bool      `json:"has_media"`
}

// IMCSessionsResponse is the current set of allocated IMC cache entries.
type IMCSessionsResponse []IMCSessionDetail

// Encode implements the encoder interface.
func (app IMCSessionsResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toIMCSessions(sessions []pool.IMCSessionDetail) IMCSessionsResponse {
	details := make(IMCSessionsResponse, len(sessions))

	for i, session := range sessions {
		details[i] = IMCSessionDetail{
			ModelID:        session.ModelID,
			ID:             session.ID,
			State:          session.State.String(),
			Context:        session.Context,
			Allocated:      session.Allocated,
			TotalAllocated: session.TotalAllocated,
			SnapshotBytes:  session.SnapshotBytes,
			PeakContext:    session.PeakContext,
			Messages:       session.Messages,
			InputMessages:  session.InputMessages,
			InputTokens:    session.InputTokens,
			OutputTokens:   session.OutputTokens,
			ContextWindow:  session.ContextWindow,
			LastUsed:       session.LastUsed,
			HasMedia:       session.HasMedia,
		}
	}

	return details
}

// IMCSystemCacheDetail provides one immutable System preload entry.
type IMCSystemCacheDetail struct {
	ModelID        string    `json:"model_id"`
	ID             int       `json:"id"`
	Tokens         int       `json:"tokens"`
	Allocated      int       `json:"allocated"`
	SnapshotBytes  int       `json:"snapshot_bytes"`
	RestoreCount   uint64    `json:"restore_count"`
	ActiveRestores int       `json:"active_restores"`
	LastUsed       time.Time `json:"last_used"`
}

// IMCSystemCachesResponse is the current set of System cache pool entries.
type IMCSystemCachesResponse []IMCSystemCacheDetail

// Encode implements the encoder interface.
func (app IMCSystemCachesResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toIMCSystemCaches(caches []pool.IMCSystemCacheDetail) IMCSystemCachesResponse {
	details := make(IMCSystemCachesResponse, len(caches))
	for i, cache := range caches {
		details[i] = IMCSystemCacheDetail{
			ModelID:        cache.ModelID,
			ID:             cache.ID,
			Tokens:         cache.Tokens,
			Allocated:      cache.Allocated,
			SnapshotBytes:  cache.SnapshotBytes,
			RestoreCount:   cache.RestoreCount,
			ActiveRestores: cache.ActiveRestores,
			LastUsed:       cache.LastUsed,
		}
	}
	return details
}

// BatchGenerationContribution describes one slot's contribution to the latest
// logical batch.
type BatchGenerationContribution struct {
	SlotID int    `json:"slot_id"`
	Rows   int    `json:"rows"`
	Mode   string `json:"mode"`
}

// BatchRequestPerformance reports first-token latency and token rates.
type BatchRequestPerformance struct {
	TTFTMS     float64 `json:"ttft_ms"`
	PrefillTPS float64 `json:"prefill_tps"`
	TPS        float64 `json:"tps"`
}

func toBatchRequestPerformance(perf model.BatchRequestPerformance) BatchRequestPerformance {
	return BatchRequestPerformance{
		TTFTMS:     float64(perf.TTFT) / float64(time.Millisecond),
		PrefillTPS: perf.PrefillTPS,
		TPS:        perf.TPS,
	}
}

// BatchCompletedRequest reports one successful request for a loaded model.
type BatchCompletedRequest struct {
	SlotID          int       `json:"slot_id"`
	RequestID       string    `json:"request_id"`
	CompletedAt     time.Time `json:"completed_at"`
	DurationMS      float64   `json:"duration_ms"`
	UncachedTokens  int       `json:"uncached_tokens"`
	GeneratedTokens int       `json:"generated_tokens"`
	BatchRequestPerformance
}

// BatchSlotDetail describes one generation slot at the latest batch-loop
// boundary.
type BatchSlotDetail struct {
	ID                      int    `json:"id"`
	Phase                   string `json:"phase"`
	RequestID               string `json:"request_id"`
	RequestAgeMS            int64  `json:"request_age_ms"`
	PrefillOwner            bool   `json:"prefill_owner"`
	PromptTokens            int    `json:"prompt_tokens"`
	PrefilledTokens         int    `json:"prefilled_tokens"`
	PrefillRemaining        int    `json:"prefill_remaining"`
	GeneratedTokens         int    `json:"generated_tokens"`
	PastTokens              int    `json:"past_tokens"`
	GenerationMode          string `json:"generation_mode"`
	GenerationRows          int    `json:"generation_rows"`
	IMCPreparedTokens       int    `json:"imc_prepared_tokens"`
	IMCTotalTokens          int    `json:"imc_total_tokens"`
	IMCPreparationRemaining int    `json:"imc_preparation_remaining"`
	BatchRequestPerformance
}

// BatchEngineDetail describes one loaded model's generation scheduler.
type BatchEngineDetail struct {
	ModelID                 string                        `json:"model_id"`
	Iteration               uint64                        `json:"iteration"`
	PrefillBatchSize        int                           `json:"prefill_batch_size"`
	NBatch                  int                           `json:"nbatch"`
	NUBatch                 int                           `json:"nubatch"`
	MTP                     bool                          `json:"mtp"`
	NDraft                  int                           `json:"ndraft"`
	QueuedRequests          int                           `json:"queued_requests"`
	PendingRequests         int                           `json:"pending_requests"`
	PrefillSelectorStart    int                           `json:"prefill_selector_start"`
	PrefillSelectorSelected int                           `json:"prefill_selector_selected"`
	PrefillSelectorNext     int                           `json:"prefill_selector_next"`
	EligiblePrefillSlots    []int                         `json:"eligible_prefill_slots"`
	IMCSelectorStart        int                           `json:"imc_selector_start"`
	IMCSelectorSelected     int                           `json:"imc_selector_selected"`
	IMCSelectorNext         int                           `json:"imc_selector_next"`
	EligibleIMCSlots        []int                         `json:"eligible_imc_slots"`
	GenerationRows          int                           `json:"generation_rows"`
	PrefillRows             int                           `json:"prefill_rows"`
	TotalRows               int                           `json:"total_rows"`
	GenerationContributions []BatchGenerationContribution `json:"generation_contributions"`
	Slots                   []BatchSlotDetail             `json:"slots"`
	RecentRequests          []BatchCompletedRequest       `json:"recent_requests"`
}

// BatchEngineSlotsResponse is the latest scheduler state for loaded generation
// models.
type BatchEngineSlotsResponse []BatchEngineDetail

// Encode implements the encoder interface.
func (app BatchEngineSlotsResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toBatchEngineSnapshots(snapshots []pool.BatchEngineDetail) BatchEngineSlotsResponse {
	details := make(BatchEngineSlotsResponse, len(snapshots))
	for i, snapshot := range snapshots {
		detail := BatchEngineDetail{
			ModelID:                 snapshot.ModelID,
			Iteration:               snapshot.Iteration,
			PrefillBatchSize:        snapshot.PrefillBatchSize,
			NBatch:                  snapshot.NBatch,
			NUBatch:                 snapshot.NUBatch,
			MTP:                     snapshot.MTP,
			NDraft:                  snapshot.NDraft,
			QueuedRequests:          snapshot.QueuedRequests,
			PendingRequests:         snapshot.PendingRequests,
			PrefillSelectorStart:    snapshot.PrefillSelectorStart,
			PrefillSelectorSelected: snapshot.PrefillSelectorSelected,
			PrefillSelectorNext:     snapshot.PrefillSelectorNext,
			EligiblePrefillSlots:    append([]int{}, snapshot.EligiblePrefillSlots...),
			IMCSelectorStart:        snapshot.IMCSelectorStart,
			IMCSelectorSelected:     snapshot.IMCSelectorSelected,
			IMCSelectorNext:         snapshot.IMCSelectorNext,
			EligibleIMCSlots:        append([]int{}, snapshot.EligibleIMCSlots...),
			GenerationRows:          snapshot.GenerationRows,
			PrefillRows:             snapshot.PrefillRows,
			TotalRows:               snapshot.TotalRows,
			GenerationContributions: make([]BatchGenerationContribution, len(snapshot.GenerationContributions)),
			Slots:                   make([]BatchSlotDetail, len(snapshot.Slots)),
			RecentRequests:          make([]BatchCompletedRequest, len(snapshot.RecentRequests)),
		}

		for j, contribution := range snapshot.GenerationContributions {
			detail.GenerationContributions[j] = BatchGenerationContribution{
				SlotID: contribution.SlotID,
				Rows:   contribution.Rows,
				Mode:   contribution.Mode,
			}
		}

		for j, slot := range snapshot.Slots {
			detail.Slots[j] = BatchSlotDetail{
				ID:                      slot.ID,
				Phase:                   slot.Phase,
				RequestID:               slot.RequestID,
				RequestAgeMS:            slot.RequestAge.Milliseconds(),
				PrefillOwner:            slot.PrefillOwner,
				PromptTokens:            slot.PromptTokens,
				PrefilledTokens:         slot.PrefilledTokens,
				PrefillRemaining:        slot.PrefillRemaining,
				GeneratedTokens:         slot.GeneratedTokens,
				PastTokens:              slot.PastTokens,
				GenerationMode:          slot.GenerationMode,
				GenerationRows:          slot.GenerationRows,
				IMCPreparedTokens:       slot.IMCPreparedTokens,
				IMCTotalTokens:          slot.IMCTotalTokens,
				IMCPreparationRemaining: slot.IMCPreparationRemaining,
				BatchRequestPerformance: toBatchRequestPerformance(slot.BatchRequestPerformance),
			}
		}

		for j, req := range snapshot.RecentRequests {
			detail.RecentRequests[j] = BatchCompletedRequest{
				SlotID:                  req.SlotID,
				RequestID:               req.RequestID,
				CompletedAt:             req.CompletedAt,
				DurationMS:              float64(req.Duration) / float64(time.Millisecond),
				UncachedTokens:          req.UncachedTokens,
				GeneratedTokens:         req.GeneratedTokens,
				BatchRequestPerformance: toBatchRequestPerformance(req.BatchRequestPerformance),
			}
		}

		details[i] = detail
	}

	return details
}
