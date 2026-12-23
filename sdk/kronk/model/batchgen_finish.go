package model

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/ardanlabs/kronk/sdk/applog"
	dflash2engine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dflash2"
	dsparkengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dspark"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
	"go.opentelemetry.io/otel/attribute"
)

// finishSlot completes a generation slot and sends the final response.
func (e *batchEngine) finishSlot(s *slot, err error) {
	if !s.active {
		return
	}
	// A successful stop inside verification must still reconcile rejected
	// target rows and synchronize the accepted sidecar prefix. Keep the slot
	// alive until the controller's finalization pass.
	if err == nil && s.job.ctx.Err() == nil && s.processingSpecToken &&
		len(s.specDraftTokens) > 0 && e.speculation.DeferFinish(e.tracksResidentText(s)) {
		s.specFinishPending = true
		return
	}
	// Stop sampling immediately, but leave the sequence intact while peers
	// still borrow logits and hidden rows from this target decode.
	if e.consumingSpecOutputs {
		s.active = false
		s.finishPending = true
		s.finishErr = err
		return
	}
	e.finishSlotNow(s, err)
}

func (e *batchEngine) finishSlotNow(s *slot, err error) {
	// Cancellation can arrive between output-free prefill submissions. Finish
	// their GPU work before clearing the sequence or freeing slot resources.
	err = errors.Join(err, e.model.waitForPendingDecode())
	if e.batchAssembling {
		e.batchReleased[s.id] = true
	}

	var elapsed time.Duration
	if !s.startTime.IsZero() {
		elapsed = time.Since(s.startTime)
	}
	inputMessages := messageCount(s.job.d)
	e.finishSlotCache(s, inputMessages)
	result, err := e.finishSlotOutput(s, e.slotUsage(s, elapsed), err)
	if len(s.job.pending) > 0 {
		if !e.stopped.Load() && s.job.ctx.Err() == nil {
			e.parkDelivery(s, func(sendErr error) {
				e.completeSlot(s, result, errors.Join(err, sendErr), elapsed, inputMessages)
			})
			return
		}
		err = cmp.Or(err, s.job.ctx.Err(), errors.New("deliver response: engine shutting down"))
	}
	e.completeSlot(s, result, err, elapsed, inputMessages)
}

func (e *batchEngine) finishSlotOutput(s *slot, usage Usage, err error) (slotResult, error) {
	if err != nil {
		s.recordSlotUsage(usage)
		e.sendSlotError(s, err, usage, "active-slot")
		return slotResult{}, err
	}
	if err = e.flushSlotOutput(s, &usage); err != nil {
		return slotResult{}, err
	}
	tools, err := e.finishSlotTools(s)
	s.recordSlotUsage(usage)
	if err != nil {
		e.sendSlotError(s, err, usage, "tool-call-parse")
		return slotResult{}, err
	}
	return e.deliverSlot(s, usage, tools)
}

func (e *batchEngine) completeSlot(s *slot, result slotResult, err error, elapsed time.Duration, inputMessages int) {
	if result.terminal {
		e.recordDelivery(s, result, err)
	}
	e.releaseSlot(s, err, result.terminal && err == nil, elapsed, inputMessages)
}

