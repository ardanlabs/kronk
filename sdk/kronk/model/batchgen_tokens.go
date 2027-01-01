package model

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/otel"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.opentelemetry.io/otel/attribute"
)

// tokenPiece returns bytes borrowed until the next use of buf. llama.cpp
// reports the required buffer size as a negative length when it doesn't fit.
func tokenPiece(vocab llama.Vocab, token llama.Token, buf []byte) ([]byte, error) {
	n := llama.TokenToPiece(vocab, token, buf, 0, true)
	if n < 0 && n != math.MinInt32 && int(-n) > len(buf) {
		buf = make([]byte, -n)
		n = llama.TokenToPiece(vocab, token, buf, 0, true)
	}
	if n < 0 || int(n) > len(buf) {
		return nil, fmt.Errorf("token %d: invalid piece length %d for buffer size %d", token, n, len(buf))
	}
	return buf[:n], nil
}

// processSlotToken samples and processes a generated token for a slot.
func (e *batchEngine) processSlotToken(s *slot, buf []byte) {
	e.recordOrdinaryDecoded(s)
	token := e.sampleSlotToken(s, s.iBatch)
	if !s.active {
		return
	}
	e.handleSampledToken(s, token, s.iBatch, buf)
}

// sampleSlotToken samples one target row or finishes the slot on error.
// Grammar applies only in the answer phase; constraining reasoning tokens
// can prevent the model from closing its reasoning block.
func (e *batchEngine) sampleSlotToken(s *slot, iBatch int32) llama.Token {
	if s.forcingReasoningEnd() {
		token := s.reasoning.forced[0]
		if len(s.reasoning.forced) == 1 {
			e.model.log(s.job.ctx, "chat-completion", "status", "reasoning-budget-forced", "id", s.job.id, "max_reasoning_tokens", s.job.params.MaxReasoningTokens)
		}
		llama.SamplerAccept(s.sampler, token)
		return token
	}

	var token llama.Token
	var err error
	switch {
	case s.grammarActive():
		token, err = s.grammarSampler.sampleWithGrammar(e.model.lctx, s.sampler, iBatch, e.model.suppressTokens)
	default:
		token, err = s.topK.sample(s.sampler, e.model.lctx, iBatch)
	}
	if err != nil {
		e.finishSlot(s, err)
		return llama.TokenNull
	}
	return token
}

func (s *slot) grammarActive() bool {
	if s.reasoning != nil {
		return s.grammarSampler != nil && s.reasoning.marker == ""
	}
	return s.grammarSampler != nil && s.reasonFlag == 0
}

// handleSampledToken processes a sampled token through the full pipeline:
// logprobs extraction, grammar acceptance, EOG check, state machine, streaming,
// and token counting. sampleSlotToken already accepts the selected token on the
// main sampler. Used by both processSlotToken and sampleFirstToken.
func (e *batchEngine) handleSampledToken(s *slot, token llama.Token, iBatch int32, buf []byte) {
	e.handleToken(s, token, iBatch, buf, true, false, nil)
}

