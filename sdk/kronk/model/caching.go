package model

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// cacheResult contains the results of cache processing.
type cacheResult struct {
	modifiedD D         // D with cached messages removed if cache was used
	cacheIdx  llama.Pos // Planned fallback checkpoint's next logical position; execution resolves its resume point at slot startup.
	err       error     // Any error that occurred

	// Token-v2 plans split the complete request's actual
	// token sequence at the stable-render boundary. The tail is consumed
	// directly by startSlot; it is never rendered or tokenized independently.
	imcTokenPlan           bool
	imcReadTarget          int // Maximum prefix length for a read-only lookup at slot startup.
	imcSamplerPromptTokens []llama.Token
	imcMediaSamplerTokens  []llama.Token
	imcTailTokens          []llama.Token
	imcMatchKind           string
	imcPromptPlan          promptPlan

	// IMC session-routing field. Sessions externalize their KV state
	// in RAM checkpoints between requests, so the matched session may run
	// on any free execution slot — the slot is chosen by the scheduler
	// at startSlot. imcSessionID identifies the matched session pool
	// entry (used by imcReleaseReservation lookup and log correlation).
	imcSessionID int
	imcExpectation
	imcReadOnlyReservation  bool // True when the session is reserved for restore/use without metadata or snapshot mutation.
	imcMediaAnchorAdvance   bool // True when a prompt-plan extension after a media anchor should be atomically committed as a larger snapshot.
	imcMediaAppend          bool // True when the media-anchor extension contains new image or audio chunks.
	imcNewLogicalPosition   int  // Next logical position after a media-anchor advance.
	imcSystemBoundaryTokens int  // Exact system-prefix boundary at which to publish a missing immutable preload.
	imcSystemCache          *imcSystemCache

	// imcSession is the matched session pointer; its RAM checkpoint
	// is the authoritative source of the cached prefix bytes restored
	// into the chosen slot's sequence at startSlot.
	imcSession *imcSession

	// IMC checkpoint target and fallback extension. The complete target remains
	// available so slot startup can choose the actual text decode suffix.
	imcNewCacheTokens    []llama.Token // Extension from cacheIdx to the checkpoint target; also used for reservation accounting.
	imcNewTotalCached    int           // Total cached KV positions after extension
	imcNewCachedMsgCount int           // New cachedMsgCount after extension
	imcNewMsgsHash       string        // New cachedMsgsHash after extension
	imcClearSeq          bool          // True if sequence must be cleared before decoding (rebuild from scratch)
	imcNewCachedTokens   []llama.Token // Full token sequence to store in session after decode

	// IMC media cache build — deferred to startSlot because media decoding
	// requires the mtmd pipeline (projection model + embedding decode).
	imcMediaBuild    bool           // True if cache build requires the mtmd pipeline (images/audio in cached messages)
	imcMediaPrompt   renderedPrompt // Stable render paired with imcPromptPlan.mediaBytes
	imcMediaKVCounts []int          // Media KV position counts to preserve during text-only media extend
}

// imcExpectation travels unchanged from planning to slot startup. The render
// hash describes the incoming request, so only exact hits compare it against
// the saved prefix. Extensions publish it with the new checkpoint.
type imcExpectation struct {
	imcExpectedHash       string
	imcExpectedCachedMsgs int
	imcExpectedTokens     int // Physical KV cells.
	imcExpectedPosition   int // Next logical position.
	imcExpectedPromptPlan promptPlan
	imcExpectedRenderHash string
}

// bindIMCSession captures the reserved checkpoint under cacheMu.
func (r *cacheResult) bindIMCSession(s *imcSession, matchKind, renderHash string) {
	r.imcSession = s
	r.imcSessionID = s.id
	r.imcMatchKind = matchKind
	r.imcReadOnlyReservation = matchKind == "exact"
	r.imcExpectation = imcExpectation{
		imcExpectedHash:       s.cache.cachedMsgsHash,
		imcExpectedCachedMsgs: s.cache.cachedMsgCount,
		imcExpectedTokens:     s.cache.totalTokensCached,
		imcExpectedPosition:   s.cache.logicalPosition(),
		imcExpectedPromptPlan: s.cache.promptPlan,
		imcExpectedRenderHash: renderHash,
	}
}

// matches checks the reserved version under cacheMu before restore or reuse.
func (v *imcExpectation) matches(s *imcSession, exact bool) bool {
	c := s.cache
	return s.reserved && s.kvState != nil && s.kvState.Len() > 0 &&
		c.cachedMsgsHash == v.imcExpectedHash && c.cachedMsgCount == v.imcExpectedCachedMsgs &&
		c.totalTokensCached == v.imcExpectedTokens && c.logicalPosition() == v.imcExpectedPosition &&
		(!exact || (v.imcExpectedRenderHash != "" && c.cachedRenderInputHash == v.imcExpectedRenderHash)) &&
		(!c.hasMedia || c.promptPlan.equal(v.imcExpectedPromptPlan))
}

// clearCaches clears all cached prompt states.
// This is useful when the model context is reset.
func (m *Model) clearCaches(ctx context.Context) error {
	m.cacheMu.Lock()
	for _, s := range m.imcSessions {
		if s != nil {
			s.reserved = true
		}
	}
	m.cacheMu.Unlock()

	// Reset all IMC sessions in place (preserving id; seqID is dynamic
	// and is set when a session binds to a slot in startSlot).
	var errs []error
	for _, s := range m.imcSessions {
		if s != nil {
			if err := resetSessionStores(ctx, s); err != nil {
				errs = append(errs, err)
			}

			m.cacheMu.Lock()
			resetSessionMetadata(s)
			m.cacheMu.Unlock()
		}
	}

	return errors.Join(errs...)
}

