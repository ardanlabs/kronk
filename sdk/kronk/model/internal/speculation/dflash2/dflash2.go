package dflash2

import (
	"fmt"
	"time"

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
	SamplingCompatible bool
	HasMedia           bool
	MaxDraft           int
	Generate           func(count int) (Proposal, error)
}

// New constructs a selector controller with request-local fallback bookkeeping.
func New(host Host) *Controller {
	n := host.SlotCount()
	c := Controller{host: host, reasons: make([]string, n), proposals: make([]Proposal, n), timings: make([]Timings, n)}
	return &c
}

// Controller coordinates proposals with authoritative target verification.
type Controller struct {
	host      Host
	reasons   []string
	proposals []Proposal
	pending   []pendingFinalize
	timings   []Timings
}

// Timings records elapsed generation work, excluding prefill. TargetDecode and
// Injection include shared batches, so neither can be summed across peers.
// Proposal excludes Selector. Native calls include their synchronization.
type Timings struct {
	Rounds                int
	TargetDecode          time.Duration
	Proposal              time.Duration
	Selector              time.Duration
	Verify                time.Duration
	Injection             time.Duration
	Rollback              time.Duration
	BatchedInjections     int
	BatchedInjectionRows  int
	InjectionDecodesSaved int
}

// Timings returns the current request's totals for the slot summary.
func (c *Controller) Timings(slot int) Timings { return c.timings[slot] }

type pendingFinalize struct {
	slot int
	plan speculation.FinalizePlan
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
	c.timings[slot] = Timings{}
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
	started := time.Now()
	proposal, err := input.Generate(input.MaxDraft)
	c.timings[slot].Proposal += time.Since(started) - proposal.selectorTime
	c.timings[slot].Selector += proposal.selectorTime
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

// AfterTargetDecode verifies the whole batch before injecting accepted rows.
// A snapshot replay for one slot can overwrite every slot's device rows.
func (c *Controller) AfterTargetDecode(buf []byte) {
	for slot := range c.host.SlotCount() {
		if c.host.SlotActive(slot) && c.host.HasSpeculativeRound(slot) {
			started := time.Now()
			proposal := c.proposals[slot]
			switch {
			case proposal.Distributions != nil:
				input := c.host.DistributionVerifyInput(slot, buf, proposal.Distributions)
				c.host.CommitDistributionVerify(slot, buf, speculation.VerifyDistribution(input))
			default:
				input := c.host.MatchVerifyInput(slot, buf)
				c.host.CommitMatchVerify(slot, buf, speculation.VerifyMatches(input))
			}
			c.timings[slot].Verify += time.Since(started)
			c.proposals[slot] = Proposal{}
		}
	}
	c.pending = c.pending[:0]
	c.host.WithDFlash2Target(c.syncVerified)
	// Ordinary completion may clear native sequences too.
	for slot := range c.host.SlotCount() {
		if c.host.SlotActive(slot) && !c.host.HasSpeculativeRound(slot) {
			c.host.ProcessOrdinary(slot, buf)
		}
	}
	for _, p := range c.pending {
		started := time.Now()
		restored, err := c.host.RollbackSpeculativeTarget(p.slot, p.plan)
		c.timings[p.slot].Rollback += time.Since(started)
		if err != nil {
			c.host.Fail(p.slot, err)
			continue
		}
		c.host.CompleteSpeculativeFinalize(p.slot, buf, p.plan, restored)
	}
}

// syncVerified consumes all borrowed rows under the target decode lock. Only
// the previously sampled token and accepted drafts belong in companion KV.
func (c *Controller) syncVerified(input SyncInput) {
	if input.RowCount == 0 || len(input.Sequences) == 0 {
		return
	}
	captureErr := input.capture()
	verified := input.Sequences[:0]
	for i, seq := range input.Sequences {
		if !c.host.SlotActive(seq.Slot) {
			continue
		}
		if !c.host.HasSpeculativeRound(seq.Slot) {
			one := input
			one.Sequences = input.Sequences[i : i+1]
			c.record("ordinary", one.synchronize(captureErr, nil, input.Resources.inject))
			continue
		}
		plan, ok := c.host.SpeculativeFinalizePlan(seq.Slot)
		if !ok {
			continue
		}
		if seq.RowError == nil && len(seq.Rows) < 1+plan.Accepted {
			seq.RowError = fmt.Errorf("DFlash2 finalize: got %d rows for %d accepted tokens", len(seq.Rows), plan.Accepted)
		}
		if seq.RowError == nil {
			seq.Rows = seq.Rows[:1+plan.Accepted]
		}
		verified = append(verified, seq)
		t := &c.timings[seq.Slot]
		t.Rounds++
		t.TargetDecode += input.TargetDecode
		c.pending = append(c.pending, pendingFinalize{slot: seq.Slot, plan: plan})
	}
	input.Sequences = verified
	c.record("finalize", input.synchronize(captureErr, c.timings, input.Resources.inject))
}

var _ speculation.Controller = (*Controller)(nil)