func (e *batchEngine) releaseSlot(s *slot, err error, delivered bool, elapsed time.Duration, inputMessages int) {
	job := s.job
	ctx := job.ctx
	slotID := s.id
	seqID := s.seqID
	nPrompt := s.nPrompt
	draftResumeSource := s.draftResumeSource
	stageStarted := s.prefillStart

	cleanupErr := e.finishResidentSequence(s, err, delivered)
	switch {
	case cleanupErr != nil:
		err = errors.Join(err, cleanupErr)
		e.model.log(ctx, "finish-slot", "status", "sequence-cleanup-failed", "slot", slotID, "seq", seqID, "err", cleanupErr)
	case s.resident == nil:
		e.model.log(ctx, "finish-slot", "status", "seq-cleared", "slot", slotID, "seq", seqID)
		if _, paired := e.model.draft.(draftSequenceLifecycle); paired {
			e.model.log(ctx, "speculative", "status", "draft-kv-cleared", "slot", slotID, "seq", seqID)
		}
	}
	e.model.decodeMu.Lock()
	e.model.graphAllocations.record(ctx, e.model.log, e.model.modelInfo.ID, "target", e.model.lctx)
	if e.model.draft != nil {
		draft := e.model.draft.core()
		draft.graphAllocations.record(ctx, e.model.log, e.model.modelInfo.ID, "draft", draft.lctx)
	}
	e.model.decodeMu.Unlock()

	s.job.releaseIMCReservation(e.model)
	s.job.releaseIMCSystemCache(e.model)
	if s.prefillSpan != nil {
		s.prefillSpan.End()
		s.prefillSpan = nil
	}

	if s.tokenGenSpan != nil {
		s.tokenGenSpan.SetAttributes(
			attribute.Int("output_tokens", s.reasonTokens+s.completionTokens),
		)
		s.tokenGenSpan.End()
		s.tokenGenSpan = nil
	}

	outputTokens := s.reasonTokens + s.completionTokens
	reusedTokens := s.reusedPromptTokens
	reuseSource := cmp.Or(s.imcReuseSource, "none")
	draftTokens := s.specDraftedTotal
	draftAcceptedTokens := s.specAcceptedTotal
	draftCoveredTokens := s.specCoveredTotal
	targetRollbacks := s.specTargetRollbacks
	mirrorDecodesSkipped := s.mtp.MirrorDecodesSkipped
	batchedTokens := s.mtp.BatchedTokens
	decodesSaved := s.mtp.DecodesSaved
	batchedMirrorRows := s.mtp.BatchedMirrorRows
	mirrorDecodesSaved := s.mtp.MirrorDecodesSaved
	disableReason := e.speculation.DisableReason(s.id)

	s.span.End()
	e.freeSlotResources(s)
	s.reset()

	// Model.Unload must see the updated stream count before the caller sees EOF.
	remaining := e.model.endActiveOperation()

	var lifecycleElapsed time.Duration
	if !stageStarted.IsZero() {
		lifecycleElapsed = time.Since(stageStarted)
	}

	args := []any{
		"status", "slot-finished",
		"slot", slotID,
		"seq", seqID,
		"id", job.id,
		"total_prompt", nPrompt,
		"output_tokens", outputTokens,
		"imc_cache_mode", func() string {
			if job.imcTokenPlan {
				return "token-v2"
			}
			return "none"
		}(),
		"imc_cache_entry", job.imcSessionID,
		"imc_active", job.imcCacheHit,
		"imc_cache_hit", reusedTokens > 0,
		"imc_reuse_source", reuseSource,
		"imc_match_kind", job.imcMatchKind,
		"imc_input_messages", inputMessages,
		"imc_input_tokens", nPrompt,
		"imc_stable_input_tokens", len(job.imcNewCachedTokens),
		"imc_actual_reused_tokens", reusedTokens,
		"imc_system_boundary_tokens", job.imcSystemBoundaryTokens,
		"imc_tail_tokens", len(job.tailTokens),
		"elapsed", elapsed.String(),
		"active_streams", remaining,
	}

	// When a draft model is configured, always emit draft metrics so
	// the log schema stays stable for scrapers/dashboards even when
	// speculation was disabled mid-request (adaptive sizing returned 0
	// due to a collapsed acceptance EMA). Models without a draft
	// model omit the fields entirely.
	if e.model.draft != nil {
		switch {
		case disableReason != "":
			draftResumeSource = "disabled"
		case draftResumeSource == "":
			draftResumeSource = "fresh-prefill"
		}
		var rate float64
		if draftTokens > 0 {
			rate = float64(draftAcceptedTokens) / float64(draftTokens)
		}
		var coverage float64
		if outputTokens > 0 {
			coverage = float64(draftCoveredTokens) / float64(outputTokens)
		}
		args = append(args,
			"draft_tokens", draftTokens,
			"draft_accepted_tokens", draftAcceptedTokens,
			"draft_acceptance_rate", fmt.Sprintf("%.2f", rate),
			"draft_coverage", fmt.Sprintf("%.2f", coverage),
			"draft_resume_source", draftResumeSource,
			"draft_target_rollbacks", targetRollbacks,
		)
		if e.model.draft.mtp() {
			args = append(args, "mtp_mirror_decodes_skipped", mirrorDecodesSkipped,
				"mtp_batched_draft_tokens", batchedTokens, "mtp_draft_decodes_saved", decodesSaved,
				"mtp_batched_mirror_rows", batchedMirrorRows, "mtp_mirror_decodes_saved", mirrorDecodesSaved)
		}
		if ds, ok := e.speculation.(*dsparkengine.Controller); ok {
			groups, rows := ds.BatchedInjections(slotID)
			args = append(args, "dspark_batched_injections", groups, "dspark_batched_injection_rows", rows)
		}
		if df, ok := e.speculation.(*dflash2engine.Controller); ok && draftTokens > 0 {
			t := df.Timings(slotID)
			args = append(args, "dflash2_rounds", t.Rounds,
				"dflash2_batched_injections", t.BatchedInjections, "dflash2_batched_injection_rows", t.BatchedInjectionRows,
				"dflash2_injection_decodes_saved", t.InjectionDecodesSaved,
				"dflash2_target_decode", t.TargetDecode.String(), "dflash2_proposal", t.Proposal.String(),
				"dflash2_selector", t.Selector.String(), "dflash2_verify", t.Verify.String(),
				"dflash2_injection", t.Injection.String(), "dflash2_rollback", t.Rollback.String())
		}
		if disableReason != "" {
			args = append(args, "draft_disable_reason", disableReason)
		}
	}

	e.model.log(ctx, "batch-engine", args...)
	e.model.log(ctx, "request-lifecycle",
		"stage", 4,
		"stage_name", "execute-in-slot",
		"status", lifecycleStatus(err),
		"id", job.id,
		"slot", slotID,
		"seq", seqID,
		"elapsed", lifecycleElapsed.String(),
		"err", err,
	)

	// Publish completed recovery counts before the caller can observe EOF.
	e.publishDiagnostics(true)
	close(job.ch)
}

