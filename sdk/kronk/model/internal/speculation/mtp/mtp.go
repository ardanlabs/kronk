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
	host   Host
	depths []depthHistory
	active int
}

// Host exposes target-engine lifecycle and one-step llama operations to MTP.
// Candidate-loop policy remains owned by this package.
type Host interface {
	SlotCount() int
	SlotActive(slot int) bool
	MTPDisableReason(slot int) string
	MTPPrefillInput(slot int, prefill speculation.Prefill) (SyncInput, error)
	CanSpeculate(slot int) bool
	MTPDraftInput(slot int) (DraftInput, error)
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
	return &Controller{host: host, depths: make([]depthHistory, host.SlotCount())}
}

func (*Controller) Mode() speculation.Mode                  { return speculation.ModeMTP }
func (*Controller) Enabled() bool                           { return true }
func (*Controller) DeferFinish(retainingSequence bool) bool { return retainingSequence }

// StartRequest resets acceptance history even when reusing a cached prefix.
func (c *Controller) StartRequest(slot int) error {
	c.depths[slot] = depthHistory{}
	return nil
}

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
	if err == nil {
		var result SyncResult
		result, err = Synchronize(input)
		if err == nil {
			c.host.CommitMTPSync(slot, result)
			return nil
		}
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

func (c *Controller) Prepare() {
	c.active = 0
	for slot := range c.host.SlotCount() {
		if c.host.SlotActive(slot) {
			c.active++
		}
	}
}

func (c *Controller) PlanGeneration(slot int) (speculation.Generation, error) {
	if !c.host.CanSpeculate(slot) {
		return speculation.Generation{}, nil
	}
	input, err := c.host.MTPDraftInput(slot)
	if err != nil {
		return speculation.Generation{}, err
	}
	input.Count = c.depths[slot].limit(input.Count, c.active)
	result, err := Generate(input)
	if err != nil {
		return speculation.Generation{}, fmt.Errorf("generating MTP draft tokens: %w", err)
	}
	// DecodeStep may disable MTP after a native draft failure. Discard any
	// candidates produced before that failure instead of committing state from
	// a draft context that has been cleared or may be poisoned.
	if !c.host.CanSpeculate(slot) {
		return speculation.Generation{}, nil
	}
	c.host.CommitMTPDraft(slot, result)
	return speculation.Generation{Candidates: result.Candidates, Mode: "mtp"}, nil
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
		c.depths[slot].observe(result)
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
	for slot := range c.host.SlotCount() {
		if c.host.SlotActive(slot) && c.host.HasPendingFinalize(slot) {
			c.finalize(slot, buf)
		}
	}
}

func (c *Controller) finalize(slot int, buf []byte) {
	plan, ok := c.host.SpeculativeFinalizePlan(slot)
	if !ok {
		return
	}
	hybridRestore, err := c.host.RollbackSpeculativeTarget(slot, plan)
	if err != nil {
		c.host.Fail(slot, err)
		return
	}
	if err := c.host.RollbackMTPDraft(slot, plan); err != nil {
		c.host.Fail(slot, err)
		return
	}

	input, err := c.host.MTPSyncInput(slot, 1+plan.Accepted)
	if err := c.sync(slot, "finalize", plan.Accepted, input, err); err != nil {
		c.host.Fail(slot, err)
		return
	}
	c.host.CompleteSpeculativeFinalize(slot, buf, plan, hybridRestore)
}
