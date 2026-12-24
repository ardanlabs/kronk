package model

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	classicengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/classic"
	dflash2engine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dflash2"
	dsparkengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dspark"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/mtp"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func newSpeculationController(e *batchEngine) speculation.Controller {
	plan := e.model.cfg.speculationPlan
	switch plan.Source {
	case speculationSourceClassic:
		if plan.Active() {
			return classicengine.New(e)
		}
	case speculationSourceMTP:
		if plan.Active() {
			return mtp.New(e)
		}
	case speculation.SourceDSpark:
		if e.model.draft != nil {
			return dsparkengine.New(e)
		}
	case speculation.SourceDFlash2:
		if e.model.draft != nil {
			return dflash2engine.New(e)
		}
	}
	return speculation.NewDisabled(e)
}

func (e *batchEngine) afterDraftPrefill(s *slot, batch *extendedBatch, start int, nextPosition llama.Pos) error {
	e.decodedPrefill = batch
	defer func() { e.decodedPrefill = nil }()
	count := int32(batch.len() - start)
	return e.speculation.AfterPrefill(s.id, speculation.Prefill{
		Start: int32(start), Count: count, NextPosition: nextPosition,
	})
}

func (e *batchEngine) SlotCount() int {
	return len(e.slots)
}

func (e *batchEngine) SlotActive(slotID int) bool {
	return e.slots[slotID].active
}

func (e *batchEngine) SlotNeedsDraftPrefill(slotID int) bool {
	s := e.slots[slotID]
	return s.prefillDone && s.draftPrefillNeeded && e.classicSamplingSupported(s.job.params)
}

func (e *batchEngine) PrefillDraft(slotID int) error {
	s := e.slots[slotID]
	return e.prefillDraft(s.job.ctx, s)
}

func (e *batchEngine) CanSpeculate(slotID int) bool {
	s := e.slots[slotID]
	if e.model.cfg.speculationPlan.Source == speculationSourceClassic && !e.classicSamplingSupported(s.job.params) {
		return false
	}
	return e.model.draft != nil && !s.draftPrefillNeeded && s.draftNPast > 0 && (!e.model.cfg.speculationPlan.MTP() || !s.mtp.Disabled)
}

func (e *batchEngine) classicSamplingSupported(p Params) bool {
	// llama.cpp probes backend sampler registration with 128K logits. Top-k
	// must fit both that probe and the matched target/draft vocabulary.
	const probeWidth = 128 * 1024
	if p.Temperature != 0 && int(p.TopK) > min(probeWidth, len(e.model.draft.core().targetProbs)) {
		return false
	}
	return independentDraftSamplingSupported(p)
}

func independentDraftSamplingSupported(p Params) bool {
	controls := speculation.Sampling{
		Grammar:          p.Grammar != "",
		AdaptivePTarget:  p.AdaptivePTarget,
		DryMultiplier:    p.DryMultiplier,
		FrequencyPenalty: p.FrequencyPenalty,
		PresencePenalty:  p.PresencePenalty,
		RepeatPenalty:    p.RepeatPenalty,
		XtcProbability:   p.XtcProbability,
	}
	return controls.SupportsIndependentDraft()
}

func (e *batchEngine) ClassicGenerationInput(slotID int) (classicengine.GenerationInput, error) {
	if _, ok := e.model.draft.(*classicDrafter); !ok {
		return classicengine.GenerationInput{}, fmt.Errorf("classic controller requires a classic drafter")
	}
	s := e.slots[slotID]
	draft := e.model.draft.core()
	return classicengine.GenerationInput{
		State:    &s.classic,
		MaxDraft: e.maxDraftForSlot(s, draft.nDraft),
		Replay: func(inputs []llama.Token) error {
			// No output rows: even a still-registered backend sampler must not
			// draw from the replayed prefix.
			batch := draft.batch
			if batch == nil || batch.capacity <= 0 {
				return errors.New("invalid draft replay batch")
			}
			for chunk := range slices.Chunk(inputs, batch.capacity) {
				if err := s.job.ctx.Err(); err != nil {
					return err
				}
				batch.clear()
				for i, token := range chunk {
					pos := s.draftNPast + llama.Pos(i)
					if _, err := batch.addToken(token, pos, s.seqIDs, extendedBatchOutputNone); err != nil {
						return fmt.Errorf("add draft input at pos %d: %w", pos, err)
					}
				}
				ret, err := batch.process(llama.ProcessTypeDecode)
				if err != nil || ret != 0 {
					s.draftCachedTokens = s.draftCachedTokens[:0]
					return fmt.Errorf("decode draft inputs at pos %d: %w", s.draftNPast, decodeError(ret, err))
				}
				s.draftNPast += llama.Pos(len(chunk))
			}
			return nil
		},
		Generate: func(count int) (classicengine.GenerationResult, error) {
			return e.generateClassicDraft(s, count)
		},
	}, nil
}