func (e *batchEngine) finishSlotCache(s *slot, inputMessages int) {
	if cache, ok := e.model.draft.(draftPromptCache); ok {
		cache.finishDraftPrompt(s.job.ctx, e.model.log, s)
	}

	// The session owns its portable checkpoint, not any retained slot state.
	// Unbind it so planner reassignment and checkpoint eviction cannot remove
	// the slot's independently owned live sequence.
	if s.job.imcSession != nil {
		outputTokens := s.reasonTokens + s.completionTokens
		e.model.imcRecordRequestUsage(s.job.imcSession, s.job.imcUsageVersion, inputMessages, s.nPrompt, outputTokens, int(s.nPast))
		e.model.cacheMu.Lock()
		// A newly published snapshot may already be serving another slot.
		// Only unbind the sequence this request actually owned.
		if s.job.imcSession.seqID == s.seqID {
			s.job.imcSession.seqID = imcSeqIDUnbound
		}
		e.model.cacheMu.Unlock()
	}
	if !e.model.imcStorageEnabled() {
		s.job.releaseIMCReservation(e.model)
	}
}

func (e *batchEngine) slotUsage(s *slot, elapsed time.Duration) Usage {
	outputTokens := s.reasonTokens + s.completionTokens
	totalTokens := s.nPrompt + outputTokens
	var tokensPerSecond float64
	if elapsed.Seconds() > 0 && outputTokens > 1 {
		tokensPerSecond = float64(outputTokens-1) / elapsed.Seconds()
	}

	usage := Usage{
		PromptTokens: s.nPrompt,
		PromptTokensDetails: PromptTokensDetails{
			CachedTokens: s.reusedPromptTokens,
		},
		CompletionTokens: outputTokens,
		CompletionTokensDetails: CompletionTokensDetails{
			ReasoningTokens: s.reasonTokens,
		},
		TotalTokens:         totalTokens,
		TokensPerSecond:     tokensPerSecond,
		TimeToFirstTokenMS:  float64(s.ttft.Microseconds()) / 1000.0,
		DraftTokens:         s.specDraftedTotal,
		DraftAcceptedTokens: s.specAcceptedTotal,
		DraftDisableReason:  e.speculation.DisableReason(s.id),
	}
	if usage.DraftTokens > 0 {
		usage.DraftAcceptanceRate = float64(usage.DraftAcceptedTokens) / float64(usage.DraftTokens)
	}
	if outputTokens > 0 && e.model.draft != nil {
		usage.DraftCoverage = float64(s.specCoveredTotal) / float64(outputTokens)
	}

	return usage
}