// =============================================================================

// hashMessages computes a SHA-256 hash of a slice of messages.
// Used by IMC to validate that the cached prefix matches the current request.
// Includes raw media bytes (images/audio) in the hash so that different images
// produce different hashes, enabling cache validation for media content.
//
// After prepareMediaContext, media content can be stored as either:
//   - []byte (single media payload — simple case)
//   - []any of strings and []byte parts (interleaved text + media in one
//     message produced by normalizeMediaMessages / toMediaMessage)
func hashMessages(messages []D) string {
	h := sha256.New()
	var frame [8]byte
	writeUint64 := func(value uint64) {
		binary.LittleEndian.PutUint64(frame[:], value)
		h.Write(frame[:])
	}
	writeBytes := func(data []byte) {
		writeUint64(uint64(len(data)))
		h.Write(data)
	}

	writeUint64(uint64(len(messages)))

	for _, msg := range messages {
		role, _ := msg["role"].(string)
		content := extractMessageContent(msg)
		writeBytes([]byte(role))
		writeBytes([]byte(content))

		var media [][]byte
		switch c := msg["content"].(type) {
		case []byte:
			media = append(media, c)

		case []any:
			for _, part := range c {
				if b, ok := part.([]byte); ok {
					media = append(media, b)
				}
			}
		}
		writeUint64(uint64(len(media)))
		for _, data := range media {
			writeBytes(data)
		}
	}

	return hex.EncodeToString(h.Sum(nil))
}

// extractMessageContent extracts the text content from a message. Handles:
//   - string content (plain text or post-normalization single-text message)
//   - []any content where each part is either a string (post-normalization
//     interleaved parts) or a typed map (raw OpenAI multipart)
//   - []D content where each part is a typed map (raw OpenAI multipart)
//
// Media payloads ([]byte) are intentionally not stringified here; callers that
// need to mix media into the hash use hashMessages, which handles []byte
// content separately.
func extractMessageContent(msg D) string {
	switch c := msg["content"].(type) {
	case string:
		return c

	case []any:
		var content strings.Builder
		for _, part := range c {
			if s, ok := part.(string); ok {
				content.WriteString(s)
				continue
			}
			content.WriteString(textFromPart(part))
		}
		return content.String()

	case []D:
		var content strings.Builder
		for _, part := range c {
			content.WriteString(textFromPart(part))
		}
		return content.String()
	}

	return ""
}

// textFromPart extracts the text value from a multi-part content element.
// The part must be a map with type "text" and a string text field.
func textFromPart(part any) string {
	var m map[string]any

	switch v := part.(type) {
	case map[string]any:
		m = v
	case D:
		m = v
	default:
		return ""
	}

	if m["type"] != "text" {
		return ""
	}

	text, _ := m["text"].(string)

	return text
}

// =============================================================================

// imcRenderFingerprintInput is the canonical render-input structure hashed by
// imcRenderFingerprint. Fields are exported with stable JSON names so the hash
// is stable across builds. ToolsPresent is emitted explicitly so a request
// with no tools and a request with an explicitly-nil tools value do not
// accidentally collapse to the same fingerprint.
type imcRenderFingerprintInput struct {
	TemplateHash        string `json:"template_hash"`
	AddGenerationPrompt bool   `json:"add_generation_prompt"`
	EnableThinking      any    `json:"enable_thinking,omitempty"`
	ReasoningEffort     any    `json:"reasoning_effort,omitempty"`
	ChatTemplateKwargs  any    `json:"chat_template_kwargs,omitempty"`
	Messages            []D    `json:"messages"`
	ToolsPresent        bool   `json:"tools_present"`
	Tools               any    `json:"tools,omitempty"`
}

// imcRenderFingerprint computes a SHA-256 fingerprint of the logical inputs
// that determine what the Jinja template will render for an IMC prefix:
// template script, add_generation_prompt=false (the IMC fixed setting),
// reasoning and template options, the cached message slice, and top-level
// tools.
//
// Returned ok=false on marshal failure so callers can disable any optimization
// that depends on a stable fingerprint. Used as the safety guard for
// IMCPureHitSnapshotSkip.
func (m *Model) imcRenderFingerprint(d D, msgs []D) (string, bool) {
	templateSum := sha256.Sum256([]byte(m.template.Script))

	in := imcRenderFingerprintInput{
		TemplateHash:        hex.EncodeToString(templateSum[:]),
		AddGenerationPrompt: false,
		EnableThinking:      d["enable_thinking"],
		ReasoningEffort:     d["reasoning_effort"],
		ChatTemplateKwargs:  d["chat_template_kwargs"],
		Messages:            msgs,
	}

	if tools, ok := d["tools"]; ok {
		in.ToolsPresent = true
		in.Tools = tools
	}

	b, err := json.Marshal(in)
	if err != nil {
		return "", false
	}

	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:]), true
}

func exactRenderFingerprintMatches(cached, current string, ok bool) bool {
	return ok && current != "" && cached == current
}