func (e *batchEngine) CommitClassicDraft(slotID int, result classicengine.GenerationResult) {
	s := e.slots[slotID]
	s.draftTokensBuf = result.Candidates
	s.classic.DraftDistributions = result.Distributions
	s.specDraftedTotal += len(result.Candidates)
}

func (e *batchEngine) CommitSpeculative(slotID int, candidates []llama.Token, targetRange speculation.TargetRange) error {
	s := e.slots[slotID]
	s.specBasePast = targetRange.BasePos
	s.specBaseBatch = targetRange.Start
	s.specDraftTokens = candidates

	s.specSnapshot = s.specSnapshot[:0]
	if needsTargetSpecSnapshot(e.model.modelInfo.profile.MemorySemantics, e.model.ctxParams.NRsSeq, len(candidates)) {
		if err := e.captureTargetSpecSnapshot(s); err != nil {
			e.model.log(s.job.ctx, "speculative", "status", "snapshot-error", "slot", s.id, "err", err)
			s.specSnapshot = s.specSnapshot[:0]
			return fmt.Errorf("capture target state for speculative decoding: %w", err)
		}
	}

	return nil
}

func (e *batchEngine) HasSpeculativeRound(slotID int) bool {
	return e.slots[slotID].specDraftTokens != nil
}

func (e *batchEngine) HasPendingFinalize(slotID int) bool {
	return e.slots[slotID].specPendingFinalize
}

func (e *batchEngine) ProcessOrdinary(slotID int, buf []byte) {
	s := e.slots[slotID]
	if s.iBatch >= 0 {
		e.processSlotToken(s, buf)
	}
}

func (e *batchEngine) ClassicVerifyInput(slotID int, buf []byte) (classicengine.VerifyInput, error) {
	s := e.slots[slotID]
	distributions := s.classic.DraftDistributions
	s.classic.DraftDistributions = nil
	input := e.DistributionVerifyInput(slotID, buf, distributions)
	return classicengine.VerifyInput{
		State: &s.classic, Candidates: input.Candidates, Distributions: input.Distributions,
		Greedy: input.Greedy, Target: input.Target, Accept: input.Accept,
		Random: input.Random,
	}, nil
}

// DistributionVerifyInput adapts target distributions and output processing
// without selecting an algorithm's proposal law or acceptance policy.
func (e *batchEngine) DistributionVerifyInput(slotID int, buf []byte, distributions [][]llama.DraftCandidate) speculation.DistributionInput {
	s := e.slots[slotID]
	draft := e.model.draft.core()
	nVocab := int(llama.VocabNTokens(e.model.vocab))
	greedy := s.job.params.Temperature == 0
	s.specPendingOriginalSampled = s.sampled
	if len(draft.targetProbs) != nVocab {
		draft.targetProbs = make([]float32, nVocab)
	}

	return speculation.DistributionInput{
		Candidates:    s.specDraftTokens,
		Distributions: distributions,
		Greedy:        greedy,
		Target: func(index int) speculation.DistributionTarget {
			row := s.specBaseBatch + int32(index)
			if s.forcingReasoningEnd() || s.grammarActive() {
				token := e.sampleSlotToken(s, row)
				return speculation.DistributionTarget{Token: token, SamplerAccepted: s.active}
			}
			logits, err := llama.GetLogitsIth(e.model.lctx, row, nVocab)
			if err == nil && len(logits) == 0 {
				err = fmt.Errorf("target logits row %d unavailable", row)
			}
			if err != nil {
				e.finishSlot(s, fmt.Errorf("read target logits: %w", err))
				return speculation.DistributionTarget{Token: llama.TokenNull}
			}
			if greedy {
				maskSuppressTokenLogits(logits, e.model.suppressTokens)
				return speculation.DistributionTarget{Token: classicengine.GreedyToken(logits)}
			}
			draft.sortIndices = applySamplerFilters(logits, draft.targetProbs, e.model.suppressTokens,
				s.job.params.Temperature, s.job.params.TopP, s.job.params.MinP, s.job.params.TopK,
				draft.sortIndices, &draft.filterBuf)
			return speculation.DistributionTarget{Probabilities: draft.targetProbs, Survivors: draft.sortIndices}
		},
		Accept: func(index int, token llama.Token, samplerAccepted bool) bool {
			s.specAcceptedTotal++
			s.nPast = specAcceptedNPast(s.specBasePast, index+1)
			e.handleSpeculativeToken(s, token, s.specBaseBatch+int32(index), buf, samplerAccepted, false, nil)
			return s.active && !s.specFinishPending
		},
		Random: s.specRNG.Float64,
	}
}