func (s *slot) recordSlotUsage(usage Usage) {
	s.span.SetAttributes(
		attribute.Int("prompt_tokens", s.nPrompt),
		attribute.Int("reasoning_tokens", s.reasonTokens),
		attribute.Int("completion_tokens", s.completionTokens),
		attribute.Int("output_tokens", usage.CompletionTokens),
		attribute.Int("total_tokens", usage.TotalTokens),
		attribute.Float64("tokens_per_second", usage.TokensPerSecond),
		attribute.Int("draft_tokens", s.specDraftedTotal),
		attribute.Int("draft_accepted_tokens", s.specAcceptedTotal),
		attribute.Int("draft_covered_tokens", s.specCoveredTotal),
	)
}

func (e *batchEngine) sendSlotError(s *slot, err error, usage Usage, class string) {
	ctx := s.job.ctx
	status := "error"
	if class != "tool-call-parse" && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil) {
		status = "cancel"
		class = "context-cancelled"
	}
	s.span.RecordError(err)
	s.span.SetAttributes(attribute.String("request_status", status))
	metrics.AddChatRequest(e.model.modelInfo.ID, status)
	metrics.AddChatError(e.model.modelInfo.ID, class)
	if !s.job.requestStart.IsZero() {
		metrics.ObserveChatRequestDuration(e.model.modelInfo.ID, class, time.Since(s.job.requestStart))
	}

	e.model.sendErrorResponse(s.job, err, usage)
}

func (e *batchEngine) flushSlotOutput(s *slot, usage *Usage) error {
	if s.stopGate != nil && s.stopSource != "request-stop" && s.stopSource != "parser-eog" {
		pieces := s.stopGate.flush()
		for i, piece := range pieces {
			logprobIndex := appendStopPieceLogprobs(s, piece)
			outcome := e.processDecodedPiece(s, piece, logprobIndex, true)
			if outcome.parserEOG {
				reconcileParserEOGRemainder(s, pieces[i+1:])
				break
			}
			if outcome.err != nil {
				outputTokens := s.reasonTokens + s.completionTokens
				usage := Usage{PromptTokens: s.nPrompt, CompletionTokens: outputTokens, TotalTokens: s.nPrompt + outputTokens}
				e.sendSlotError(s, outcome.err, usage, "stop-gate-flush")
				return outcome.err
			}
		}
		// Flushing can reclassify buffered tokens without changing the total.
		usage.CompletionTokensDetails.ReasoningTokens = s.reasonTokens
	}

	if flusher, ok := s.stateMachine.(StateMachineFlusher); ok {
		e.flushAllStateMachine(s, flusher)
	}

	// Flush any remaining buffered UTF-8 bytes into the final accumulators.
	// Only emit complete codepoints; drop any trailing incomplete sequence
	// to avoid injecting replacement characters into the final response.
	if len(s.utf8Buf) > 0 {
		complete, _ := extractCompleteUTF8(s.utf8Buf)
		if len(complete) > 0 {
			leftover := string(complete)
			switch {
			case s.reasonFlag > 0:
				s.finalReasoning.WriteString(leftover)
			case s.toolFlag > 0:
				s.finalTooling.WriteString(leftover)
			default:
				s.finalContent.WriteString(leftover)
			}
		}
		s.utf8Buf = s.utf8Buf[:0]
	}
	return nil
}

type terminalTools struct {
	content       string
	bufferedBytes int
}

