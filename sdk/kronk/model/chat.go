package model

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"uuid"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/otel"
	"github.com/hybridgroup/yzma/pkg/llama"
)

const streamChBuffer = 32

// Chat performs a chat request and returns the final response.
// All requests (including vision/audio) use batch processing and can run
// concurrently based on the NSeqMax config value, which controls parallel
// sequence processing.
func (m *Model) Chat(ctx context.Context, d D) (ChatResponse, error) {
	if err := ValidateChatRequest(d); err != nil {
		return ChatResponse{}, err
	}

	ch, err := m.chatStreaming(ctx, d, false)
	if err != nil {
		return ChatResponse{}, err
	}

	return collectChatResponse(ctx, ch)
}

func collectChatResponse(ctx context.Context, ch <-chan ChatResponse) (ChatResponse, error) {
	var lastMsg ChatResponse
	for msg := range ch {
		lastMsg = msg
	}

	// Cancellation can close the channel without delivering an error choice.
	if len(lastMsg.Choices) == 0 || lastMsg.Choices[0].FinishReason() == "" {
		if err := ctx.Err(); err != nil {
			return ChatResponse{}, err
		}
		return ChatResponse{}, errors.New("chat: response closed without a finish reason")
	}

	// If the response is an error, return the original internal error. Fall
	// back to the message in Delta if the response does not contain one.
	if lastMsg.Choices[0].FinishReason() == FinishReasonError {
		if err := ctx.Err(); err != nil {
			return lastMsg, err
		}
		if lastMsg.internal.cause != nil {
			return lastMsg, lastMsg.internal.cause
		}

		errMsg := "unknown error"
		if lastMsg.Choices[0].Delta != nil && lastMsg.Choices[0].Delta.Content != "" {
			errMsg = lastMsg.Choices[0].Delta.Content
		}
		return lastMsg, errors.New(errMsg)
	}

	if lastMsg.Object == ObjectChatText {
		lastMsg.Object = ObjectChatTextFinal
	}

	lastMsg.Choices[0].Index = 0
	lastMsg.Choices[0].Delta = nil

	return lastMsg, nil
}

// ChatStreaming performs a chat request and streams the response.
// All requests (including vision/audio) use batch processing and can run
// concurrently based on the NSeqMax config value, which controls parallel
// sequence processing.
// When stream_options.include_usage is true, the terminal choice is followed
// by a usage response with an empty Choices slice.
// Validation failures are returned before a response channel is created.
func (m *Model) ChatStreaming(ctx context.Context, d D) (<-chan ChatResponse, error) {
	return m.chatStreaming(ctx, d, true)
}

