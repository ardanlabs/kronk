package model

import (
	"fmt"
	"slices"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// residentBypassReason limits retention and reuse to causal text with
// contiguous, persistent attention state. IMC reuse also requires a checkpoint.
func (e *batchEngine) residentBypassReason(job *chatJob) string {
	m := e.model
	p := m.modelInfo.profile
	switch {
	case job.params.CacheReadOnly:
		return "read-only"
	case job.object != ObjectChatText || len(job.media) != 0 || job.imcSessionMedia:
		return "media"
	case m.cfg.IncrementalCache() && !job.imcTokenPlan:
		return "unsupported-plan"
	case m.draft != nil:
		return "drafter"
	case m.mem == 0 || p.NoPersistentCache || !p.MemorySemantics.Equal(modelprofile.MemoryAttention) ||
		llama.ModelIsRecurrent(m.model) || llama.ModelIsHybrid(m.model) || !llama.GetCausalAttn(m.lctx):
		return "unsupported-memory"
	case m.modelInfo.NSWA != 0 || p.Attention.SlidingWindow != 0 || p.Attention.SlidingWindowLayers != 0:
		return "sliding-window"
	}
	switch llama.ModelRopeType(m.model) {
	case llama.RoPETypeNone, llama.RoPETypeNorm, llama.RoPETypeNEOX:
		return ""
	default:
		return "unsupported-positions"
	}
}

// clearResidentSequence invalidates the record before removing native state.
// Callers drain pending decode work before entering this mutation boundary.
func (e *batchEngine) clearResidentSequence(s *slot) error {
	s.residentTokens = nil
	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()
	removed, err := llama.MemorySeqRm(e.model.mem, s.seqID, -1, -1)
	if err != nil {
		return fmt.Errorf("clear resident sequence %d: %w", s.seqID, err)
	}
	if !removed {
		return fmt.Errorf("clear resident sequence %d: native removal rejected", s.seqID)
	}
	return nil
}

// prepareResidentText revalidates and trims the completed prefix, keeping one
// input token for fresh logits even for exact or shorter repeated prompts.
// The complete logical input remains available for sampler priming/retention.
func (e *batchEngine) prepareResidentText(s *slot, tokens []llama.Token) ([]llama.Token, error) {
	s.residentInput = tokens
	s.reuseOutcome = "miss"
	s.reuseReason = "empty"
	if len(s.residentTokens) > 0 {
		s.reuseReason = "no-prefix"
	}
	reuse := min(commonTokenPrefixLen(tokens, s.residentTokens), max(0, len(tokens)-1))
	if reuse > 0 && e.trimResidentSequence(s, reuse) {
		s.nPast = llama.Pos(reuse)
		s.reusedPromptTokens = reuse
		s.job.reusedPromptTokens = reuse
		s.reuseOutcome = "hit"
		s.reuseReason = "prefix-match"
		return tokens[reuse:], nil
	}
	if err := e.clearResidentSequence(s); err != nil {
		return nil, err
	}
	return tokens, nil
}

// prepareResidentIMC substitutes resident KV only for the entire authoritative
// checkpoint boundary. The planner's extension, tail, and usage stay unchanged.
// A miss clears the destination before its ordinary checkpoint restore.
func (e *batchEngine) prepareResidentIMC(s *slot, boundary int, checkpointTokens []llama.Token) (bool, error) {
	s.reuseReason = "empty"
	if len(s.residentTokens) > 0 {
		s.reuseReason = "insufficient-coverage"
	}
	if boundary > 0 && len(checkpointTokens) == boundary &&
		boundary < len(s.residentInput) && tokensHavePrefix(s.residentInput, checkpointTokens) &&
		tokensHavePrefix(s.residentTokens, checkpointTokens) && e.trimResidentSequence(s, boundary) {
		s.reuseOutcome = "hit"
		s.reuseReason = "imc-boundary-match"
		return true, nil
	}
	return false, e.clearResidentSequence(s)
}

// trimResidentSequence checks contiguous decoded provenance and the native
// extent before trimming, then verifies the exact boundary left behind.
func (e *batchEngine) trimResidentSequence(s *slot, boundary int) bool {
	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()
	first, firstErr := llama.MemorySeqPosMin(e.model.mem, s.seqID)
	last, lastErr := llama.MemorySeqPosMax(e.model.mem, s.seqID)
	s.reuseReason = "position-mismatch"
	if firstErr != nil || lastErr != nil || first != 0 || last < llama.Pos(len(s.residentTokens)-1) {
		return false
	}
	removed, err := llama.MemorySeqRm(e.model.mem, s.seqID, llama.Pos(boundary), -1)
	first, firstErr = llama.MemorySeqPosMin(e.model.mem, s.seqID)
	last, lastErr = llama.MemorySeqPosMax(e.model.mem, s.seqID)
	s.reuseReason = "trim-failed"
	if err != nil {
		e.model.log(s.job.ctx, "start-slot", "status", "resident-trim-failed", "slot", s.id, "err", err)
	}
	if err != nil || !removed || firstErr != nil || lastErr != nil || first != 0 || last != llama.Pos(boundary-1) {
		return false
	}
	s.residentTokens = nil
	return true
}

// finishResidentText runs after the final completion/delivery decision. Native
// positions and successful input coverage, not output counts or prefillDone,
// certify retention (first-token EOG can precede prefillDone).
func (e *batchEngine) finishResidentText(s *slot, err error) {
	if s.residentInput == nil {
		return
	}
	retain := err == nil && s.job.ctx.Err() == nil && !e.batchAssembling &&
		len(s.residentInput) == s.nPrompt && s.nPrompt > 0 &&
		s.inputTokensSubmitted+s.reusedPromptTokens == s.nPrompt && s.nPast >= llama.Pos(s.nPrompt)
	if retain {
		e.model.decodeMu.Lock()
		first, firstErr := llama.MemorySeqPosMin(e.model.mem, s.seqID)
		last, lastErr := llama.MemorySeqPosMax(e.model.mem, s.seqID)
		e.model.decodeMu.Unlock()
		if firstErr == nil && lastErr == nil && first == 0 && last >= llama.Pos(s.nPrompt-1) {
			s.residentTokens = slices.Clone(s.residentInput)
			e.model.log(s.job.ctx, "finish-slot", "status", "seq-retained", "slot", s.id, "seq", s.seqID,
				"resident_input_tokens", len(s.residentTokens))
			return
		}
	}
	if clearErr := e.clearResidentSequence(s); clearErr != nil {
		e.model.log(s.job.ctx, "finish-slot", "status", "resident-clear-failed", "slot", s.id, "err", clearErr)
	}
}