func (e *batchEngine) finishSlotTools(s *slot) (terminalTools, error) {
	ctx := s.job.ctx
	var toolCallErr error
	var replacement string
	var lengthTerminatedToolOutput bool
	content := strings.TrimSuffix(s.finalTooling.String(), "\n")
	if len(content) > 0 {

		// Parser diagnostics can include the entire model output, even in
		// error strings such as duplicate JSON keys.
		parserLog := applog.DiscardLogger
		if e.model.cfg.InsecureLogging() {
			parserLog = e.model.log
			rawContent := s.rawOutput.String()
			if rawContent == "" {
				rawContent = content
			}
			e.model.log(ctx, "tool-call", "status", "raw-model-output",
				"bytes", len(rawContent), "content", rawContent,
				"buffered_content", content)
		}

		replacement, lengthTerminatedToolOutput = retainLengthTerminatedToolOutput(s.finishReason, &s.finalContent, &s.respToolCalls)
		if lengthTerminatedToolOutput {
			e.model.log(ctx, "tool-call",
				"status", "max-tokens-output-replaced",
				"bytes", len(replacement),
				"stream", s.job.params.Stream,
				"parser", e.model.parser.Name())
		} else {
			if parser, ok := e.model.parser.(ToolCallSchemaParser); ok {
				tools, _ := s.job.d["tools"].([]D)
				s.respToolCalls = parser.ToolCallWithSchema(ctx, parserLog, content, tools)
			} else {
				s.respToolCalls = e.model.parser.ToolCall(ctx, parserLog, content)
			}

			// Terminal errors also reach request logs and spans. Keep model
			// data in the opt-in diagnostics only.
			for i, tc := range s.respToolCalls {
				if tc.Status != 0 {
					e.model.log(ctx, "tool-call", "status", "parse-error", "index", i, "parser", e.model.parser.Name())
					parserLog(ctx, "tool-call", "status", "parse-error-detail", "index", i,
						"func", tc.Function.Name, "error", tc.Error, "raw", tc.Raw)
					if toolCallErr == nil {
						toolCallErr = fmt.Errorf("model emitted an invalid tool call at index %d", i)
					}
					continue
				}

				if !s.allowsTool(tc.Function.Name) {
					return terminalTools{}, fmt.Errorf("model emitted a function outside tool_choice at index %d", i)
				}

				if _, err := json.Marshal(map[string]any(tc.Function.Arguments)); err != nil {
					e.model.log(ctx, "tool-call", "status", "invalid-args", "index", i, "parser", e.model.parser.Name())
					parserLog(ctx, "tool-call", "status", "invalid-args-detail", "index", i, "func", tc.Function.Name, "error", err)
					s.respToolCalls[i].Status = 2
					s.respToolCalls[i].Error = err.Error()
					if toolCallErr == nil {
						toolCallErr = fmt.Errorf("model emitted invalid tool call arguments at index %d", i)
					}
				}
			}
		}
	}

	if toolCallErr != nil && s.stopSource == "request-stop" {
		s.respToolCalls = validToolCalls(s.respToolCalls)
	} else if toolCallErr != nil {
		var recovered bool
		replacement, recovered = recoverInvalidToolCallOutput(s.job.params.Stream, s.startedTools, &s.finalContent, &s.respToolCalls)
		if recovered {
			e.model.log(ctx, "tool-call", "status", "parse-error-recovered",
				"parser", e.model.parser.Name(), "remaining", len(s.respToolCalls))
			toolCallErr = nil
		}
	}

	if s.finishReason != FinishReasonLength && s.stopSource != "request-stop" {
		if toolCallErr != nil {
			return terminalTools{}, toolCallErr
		}
		if s.requiredTools != nil && len(s.respToolCalls) == 0 {
			return terminalTools{}, errors.New("model completed without the required tool call")
		}
	}

	assignToolCallIDs(s.respToolCalls, s.startedTools)
	return terminalTools{
		content:       replacement,
		bufferedBytes: len(content),
	}, nil
}

type slotResult struct {
	terminal       bool
	usage          Usage
	history        D
	storageRequest json.RawMessage
}

