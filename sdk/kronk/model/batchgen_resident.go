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
// reservation, or checkpoint buffer. DSpark's Markov ring stays in its sequence
// resources; MTP's pending hidden vector is transferred here without copying.
type residentSequence struct {
	tokens        []llama.Token
	draftPosition llama.Pos
	pendingHidden []float32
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
	return j.imcTokenPlan && j.imcCacheHit && !j.params.IMCIgnore && !j.params.IMCReadOnly &&
		j.object == ObjectChatText && len(j.media) == 0 && !j.imcSessionMedia &&
		!e.model.modelInfo.profile.NoPersistentCache &&
		(e.model.draft == nil || e.model.draft.mtp() || e.model.draft.kind() == draftDSpark)
}

// residentResumePosition ranks only usable token boundaries. Rewinding ordinary
// full attention is safe; recurrent state, sliding windows, and sidecar hidden
// state cannot be reconstructed from an arbitrary common token prefix.
func (e *batchEngine) residentResumePosition(s *slot, job *chatJob) (int, string) {
	if s.resident == nil {
		return 0, "empty"
	}
	if !e.residentTextEligible(job) {
		return 0, "ineligible"
	}
	r := s.resident
	position := min(commonTokenPrefixLen(r.tokens, job.imcNewCachedTokens), len(job.samplerPromptTokens)-1)
	if position <= 0 || position < int(job.imcRestorePosition) {
		return 0, "checkpoint-covers-more"
	}
	if position < len(r.tokens) {
		p := e.model.modelInfo.profile
		if e.model.draft != nil || !p.MemorySemantics.Equal(modelprofile.MemoryAttention) ||
			p.Attention.RecurrentLayers != 0 || e.model.modelInfo.NSWA != 0 ||
			p.Attention.SlidingWindow != 0 || p.Attention.SlidingWindowLayers != 0 {
			return 0, "unsupported-rewind"
		}
	}
	return position, "prefix-match"
}

// resumeResidentSequence validates and consumes a slot-owned continuation. The
// caller has drained pending decode and holds decodeMu. A failed validation
// leaves cleanup to the ordinary checkpoint path; no checkpoint is read here.
func (e *batchEngine) resumeResidentSequence(s *slot, job *chatJob) (int, string, error) {
	position, reason := e.residentResumePosition(s, job)
	if position == 0 {
		return 0, reason, nil
	}
	r := s.resident
	end := llama.Pos(len(r.tokens))
	last, err := llama.MemorySeqPosMax(e.model.mem, s.seqID)
	if err != nil || last != end-1 {
		return 0, "target-coverage", nil
	}
	if e.model.draft != nil {
		if r.draftPosition != end {
			return 0, "sidecar-position", nil
		}
		switch d := e.model.draft.(type) {
		case *dsparkDrafter:
			last, err := llama.MemorySeqPosMax(d.c.mem, s.seqID)
			if err != nil || last != end-1 || len(d.r.CheckpointState(s.seqID, end)) == 0 {
				return 0, "dspark-coverage", nil
			}
		case mtpBackendDrafter:
			if len(r.pendingHidden) != d.mtpResources().EmbeddingSize() {
				return 0, "mtp-hidden-state", nil
			}
			if !d.mtpBackend().SharedKV() {
				last, err := llama.MemorySeqPosMax(d.core().mem, s.seqID)
				if err != nil || last != end-1 {
					return 0, "mtp-coverage", nil
				}
			}
		default:
			return 0, "unsupported-sidecar", nil
		}
	}
	if llama.Pos(position) < end {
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
	s.draftNPast = r.draftPosition
	s.mtp.PendingHidden = r.pendingHidden
	if e.model.draft != nil {
		s.draftResumeSource = "resident-sequence"
	}
	s.resident = nil
	job.reusedPromptTokens = position
	s.reusedPromptTokens = position
	return position, "prefix-match", nil
}

// recordOrdinaryDecoded runs after successful target decode and sidecar handoff,
// before sampling the next token. Sampling and response emission alone are not
// evidence of native coverage. The full input is certified only after prefill.
func (e *batchEngine) recordOrdinaryDecoded(s *slot) {
	if !e.tracksResidentText(s) {
		return
	}
	switch {
	case !s.prefillDone && s.nPast == llama.Pos(len(s.job.samplerPromptTokens)):
		s.decodedTokens = slices.Clone(s.job.samplerPromptTokens)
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
	if retain && e.model.draft != nil {
		switch d := e.model.draft.(type) {
		case *dsparkDrafter:
			last, err := llama.MemorySeqPosMax(d.c.mem, s.seqID)
			retain = err == nil && last == s.nPast-1 && len(d.r.CheckpointState(s.seqID, s.nPast)) > 0
		case mtpBackendDrafter:
			retain = s.draftNPast == s.nPast && len(s.mtp.CheckpointState(d.mtpResources().EmbeddingSize())) > 0
			if retain && !d.mtpBackend().SharedKV() {
				last, err := llama.MemorySeqPosMax(d.core().mem, s.seqID)
				retain = err == nil && last == s.nPast-1
			}
		default:
			retain = false
		}
		retain = retain && e.speculation.DisableReason(s.id) == ""
	}

	if retain {
		draftPosition := llama.Pos(0)
		if e.model.draft != nil {
			draftPosition = s.nPast
		}
		s.resident = &residentSequence{
			tokens: s.decodedTokens, draftPosition: draftPosition, pendingHidden: s.mtp.PendingHidden,
		}
		s.decodedTokens = nil
		s.mtp.PendingHidden = nil
		e.model.log(s.job.ctx, "finish-slot", "status", "seq-retained", "slot", s.id, "seq", s.seqID,
			"resident_tokens", len(s.resident.tokens), "next_position", s.nPast,
			"draft_position", s.resident.draftPosition, "hidden_values", len(s.resident.pendingHidden))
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