func (e *batchEngine) handleToken(s *slot, token llama.Token, iBatch int32, buf []byte, samplerAccepted bool, logprobReady bool, precomputedLogprob *ContentLogprob) {
	if isSuppressedToken(e.model.suppressTokens, token) {
		e.finishSlot(s, fmt.Errorf("sampler selected model-suppressed token %d", token))
		return
	}

	// Extract logprobs before any manually required acceptance. Reset
	// currentLogprob each token; it's used for streaming.
	s.currentLogprob = nil
	if s.job.params.Logprobs {
		logprob := precomputedLogprob
		if !logprobReady {
			var err error
			logprob, err = extractLogprobs(e.model.lctx, e.model.vocab, e.model.suppressTokens, token, iBatch, s.job.params.TopLogprobs, buf)
			if err != nil {
				e.finishSlot(s, fmt.Errorf("extract logprobs: %w", err))
				return
			}
		}
		if logprob != nil {
			s.currentLogprob = logprob
		}
	}

	// Accept the grammar sampler separately to avoid the crash that occurs when
	// grammar is in the main chain. Skip
	// grammar acceptance during reasoning — reasoning tokens are not
	// grammar-constrained and must not advance the grammar state machine.
	if s.grammarActive() {
		s.grammarSampler.Accept(token)
	}

	if !samplerAccepted {
		llama.SamplerAccept(s.sampler, token)
	}

	eog := llama.VocabIsEOG(e.model.vocab, token)
	var consumer VocabEOGConsumer
	if eog {
		consumer, _ = s.stateMachine.(VocabEOGConsumer)
		if consumer == nil {
			s.stopSource = "vocab-eog"
			e.finishSlot(s, nil)
			return
		}
	}

	// Logprob extraction already copied the sampled bytes out of native scratch.
	var data []byte
	if s.currentLogprob != nil {
		data = s.currentLogprob.Bytes
	} else {
		var err error
		data, err = tokenPiece(e.model.vocab, token, buf)
		if err != nil {
			e.finishSlot(s, err)
			return
		}
	}
	if eog {
		err := e.consumeVocabEOG(s, consumer, string(data))
		e.finishSlot(s, err)
		return
	}

	// Streams send logprobs with each delta, never with the final response.
	if !s.job.params.Stream && s.stopGate == nil && s.currentLogprob != nil {
		s.logprobsData = append(s.logprobsData, *s.currentLogprob)
	}

	// Only opt-in parsers need the native classification. A piece assembled
	// with bytes from an earlier token is text, not one complete special token.
	var special bool
	if _, ok := s.stateMachine.(TokenStateMachine); ok && len(s.utf8Buf) == 0 {
		attr := llama.VocabGetAttr(e.model.vocab, token)
		special = attr&(llama.TokenAttrControl|llama.TokenAttrUserDef) != 0
	}

	s.utf8Buf = append(s.utf8Buf, data...)

	complete, remainder := extractCompleteUTF8(s.utf8Buf)
	special = special && len(complete) == len(data)

	// Convert to string BEFORE mutating the buffer. The complete slice
	// shares the same backing array as s.utf8Buf, so we must copy via
	// string() first to avoid corruption.
	var content string
	if len(complete) > 0 {
		content = string(complete)
	}

	switch {
	case len(remainder) > 0:
		s.utf8Buf = append(s.utf8Buf[:0], remainder...)
	default:
		s.utf8Buf = s.utf8Buf[:0]
	}

	s.sampled = token
	if s.reasonFlag > 0 && s.recovery == nil && e.nearReasoningEnd(s, content) {
		s.recoveryRequested = true
	}
	if b := s.reasoning; b != nil && (b.lookahead != nil || content == "") {
		if content != "" {
			classifyPiece(b.lookahead, content, special)
		}
		if err := b.advance(token, len(s.utf8Buf) == 0); err != nil {
			e.finishSlot(s, err)
			return
		}
	}

	if !s.prefillDone {
		s.prefillDone = true
		s.startTime = time.Now() // Start TPS clock after prefill, when first output token is generated

		// Record TTFT and end the prefill span.
		var ttft, preparedTTFT time.Duration
		if !s.prefillStart.IsZero() {
			ttft = s.startTime.Sub(s.prefillStart)
		}
		if !s.job.queuedAt.IsZero() {
			preparedTTFT = s.startTime.Sub(s.job.queuedAt)
		}
		s.ttft = ttft
		metrics.AddPrefillTTFT(e.model.modelInfo.ID, ttft)

		e.model.log(s.job.ctx, "batch-engine", "status", "prefill-done",
			"slot", s.id, "seq", s.seqID, "id", s.job.id,
			"prepared_ttft", preparedTTFT.String(), "prefill_owner_wait", s.prefillOwnerWait.String(),
			"prompt_tokens", s.nPrompt, "ttft", ttft.String())

		if s.prefillSpan != nil {
			if s.prefillSpan.IsRecording() {
				s.prefillSpan.SetAttributes(attribute.String("ttft", ttft.String()))
			}
			s.prefillSpan.End()
			s.prefillSpan = nil
		}

		// Start token generation span.
		_, s.tokenGenSpan = otel.AddSpan(s.job.ctx, "token-generation",
			attribute.Int("slot", s.id),
		)
	}

	// If no complete UTF-8 codepoints are ready, count the token using the
	// current flags (partial bytes can't trigger a state transition) and skip
	// the parser and streaming.
	if len(content) == 0 {
		if !s.job.params.Stream && s.stopGate != nil && s.currentLogprob != nil {
			s.stopUTF8Logprobs = append(s.stopUTF8Logprobs, s.currentLogprob)
		}

		accountCurrentChannel(s, s.processingSpecToken)

		outputTokens := s.reasonTokens + s.completionTokens

		if outputTokens >= s.job.params.MaxTokens {
			s.finishReason = FinishReasonLength
			s.stopSource = "max-tokens"
			e.finishSlot(s, nil)
			return
		}

		s.iBatch = -1
		return
	}

	// Preserve the original immediate path when request stops are not active.
	// In particular, classification precedes accounting and max-token checks.
	if s.stopGate == nil {
		outcome := e.processDecodedPiece(s, stopPiece{content: content, special: special, logprob: s.currentLogprob}, len(s.logprobsData)-1, false)
		if outcome.parserEOG {
			s.stopSource = "parser-eog"
			e.finishSlot(s, nil)
			return
		}
		if outcome.err != nil {
			e.finishSlot(s, outcome.err)
			return
		}

		outputTokens := s.reasonTokens + s.completionTokens
		if outputTokens >= s.job.params.MaxTokens {
			s.finishReason = FinishReasonLength
			s.stopSource = "max-tokens"
			e.finishSlot(s, nil)
			return
		}

		s.iBatch = -1
		return
	}

	piece := stopPiece{
		content:           content,
		special:           special,
		logprob:           s.currentLogprob,
		utf8Logprobs:      s.stopUTF8Logprobs,
		provisionalReason: s.reasoningToken(),
		speculative:       s.processingSpecToken,
	}
	s.stopUTF8Logprobs = nil
	accountStopPiece(s, piece)
	pieces, matched := s.stopGate.feed(piece)
	if outcome := e.processStopPieces(s, pieces); outcome.parserEOG || outcome.err != nil {
		e.finishSlot(s, outcome.err)
		return
	}

	if matched {
		for _, piece := range s.stopGate.takeDiscarded() {
			reconcileStopPiece(s, piece)
		}
		s.finishReason = FinishReasonStop
		s.stopSource = "request-stop"
		e.finishSlot(s, nil)
		return
	}

	outputTokens := s.reasonTokens + s.completionTokens
	if outputTokens >= s.job.params.MaxTokens {
		s.finishReason = FinishReasonLength
		s.stopSource = "max-tokens"
		e.finishSlot(s, nil)
		return
	}

	s.iBatch = -1
}