func (e *batchEngine) deliverSlot(s *slot, usage Usage, tools terminalTools) (slotResult, error) {
	ctx := s.job.ctx
	outputTokens := usage.CompletionTokens
	if s.stopSource == "" {
		s.stopSource = "unknown"
	}

	var deliveryErr error
	if s.job.params.Stream && tools.content != "" {
		deliveryErr = e.model.sendDeltaResponse(s.job, tools.content, ChannelAnswer, s.reasonTokens, outputTokens, nil)
	}

	var terminalToolCallDeltas []ResponseToolCallDelta
	if s.job.params.Stream {
		terminalToolCallDeltas = reconcileStartedToolCalls(s.respToolCalls, s.startedTools)
	}

	finalChannel := slotChannel(s)
	if tools.content != "" {
		finalChannel = ChannelAnswer
	}

	// Capture input separately before completed RAM history appends output.
	var storageRequest json.RawMessage
	if e.model.imcStorageEnabled() && s.job.hasIMCReservation() {
		var encodeErr error
		storageRequest, encodeErr = imcStorageRequest(s.job)
		if encodeErr != nil {
			e.model.log(ctx, "imc-storage", "status", "request-encode-failed", "err", encodeErr)
		}
	}
	history, historyErr := prepareIMCCompletedHistory(s.job.imcRequest, ResponseMessage{
		Role:      RoleAssistant,
		Content:   s.finalContent.String(),
		Reasoning: s.finalReasoning.String(),
		ToolCalls: s.respToolCalls,
	})
	if historyErr != nil {
		e.model.log(ctx, "imc", "status", "completion-history-failed", "imc_cache_entry", s.job.imcSessionID, "err", historyErr)
	}

	if deliveryErr == nil {
		deliveryErr = e.model.sendFinalResponse(s.job,
			&s.finalContent, &s.finalReasoning, s.respToolCalls, terminalToolCallDeltas, s.logprobsData, s.finishReason, s.stopSource, finalChannel, tools.bufferedBytes, s.job.params.Stream, !s.job.params.Stream || s.job.params.IncludeUsage, usage)
	}

	return slotResult{terminal: true, usage: usage, history: history, storageRequest: storageRequest}, deliveryErr
}

func (e *batchEngine) recordDelivery(s *slot, result slotResult, deliveryErr error) {
	if deliveryErr != nil {
		status := "error"
		class := "terminal-delivery"
		if errors.Is(deliveryErr, context.Canceled) || errors.Is(deliveryErr, context.DeadlineExceeded) {
			status = "cancel"
			class = "context-cancelled"
		}
		s.span.RecordError(deliveryErr)
		s.span.SetAttributes(attribute.String("request_status", status))
		metrics.AddChatRequest(e.model.modelInfo.ID, status)
		metrics.AddChatError(e.model.modelInfo.ID, class)
		if !s.job.requestStart.IsZero() {
			metrics.ObserveChatRequestDuration(e.model.modelInfo.ID, class, time.Since(s.job.requestStart))
		}
		return
	}

	e.model.imcRecordCompletedHistory(s.job.imcSession, s.job.imcUsageVersion, result.history)
	e.model.imcSaveCompleted(s.job.ctx, s.job, result.storageRequest, s.finalContent.String())

	usage := result.usage
	s.span.SetAttributes(attribute.String("request_status", "ok"))
	metrics.AddChatCompletionsUsage(e.model.modelInfo.ID, s.nPrompt, s.reasonTokens, s.completionTokens, usage.CompletionTokens, usage.TotalTokens, usage.TokensPerSecond)
	metrics.AddChatRequest(e.model.modelInfo.ID, "ok")
	if !s.job.requestStart.IsZero() {
		// Publish first-token latency only after the response succeeds. The
		// decode clock starts at the first sampled token, before generation.
		if !s.startTime.IsZero() {
			metrics.AddRequestTTFT(e.model.modelInfo.ID, s.startTime.Sub(s.job.requestStart))
		}
		metrics.ObserveChatRequestDuration(e.model.modelInfo.ID, "", time.Since(s.job.requestStart))
	}
}

const lengthTerminatedToolMessage = "Response truncated before completion."

const invalidToolCallMessage = "The model produced an invalid tool call. Please try again."

func retainLengthTerminatedToolOutput(finishReason string, finalContent *strings.Builder, respToolCalls *[]ResponseToolCall) (string, bool) {
	if finishReason != FinishReasonLength {
		return "", false
	}

	finalContent.WriteString(lengthTerminatedToolMessage)
	*respToolCalls = nil
	return lengthTerminatedToolMessage, true
}

// Clear rejected payloads from the backing array retained by the response.
func validToolCalls(calls []ResponseToolCall) []ResponseToolCall {
	calls = slices.DeleteFunc(calls, func(call ResponseToolCall) bool { return call.Status != 0 })
	if len(calls) == 0 {
		return nil
	}
	return calls
}

