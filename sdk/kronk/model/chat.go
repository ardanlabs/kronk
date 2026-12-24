package model

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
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
// Drain the channel to close or cancel ctx when you stop reading early.
func (m *Model) ChatStreaming(ctx context.Context, d D) (<-chan ChatResponse, error) {
	return m.chatStreaming(ctx, d, true)
}

func (m *Model) chatStreaming(ctx context.Context, d D, streaming bool) (out <-chan ChatResponse, err error) {
	if m.batch == nil {
		return nil, fmt.Errorf("chat: model %q doesn't support chat", m.modelInfo.ID)
	}

	requestStart := time.Now()
	id := "chatcmpl-" + uuid.New().String()

	if err := m.beginActiveOperation(); err != nil {
		return nil, fmt.Errorf("chat: %w", err)
	}

	// Only Chat validates before checking model availability. Direct
	// ChatStreaming calls still need validation on the owned snapshot.
	prepared := preparedChat{validated: !streaming}
	defer func() {
		if out != nil {
			return
		}
		m.releaseIMCReservationIfHeld(prepared.cache)
		remaining := m.endActiveOperation()
		if err != nil {
			m.log(ctx, "chat-streaming", "status", "finished", "id", id, "active_streams", remaining)
		}
	}()

	m.log(ctx, "chat-streaming", "status", "started", "id", id, "active_streams", m.activeStreams.Load())
	m.log(ctx, "request-lifecycle",
		"stage", 2,
		"stage_name", "prepare-model-work",
		"status", "started",
		"id", id,
	)

	if err := m.prepareChat(ctx, d, streaming, requestStart, &prepared); err != nil {
		m.log(ctx, "request-lifecycle", "stage", 2, "stage_name", "prepare-model-work",
			"status", lifecycleStatus(err), "id", id, "elapsed", time.Since(requestStart).String(), "err", err)
		m.recordChatFailure(ctx, requestStart, err)
		return nil, err
	}

	if m.cfg.InsecureLogging() {
		m.log(ctx, "chat-streaming", "IN-MESSAGES", prepared.d.Messages())
	}

	m.log(ctx, "request-lifecycle",
		"stage", 2,
		"stage_name", "prepare-model-work",
		"status", "complete",
		"id", id,
		"elapsed", time.Since(requestStart).String(),
		"imc_session", prepared.cache.imcSessionID,
		"imc_match_kind", prepared.cache.imcMatchKind,
	)

	returnCh, ch := m.chatChannels(ctx, streaming)

	go func() {
		var submitErr error
		defer func() {
			rec := recover()
			if rec == nil && submitErr == nil {
				return // The batch loop owns the reservation, stream and channel.
			}

			m.releaseIMCReservationIfHeld(prepared.cache)
			if rec != nil {
				m.recordChatFailure(ctx, requestStart, fmt.Errorf("panic: %v", rec))
				submitErr = fmt.Errorf("%v", rec)
			} else {
				m.recordChatFailure(ctx, requestStart, submitErr)
			}
			m.sendChatError(ctx, ch, id, submitErr)

			// A sequential caller can start as soon as it sees EOF. Make the
			// model eligible for pool eviction before closing the channel.
			remaining := m.endActiveOperation()
			close(ch)
			m.log(ctx, "chat-streaming", "status", "finished", "id", id, "active_streams", remaining)
		}()

		submitErr = m.submitToBatchEngine(ctx, ch, id, prepared, requestStart)
	}()

	return returnCh, nil
}

type preparedChat struct {
	validated  bool
	d          D
	imcRequest D
	object     string
	prompt     renderedPrompt
	media      [][]byte
	params     Params
	cache      cacheResult
	textTokens []llama.Token
}

