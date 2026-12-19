// Package mtp provides Multi-Token Prediction lifecycle orchestration.
package mtp

import (
	"errors"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Controller implements MTP speculative-decoding lifecycle orchestration.
type Controller struct {
	host    Host
	drafts  []draft
	active  []int
	pending []finalization
}

// Host exposes target-engine lifecycle and one-step llama operations to MTP.
// Candidate-loop policy remains owned by this package.
type Host interface {
	SlotCount() int
	SlotActive(slot int) bool
	MTPDisableReason(slot int) string
	MTPPrefillInput(slot int, prefill speculation.Prefill) (SyncInput, error)
	MTPDraftInput(slot int) (DraftInput, bool)
	MTPDraftBatch() DraftBatch
	CommitMTPDraft(slot int, result DraftResult)
	CommitSpeculative(slot int, candidates []llama.Token, targetRange speculation.TargetRange) error
	TrackTargetRange(slot int, targetRange speculation.TargetRange)
	ResetTargetRange(slot int)
	HasSpeculativeRound(slot int) bool
	HasPendingFinalize(slot int) bool
	MTPSyncInput(slot int, effectiveCount int) (SyncInput, error)
	CommitMTPSync(slot int, result SyncResult)
	ProcessOrdinary(slot int, buf []byte)
	MatchVerifyInput(slot int, buf []byte) VerifyInput
	CommitMatchVerify(slot int, buf []byte, result VerifyResult)
	HasTargetSnapshot(slot int) bool
	CaptureMTPRows(slot int, allowDevice bool) error
	SpeculativeFinalizePlan(slot int) (FinalizePlan, bool)
	RollbackSpeculativeTarget(slot int, plan FinalizePlan) (bool, error)
	RollbackMTPDraft(slot int, plan FinalizePlan) error
	DisableMTP(slot int, reason, phase string, accepted int, cause error) error
	CompleteSpeculativeFinalize(slot int, buf []byte, plan FinalizePlan, hybridRestore bool)
	Fail(slot int, err error)
}

// New constructs an MTP speculation controller.
func New(host Host) *Controller {
	n := host.SlotCount()
	return &Controller{
		host:    host,
		drafts:  make([]draft, n),
		active:  make([]int, 0, n),
		pending: make([]finalization, 0, n),
	}
}

func (*Controller) Mode() speculation.Mode                  { return speculation.ModeMTP }
func (*Controller) Enabled() bool                           { return true }
func (*Controller) DeferFinish(retainingSequence bool) bool { return retainingSequence }

// StartRequest retains MTP's cached native prefix; the host resets slot state.
func (*Controller) StartRequest(int) error { return nil }

// DisableReason reports the selected slot's request-local fallback status.
func (c *Controller) DisableReason(slot int) string { return c.host.MTPDisableReason(slot) }

// AfterPrefill synchronizes a direct target contribution without emitting tokens.
// A failed draft handoff disables this request; target or cleanup failures remain
// fatal to the caller.
func (c *Controller) AfterPrefill(slot int, prefill speculation.Prefill) error {
	input, err := c.host.MTPPrefillInput(slot, prefill)
	return c.sync(slot, "prefill", 0, input, err)
}

func (c *Controller) sync(slot int, phase string, accepted int, input SyncInput, err error) error {
	var result SyncResult
	if err == nil {
		result, err = Synchronize(input)
	}
	return c.commitSync(slot, phase, accepted, result, err)
}

func (c *Controller) commitSync(slot int, phase string, accepted int, result SyncResult, err error) error {
	if err == nil {
		c.host.CommitMTPSync(slot, result)
		return nil
	}
	if disableErr := c.host.DisableMTP(slot, "sync-error", phase, accepted, err); disableErr != nil {
		return fmt.Errorf("disabling MTP after %s sync failure: %w", phase, errors.Join(err, disableErr))
	}
	return nil
}

func (c *Controller) BeginBatch() {
	for slot := range c.host.SlotCount() {
		c.host.ResetTargetRange(slot)
	}
}

func (c *Controller) PlanGeneration(slot int) (speculation.Generation, error) {
	d := &c.drafts[slot]
	if len(d.result.Candidates) == 0 {
		return speculation.Generation{}, d.err
	}
	c.host.CommitMTPDraft(slot, d.result)
	return speculation.Generation{Candidates: d.result.Candidates, Mode: "mtp"}, nil
}

func (c *Controller) CommitGeneration(slot int, candidates []llama.Token, targetRange speculation.TargetRange) error {
	if err := c.host.CommitSpeculative(slot, candidates, targetRange); err != nil {
		return err
	}
	c.host.TrackTargetRange(slot, targetRange)
	return nil
}

func (c *Controller) TargetRowsStaged(slot int, targetRange speculation.TargetRange) {
	c.host.TrackTargetRange(slot, targetRange)
}

func (c *Controller) AfterTargetDecode(buf []byte) {
	for slot := range c.host.SlotCount() {
		if !c.host.SlotActive(slot) || c.host.HasSpeculativeRound(slot) {
			continue
		}
		input, err := c.host.MTPSyncInput(slot, 0)
		if err := c.sync(slot, "ordinary", 0, input, err); err != nil {
			c.host.Fail(slot, err)
			continue
		}
		c.host.ProcessOrdinary(slot, buf)
	}
	// Snapshot replay decodes on the target, overwriting every slot's device
	// rows. Decide for the entire batch before the first rollback.
	allowDevice := true
	for slot := range c.host.SlotCount() {
		if !c.host.SlotActive(slot) || !c.host.HasSpeculativeRound(slot) {
			continue
		}
		result := Verify(c.host.MatchVerifyInput(slot, buf))
		c.host.CommitMatchVerify(slot, buf, result)
		if result.Accepted < result.Drafted && c.host.HasTargetSnapshot(slot) {
			allowDevice = false
		}
	}
	for slot := range c.host.SlotCount() {
		if !c.host.SlotActive(slot) || !c.host.HasPendingFinalize(slot) {
			continue
		}
		if err := c.host.CaptureMTPRows(slot, allowDevice); err != nil {
			plan, _ := c.host.SpeculativeFinalizePlan(slot)
			if disableErr := c.host.DisableMTP(slot, "verify-prenorm-capture", "verify", plan.Accepted, err); disableErr != nil {
				c.host.Fail(slot, fmt.Errorf("MTP verify: %w", errors.Join(err, disableErr)))
			}
		}
	}
	c.finalize(buf)
}

func (c *Controller) finalize(buf []byte) {
	for slot := range c.host.SlotCount() {
		if !c.host.SlotActive(slot) || !c.host.HasPendingFinalize(slot) {
			continue
		}
		plan, ok := c.host.SpeculativeFinalizePlan(slot)
		if !ok {
			continue
		}
		restored, err := c.host.RollbackSpeculativeTarget(slot, plan)
		if err == nil {
			err = c.host.RollbackMTPDraft(slot, plan)
		}
		if err != nil {
			c.host.Fail(slot, err)
			continue
		}
		input, err := c.host.MTPSyncInput(slot, 1+plan.Accepted)
		c.pending = append(c.pending, finalization{slot: slot, plan: plan, restored: restored, input: input, err: err})
	}

	// Finish all native reads before completing a request can release its rows.
	mirrorPrefixes(c.pending)
	for _, p := range c.pending {
		if err := c.commitSync(p.slot, "finalize", p.plan.Accepted, p.result, p.err); err != nil {
			c.host.Fail(p.slot, err)
			continue
		}
		c.host.CompleteSpeculativeFinalize(p.slot, buf, p.plan, p.restored)
	}
	clear(c.pending)
	c.pending = c.pending[:0]
}
