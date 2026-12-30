package model

import (
	"context"
	"math/rand"
	"strings"
	"time"

	classicengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/classic"
	mtpengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/mtp"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
	"go.opentelemetry.io/otel/trace"
)

// chatJob represents a validated chat request ready for generation batch processing.
// Created by submitToBatchEngine after request validation and cache lookup.
type chatJob struct {

	// -------------------------------------------------------------------------
	// Request Identity

	id                    string              // Unique request ID for logging and responses
	ctx                   context.Context     // Request context for cancellation and tracing
	ch                    chan<- ChatResponse // Channel for streaming responses back to caller
	pending               []ChatResponse      // Unsent remainder of one decode round, in emission order.
	answerBeforeReasoning bool                // First visible channel for Responses item ordering.
	queueWaitSpan         trace.Span          // Span covering time spent waiting in the queue
	queuedAt              time.Time           // Time when the job was submitted to the queue
	enginePickupWait      time.Duration       // From prepared submission to receipt by the batch loop.
	availableAtPickup     int                 // Assignable slots when the loop received this job.
	requestStart          time.Time           // Time when the request entered the SDK (for end-to-end TTFT)

	// -------------------------------------------------------------------------
	// Request Content

	d                   D              // Original request document (messages, parameters)
	imcRequest          D              // Owned, unnormalized request retained for completed IMC history.
	object              string         // Request type: ObjectChatText or ObjectChatMedia
	prompt              renderedPrompt // Templated text and render-scoped media placeholder
	media               [][]byte       // Raw media bytes (images/audio) for vision/audio models
	params              Params         // Sampling and generation parameters
	textTokens          []llama.Token  // Complete text prompt tokenized during synchronous request preparation.
	samplerPromptTokens []llama.Token  // Complete logical text-token prompt used to prime the request sampler.
	tailTokens          []llama.Token  // Non-empty inference tail after the stable cached target.
	imcTokenPlan        bool           // True when samplerPromptTokens/tailTokens are authoritative.
	imcReadTarget       int            // Maximum prefix length for a read-only lookup at slot startup.
	imcReadSeed         *uint32        // Seed copied from the borrowed checkpoint, never written back.
	imcMatchKind        string         // exact, append, anchor, media-append, or rebuild; used for diagnostics.
	imcPromptPlan       promptPlan     // Logical stable prefix committed with the session.

	// -------------------------------------------------------------------------
	// Incremental Message Cache (IMC)

	imcSession         *imcSession // Matched IMC session (the session-pool entry whose KV state will be restored into the assigned slot)
	imcSessionMedia    bool        // True if session has media (snapshot at job creation; safe to read without lock)
	imcSessionUseMRoPE bool        // M-RoPE mode captured while the selected session is reserved.
	imcPhysicalCached  int         // Physical cached context owned by this job after build or extension.
	imcUsageVersion    uint64      // Session request generation assigned when this job starts execution.
	imcSessionID       int         // Session-pool index (== imcSession.id); used by imcReleaseReservation lookup and log correlation. Not related to execution slot identity.
	imcCacheHit        bool        // True when this request uses the IMC build/restore path.
	imcRestorePosition llama.Pos   // Planned fallback checkpoint boundary, independent of the slot's execution resume point.

	imcExpectation
	imcReadOnlyReservation  bool // True when the session is reserved for restore/use without metadata or snapshot mutation.
	imcMediaAnchorAdvance   bool // True when a prompt-plan extension after a media anchor should be atomically committed as a larger snapshot.
	imcMediaAppend          bool // True when the media-anchor extension contains new image or audio chunks.
	imcNewLogicalPosition   int  // Next logical position after a media-anchor advance.
	imcReservationHeld      bool // True until this request publishes or releases its reservation.
	imcSystemBoundaryTokens int  // Exact system-prefix boundary for publishing a missing immutable preload.
	imcSystemCache          *imcSystemCache

	// IMC checkpoint target and fallback extension. Text execution chooses its
	// decode slice from imcNewCachedTokens after resolving the resume position.
	imcNewCacheTokens    []llama.Token // Planned fallback extension; media plans also use it for text-only anchor advancement.
	imcNewTotalCached    int           // Total cached KV positions after extension
	imcNewCachedMsgCount int           // New cachedMsgCount after extension
	imcNewMsgsHash       string        // New cachedMsgsHash after extension
	imcClearSeq          bool          // True if sequence must be cleared before decoding (rebuild)
	imcNewCachedTokens   []llama.Token // Full token sequence to store in session after decode
	imcRollbackPosition  int           // Rollback boundary this preparation captured; the session offers it only once published.

	// IMC media cache build — deferred media decode using mtmd pipeline.
	imcMediaBuild         bool            // True if cache build requires the mtmd pipeline (images/audio)
	imcMediaPrompt        renderedPrompt  // Stable render paired with imcPromptPlan.mediaBytes
	imcMediaKVCounts      []int           // Media KV position counts to preserve during text-only media extend
	imcMediaSamplerTokens []llama.Token   // Authoritative mtmd text tokens in the stable media cache prefix.
	imcMediaNativeChunks  []imcMediaChunk // Authoritative mtmd chunk stream for validating a media append.
}