func (m *Model) chatStreaming(ctx context.Context, d D, streaming bool) (<-chan ChatResponse, error) {
	if m.batch == nil {
		return nil, fmt.Errorf("chat: model %q doesn't support chat", m.modelInfo.ID)
	}

	requestStart := time.Now()

	// Increment active streams before preparing the request to prevent Unload
	// from freeing the model during template rendering or tokenization.
	active := m.activeStreams.Add(1)
	metrics.AddPoolActiveStreams(m.modelInfo.ID, 1)

	id := "chatcmpl-" + uuid.New().String()

	m.log(ctx, "chat-streaming", "status", "started", "id", id, "active_streams", active)
	m.log(ctx, "request-lifecycle",
		"stage", 2,
		"stage_name", "prepare-model-work",
		"status", "started",
		"id", id,
	)

	prepCtx, prepSpan := otel.AddSpan(ctx, "prepare-request")

	prepared, err := m.prepareChat(prepCtx, d, streaming, requestStart)
	if err != nil {
		m.releaseIMCReservationIfHeld(prepared.cache)
		prepSpan.End()
		m.log(ctx, "request-lifecycle", "stage", 2, "stage_name", "prepare-model-work",
			"status", lifecycleStatus(err), "id", id, "elapsed", time.Since(requestStart).String(), "err", err)
		m.recordChatFailure(ctx, requestStart, err)
		remaining := m.activeStreams.Add(-1)
		metrics.AddPoolActiveStreams(m.modelInfo.ID, -1)
		m.log(ctx, "chat-streaming", "status", "finished", "id", id, "active_streams", remaining)
		return nil, err
	}

	if m.cfg.InsecureLogging() {
		m.log(ctx, "chat-streaming", "IN-MESSAGES", prepared.d.Messages())
	}

	prepSpan.End()
	m.log(ctx, "request-lifecycle",
		"stage", 2,
		"stage_name", "prepare-model-work",
		"status", "complete",
		"id", id,
		"elapsed", time.Since(requestStart).String(),
		"imc_session", prepared.cache.imcSessionID,
		"imc_match_kind", prepared.cache.imcMatchKind,
	)

	returnCh := make(chan ChatResponse, streamChBuffer)
	ch := m.wrapChannelForLogging(ctx, returnCh)

	go func() {
		batching := false

		defer func() {
			if rec := recover(); rec != nil {
				if !batching {
					m.releaseIMCReservationIfHeld(prepared.cache)
				}
				m.recordChatFailure(ctx, requestStart, fmt.Errorf("panic: %v", rec))
				m.sendChatError(ctx, ch, id, fmt.Errorf("%v", rec))
			}

			if !batching {
				// Decrement activeStreams BEFORE close(ch). The HTTP handler
				// (and Chat()'s range loop) blocks on the response channel; the
				// instant close fires, the request is considered done by the
				// caller and the next sequential request can start. The pool's
				// evictOneIdle reads ActiveStreams() once and returns
				// ErrServerBusy when it's still nonzero (no retry), so closing
				// before decrementing leaves a race window where back-to-back
				// requests against a one-slot pool flake with "no idle pool
				// entry available to evict".
				remaining := m.activeStreams.Add(-1)
				metrics.AddPoolActiveStreams(m.modelInfo.ID, -1)
				close(ch)
				m.log(ctx, "chat-streaming", "status", "finished", "id", id, "active_streams", remaining)
			}
		}()

		if m.submitToBatchEngine(ctx, ch, id, prepared, requestStart) {
			batching = true
			return
		}
	}()

	return returnCh, nil
}

type preparedChat struct {
	d          D
	imcRequest D
	object     string
	prompt     renderedPrompt
	media      [][]byte
	params     Params
	cache      cacheResult
	textTokens []llama.Token
}

func (m *Model) prepareChat(ctx context.Context, d D, streaming bool, requestStart time.Time) (preparedChat, error) {
	// Establish ownership before preparation starts. Callers may reuse or modify
	// their request after ChatStreaming returns; the queued job must retain a
	// stable snapshot of all mutable JSON containers.
	request := d
	d = d.Clone()

	params, d, err := m.validateOwnedDocument(ctx, d)
	if err != nil {
		return preparedChat{}, err
	}
	params.Stream = streaming

	d, object, err := m.prepareContext(ctx, d)
	if err != nil {
		return preparedChat{}, err
	}

	prompt, media, cache, err := m.prepareCacheAndPrompt(ctx, d, object, requestStart, params)
	prepared := preparedChat{
		d:      cache.modifiedD,
		object: object,
		prompt: prompt,
		media:  media,
		params: params,
		cache:  cache,
	}
	if err != nil {
		return prepared, err
	}

	if err := m.prepareTextBudget(ctx, &prepared); err != nil {
		return prepared, err
	}

	// Keep the submitted history before media/text normalization and template
	// defaults. Only requests assigned an IMC session need a recovery record.
	if cache.imcSession != nil {
		prepared.imcRequest = request.Clone()
	}

	return prepared, nil
}