func recoverInvalidToolCallOutput(streaming bool, started []ResponseToolCallDelta, finalContent *strings.Builder, respToolCalls *[]ResponseToolCall) (string, bool) {
	if streaming && len(started) > 0 {
		return "", false
	}

	*respToolCalls = validToolCalls(*respToolCalls)
	if len(*respToolCalls) > 0 {
		return "", true
	}

	delta := invalidToolCallMessage
	if finalContent.Len() > 0 {
		delta = "\n\n" + delta
	}
	finalContent.WriteString(delta)
	return delta, true
}

// Custom parsers may omit or reuse IDs. Reserve published identities before
// assigning IDs to any calls that first appear in the terminal result.
func assignToolCallIDs(calls []ResponseToolCall, started []ResponseToolCallDelta) {
	if len(calls) == 0 {
		return
	}
	used := make(map[string]bool, len(calls))
	for _, start := range started {
		used[start.ID] = true
	}
	for i := range calls {
		if strings.TrimSpace(calls[i].ID) == "" || used[calls[i].ID] {
			calls[i].ID = "call_" + uuid.New().String()
		}
		used[calls[i].ID] = true
	}
}

func reconcileStartedToolCalls(toolCalls []ResponseToolCall, started []ResponseToolCallDelta) []ResponseToolCallDelta {
	if len(toolCalls) == 0 {
		return nil
	}

	terminal := make([]ResponseToolCallDelta, len(toolCalls))
	// A wrapper can contain several calls but announce only its first. Keep
	// those gaps available, even when a later call has the same name.
	byIndex := make(map[int]ResponseToolCallDelta, len(started))
	displaced := make(map[string][]ResponseToolCallDelta)
	for _, start := range started {
		byIndex[start.Index] = start
		name := start.Function.Name
		if start.Index >= len(toolCalls) || toolCalls[start.Index].Function.Name != name {
			displaced[name] = append(displaced[name], start)
		}
	}
	nextUnannouncedIndex := 0

	for i := range toolCalls {
		arguments := "{}"
		if toolCalls[i].Function.Arguments != nil {
			data, err := json.Marshal(map[string]any(toolCalls[i].Function.Arguments))
			if err != nil {
				return nil
			}
			arguments = string(data)
		}

		terminal[i] = ResponseToolCallDelta{
			ID:    toolCalls[i].ID,
			Index: toolCalls[i].Index,
			Type:  toolCalls[i].Type,
			Function: ResponseToolCallDeltaFunction{
				Name:      toolCalls[i].Function.Name,
				Arguments: arguments,
			},
		}

		name := toolCalls[i].Function.Name
		start, found := byIndex[i]
		matched := found && start.Function.Name == name
		if candidates := displaced[name]; !matched && len(candidates) > 0 {
			start, matched = candidates[0], true
			displaced[name] = candidates[1:]
		}
		if !matched {
			for {
				if _, reserved := byIndex[nextUnannouncedIndex]; !reserved {
					break
				}
				nextUnannouncedIndex++
			}
			toolCalls[i].Index = nextUnannouncedIndex
			terminal[i].Index = nextUnannouncedIndex
			nextUnannouncedIndex++
			continue
		}

		if toolCalls[i].Status == 0 {
			toolCalls[i].ID = start.ID
			toolCalls[i].Index = start.Index
		}
		terminal[i].ID = ""
		terminal[i].Index = start.Index
		terminal[i].Type = ""
		terminal[i].Function.Name = ""
	}

	return terminal
}

func (e *batchEngine) flushAllStateMachine(s *slot, flusher StateMachineFlusher) {
	for result := flusher.Flush(); result != (Result{}); result = flusher.Flush() {
		e.flushStateMachine(s, result)
	}
}

// flushStateMachine preserves model output held by parser lookahead when
// generation ends before the parser sees a closing delimiter.
func (e *batchEngine) flushStateMachine(s *slot, result Result) {
	if result.Content == "" {
		return
	}
	if s.suppressTools && result.Channel == ChannelTool {
		result.Channel = ChannelAnswer
	}

	outputTokens := s.reasonTokens + s.completionTokens

	updateSlotChannel(s, result.Channel)
	if err := e.retainAndStreamResult(s, result, outputTokens, nil, -1); err != nil {
		e.model.log(s.job.ctx, "parser-flush", "status", "delta-failed", "err", err)
	}
}