type decodedPieceOutcome struct {
	parserEOG bool
	err       error
}

func (e *batchEngine) consumeVocabEOG(s *slot, consumer VocabEOGConsumer, marker string) error {
	// A partial request stop is ordinary text when the vocabulary ends.
	// Deliver it while the parser is still in its original channel.
	if s.stopGate != nil {
		if outcome := e.processStopPieces(s, s.stopGate.flush()); outcome.parserEOG || outcome.err != nil {
			return outcome.err
		}
	}
	consumer.ConsumeVocabEOG(marker)
	s.stopSource = "vocab-eog"
	return nil
}

func (e *batchEngine) processStopPieces(s *slot, pieces []stopPiece) decodedPieceOutcome {
	for i, piece := range pieces {
		// Earlier pieces can open a channel. Decide whether the cut prefix
		// belongs to framing only after those pieces have been classified.
		if piece.cutSpecial != "" {
			if sm, ok := s.stateMachine.(*builtinTokenStateMachine); ok && sm.isFramingToken(piece.cutSpecial) {
				piece.content = ""
			}
		}
		logprobIndex := appendStopPieceLogprobs(s, piece)
		outcome := e.processDecodedPiece(s, piece, logprobIndex, true)
		if outcome.parserEOG {
			reconcileParserEOGRemainder(s, pieces[i+1:])
			s.stopSource = "parser-eog"
			return outcome
		}
		if outcome.err != nil {
			return outcome
		}
	}
	return decodedPieceOutcome{}
}