func (e *batchEngine) CommitDistributionVerify(slotID int, buf []byte, result speculation.DistributionResult) {
	s := e.slots[slotID]
	if s.active && s.specFinishPending {
		s.specPendingAccepted = result.Accepted
		s.specPendingFinalize = true
		return
	}
	if !result.Complete || !s.active {
		return
	}

	var bonusLogprob *ContentLogprob
	bonusLogprobReady := false
	if s.job.params.Logprobs {
		bonusLogprobReady = true
		var err error
		bonusLogprob, err = extractLogprobs(e.model.lctx, e.model.vocab, e.model.suppressTokens, result.Bonus,
			s.specBaseBatch+int32(result.Accepted), s.job.params.TopLogprobs, buf)
		if err != nil {
			e.finishSlot(s, fmt.Errorf("extract bonus logprobs: %w", err))
			return
		}
	}
	s.specPendingAccepted = result.Accepted
	s.specPendingBonusToken = result.Bonus
	s.specPendingSamplerAccepted = result.SamplerAccepted
	s.specPendingLogprobReady = bonusLogprobReady
	s.specPendingLogprob = bonusLogprob
	s.specPendingFinalize = true
}

func (e *batchEngine) RollbackClassicDraft(slotID int, plan classicengine.FinalizePlan) error {
	s := e.slots[slotID]
	return e.rollbackDraft(s.job.ctx, s, plan.Accepted, plan.Drafted)
}

func (e *batchEngine) CompleteClassicFinalize(slotID int, buf []byte, plan classicengine.FinalizePlan, hybridRestore bool) {
	s := e.slots[slotID]
	s.classic.Rounds++
	if s.classic.Rounds == 1 || s.classic.Rounds%32 == 0 {
		e.model.log(s.job.ctx, "speculative", "status", "verify-done",
			"slot", s.id, "round", s.classic.Rounds, "accepted", plan.Accepted, "nDraft", plan.Drafted,
			"target_nPast", specAcceptedNPast(s.specBasePast, plan.Accepted), "draft_nPast", s.draftNPast,
			"acc_ema", fmt.Sprintf("%.2f", s.classic.AcceptanceEMA))
	}

	e.CompleteSpeculativeFinalize(slotID, buf, plan, hybridRestore)
}

// MatchVerifyInput exposes target sampling/output without algorithm state.
func (e *batchEngine) MatchVerifyInput(slotID int, buf []byte) speculation.MatchInput {
	s := e.slots[slotID]
	s.specPendingOriginalSampled = s.sampled

	return speculation.MatchInput{
		Candidates: s.specDraftTokens,
		Sample: func(index int) llama.Token {
			row := s.specBaseBatch + int32(index)
			return e.sampleSlotToken(s, row)
		},
		Accept: func(index int, token llama.Token) bool {
			s.specAcceptedTotal++
			s.nPast = specAcceptedNPast(s.specBasePast, index+1)
			e.handleSpeculativeToken(s, token, s.specBaseBatch+int32(index), buf, true, false, nil)
			return s.active && !s.specFinishPending
		},
	}
}

func (e *batchEngine) CommitMatchVerify(slotID int, buf []byte, result speculation.MatchResult) {
	s := e.slots[slotID]
	if s.active && s.specFinishPending {
		s.specPendingAccepted = result.Accepted
		s.specPendingFinalize = true
		return
	}
	if !result.Complete || !s.active {
		return
	}

	var bonusLogprob *ContentLogprob
	bonusLogprobReady := false
	if s.job.params.Logprobs {
		bonusLogprobReady = true
		var err error
		bonusLogprob, err = extractLogprobs(e.model.lctx, e.model.vocab, e.model.suppressTokens, result.Bonus,
			s.specBaseBatch+int32(result.Accepted), s.job.params.TopLogprobs, buf)
		if err != nil {
			e.finishSlot(s, fmt.Errorf("extract bonus logprobs: %w", err))
			return
		}
	}
	s.specPendingAccepted = result.Accepted
	s.specPendingBonusToken = result.Bonus
	s.specPendingSamplerAccepted = true
	s.specPendingLogprobReady = bonusLogprobReady
	s.specPendingLogprob = bonusLogprob
	s.specPendingFinalize = true
}

