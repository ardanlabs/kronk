package dflash2

import (
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Host supplies batch/slot adaptation and shared target verification. The
// controller owns selector policy and accepted-feature synchronization.
type Host interface {
	speculation.Host
	WithDFlash2Target(consume func(SyncInput))
	LogDFlash2Sync(phase string, result SyncResult)
	DFlash2GenerationInput(slot int) GenerationInput
	CommitSpeculative(slot int, candidates []llama.Token, targetRange speculation.TargetRange) error
	HasSpeculativeRound(slot int) bool
	HasPendingFinalize(slot int) bool
	MatchVerifyInput(slot int, buf []byte) speculation.MatchInput
	CommitMatchVerify(slot int, buf []byte, result speculation.MatchResult)
	DistributionVerifyInput(slot int, buf []byte, distributions [][]llama.DraftCandidate) speculation.DistributionInput
	CommitDistributionVerify(slot int, buf []byte, result speculation.DistributionResult)
	SpeculativeFinalizePlan(slot int) (speculation.FinalizePlan, bool)
	RollbackSpeculativeTarget(slot int, plan speculation.FinalizePlan) (bool, error)
	CompleteSpeculativeFinalize(slot int, buf []byte, plan speculation.FinalizePlan, restored bool)
	Fail(slot int, err error)
}

// GenerationInput borrows proposal resources and describes request limits.
type GenerationInput struct {
	Temperature        float32
	SamplingCompatible bool
	HasMedia           bool
	MaxDraft           int
	Generate           func(count int) (Proposal, error)
}

// New constructs a selector controller with request-local fallback bookkeeping.
func New(host Host) *Controller {
	c := Controller{host: host, reasons: make([]string, host.SlotCount()), proposals: make([]Proposal, host.SlotCount())}
	return &c
}

// Controller coordinates proposals with authoritative target verification.
type Controller struct {
	host      Host
	reasons   []string
	proposals []Proposal
}

func (*Controller) Mode() speculation.Mode                        { return speculation.ModeDFlash2 }
func (*Controller) Enabled() bool                                 { return true }
func (*Controller) DeferFinish(bool) bool                         { return true }
func (*Controller) BeginBatch()                                   {}
func (*Controller) Prepare()                                      {}
func (*Controller) TargetRowsStaged(int, speculation.TargetRange) {}

// StartRequest establishes eligibility before shared prefill. A one-token
// request can finish without ever reaching PlanGeneration.
func (c *Controller) StartRequest(slot int) error {
	c.proposals[slot] = Proposal{}
	input := c.host.DFlash2GenerationInput(slot)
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

// PlanGeneration leaves unsupported requests on the observable target-only path.
func (c *Controller) PlanGeneration(slot int) (speculation.Generation, error) {
	if c.reasons[slot] != "" {
		return speculation.Generation{}, nil
	}
	input := c.host.DFlash2GenerationInput(slot)
	if input.MaxDraft <= 0 {
		return speculation.Generation{}, nil
	}
	proposal, err := input.Generate(input.MaxDraft)
	if err != nil {
		return speculation.Generation{}, fmt.Errorf("generating DFlash2 block: %w", err)
	}
	c.proposals[slot] = proposal
	return speculation.Generation{Candidates: proposal.Candidates, Mode: "dflash2"}, nil
}

func (c *Controller) CommitGeneration(slot int, candidates []llama.Token, targetRange speculation.TargetRange) error {
	return c.host.CommitSpeculative(slot, candidates, targetRange)
}

// AfterPrefill keeps text IMC checkpoints usable by a later eligible request
// even when this request's sampler cannot use DFlash2.
func (c *Controller) AfterPrefill(slot int, prefill speculation.Prefill) error {
	if reason := c.reasons[slot]; reason != "" && reason != "unsupported-sampling" {
		return nil
	}
	c.host.WithDFlash2Target(func(input SyncInput) {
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
			input.Sequences = []SequenceInput{seq}
			c.record("prefill", SynchronizeTarget(input))
			return
		}
	})
	return nil
}

// DisableReason reports why this request uses target-only generation.
func (c *Controller) DisableReason(slot int) string { return c.reasons[slot] }

func (c *Controller) record(phase string, results []SyncResult) {
	for _, result := range results {
		if c.reasons[result.Slot] == "" {
			c.reasons[result.Slot] = "accepted-prefix-unavailable"
		}
		c.host.LogDFlash2Sync(phase, result)
	}
}

// AfterTargetDecode copies features before verification can trigger recovery.
// Every slot's verification reads finish before any target rollback or bonus.
func (c *Controller) AfterTargetDecode(buf []byte) {
	var captured SyncInput
	var captureErr error
	c.host.WithDFlash2Target(func(input SyncInput) {
		captured = input
		if input.RowCount == 0 || len(input.Sequences) == 0 {
			return
		}
		captureErr = input.capture()
		ordinary := input
		ordinary.Sequences = nil
		for _, seq := range input.Sequences {
			if !c.host.HasSpeculativeRound(seq.Slot) {
				ordinary.Sequences = append(ordinary.Sequences, seq)
			}
		}
		c.record("ordinary", synchronizeCaptured(ordinary, captureErr))
	})
	for slot := range c.host.SlotCount() {
		if c.host.SlotActive(slot) && c.host.HasSpeculativeRound(slot) {
			proposal := c.proposals[slot]
			switch {
			case proposal.Distributions != nil:
				input := c.host.DistributionVerifyInput(slot, buf, proposal.Distributions)
				c.host.CommitDistributionVerify(slot, buf, speculation.VerifyDistribution(input))
			default:
				input := c.host.MatchVerifyInput(slot, buf)
				c.host.CommitMatchVerify(slot, buf, speculation.VerifyMatches(input))
			}
			c.proposals[slot] = Proposal{}
		}
	}
	// Ordinary completion may clear native sequences too; defer it until
	// all speculative verification/logprob reads have finished.
	for slot := range c.host.SlotCount() {
		if c.host.SlotActive(slot) && !c.host.HasSpeculativeRound(slot) {
			c.host.ProcessOrdinary(slot, buf)
		}
	}
	for _, seq := range captured.Sequences {
		if !c.host.SlotActive(seq.Slot) || !c.host.HasPendingFinalize(seq.Slot) {
			continue
		}
		plan, ok := c.host.SpeculativeFinalizePlan(seq.Slot)
		if !ok {
			continue
		}
		restored, err := c.host.RollbackSpeculativeTarget(seq.Slot, plan)
		if err != nil {
			c.host.Fail(seq.Slot, err)
			continue
		}
		if seq.RowError == nil && len(seq.Rows) < 1+plan.Accepted {
			seq.RowError = fmt.Errorf("DFlash2 finalize: got %d rows for %d accepted tokens", len(seq.Rows), plan.Accepted)
		}
		if seq.RowError == nil {
			seq.Rows = seq.Rows[:1+plan.Accepted]
		}
		accepted := captured
		accepted.Sequences = []SequenceInput{seq}
		c.record("finalize", synchronizeCaptured(accepted, captureErr))
		c.host.CompleteSpeculativeFinalize(seq.Slot, buf, plan, restored)
	}
}

var _ speculation.Controller = (*Controller)(nil)
