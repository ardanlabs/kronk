package model

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// residentSequence owns accepted text history and the continuation state paired
// with the slot's live native sequence. It never owns a request, sampler, session
// reservation, or session checkpoint. Resource-owned continuation stays in place;
// request-owned state is transferred here without copying.
type residentSequence struct {
	tokens        []llama.Token
	stableTokens  int // Previous input before the generation cue and reply.
	sessionID     int // Scheduling hint only; the session pool can recycle IDs.
	draftPosition llama.Pos
	draftState    []float32
	recovery      *residentRecovery
}

// prepareSlotSequence drains pending work before preparing native sequence
// state. Eligible residents stay intact until their provenance is checked.
func (e *batchEngine) prepareSlotSequence(s *slot, job *chatJob) error {
	if err := e.model.waitForPendingDecode(); err != nil {
		return err
	}
	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()
	var err error
	switch {
	case s.resident != nil && !e.residentTextEligible(job):
		err = e.clearResidentSequence(s)
	case s.resident == nil:
		if lifecycle, ok := e.model.draft.(draftSequenceLifecycle); ok {
			err = lifecycle.startDraftSequence(s.seqID)
		}
	}
	if err != nil {
		return fmt.Errorf("start-slot: clear previous sequence: %w", err)
	}
	return nil
}

// tracksResidentText deliberately excludes media and classic drafting. A text
// token prefix cannot certify media identity, and classic draft alignment has a
// different contract. Neither path loses its existing checkpoint behavior.
func (e *batchEngine) tracksResidentText(s *slot) bool {
	return e.residentTextEligible(s.job)
}

func (e *batchEngine) residentTextEligible(j *chatJob) bool {
	_, residentDraft := e.model.draft.(draftResidentSequence)
	return j.imcTokenPlan && j.imcCacheHit && !j.params.IMCIgnore && !j.params.IMCReadOnly &&
		j.object == ObjectChatText && len(j.media) == 0 && !j.imcSessionMedia &&
		!e.model.modelInfo.profile.NoPersistentCache &&
		(e.model.draft == nil || residentDraft)
}

func (e *batchEngine) canRewindResident() bool {
	p := e.model.modelInfo.profile
	return e.model.draft == nil && p.MemorySemantics.Equal(modelprofile.MemoryAttention) &&
		p.Attention.RecurrentLayers == 0 && e.model.modelInfo.NSWA == 0 &&
		p.Attention.SlidingWindow == 0 && p.Attention.SlidingWindowLayers == 0
}

// residentMatch keeps the prompt overlap separate from the boundary the
// backend can use. A miss can still have a long matching prefix.
type residentMatch struct {
	position     int
	reason       string
	tokens       int
	commonPrefix int
	candidate    int
	recovery     *residentRecovery
}

// matchResident ranks only usable token boundaries. Rewinding ordinary
// full attention is safe; recurrent state, sliding windows, and sidecar hidden
// state cannot be reconstructed from an arbitrary common token prefix.
func (e *batchEngine) matchResident(s *slot, job *chatJob) residentMatch {
	if s.resident == nil {
		return residentMatch{reason: "empty"}
	}
	if !e.residentTextEligible(job) {
		return residentMatch{reason: "ineligible"}
	}

	// The stable cache target is a prefix of the full prompt. Keep the raw
	// match even when the stable boundary or final logits token limits reuse.
	m := residentMatch{tokens: len(s.resident.tokens)}
	m.commonPrefix = commonTokenPrefixLen(s.resident.tokens, job.samplerPromptTokens)
	m.candidate = min(m.commonPrefix, len(job.imcNewCachedTokens), max(0, len(job.samplerPromptTokens)-1))
	switch {
	case m.candidate == 0 || m.candidate < int(job.imcRestorePosition):
		m.reason = "checkpoint-covers-more"
	case m.candidate < m.tokens && !e.canRewindResident():
		m.reason = "unsupported-rewind"
		if cp := s.resident.recovery; cp != nil && cp.position <= m.candidate && cp.position > int(job.imcRestorePosition) {
			m.position = cp.position
			m.recovery = cp
			m.reason = "resident-recovery"
		}
	default:
		m.position = m.candidate
		m.reason = "prefix-match"
	}
	return m
}

func (e *batchEngine) logResidentMiss(s *slot, match residentMatch, reason, source string) {
	job := s.job
	args := []any{"status", "imc-resident-miss", "execution_source", source,
		"slot", s.id, "seq", s.seqID, "reason", reason, "fallback_position", job.imcRestorePosition}

	// Media positions are not comparable to text sampler token counts.
	if e.residentTextEligible(job) {
		fallback := int(job.imcRestorePosition)
		args = append(args, "resident_tokens", match.tokens, "common_prefix_tokens", match.commonPrefix,
			"required_rewind_tokens", match.tokens-match.candidate,
			"additional_prefill_tokens", max(0, match.candidate-fallback),
			"input_tokens_to_decode", len(job.samplerPromptTokens)-fallback)
	}
	e.model.log(job.ctx, "start-slot", args...)
}