func (e *batchEngine) SpeculativeFinalizePlan(slotID int) (speculation.FinalizePlan, bool) {
	s := e.slots[slotID]
	if !s.specPendingFinalize {
		return speculation.FinalizePlan{}, false
	}
	return speculation.FinalizePlan{Accepted: s.specPendingAccepted, Drafted: len(s.specDraftTokens)}, true
}

func (e *batchEngine) RollbackSpeculativeTarget(slotID int, plan speculation.FinalizePlan) (bool, error) {
	s := e.slots[slotID]
	rollbackFrom := s.specBasePast + llama.Pos(1+plan.Accepted)
	rollbackTo := s.specBasePast + llama.Pos(1+plan.Drafted)
	recurrentRestore := e.model.modelInfo.profile.MemorySemantics == modelprofile.MemoryRecurrent && len(s.specSnapshot) > 0 && rollbackFrom < rollbackTo
	if recurrentRestore {
		if err := e.restoreTargetSpecSnapshot(s, s.specBasePast, s.specPendingOriginalSampled, s.specDraftTokens, plan.Accepted); err != nil {
			return false, fmt.Errorf("restoring target state after speculative rejection: %w", err)
		}
		e.recordTargetSpecRollback(s, true)
		return true, nil
	}
	if rollbackFrom < rollbackTo {
		e.model.decodeMu.Lock()
		removed, err := llama.MemorySeqRm(e.model.mem, s.seqID, rollbackFrom, rollbackTo)
		e.model.decodeMu.Unlock()
		if err != nil {
			return false, fmt.Errorf("removing rejected target draft positions: %w", err)
		}
		if !removed {
			return false, fmt.Errorf("removing rejected target draft positions for seq %d", s.seqID)
		}
		e.recordTargetSpecRollback(s, false)
	}
	return false, nil
}

// recordTargetSpecRollback counts completed native recovery, not just rejected
// verification results. Failed restore/removal operations must not be counted.
func (e *batchEngine) recordTargetSpecRollback(s *slot, snapshot bool) {
	strategy := "attention-suffix"
	switch {
	case snapshot:
		strategy = "recurrent-snapshot-replay"
	case e.model.modelInfo.profile.MemorySemantics == modelprofile.MemoryRecurrent:
		strategy = "recurrent-native"
	}
	if s.specTargetRollbacks == nil {
		s.specTargetRollbacks = make(map[string]uint64)
	}
	if e.specTargetRollbacks == nil {
		e.specTargetRollbacks = make(map[string]uint64)
	}
	s.specTargetRollbacks[strategy]++
	e.specTargetRollbacks[strategy]++
}

func (e *batchEngine) CompleteSpeculativeFinalize(slotID int, buf []byte, plan speculation.FinalizePlan, hybridRestore bool) {
	s := e.slots[slotID]
	bonusToken := s.specPendingBonusToken
	bonusSamplerAccepted := s.specPendingSamplerAccepted
	bonusLogprobReady := s.specPendingLogprobReady
	bonusLogprob := s.specPendingLogprob
	baseBatch := s.specBaseBatch
	basePast := s.specBasePast

	// Only finalized accepted rows become reusable history. A bonus token
	// is sampled from these rows but has not itself been decoded yet.
	if len(s.decodedTokens) > 0 && llama.Pos(len(s.decodedTokens)) == basePast {
		s.decodedTokens = append(s.decodedTokens, s.specPendingOriginalSampled)
		s.decodedTokens = append(s.decodedTokens, s.specDraftTokens[:plan.Accepted]...)
	} else {
		s.decodedTokens = nil
	}

	s.specPendingFinalize = false
	s.specPendingAccepted = 0
	s.specPendingBonusToken = 0
	s.specPendingOriginalSampled = 0
	s.specPendingSamplerAccepted = false
	s.specPendingLogprobReady = false
	s.specPendingLogprob = nil
	s.specDraftTokens = nil
	s.nPast = specAcceptedNPast(basePast, plan.Accepted)

	if s.specFinishPending {
		s.specFinishPending = false
		e.finishSlot(s, nil)
		return
	}

	bonusBatch := baseBatch + int32(plan.Accepted)
	if hybridRestore {
		bonusBatch = int32(plan.Accepted)
	}
	e.handleSpeculativeToken(s, bonusToken, bonusBatch, buf, bonusSamplerAccepted, bonusLogprobReady, bonusLogprob)
	if s.active {
		s.iBatch = -1
	}
}

func (e *batchEngine) Fail(slotID int, err error) {
	e.finishSlot(e.slots[slotID], err)
}

var _ speculation.Host = (*batchEngine)(nil)
var _ classicengine.Host = (*batchEngine)(nil)
var _ mtp.Host = (*batchEngine)(nil)