func (m *Model) prepareTextBudget(ctx context.Context, prepared *preparedChat) error {
	// Multimodal token usage depends on mtmd processing performed by the batch
	// slot. Text prompts can be fully tokenized and rejected before an HTTP
	// streaming response is committed.
	if prepared.object != ObjectChatText {
		return nil
	}

	if prepared.cache.imcTokenPlan {
		prepared.textTokens = prepared.cache.imcSamplerPromptTokens
	} else {
		prepared.textTokens = llama.Tokenize(m.vocab, prepared.prompt.text, m.addBOSToken, true)
	}

	contextWindow := m.cfg.ContextWindow()
	requestedMaxTokens := prepared.params.MaxTokens
	effectiveMaxTokens, ok := contextOutputBudget(len(prepared.textTokens), requestedMaxTokens, contextWindow)
	if !ok {
		return fmt.Errorf("%w: input tokens [%d] exceed context window [%d]", ErrInvalidRequest, len(prepared.textTokens), contextWindow)
	}

	prepared.params.MaxTokens = effectiveMaxTokens
	if effectiveMaxTokens < requestedMaxTokens {
		m.log(ctx, "prepare-chat",
			"status", "max-tokens-clamped",
			"prompt_tokens", len(prepared.textTokens),
			"context_window", contextWindow,
			"requested_max_tokens", requestedMaxTokens,
			"effective_max_tokens", effectiveMaxTokens)
	}

	return nil
}

// wrapChannelForLogging wraps the response channel with logging when insecure
// logging is enabled. Returns the channel to use for sending responses.
func (m *Model) wrapChannelForLogging(ctx context.Context, returnCh chan ChatResponse) chan ChatResponse {
	if !m.cfg.InsecureLogging() {
		return returnCh
	}

	ch := make(chan ChatResponse, streamChBuffer)

	go func() {
		var srl StreamingResponseLogger
		canceled := false

		for resp := range ch {
			srl.Capture(resp)

			if canceled {
				if len(resp.Choices) > 0 && resp.Choices[0].FinishReason() != "" {
					select {
					case returnCh <- resp:
					default:
					}
				}
				continue
			}

			select {
			case returnCh <- resp:
			case <-ctx.Done():
				canceled = true
				if len(resp.Choices) > 0 && resp.Choices[0].FinishReason() != "" {
					select {
					case returnCh <- resp:
					default:
					}
				}
			}
		}

		m.log(ctx, "chat-streaming", "OUT-MESSAGES", srl.String())
		close(returnCh)
	}()

	return ch
}

// prepareContext prepares the document for inference, handling both text-only
// and media (vision/audio) paths. Returns the modified document and object type.
func (m *Model) prepareContext(ctx context.Context, d D) (D, string, error) {
	if m.projFile == "" {
		return m.prepareTextContext(d), ObjectChatText, nil
	}

	// If the model supports media but this request has no media content,
	// treat it as text so caching (IMC) can operate.
	mediaType, _, _, _ := detectMediaContent(d)
	if mediaType == MediaTypeNone {
		return m.prepareTextContext(d), ObjectChatText, nil
	}

	d, err := m.prepareMediaContext(ctx, d)
	if err != nil {
		return nil, ObjectChatUnknown, err
	}

	return d, ObjectChatMedia, nil
}