func classifyPiece(state StateMachine, content string, special bool) (Result, bool) {
	if tokens, ok := state.(TokenStateMachine); ok {
		return tokens.ClassifyToken(content, special)
	}
	return state.Classify(content)
}

// processDecodedPiece passes one released stop-gate piece through the parser.
// It reports terminal conditions to its caller and never finalizes the slot.
func (e *batchEngine) processDecodedPiece(s *slot, piece stopPiece, logprobIndex int, reconcile bool) decodedPieceOutcome {
	if e.model.cfg.InsecureLogging() {
		s.rawOutput.WriteString(piece.content)
	}

	result, eog := classifyPiece(s.stateMachine, piece.content, piece.special)
	if b := s.reasoning; b != nil && b.lookahead == nil {
		if err := b.advance(s.sampled, len(s.utf8Buf) == 0); err != nil {
			return decodedPieceOutcome{err: err}
		}
	}

	if s.suppressTools && result.Channel == ChannelTool {
		result.Channel = ChannelAnswer
	}

	previousChannel := slotChannel(s)

	updateSlotChannel(s, result.Channel)
	if reconcile {
		reconcileStopPiece(s, piece)
	} else {
		accountCurrentChannel(s, s.processingSpecToken)
	}

	if result.Channel != ChannelNone && previousChannel != result.Channel {
		args := []any{
			"status", "channel-transition",
			"id", s.job.id,
			"from", channelName(previousChannel),
			"to", channelName(result.Channel),
		}
		if result.Channel == ChannelTool {
			args = append(args, "tool_buffering", "started")
		}
		e.model.log(s.job.ctx, "chat-completion", args...)
	}

	if streamer, ok := s.stateMachine.(ToolCallDeltaStreamer); ok && !s.suppressTools {
		deltas := streamer.ToolCallDeltas()
		if s.job.params.Stream {
			for _, delta := range deltas {
				if !s.allowsTool(delta.Function.Name) {
					continue
				}
				for _, start := range s.startedTools {
					if start.Index == delta.Index || start.ID == delta.ID {
						return decodedPieceOutcome{err: fmt.Errorf("duplicate tool call identity at index %d", delta.Index)}
					}
				}
				if strings.TrimSpace(delta.ID) == "" || delta.Index < 0 {
					return decodedPieceOutcome{err: fmt.Errorf("invalid tool call identity at index %d", delta.Index)}
				}
				if err := e.model.sendToolCallDeltaResponse(s.job, delta); err != nil {
					return decodedPieceOutcome{err: err}
				}
				s.startedTools = append(s.startedTools, delta)
			}
		}
	}

	// Non-streamable tokens (ChannelNone) have been counted above but have
	// no content to stream or further process.
	if result.Channel == ChannelNone {
		return decodedPieceOutcome{parserEOG: eog}
	}

	outputTokens := s.reasonTokens + s.completionTokens

	if err := e.retainAndStreamResult(s, result, outputTokens, piece.logprob, logprobIndex); err != nil {
		return decodedPieceOutcome{err: err}
	}

	return decodedPieceOutcome{parserEOG: eog}
}

func reconcileParserEOGRemainder(s *slot, released []stopPiece) {
	for _, piece := range released {
		reconcileStopPiece(s, piece)
	}
	if s.stopGate == nil {
		return
	}
	for _, piece := range s.stopGate.flush() {
		reconcileStopPiece(s, piece)
	}
	for _, piece := range s.stopGate.takeDiscarded() {
		reconcileStopPiece(s, piece)
	}
}

func accountCurrentChannel(s *slot, speculative bool) {
	if s.reasoningToken() {
		s.reasonTokens++
	} else {
		s.completionTokens++
	}
	if speculative {
		s.specCoveredTotal++
	}
}

func accountStopPiece(s *slot, piece stopPiece) {
	if piece.provisionalReason {
		s.reasonTokens++
	} else {
		s.completionTokens++
	}
	if piece.speculative {
		s.specCoveredTotal++
	}
}

