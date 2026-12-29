package glm

import (
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

// stateMachine is a per-slot streaming state machine for GLM.
//
// Recognized markers:
//   - <think>…</think>             reasoning wrap
//   - <tool_call>…</tool_call>     tool-call envelope (also <|tool_call>/<tool_call|>)
type stateMachine struct {
	status parsers.Channel
	spark  bool

	specialMarkers map[string]bool
	tokenMode      bool
	tokenPending   string
	tokenResults   parsers.ResultQueue

	toolCallBuf      strings.Builder
	pendingEnvelope  strings.Builder
	inToolCall       bool
	pendingAfterTool bool
	emittedFrame     bool
	toolCallDeltas   []parsers.ResponseToolCallDelta
	startedCalls     []parsers.ResponseToolCallDelta
	foundKey         bool
}

const thinkClose = "</think>"

// ReasoningPrefixes lists assistant prefixes that open reasoning.
func (*stateMachine) ReasoningPrefixes() []string { return []string{"<think>"} }

// ReasoningEndMarker excludes tool envelopes split across chunks.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.status == parsers.ChannelReasoning && !sm.inToolCall && !sm.pendingAfterTool && sm.pendingEnvelope.Len() == 0 {
		return thinkClose
	}
	return ""
}

// Reset returns the stateMachine to its initial state for reuse on a new
// request.
func (sm *stateMachine) Reset() {
	sm.status = parsers.ChannelAnswer
	sm.tokenMode = false
	sm.tokenPending = ""
	sm.tokenResults = parsers.ResultQueue{}
	sm.toolCallBuf.Reset()
	sm.pendingEnvelope.Reset()
	sm.inToolCall = false
	sm.pendingAfterTool = false
	sm.emittedFrame = false
	sm.toolCallDeltas = nil
	sm.startedCalls = nil
	sm.foundKey = false
}

// SetTokenVocabulary resolves both envelope and argument-tag framing. Laguna
// uses the same protocol with ordinary-text argument tags, unlike GLM.
func (sm *stateMachine) SetTokenVocabulary(isSpecial func(string) bool) {
	sm.specialMarkers = make(map[string]bool)
	for _, marker := range glmTokenMarkers {
		sm.specialMarkers[marker] = isSpecial(marker)
	}
}

var glmTokenMarkers = []string{
	"<think>", thinkClose, "<tool_call>", "<|tool_call>", "</tool_call>", "<tool_call|>",
	"<arg_key>", "</arg_key>", "<arg_value>", "</arg_value>",
}

// ClassifyToken requires native identity for dedicated markers. Tool payloads
// retain literal '<' bytes in an escaped internal form until final decoding;
// otherwise the final argument-tag parser would mistake them for framing.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	sm.tokenMode = true
	if special && sm.specialMarkers[content] {
		sm.tokenLiteral(sm.tokenPending)
		sm.tokenPending = ""
		sm.tokenMarker(content)
		return sm.tokenResults.Pop(), false
	}
	content = sm.tokenPending + content
	sm.tokenPending = ""
	start := 0
	for i := 0; i < len(content); {
		matched := false
		for _, marker := range glmTokenMarkers {
			if sm.specialMarkers[marker] {
				continue
			}
			if strings.HasPrefix(content[i:], marker) {
				sm.tokenLiteral(content[start:i])
				sm.tokenMarker(marker)
				i += len(marker)
				start = i
				matched = true
				break
			}
			if strings.HasPrefix(marker, content[i:]) {
				sm.tokenLiteral(content[start:i])
				sm.tokenPending = content[i:]
				return sm.tokenResults.Pop(), false
			}
		}
		if !matched {
			i++
		}
	}
	sm.tokenLiteral(content[start:])
	return sm.tokenResults.Pop(), false
}

func (sm *stateMachine) tokenMarker(marker string) {
	if sm.inToolCall || sm.pendingAfterTool || marker == "<tool_call>" || marker == "<|tool_call>" || marker == "<think>" || marker == thinkClose {
		r, _ := sm.Classify(marker)
		sm.pushTokenResult(r)
		return
	}
	sm.tokenLiteral(marker)
}