// failJob fails a job that was dequeued but never assigned to a slot. It sends
// an error response, ends the queue-wait span, closes the channel, clears any
// held IMC reservation, and decrements activeStreams.
func (e *batchEngine) failJob(job *chatJob, err error) {
	if job.queueWaitSpan != nil {
		job.queueWaitSpan.RecordError(err)
		job.queueWaitSpan.End()
	}
	if !job.queuedAt.IsZero() {
		metrics.ObserveChatQueueWait(e.model.modelInfo.ID, time.Since(job.queuedAt))
	}

	status := "error"
	class := "fail-job"
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		status = "cancel"
		class = "context-cancelled"
	}
	metrics.AddChatRequest(e.model.modelInfo.ID, status)
	metrics.AddChatError(e.model.modelInfo.ID, class)
	if !job.requestStart.IsZero() {
		metrics.ObserveChatRequestDuration(e.model.modelInfo.ID, class, time.Since(job.requestStart))
	}

	job.releaseIMCReservation(e.model)
	job.releaseIMCSystemCache(e.model)

	// Decrement activeStreams BEFORE close(job.ch). See finishSlot's
	// defer for the full rationale: closing first leaves a race window
	// where the next sequential request can hit ErrServerBusy while
	// this stream's count is still in flight.
	remaining := e.model.endActiveOperation()

	e.model.log(job.ctx, "request-lifecycle",
		"stage", 3,
		"stage_name", "schedule-job",
		"status", lifecycleStatus(err),
		"id", job.id,
		"elapsed", time.Since(job.queuedAt).String(),
		"err", err,
	)
	e.model.log(job.ctx, "batch-engine", "status", "job-failed", "id", job.id,
		"imc_cache_entry", job.imcSessionID, "imc_active", job.imcCacheHit,
		"imc_cache_hit", false, "imc_reuse_source", "none", "imc_actual_reused_tokens", 0,
		"err", err, "active_streams", remaining)

	e.model.sendErrorResponse(job, err, Usage{})
	close(job.ch)
}

func (e *batchEngine) freeSlotResources(s *slot) {
	// Join CPU preparation before freeing its projector, including shutdown
	// and errors before the worker's resources were handed to prefill.
	if s.mediaSetup != nil {
		s.mediaSetup.free()
		s.mediaSetup = nil
	}

	// Unregister the per-slot draft sampler from the draft context before
	// freeing it, to prevent a dangling pointer in the context's sampler map.
	if s.draftSampler != 0 && e.model.draft != nil {
		draft := e.model.draft.core()
		if draft.registeredSampler == s.draftSampler {
			llama.SetSampler(draft.lctx, draft.registeredSeqID, 0)
			draft.registeredSampler = 0
		}
	}
	if s.draftSampler != 0 {
		llama.SamplerFree(s.draftSampler)
		s.draftSampler = 0
	}

	if s.sampler != 0 {
		llama.SamplerFree(s.sampler)
		s.sampler = 0
	}

	if s.grammarSampler != nil {
		s.grammarSampler.Free()
		s.grammarSampler = nil
	}

	// Free MTMD resources.
	if s.imcPrep != nil && s.imcPrep.media != nil {
		s.imcPrep.media.free()
		s.imcPrep.media = nil
	}
	if s.inputChunks != 0 {
		mtmd.InputChunksFree(s.inputChunks)
		s.inputChunks = 0
	}

	for _, b := range s.bitmaps {
		if b != 0 {
			mtmd.BitmapFree(b)
		}
	}
	s.bitmaps = nil

	// Free the per-request mtmd context. This is created on demand in
	// startSlot for media-bearing requests and lives only for the
	// duration of one request, so any internal state mtmd accumulates
	// (image_tokens, output buffer, bitmap registry, vision/audio
	// support flags) cannot bleed into subsequent requests.
	if s.mtmdCtx != 0 {
		mtmd.Free(s.mtmdCtx)
		s.mtmdCtx = 0
	}
}