func unaccountStopPiece(s *slot, piece stopPiece) {
	if piece.provisionalReason {
		s.reasonTokens--
	} else {
		s.completionTokens--
	}
	if piece.speculative {
		s.specCoveredTotal--
	}
}

func appendStopPieceLogprobs(s *slot, piece stopPiece) int {
	if s.job.params.Stream {
		return -1
	}
	for _, logprob := range piece.utf8Logprobs {
		s.logprobsData = append(s.logprobsData, *logprob)
	}
	if piece.logprob == nil {
		return -1
	}

	s.logprobsData = append(s.logprobsData, *piece.logprob)
	return len(s.logprobsData) - 1
}

func reconcileStopPiece(s *slot, piece stopPiece) {
	if s.reasoning != nil {
		// The budget's lookahead already classified this token before buffering.
		return
	}
	actualReason := s.reasonFlag > 0
	if actualReason == piece.provisionalReason {
		return
	}
	if actualReason {
		s.reasonTokens++
		s.completionTokens--
		return
	}
	s.reasonTokens--
	s.completionTokens++
}

// retainAndStreamResult applies response cleanup once, before both the final
// accumulators and streaming deltas consume the content.
func (e *batchEngine) retainAndStreamResult(s *slot, result Result, outputTokens int, logprob *ContentLogprob, logprobIndex int) error {
	if result.Channel != ChannelTool && e.model.isUnnecessaryCRLF(s.reasonFlag, s.completionFlag, result.Content) {
		if logprob != nil && logprobIndex >= 0 {
			s.logprobsData = slices.Delete(s.logprobsData, logprobIndex, logprobIndex+1)
		}
		if logprob == s.currentLogprob {
			s.currentLogprob = nil
		}
		return nil
	}

	switch result.Channel {
	case ChannelReasoning:
		if s.finalReasoning.Len() == 0 && result.Content != "" {
			s.job.answerBeforeReasoning = s.finalContent.Len() > 0
		}
		s.finalReasoning.WriteString(result.Content)

	case ChannelTool:
		s.finalTooling.WriteString(result.Content)
		return nil

	default:
		s.finalContent.WriteString(result.Content)
	}

	if !s.job.params.Stream {
		return s.job.ctx.Err()
	}

	// Per OpenAI spec, usage is only sent in the final response, not deltas.
	return e.model.sendDeltaResponse(s.job, result.Content, result.Channel, s.reasonTokens, outputTokens, logprob)
}

func updateSlotChannel(s *slot, channel Channel) {
	switch channel {
	case ChannelReasoning:
		s.reasonFlag++
		s.completionFlag = 0
		s.toolFlag = 0

	case ChannelAnswer:
		s.completionFlag++
		s.reasonFlag = 0
		s.toolFlag = 0

	case ChannelTool:
		s.toolFlag++
		s.reasonFlag = 0
		s.completionFlag = 0
	}
}

// handleSpeculativeToken processes an accepted draft or bonus token and marks
// emitted output for speculative coverage accounting.
func (e *batchEngine) handleSpeculativeToken(s *slot, token llama.Token, iBatch int32, buf []byte, samplerAccepted bool, logprobReady bool, logprob *ContentLogprob) {
	s.processingSpecToken = true
	e.handleToken(s, token, iBatch, buf, samplerAccepted, logprobReady, logprob)
	if s.active {
		s.processingSpecToken = false
	}
}

// sampleFirstToken samples the first output token after prefill completes.
// This is called when the last chunk used a separate decode path (M-RoPE text
// or image embeddings) and nothing was added to the shared batch.
// Returns false if slot finished (EOG or error), true otherwise.
func (e *batchEngine) sampleFirstToken(s *slot, buf []byte) bool {
	e.recordOrdinaryDecoded(s)
	// Sample from last logits position (-1).
	token := e.sampleSlotToken(s, -1)
	if !s.active {
		return false
	}

	// Process through full pipeline (logprobs, accept, stream, count).
	// This may call finishSlot on EOG/error/maxTokens.
	wasActive := s.active
	e.handleSampledToken(s, token, -1, buf)

	// Return false if slot was finished by handleSampledToken.
	return s.active == wasActive && s.active
}