func (sm *stateMachine) tokenLiteral(content string) {
	if content == "" {
		return
	}
	if sm.inToolCall || sm.pendingAfterTool {
		// Escape the escape byte first, so arbitrary literal
		// NULs, entity-like strings and chunk boundaries round-trip exactly.
		content = strings.ReplaceAll(strings.ReplaceAll(content, "\x00", "\x000"), "<", "\x00l")
		r, _ := sm.Classify(content)
		sm.pushTokenResult(r)
		return
	}
	sm.pushTokenResult(parsers.Result{Channel: sm.status, Content: content})
}

func (sm *stateMachine) pushTokenResult(r parsers.Result) {
	if r.Content != "" {
		sm.tokenResults.Push(r)
	}
}

// Classify classifies a single decoded token's content.
//
// Behavior is undefined if Classify is called after a previous call returned
// eog=true. Reset must be invoked between requests.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	if sm.pendingEnvelope.Len() > 0 {
		sm.pendingEnvelope.WriteString(content)
		candidate := sm.pendingEnvelope.String()
		if isGLMOpenerPrefix(candidate) {
			return parsers.Result{}, false
		}
		sm.pendingEnvelope.Reset()
		for _, opener := range glmOpeners {
			if strings.HasPrefix(candidate, opener) {
				sm.pendingAfterTool = false
				sm.startToolCall()
				return sm.consumeToolContent(candidate[len(opener):]), false
			}
		}
		if sm.pendingAfterTool {
			sm.pendingAfterTool = false
			return sm.toolResult("\n</tool_call>"+candidate, candidate), false
		}
		return parsers.Result{Channel: sm.status, Content: candidate}, false
	}

	if sm.inToolCall {
		return sm.consumeToolContent(content), false
	}

	if sm.pendingAfterTool {
		content = strings.TrimLeft(content, " \t\r\n")
		if content == "" {
			return parsers.Result{}, false
		}
		for _, opener := range glmOpeners {
			if strings.HasPrefix(content, opener) {
				sm.pendingAfterTool = false
				sm.startToolCall()
				return sm.consumeToolContent(content[len(opener):]), false
			}
		}
		if isGLMOpenerPrefix(content) {
			sm.pendingEnvelope.WriteString(content)
			return parsers.Result{}, false
		}
		sm.pendingAfterTool = false
		return sm.toolResult("\n</tool_call>"+content, content), false
	}

	switch content {
	case "<think>":
		sm.status = parsers.ChannelReasoning
		return parsers.Result{}, false

	case thinkClose:
		sm.status = parsers.ChannelAnswer
		return parsers.Result{}, false

	default:
		for _, opener := range glmOpeners {
			if strings.HasPrefix(content, opener) {
				sm.status = parsers.ChannelTool
				sm.startToolCall()
				return sm.consumeToolContent(content[len(opener):]), false
			}
		}
		if isGLMOpenerPrefix(content) {
			sm.pendingEnvelope.WriteString(content)
			return parsers.Result{}, false
		}
		return parsers.Result{Channel: sm.status, Content: content}, false
	}
}

var glmOpeners = []string{"<tool_call>", "<|tool_call>"}
var glmClosers = []string{"</tool_call>", "<tool_call|>"}

func isGLMOpenerPrefix(content string) bool {
	for _, opener := range glmOpeners {
		if len(content) < len(opener) && strings.HasPrefix(opener, content) {
			return true
		}
	}
	return false
}

func (sm *stateMachine) startToolCall() {
	sm.inToolCall = true
	sm.toolCallBuf.Reset()
	sm.foundKey = false
}

func (sm *stateMachine) toolResult(content, literal string) parsers.Result {
	if sm.tokenMode {
		literal = decodeTokenText(literal)
	}
	return parsers.Result{Channel: parsers.ChannelTool, Content: content, Literal: literal, LiteralSet: true}
}