func (m *Model) prepareChat(ctx context.Context, d D, streaming bool, requestStart time.Time, prepared *preparedChat) error {
	ctx, span := otel.AddSpan(ctx, "prepare-request")
	defer span.End()

	// Establish ownership before preparation starts. Callers may reuse or modify
	// their request after ChatStreaming returns; the queued job must retain a
	// stable snapshot of all mutable JSON containers.
	request := d
	d = d.Clone()

	params, d, err := m.prepareOwnedDocument(ctx, d, prepared.validated)
	if err != nil {
		return err
	}
	params.Stream = streaming
	if params.MaxReasoningTokens > 0 && len(m.batch.reasoningClosers) == 0 {
		return fmt.Errorf("%w: max_reasoning_tokens requires a supported reasoning marker for this model", ErrInvalidRequest)
	}

	d, object, err := m.prepareContext(ctx, d)
	if err != nil {
		return err
	}

	prompt, media, cache, err := m.prepareCacheAndPrompt(ctx, d, object, requestStart, params)
	*prepared = preparedChat{
		d:      cache.modifiedD,
		object: object,
		prompt: prompt,
		media:  media,
		params: params,
		cache:  cache,
	}
	if err != nil {
		return err
	}

	if err := m.prepareTextBudget(ctx, prepared); err != nil {
		return err
	}

	// Keep the submitted history before media/text normalization and template
	// defaults. Only requests assigned an IMC session need a recovery record.
	if cache.imcSession != nil {
		prepared.imcRequest = request.Clone()
	}

	return nil
}