func (j *chatJob) hasIMCReservation() bool {
	return j != nil && j.imcSession != nil && j.imcReservationHeld
}

// A published session may already have another owner when this job finishes.
func (j *chatJob) releaseIMCReservation(m *Model) {
	if j.hasIMCReservation() {
		j.imcReservationHeld = false
		m.imcReleaseReservation(j.imcSessionID)
	}
}

func (j *chatJob) releaseIMCSystemCache(m *Model) {
	if j == nil || j.imcSystemCache == nil {
		return
	}

	cache := j.imcSystemCache
	j.imcSystemCache = nil
	m.imcReleaseSystemCache(cache)
}

// slot represents a processing slot for parallel inference. Each slot can
// process one chat request at a time, with multiple slots enabling concurrent
// request handling within a single model context.
type slot struct {
	id           int           // Slot index within the batch engine
	seqID        llama.SeqId   // KV cache sequence ID for this slot
	seqIDs       []llama.SeqId // Pre-allocated slice for batch.Add calls
	stateMachine StateMachine

	// Native sequence ownership survives request reset.
	resident          *residentSequence
	draftCachedTokens []llama.Token

	// Per-slot scratch retains capacity without sharing rows between slots.
	utf8Buf          []byte
	stopUTF8Logprobs []*ContentLogprob
	draftTokensBuf   []llama.Token
	draftCandDistBuf [][]llama.DraftCandidate
	specSnapshot     []byte              // Hybrid rollback restores the recurrent state before replaying accepted rows.
	mtp              mtpengine.SlotState // Reset retains hidden-state buffers.

	slotRequest
}