// prepareCacheAndPrompt handles cache processing and prompt creation. Returns
// the prompt, media bytes, cache result, and any error.
func (m *Model) prepareCacheAndPrompt(ctx context.Context, d D, object string, requestStart time.Time, params Params) (renderedPrompt, [][]byte, cacheResult, error) {
	var cache cacheResult

	// Deserialize tool call arguments from JSON strings to maps so Jinja
	// templates can iterate over them with |items. The OpenAI API spec
	// sends arguments as JSON-encoded strings, but templates like Qwen3
	// need them as mappings to render prior tool calls correctly.
	d = deserializeToolCallArguments(d)

	// IMC caches through media messages using the mtmd pipeline —
	// images and audio remain in the KV cache across requests.
	cachingEnabled := !params.IMCIgnore && m.cfg.IncrementalCache() &&
		(object == ObjectChatText || (object == ObjectChatMedia && m.projFile != "" && !params.IMCReadOnly))

	// Each distinct render needs its own top-level map because Jinja injects
	// request defaults. Nested request data remains read-only.
	if cachingEnabled {
		actualD := maps.Clone(d)
		actualPrompt, actualMedia, err := m.createPrompt(ctx, actualD)
		if err != nil {
			return renderedPrompt{}, nil, cache, fmt.Errorf("chat-streaming: render complete actual prompt: %w", err)
		}
		stableD, stablePrompt, stableMedia := actualD, actualPrompt, actualMedia
		if d["add_generation_prompt"] != false {
			stableD = maps.Clone(d)
			stableD["add_generation_prompt"] = false
			stablePrompt, stableMedia, err = m.createPrompt(ctx, stableD)
			if err != nil {
				return renderedPrompt{}, nil, cache, fmt.Errorf("chat-streaming: render complete stable prompt: %w", err)
			}
		}

		if object == ObjectChatMedia {
			system := m.imcSystemTokens(ctx, stableD)
			cache = m.processIMCMediaTokenPlan(ctx, d, stableD, actualPrompt, stablePrompt, actualMedia, stableMedia, system, requestStart)
		} else {
			actual := llama.Tokenize(m.vocab, actualPrompt.text, m.addBOSToken, true)
			stable := actual
			if stablePrompt.text != actualPrompt.text {
				stable = llama.Tokenize(m.vocab, stablePrompt.text, m.addBOSToken, true)
			}
			if params.IMCReadOnly {
				cache.modifiedD = d
				if len(actualMedia) != 0 || len(stableMedia) != 0 || len(actual) == 0 || !tokensHavePrefix(actual, stable) {
					return actualPrompt, actualMedia, cache, nil
				}
				cache.imcReadTarget = min(len(stable), len(actual)-1)
				if cache.imcReadTarget >= m.cfg.CacheMinTokens() {
					cache.imcExpectedRenderHash, _ = m.imcRenderFingerprint(d, dMessages(d))
				}
				cache.imcTokenPlan = true
				cache.imcSamplerPromptTokens = actual
				cache.imcTailTokens = actual
				return actualPrompt, actualMedia, cache, nil
			}
			cache = m.processIMCTokenPlan(ctx, d, actual, stable, m.imcSystemTokens(ctx, stableD), requestStart)
		}
		if cache.err != nil {
			return renderedPrompt{}, nil, cache, cache.err
		}
		if cache.imcTokenPlan {
			return actualPrompt, nil, cache, nil
		}
		m.log(ctx, "imc", "status", "token-plan-fallback", "cache_mode", "token-v2", "reason", "render-not-prefix-compatible")
		cache.modifiedD = d
		return actualPrompt, actualMedia, cache, nil
	}

	cache.modifiedD = d

	prompt, media, err := m.createPrompt(ctx, d)
	if err != nil {
		return renderedPrompt{}, nil, cache, fmt.Errorf("chat-streaming: unable to apply jinja template: %w", err)
	}

	return prompt, media, cache, nil
}

// releaseIMCReservationIfHeld releases an IMC session reservation when the
// batch engine does not take ownership. Pure cache read-only exact/anchor hits
// carry an explicit reservation too.
func (m *Model) releaseIMCReservationIfHeld(cache cacheResult) {
	m.imcReleaseSystemCache(cache.imcSystemCache)
	if cache.imcSession == nil {
		return
	}
	if len(cache.imcNewCacheTokens) == 0 && !cache.imcMediaBuild && !cache.imcMediaAppend && !cache.imcReadOnlyReservation {
		return
	}
	m.imcReleaseReservation(cache.imcSessionID)
}