func (m *Model) prepareTextBudget(ctx context.Context, prepared *preparedChat) error {
	// Multimodal token usage depends on mtmd processing performed by the batch
	// slot. Text prompts can be fully tokenized and rejected before an HTTP
	// streaming response is committed.
	if prepared.object != ObjectChatText {
		return nil
	}

	// The complete render owns the budget even when the stable render was
	// not a prefix. Never retry an empty tokenization or budget only the tail.
	prepared.textTokens = prepared.cache.imcSamplerPromptTokens
	if len(prepared.textTokens) == 0 {
		return fmt.Errorf("%w: rendered prompt has no tokens", ErrInvalidRequest)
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

// chatChannels returns the caller's channel and the batch producer's channel.
// Synchronous requests only deliver a single final response or error.
func (m *Model) chatChannels(ctx context.Context, streaming bool) (<-chan ChatResponse, chan ChatResponse) {
	size := 1
	if streaming {
		size = streamChBuffer
	}
	returnCh := make(chan ChatResponse, size)
	if !m.cfg.InsecureLogging() {
		return returnCh, returnCh
	}

	ch := make(chan ChatResponse, size)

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

	return returnCh, ch
}

// prepareContext prepares the document for inference, handling both text-only
// and media (vision/audio) paths. Returns the modified document and object type.
func (m *Model) prepareContext(ctx context.Context, d D) (D, string, error) {
	if m.projFile == "" {
		return m.prepareTextContext(d), ObjectChatText, nil
	}

	// If the model supports media but this request has no media content,
	// treat it as text so caching (IMC) can operate.
	mediaType, structured, msgs, err := detectMediaContent(d)
	if err != nil {
		return nil, ObjectChatUnknown, fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	if mediaType == MediaTypeNone {
		return m.prepareTextContext(d), ObjectChatText, nil
	}

	d, err = m.prepareMediaContext(d, mediaType, structured, msgs)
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

	if cachingEnabled {
		actualPrompt, actualMedia, err := m.createPrompt(ctx, d)
		if err != nil {
			return renderedPrompt{}, nil, cache, fmt.Errorf("chat-streaming: render complete actual prompt: %w", err)
		}
		stableD, stablePrompt, stableMedia := d, actualPrompt, actualMedia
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
			cache = m.processIMCMediaTokenPlan(ctx, d, actualPrompt, stablePrompt, actualMedia, stableMedia, system, requestStart)
		} else {
			actual := slices.Clip(llama.Tokenize(m.vocab, actualPrompt.text, m.addBOSToken, true))
			stable := actual
			if stablePrompt.text != actualPrompt.text {
				stable = llama.Tokenize(m.vocab, stablePrompt.text, m.addBOSToken, true)
			}
			if params.IMCReadOnly {
				cache.modifiedD = d
				cache.imcSamplerPromptTokens = actual
				if len(actualMedia) != 0 || len(stableMedia) != 0 || len(actual) == 0 || !tokensHavePrefix(actual, stable) {
					return actualPrompt, actualMedia, cache, nil
				}
				cache.imcReadTarget = min(len(stable), len(actual)-1)
				if cache.imcReadTarget >= m.cfg.CacheMinTokens() {
					cache.imcExpectedRenderHash, _ = m.imcRenderFingerprint(d, dMessages(d))
				}
				cache.imcTokenPlan = true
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
	if object == ObjectChatText {
		cache.imcSamplerPromptTokens = slices.Clip(llama.Tokenize(m.vocab, prompt.text, m.addBOSToken, true))
	}

	return prompt, media, cache, nil
}

// Read-only forks resolve their source on the batch loop and never reserve it.
func (r *cacheResult) hasIMCReservation() bool {
	return r.imcSession != nil && (r.imcReadOnlyReservation || len(r.imcNewCacheTokens) > 0 || r.imcMediaBuild || r.imcMediaAppend)
}

// releaseIMCReservationIfHeld handles requests the batch loop never accepted.
func (m *Model) releaseIMCReservationIfHeld(cache cacheResult) {
	m.imcReleaseSystemCache(cache.imcSystemCache)
	if cache.hasIMCReservation() {
		m.imcReleaseReservation(cache.imcSessionID)
	}
}

// submitToBatchEngine transfers ownership to the batch loop on success.
func (m *Model) submitToBatchEngine(ctx context.Context, ch chan ChatResponse, id string, prepared preparedChat, requestStart time.Time) error {
	cache := prepared.cache
	reserved := cache.hasIMCReservation()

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
		imcCacheHit:        reserved,
		imcRestorePosition: cache.cacheIdx,

		imcExpectation:          cache.imcExpectation,
		imcReadOnlyReservation:  cache.imcReadOnlyReservation,
		imcMediaAnchorAdvance:   cache.imcMediaAnchorAdvance,
		imcMediaAppend:          cache.imcMediaAppend,
		imcNewLogicalPosition:   cache.imcNewLogicalPosition,
		imcReservationHeld:      reserved,
		imcSystemBoundaryTokens: cache.imcSystemBoundaryTokens,
		imcSystemCache:          cache.imcSystemCache,

		imcNewCacheTokens:     cache.imcNewCacheTokens,
		imcNewTotalCached:     cache.imcNewTotalCached,
		imcNewCachedMsgCount:  cache.imcNewCachedMsgCount,
		imcNewMsgsHash:        cache.imcNewMsgsHash,
		imcClearSeq:           cache.imcClearSeq,
		imcNewCachedTokens:    cache.imcNewCachedTokens,
		imcMediaBuild:         cache.imcMediaBuild,
		imcMediaPrompt:        cache.imcMediaPrompt,
		imcMediaKVCounts:      cache.imcMediaKVCounts,
		imcMediaSamplerTokens: cache.imcMediaSamplerTokens,
	}

	if err := m.batch.submit(&job); err != nil {
		queueSpan.RecordError(err)
		queueSpan.End()
		if !job.queuedAt.IsZero() {
			metrics.ObserveChatQueueWait(m.modelInfo.ID, time.Since(job.queuedAt))
		}

		m.log(ctx, "request-lifecycle",
			"stage", 3,
			"stage_name", "schedule-job",
			"status", lifecycleStatus(err),
			"id", id,
			"elapsed", time.Since(job.queuedAt).String(),
			"err", err,
		)

		return err
	}

	return nil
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

func (m *Model) prepareMediaContext(d D, mediaType MediaType, isOpenAIFormat bool, msgs chatMessages) (D, error) {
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

	if !isOpenAIFormat {
		return convertPlainBase64ToBytes(d, msgs), nil
	}

	d, err := toMediaMessage(d, msgs)
	if err != nil {
		return nil, fmt.Errorf("prepare-media-context: unable to convert document to media message: %w", err)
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