// slotRequest is discarded as a unit after native resources are released.
type slotRequest struct {
	job           *chatJob // Current request being processed
	active        bool     // Eligible for engine work. A parked slot still owns its job and sequence.
	delivery      *slotDelivery
	finishPending bool // Inactive until every slot has consumed the shared target outputs.
	finishErr     error
	span          trace.Span // OpenTelemetry span for request tracing

	// -------------------------------------------------------------------------
	// Sampling

	sampler        llama.Sampler // Token sampler with temperature, top-p, etc.
	topK           topKPrefilter
	grammarSampler *grammarSampler // Grammar-constrained sampler (separate from chain)
	reasoning      *reasoningBudget
	sampled        llama.Token // Most recently sampled token
	iBatch         int32       // Index of this slot's token within the batch

	// -------------------------------------------------------------------------
	// Position & Token Counts

	nPast              llama.Pos     // Current position in KV cache
	nPrompt            int           // Total prompt tokens (cached + new)
	reusedPromptTokens int           // Logical prompt-prefix tokens reused by this request
	imcReuseSource     string        // resident, checkpoint or system after successful reuse
	reasonTokens       int           // Tokens in reasoning/thinking section
	completionTokens   int           // Tokens in completion section
	decodedTokens      []llama.Token // Accepted decoded text history; excludes sampled-but-undecoded output.
	recoveryRequested  bool          // Defer capture until all verification rows have been consumed.
	recovery           *residentRecovery

	// -------------------------------------------------------------------------
	// Text Prefill (text-only requests)

	prefillTokens []llama.Token   // Tokens awaiting prefill
	nPrefilled    int             // Number of tokens already prefilled
	prefillDone   bool            // True when prefill complete, generation started
	imcPrep       *imcPreparation // Resumable text/media IMC build or extension state
	imcRestoring  bool            // True while session sequence state is restored into this slot

	// -------------------------------------------------------------------------
	// MTMD Prefill (vision/audio requests)

	mediaSetup       *mediaSetup      // CPU preparation owned by a worker until done, then consumed by the batch loop.
	mtmdCtx          mtmd.Context     // Per-request multimodal projector context (created in startSlot for media-bearing requests; freed in freeSlotResources). Zero for text-only requests and text-only models.
	inputChunks      mtmd.InputChunks // Tokenized chunks (text + media interleaved)
	chunkIdx         int              // Index of chunk currently being processed
	chunkTokIdx      int              // Token index within current text chunk (for partial prefill)
	mediaPrefilling  bool             // True while an IMC media build or append is preparing
	mediaPrefillDone bool             // True after all chunks are consumed; inputChunks remains owned until slot teardown
	bitmaps          []mtmd.Bitmap    // Image bitmaps to free when done
	useMRoPE         bool             // Model uses M-RoPE 4D positioning
	useNonCausal     bool             // Model uses non-causal attention for media

	// -------------------------------------------------------------------------
	// Response Accumulation

	reasonFlag     int                     // State: in reasoning section
	completionFlag int                     // State: in completion section
	toolFlag       int                     // State: in tool call section
	suppressTools  bool                    // Request explicitly set tool_choice to none
	requiredTools  []D                     // Permitted declarations for required or named selection.
	startedTools   []ResponseToolCallDelta // Identities actually sent to this stream.
	finalContent   strings.Builder         // Accumulated completion text
	finalReasoning strings.Builder         // Accumulated reasoning text
	finalTooling   strings.Builder         // Accumulated tool call JSON
	rawOutput      strings.Builder         // Decoded model output retained for insecure logging
	respToolCalls  []ResponseToolCall
	finishReason   string
	stopSource     string
	stopGate       *stopGate

	// -------------------------------------------------------------------------
	// Logprobs

	logprobsData   []ContentLogprob // Accumulated logprobs for all tokens
	currentLogprob *ContentLogprob  // Current token's logprob (for streaming)

	// -------------------------------------------------------------------------
	// Speculative Decoding

	draftNPast          llama.Pos         // Draft model's KV cache position
	draftPrefillNeeded  bool              // True when draft model needs prefill after target prefill
	draftPromptTokens   []llama.Token     // Full prompt tokens for draft model prefill
	specDraftTokens     []llama.Token     // Draft tokens for current speculative step
	specBasePast        llama.Pos         // Target nPast before speculative tokens were added
	specBaseBatch       int32             // Batch index where speculative tokens start
	specDraftedTotal    int               // Total draft tokens generated across all speculative steps
	specAcceptedTotal   int               // Total draft tokens accepted across all speculative steps
	specCoveredTotal    int               // Emitted output tokens processed through speculative verification
	specTargetRollbacks map[string]uint64 // Successful target recoveries by strategy for this request
	draftResumeSource   string            // How this request resumed draft state, independent of backend
	processingSpecToken bool              // True while an accepted draft or bonus token is being processed
	specFinishPending   bool              // Successful output stop waiting for accepted target/draft finalization.
	samplingSeeds       samplingSeeds     // Derived native and Go RNG seeds for this request
	specRNG             *rand.Rand        // Request-local RNG for speculative acceptance and manual sampling

	classic      classicengine.SlotState
	draftSampler llama.Sampler

	// Pending-finalize fields populated by speculative verification and
	// consumed by finalization. The split exists because finalization may
	// re-decode on the target context (hybrid restoreTargetSpecSnapshot),
	// which wipes the per-context logit buffer for every other slot's
	// rows. Running all spec slots through Phase A first lets every slot
	// read its logits before any restore mutates them; then a second
	// pass runs the per-slot Phase B in any order.
	//
	// specPendingFinalize gates Phase B. Successful resident-eligible stops
	// inside Phase A still finalize the accepted prefix before completing;
	// other finished slots skip Phase B. Cleared by finalization and reset.
	specPendingFinalize        bool
	specPendingAccepted        int
	specPendingBonusToken      llama.Token
	specPendingOriginalSampled llama.Token
	specPendingSamplerAccepted bool
	specPendingLogprobReady    bool
	specPendingLogprob         *ContentLogprob

	// -------------------------------------------------------------------------
	// Metrics

	startTime        time.Time     // Start time for TPS calculation (set after prefill)
	prefillStart     time.Time     // Start time for TTFT calculation
	prefillReady     time.Time     // Set when IMC text or ordinary text becomes eligible for selection.
	prefillOwnerWait time.Duration // Combined wait for first selection in each text phase.
	prefillSpan      trace.Span    // Span covering the prefill phase
	tokenGenSpan     trace.Span    // Span covering the token generation phase
	ttft             time.Duration // Time to first token (prefill duration)
}

func (s *slot) configureTools() {
	// Validation and named-function filtering precede slot admission.
	mode, _, _ := parseToolChoice(s.job.d["tool_choice"])
	if mode == "required" || mode == "function" {
		s.requiredTools = functionTools(s.job.d)
	}
	s.suppressTools = mode == "none"
	if s.suppressTools {
		// Built-ins can carry private framing through the tool channel.
		// Select literal text before the slot routes it to the answer.
		if sm, ok := s.stateMachine.(interface{ suppressToolFraming() }); ok {
			sm.suppressToolFraming()
		}
	}
	if sm, ok := s.stateMachine.(ToolAwareStateMachine); ok {
		tools, _ := s.job.d["tools"].([]D)
		sm.SetTools(tools)
	}
}

func (s *slot) allowsTool(name string) bool {
	if s.requiredTools == nil {
		return true
	}
	for _, tool := range s.requiredTools {
		if tool["function"].(D)["name"] == name {
			return true
		}
	}
	return false
}

func (s *slot) reset() {
	s.slotRequest = slotRequest{iBatch: -1}
	s.classic.Reset()
	s.mtp.Reset()
	s.utf8Buf = s.utf8Buf[:0]
	clear(s.stopUTF8Logprobs)
	s.stopUTF8Logprobs = s.stopUTF8Logprobs[:0]
	s.specSnapshot = s.specSnapshot[:0]
	s.draftTokensBuf = s.draftTokensBuf[:0]

	if s.stateMachine != nil {
		s.stateMachine.Reset()
	}
}