func (sm *stateMachine) consumeToolContent(content string) parsers.Result {
	previous := sm.toolCallBuf.Len()
	sm.toolCallBuf.WriteString(content)
	buffered := sm.toolCallBuf.String()
	closeAt, closer := firstGLMCloser(buffered, previous)
	if closeAt == -1 {
		sm.updateToolCallDeltas(buffered, previous, false)
		return parsers.Result{}
	}

	sm.updateToolCallDeltas(buffered[:closeAt], previous, true)
	body := strings.Trim(buffered[:closeAt], "\n")
	complete := body + "\n"
	if strings.TrimSpace(body) == "" {
		complete = "</tool_call>\n"
	}
	// Preserve boundaries even for text-only callers with a plain first body.
	if sm.tokenMode || sm.emittedFrame {
		complete = tokenToolPrefix + complete
	}
	sm.emittedFrame = true
	remainder := strings.TrimLeft(buffered[closeAt+len(closer):], " \t\r\n")
	sm.toolCallBuf.Reset()
	sm.inToolCall = false
	sm.pendingAfterTool = true
	result := sm.toolResult(complete, buffered[:closeAt])
	if remainder == "" {
		return result
	}
	for _, opener := range glmOpeners {
		if strings.HasPrefix(remainder, opener) {
			sm.pendingAfterTool = false
			sm.startToolCall()
			next := sm.consumeToolContent(remainder[len(opener):])
			result.Content += next.Content
			result.Literal += next.Literal
			return result
		}
	}
	if isGLMOpenerPrefix(remainder) {
		sm.pendingEnvelope.WriteString(remainder)
		return result
	}
	sm.pendingAfterTool = false
	result.Content += "</tool_call>" + remainder
	result.Literal += remainder
	return result
}

// Only a partial marker can begin in previously inspected bytes.
func newMarkerIndex(content, marker string, previous int) int {
	start := max(0, previous-len(marker)+1)
	if start >= len(content) {
		return -1
	}
	at := strings.Index(content[start:], marker)
	if at == -1 {
		return -1
	}
	return start + at
}

func firstGLMCloser(content string, previous int) (int, string) {
	first := -1
	var marker string
	for _, closer := range glmClosers {
		if at := newMarkerIndex(content, closer, previous); at != -1 && (first == -1 || at < first) {
			first = at
			marker = closer
		}
	}
	return first, marker
}

// ToolCallDeltas drains OpenAI-compatible tool-call activity deltas.
func (sm *stateMachine) ToolCallDeltas() []parsers.ResponseToolCallDelta {
	deltas := sm.toolCallDeltas
	sm.toolCallDeltas = nil
	return deltas
}

// StartedToolCalls returns all tool-call identities emitted for this request.
func (sm *stateMachine) StartedToolCalls() []parsers.ResponseToolCallDelta { return sm.startedCalls }

func (sm *stateMachine) updateToolCallDeltas(body string, previous int, closed bool) {
	if sm.foundKey {
		return
	}
	at := newMarkerIndex(body, "<arg_key>", previous)
	if at == -1 {
		if !sm.spark || !closed || !sparkBareName.MatchString(strings.TrimSpace(body)) {
			return
		}
		at = len(body)
	}
	sm.foundKey = true
	name := strings.TrimSpace(body[:at])
	if name == "" {
		return
	}
	if sm.tokenMode {
		name = decodeTokenText(name)
	}
	delta := parsers.ResponseToolCallDelta{ID: newToolCallID(), Index: len(sm.startedCalls), Type: "function", Function: parsers.ResponseToolCallDeltaFunction{Name: name}}
	sm.toolCallDeltas = append(sm.toolCallDeltas, delta)
	sm.startedCalls = append(sm.startedCalls, delta)
}

// Flush drains tool-call content held while waiting for a closing marker.
func (sm *stateMachine) Flush() parsers.Result {
	if r := sm.tokenResults.Pop(); r != (parsers.Result{}) {
		return r
	}
	if sm.tokenPending != "" {
		content := sm.tokenPending
		sm.tokenPending = ""
		sm.tokenLiteral(content)
		if r := sm.tokenResults.Pop(); r != (parsers.Result{}) {
			return r
		}
	}
	if sm.inToolCall {
		body := sm.toolCallBuf.String()
		content := strings.Trim(body, "\n")
		sm.toolCallBuf.Reset()
		sm.inToolCall = false
		if sm.tokenMode || sm.emittedFrame {
			content = tokenToolPrefix + content
		}
		return sm.toolResult(content+"\n</tool_call>", body)
	}
	if sm.pendingEnvelope.Len() > 0 {
		content := sm.pendingEnvelope.String()
		sm.pendingEnvelope.Reset()
		channel := sm.status
		if sm.pendingAfterTool {
			channel = parsers.ChannelTool
		}
		sm.pendingAfterTool = false
		return parsers.Result{Channel: channel, Content: content}
	}
	return parsers.Result{}
}