// submitToBatchEngine attempts to submit the prepared request to the batch engine.
// Returns true if the job was submitted (caller should set batching=true),
// false if batch engine is not available or not applicable.
func (m *Model) submitToBatchEngine(ctx context.Context, ch chan ChatResponse, id string, prepared preparedChat, requestStart time.Time) bool {
	cache := prepared.cache
	imcCacheHit := m.cfg.IncrementalCache() && (cache.cacheIdx > 0 || len(cache.imcNewCacheTokens) > 0 || cache.imcMediaBuild || cache.imcMediaAppend)

	_, queueSpan := otel.AddSpan(ctx, "queue-wait")
	m.log(ctx, "request-lifecycle",
		"stage", 3,
		"stage_name", "schedule-job",
		"status", "started",
		"id", id,
	)

	job := chatJob{
		id:                  id,
		ctx:                 ctx,
		queueWaitSpan:       queueSpan,
		queuedAt:            time.Now(),
		requestStart:        requestStart,
		d:                   prepared.d,
		imcRequest:          prepared.imcRequest,
		object:              prepared.object,
		prompt:              prepared.prompt,
		media:               prepared.media,
		params:              prepared.params,
		ch:                  ch,
		textTokens:          prepared.textTokens,
		samplerPromptTokens: cache.imcSamplerPromptTokens,
		tailTokens:          cache.imcTailTokens,
		imcTokenPlan:        cache.imcTokenPlan,
		imcReadTarget:       cache.imcReadTarget,
		imcMatchKind:        cache.imcMatchKind,
		imcPromptPlan:       cache.imcPromptPlan,

		imcSession:         cache.imcSession,
		imcSessionMedia:    cache.imcSession != nil && (cache.imcSession.cache.hasMedia || cache.imcMediaBuild),
		imcSessionUseMRoPE: cache.imcSession != nil && cache.imcSession.cache.useMRoPE,
		imcPhysicalCached:  cache.imcExpectedTokens,
		imcSessionID:       cache.imcSessionID,
		imcCacheHit:        imcCacheHit,
		imcRestorePosition: cache.cacheIdx,
		reusedPromptTokens: int(cache.cacheIdx),
		imcExpectedHash:    cache.imcExpectedHash,

		imcExpectedCachedMsgs:   cache.imcExpectedCachedMsgs,
		imcExpectedTokens:       cache.imcExpectedTokens,
		imcExpectedPosition:     cache.imcExpectedPosition,
		imcExpectedRenderHash:   cache.imcExpectedRenderHash,
		imcExpectedPromptPlan:   cache.imcExpectedPromptPlan,
		imcReadOnlyReservation:  cache.imcReadOnlyReservation,
		imcMediaAnchorAdvance:   cache.imcMediaAnchorAdvance,
		imcMediaAppend:          cache.imcMediaAppend,
		imcNewLogicalPosition:   cache.imcNewLogicalPosition,
		imcReservationHeld:      cache.imcReadOnlyReservation || len(cache.imcNewCacheTokens) > 0 || cache.imcMediaBuild || cache.imcMediaAppend,
		imcPureHitSkipSnapshot:  cache.imcPureHitSkipSnapshot,
		imcSystemBoundaryTokens: cache.imcSystemBoundaryTokens,
		imcSystemCache:          cache.imcSystemCache,

		imcNewCacheTokens:     cache.imcNewCacheTokens,
		imcNewTotalCached:     cache.imcNewTotalCached,
		imcNewCachedMsgCount:  cache.imcNewCachedMsgCount,
		imcNewMsgsHash:        cache.imcNewMsgsHash,
		imcClearSeq:           cache.imcClearSeq,
		imcNewCachedTokens:    cache.imcNewCachedTokens,
		imcMediaBuild:         cache.imcMediaBuild,
		imcMediaCacheD:        cache.imcMediaCacheD,
		imcMediaKVCounts:      cache.imcMediaKVCounts,
		imcMediaSamplerTokens: cache.imcMediaSamplerTokens,
	}

	if err := m.batch.submit(&job); err != nil {
		queueSpan.RecordError(err)
		queueSpan.End()
		if !job.queuedAt.IsZero() {
			metrics.ObserveChatQueueWait(m.modelInfo.ID, time.Since(job.queuedAt))
		}

		// The batch engine never took ownership, so release any exact,
		// append, or rebuild reservation made while planning the request.
		m.releaseIMCReservationIfHeld(cache)
		m.log(ctx, "request-lifecycle",
			"stage", 3,
			"stage_name", "schedule-job",
			"status", lifecycleStatus(err),
			"id", id,
			"elapsed", time.Since(job.queuedAt).String(),
			"err", err,
		)

		m.recordChatFailure(ctx, requestStart, err)
		m.sendChatError(ctx, ch, id, err)
		return false
	}

	return true
}

