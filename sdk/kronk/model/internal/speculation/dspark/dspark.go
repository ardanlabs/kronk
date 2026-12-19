package dspark

import (
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Host supplies target batch synchronization without exposing slots or engine
// state. Target output processing remains owned by the model engine.
type Host interface {
	speculation.Host
	WithDSparkTarget(consume func(SyncInput))
	LogDSparkSync(phase string, result SyncResult)
	DSparkGenerationInput(slot int) GenerationInput
	CommitSpeculative(slot int, candidates []llama.Token, targetRange speculation.TargetRange) error
	HasSpeculativeRound(slot int) bool
	MatchVerifyInput(slot int, buf []byte) speculation.MatchInput
	CommitMatchVerify(slot int, buf []byte, result speculation.MatchResult)
	DistributionVerifyInput(slot int, buf []byte, distributions [][]llama.DraftCandidate) speculation.DistributionInput
	CommitDistributionVerify(slot int, buf []byte, result speculation.DistributionResult)
	SpeculativeFinalizePlan(slot int) (speculation.FinalizePlan, bool)
	RollbackSpeculativeTarget(slot int, plan speculation.FinalizePlan) (bool, error)
	CompleteSpeculativeFinalize(slot int, buf []byte, plan speculation.FinalizePlan, restored bool)
	Fail(slot int, err error)
}

// GenerationInput borrows proposal resources and describes the request's limits.
// The algorithm owns support policy; the host owns slot and parameter adaptation.
type GenerationInput struct {
	Temperature        float32
	SamplingCompatible bool
	HasMedia           bool
	MaxDraft           int
	Generate           func(count int) (Proposal, error)
}

// New constructs a block controller with request-local synchronization.
func New(host Host) *Controller {
	slots := host.SlotCount()
	c := Controller{
		host: host, reasons: make([]string, slots), proposals: make([]Proposal, slots),
		batched: make([]injectionStats, slots),
	}
	return &c
}

// Controller owns proposal policy and the accepted-feature handoff. Target
// sampling, output processing, and rollback stay behind the shared host contract.
type Controller struct {
	host      Host
	reasons   []string
	proposals []Proposal
	pending   []pendingFinalize
	accepted  []SequenceInput
	batched   []injectionStats
}

type injectionStats struct {
	groups int
	rows   int
}

// BatchedInjections reports this request's participation in successful
// multi-sequence submissions and the number of its own rows in those batches.
func (c *Controller) BatchedInjections(slot int) (groups, rows int) {
	stats := c.batched[slot]
	return stats.groups, stats.rows
}

type pendingFinalize struct {
	slot int
	plan speculation.FinalizePlan
}

func (*Controller) Mode() speculation.Mode                        { return speculation.ModeDSpark }
func (*Controller) Enabled() bool                                 { return true }
func (*Controller) DeferFinish(retainingSequence bool) bool       { return retainingSequence }
func (*Controller) BeginBatch()                                   {}
func (*Controller) Prepare()                                      {}
func (*Controller) TargetRowsStaged(int, speculation.TargetRange) {}

// StartRequest resets proposal and fallback bookkeeping, not native accepted
// KV or Markov state. The host explicitly clears or retains that sequence before
// beginning a request, independently of this request-local controller state.
func (c *Controller) StartRequest(slot int) error {
	c.proposals[slot] = Proposal{}
	c.batched[slot] = injectionStats{}
	input := c.host.DSparkGenerationInput(slot)
	switch {
	case input.HasMedia:
		c.reasons[slot] = "unsupported-media"
	case !input.SamplingCompatible:
		c.reasons[slot] = "unsupported-sampling"
	default:
		c.reasons[slot] = ""
	}
	return nil
}

// PlanGeneration proposes only supported text requests. Unsupported
// requests keep the authoritative target sampler and expose a fallback reason.
func (c *Controller) PlanGeneration(slot int) (speculation.Generation, error) {
	if c.reasons[slot] != "" {
		return speculation.Generation{}, nil
	}
	input := c.host.DSparkGenerationInput(slot)
	if input.MaxDraft <= 0 {
		return speculation.Generation{}, nil
	}
	proposal, err := input.Generate(input.MaxDraft)
	if err != nil {
		// Cleanup can also fail; do not conceal uncertain native state behind
		// a target-only fallback. Fail this request and reset before reuse.
		return speculation.Generation{}, fmt.Errorf("generating DSpark block: %w", err)
	}
	c.proposals[slot] = proposal
	return speculation.Generation{Candidates: proposal.Candidates, Mode: "dspark"}, nil
}

func (c *Controller) CommitGeneration(slot int, candidates []llama.Token, targetRange speculation.TargetRange) error {
	return c.host.CommitSpeculative(slot, candidates, targetRange)
}

// AfterPrefill consumes the host's borrowed prefill batch without emitting tokens.
func (c *Controller) AfterPrefill(slot int, prefill speculation.Prefill) error {
	c.host.WithDSparkTarget(func(input SyncInput) {
		for _, seq := range input.Sequences {
			if seq.Slot != slot {
				continue
			}
			rows := seq.Rows[:0]
			for _, row := range seq.Rows {
				if row.Row >= int(prefill.Start) && row.Row < int(prefill.Start+prefill.Count) {
					rows = append(rows, row)
				}
			}
			seq.Rows = rows
			if input.RowCount > 0 {
				c.syncSequences("prefill", input.Resources, []SequenceInput{seq}, input.Resources.Capture(input.RowCount))
			}
			return
		}
	})
	return nil
}

// DisableReason reports why this request uses target-only generation.
func (c *Controller) DisableReason(slot int) string { return c.reasons[slot] }

// NeedsTargetRows keeps prompt checkpoints for later requests, even when
// this request cannot draft. Temporary budget limits do not disable sync.
func NeedsTargetRows(prefillDone bool, disableReason string) bool {
	return !prefillDone || disableReason == ""
}

// AfterTargetDecode injects ordinary rows immediately and speculative rows
// only after verification establishes each accepted prefix.
func (c *Controller) AfterTargetDecode(buf []byte) {
	var captured SyncInput
	var captureErr error
	c.host.WithDSparkTarget(func(input SyncInput) {
		captured = input
		if input.RowCount == 0 || len(input.Sequences) == 0 {
			return
		}
		captureErr = input.Resources.Capture(input.RowCount)
		c.accepted = c.accepted[:0]
		for _, seq := range input.Sequences {
			if !c.host.HasSpeculativeRound(seq.Slot) {
				c.accepted = append(c.accepted, seq)
			}
		}
		c.syncSequences("ordinary", input.Resources, c.accepted, captureErr)
	})
	for slot := range c.host.SlotCount() {
		if !c.host.SlotActive(slot) {
			continue
		}
		if !c.host.HasSpeculativeRound(slot) {
			c.host.ProcessOrdinary(slot, buf)
			continue
		}
		proposal := c.proposals[slot]
		if proposal.Distributions != nil {
			input := c.host.DistributionVerifyInput(slot, buf, proposal.Distributions)
			c.host.CommitDistributionVerify(slot, buf, speculation.VerifyDistribution(input))
		} else {
			input := c.host.MatchVerifyInput(slot, buf)
			c.host.CommitMatchVerify(slot, buf, speculation.VerifyMatches(input))
		}
		c.proposals[slot] = Proposal{}
	}
	// Snapshot replay for even one slot can overwrite every device row.
	// Finish reading the whole tray before the first target rollback.
	c.pending = c.pending[:0]
	c.accepted = c.accepted[:0]
	for _, seq := range captured.Sequences {
		if !c.host.SlotActive(seq.Slot) {
			continue
		}
		plan, ok := c.host.SpeculativeFinalizePlan(seq.Slot)
		if !ok {
			continue
		}
		if seq.RowError == nil && len(seq.Rows) < 1+plan.Accepted {
			seq.RowError = fmt.Errorf("DSpark finalize: got %d rows for %d accepted tokens", len(seq.Rows), plan.Accepted)
		}
		if seq.RowError == nil {
			seq.Rows = seq.Rows[:1+plan.Accepted]
		}
		c.accepted = append(c.accepted, seq)
		c.pending = append(c.pending, pendingFinalize{slot: seq.Slot, plan: plan})
	}
	c.syncSequences("finalize", captured.Resources, c.accepted, captureErr)
	for _, p := range c.pending {
		restored, err := c.host.RollbackSpeculativeTarget(p.slot, p.plan)
		if err != nil {
			c.host.Fail(p.slot, err)
			continue
		}
		c.host.CompleteSpeculativeFinalize(p.slot, buf, p.plan, restored)
	}
}

var _ speculation.Controller = (*Controller)(nil)