// resumeResidentSequence validates and consumes a slot-owned continuation. The
// caller has drained pending decode and holds decodeMu. A failed validation
// leaves cleanup to the ordinary checkpoint path, including after partial writes.
func (e *batchEngine) resumeResidentSequence(s *slot, match residentMatch) (int, string, error) {
	position := match.position
	if position == 0 {
		return 0, match.reason, nil
	}
	r := s.resident
	end := llama.Pos(len(r.tokens))
	last, err := llama.MemorySeqPosMax(e.model.mem, s.seqID)
	if err != nil || last != end-1 {
		return 0, "target-coverage", nil
	}
	source := "resident"
	switch {
	case match.recovery != nil:
		if err := e.restoreResidentRecovery(s, match.recovery); err != nil {
			e.model.log(s.job.ctx, "imc", "status", "resident-recovery-failed", "slot", s.id, "err", err)
			return 0, "recovery-failed", nil
		}
		source = "resident-recovery"
	case e.model.draft != nil:
		if r.draftPosition != end {
			return 0, "sidecar-position", nil
		}
		d := e.model.draft.(draftResidentSequence)
		if reason := d.resumeDraftSequence(s, end, r.draftState); reason != "" {
			return 0, reason, nil
		}
		s.draftNPast = r.draftPosition
		s.draftResumeSource = "resident-sequence"
	case llama.Pos(position) < end:
		removed, err := llama.MemorySeqRm(e.model.mem, s.seqID, llama.Pos(position), -1)
		if err != nil {
			return 0, "rewind-failed", fmt.Errorf("resident rewind: %w", err)
		}
		if !removed {
			return 0, "rewind-rejected", nil
		}
		last, err := llama.MemorySeqPosMax(e.model.mem, s.seqID)
		if err != nil || last != llama.Pos(position)-1 {
			return 0, "rewind-coverage", nil
		}
	}
	s.resident = nil
	s.imcReuseSource = source
	s.reusedPromptTokens = position
	return position, match.reason, nil
}

// recordOrdinaryDecoded runs after successful target decode and sidecar handoff,
// before sampling the next token. Sampling and response emission alone are not
// evidence of native coverage. The full input is certified only after prefill.
func (e *batchEngine) recordOrdinaryDecoded(s *slot) {
	if _, classic := e.model.draft.(*classicDrafter); classic {
		// A draft that stopped at its first EOG already decoded this input.
		// An adaptive skip or a full tray left it entirely to the target.
		if s.prefillDone && s.draftNPast > 0 && s.draftNPast < s.nPast {
			s.classic.QueueInput(s.sampled)
		}
		return
	}
	if !e.tracksResidentText(s) {
		return
	}
	switch {
	case !s.prefillDone && s.nPast == llama.Pos(len(s.job.samplerPromptTokens)):
		// The first generated token detaches history from the immutable prompt.
		s.decodedTokens = slices.Clip(s.job.samplerPromptTokens)
	case len(s.decodedTokens) > 0 && s.nPast == llama.Pos(len(s.decodedTokens)+1):
		s.decodedTokens = append(s.decodedTokens, s.sampled)
	default:
		s.decodedTokens = nil
	}
}

// finishResidentSequence runs only after the final delivery decision. Pending
// speculative rows must already have been reconciled with the accepted prefix;
// incomplete or disabled sidecar state is discarded with its target sequence.
func (e *batchEngine) finishResidentSequence(s *slot, requestErr error, delivered bool) error {
	retain := delivered && requestErr == nil && s.job.ctx.Err() == nil &&
		!e.batchAssembling && !s.specPendingFinalize && !s.specFinishPending && len(s.specDraftTokens) == 0 &&
		len(s.decodedTokens) >= s.nPrompt && s.nPrompt > 0 &&
		llama.Pos(len(s.decodedTokens)) == s.nPast

	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()
	if retain {
		last, err := llama.MemorySeqPosMax(e.model.mem, s.seqID)
		retain = err == nil && last == s.nPast-1
	}
	var draftState []float32
	if retain && e.model.draft != nil {
		d, ok := e.model.draft.(draftResidentSequence)
		retain = ok && e.speculation.DisableReason(s.id) == ""
		if retain {
			draftState, retain = d.retainDraftSequence(s)
		}
	}

	if retain {
		draftPosition := llama.Pos(0)
		if e.model.draft != nil {
			draftPosition = s.nPast
		}
		s.resident = &residentSequence{
			tokens: s.decodedTokens, stableTokens: len(s.job.imcNewCachedTokens), sessionID: s.job.imcSessionID,
			draftPosition: draftPosition, draftState: draftState,
		}
		// Tool completion is inferred from the parsed calls at delivery.
		if s.finishReason == FinishReasonLength || (s.finishReason == "" && len(s.respToolCalls) > 0) {
			s.resident.recovery = s.recovery
		}
		s.decodedTokens = nil
		e.model.log(s.job.ctx, "finish-slot", "status", "seq-retained", "slot", s.id, "seq", s.seqID,
			"resident_tokens", len(s.resident.tokens), "next_position", s.nPast,
			"draft_position", s.resident.draftPosition, "hidden_values", len(s.resident.draftState))
		return nil
	}
	return e.clearResidentSequence(s)
}

// clearResidentSequence invalidates provenance before clearing owned native
// state. The caller drains pending decode and holds decodeMu. Shared-KV MTP is
// cleared through the target only, never through its aliased draft memory.
func (e *batchEngine) clearResidentSequence(s *slot) error {
	s.resident = nil
	s.decodedTokens = nil
	removed, err := llama.MemorySeqRm(e.model.mem, s.seqID, -1, -1)
	if !removed && err == nil {
		err = fmt.Errorf("clearing target sequence %d: native removal rejected", s.seqID)
	}
	if lifecycle, ok := e.model.draft.(draftSequenceLifecycle); ok {
		err = errors.Join(err, lifecycle.clearDraftSequence(s.seqID))
	}
	return err
}