// prepareTextContext converts messages using the OpenAI array format
// for content ([]D with type:"text") to simple string content. This is used
// for text-only inference paths. Uses copy-on-write: only allocates a new
// messages slice and message maps when array-format content is found.
func (*Model) prepareTextContext(d D) D {
	messages, ok := d["messages"].([]D)
	if !ok {
		return d
	}

	var copied bool
	for i, msg := range messages {
		content, ok := msg["content"].([]D)
		if !ok {
			continue
		}

		var text strings.Builder
		for _, part := range content {
			if part["type"] == "text" {
				if s, ok := part["text"].(string); ok {
					text.WriteString(s)
				}
			}
		}

		if text.Len() > 0 {
			if !copied {
				newMsgs := make([]D, len(messages))
				copy(newMsgs, messages)
				messages = newMsgs
				d["messages"] = messages
				copied = true
			}

			newMsg := msg.ShallowClone()
			newMsg["content"] = text.String()
			messages[i] = newMsg
		}
	}

	return d
}

func (m *Model) prepareMediaContext(ctx context.Context, d D) (D, error) {
	mediaType, isOpenAIFormat, msgs, err := detectMediaContent(d)
	if err != nil {
		return nil, fmt.Errorf("prepare-media-context: %w", err)
	}

	if mediaType != MediaTypeNone && m.projFile == "" {
		return nil, fmt.Errorf("prepare-media-context: media detected in request but model does not support media processing")
	}

	// Capabilities are captured at load time. Per-request processing contexts
	// are created and freed by each slot.
	if m.mtmdMetaCtx == 0 {
		return nil, fmt.Errorf("prepare-media-context: model has no mtmd context loaded")
	}

	switch mediaType {
	case MediaTypeVision:
		if !m.mtmdCapabilities.Vision {
			return nil, fmt.Errorf("prepare-media-context: image/video detected but model does not support vision")
		}

	case MediaTypeAudio:
		if !m.mtmdCapabilities.Audio {
			return nil, fmt.Errorf("prepare-media-context: audio detected but model does not support audio")
		}
	}

	switch {
	case isOpenAIFormat:
		d, err = toMediaMessage(d, msgs)
		if err != nil {
			return nil, fmt.Errorf("prepare-media-context: unable to convert document to media message: %w", err)
		}

	case mediaType != MediaTypeNone:
		d = convertPlainBase64ToBytes(d)
	}

	return d, nil
}

func (m *Model) createPrompt(ctx context.Context, d D) (renderedPrompt, [][]byte, error) {
	ctx, span := otel.AddSpan(ctx, "create-prompt")
	defer span.End()

	start := time.Now()
	defer func() {
		metrics.AddPromptCreationTime(m.modelInfo.ID, time.Since(start))
	}()

	prompt, media, err := m.applyRequestJinjaTemplate(ctx, d)
	if err != nil {
		return renderedPrompt{}, nil, err
	}

	return prompt, media, nil
}

// recordChatFailure emits the request_total/error counters and the
// request duration histogram for a chat that failed before being handed
// to the batch engine. errors.Is checks pull context cancellations into
// the "cancel" status so dashboards can distinguish them from genuine
// errors.
func (m *Model) recordChatFailure(ctx context.Context, requestStart time.Time, err error) {
	status := "error"
	class := "pre-batch"

	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		status = "cancel"
		class = "context-cancelled"
	case ctx.Err() != nil:
		status = "cancel"
		class = "context-cancelled"
	}

	metrics.AddChatRequest(m.modelInfo.ID, status)
	metrics.AddChatError(m.modelInfo.ID, class)
	if !requestStart.IsZero() {
		metrics.ObserveChatRequestDuration(m.modelInfo.ID, class, time.Since(requestStart))
	}
}

func lifecycleStatus(err error) string {
	switch {
	case err == nil:
		return "complete"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancel"
	default:
		return "error"
	}
}

func (m *Model) sendChatError(ctx context.Context, ch chan<- ChatResponse, id string, err error) {
	m.log(ctx, "send-chat-error", "ERROR", err.Error(), "id", id)

	// I want to try and send this message before we check the context.
	select {
	case ch <- ChatResponseErr(id, ObjectChatUnknown, m.responseModelID(), 0, err, Usage{}):
		return
	default:
	}

	select {
	case <-ctx.Done():
		select {
		case ch <- ChatResponseErr(id, ObjectChatUnknown, m.responseModelID(), 0, ctx.Err(), Usage{}):
		default:
		}

	case ch <- ChatResponseErr(id, ObjectChatUnknown, m.responseModelID(), 0, err, Usage{}):
	}
}
