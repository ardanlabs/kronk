package gemma

import (
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

// stateMachine is a per-slot streaming state machine for Gemma.
//
// Recognized markers:
//
//   - <|channel>thought … <channel|> reasoning wrap
//   - <tool_call> … </tool_call>    tool-call envelope (also <|tool_call>/<tool_call|>)
//   - <|tool_response>, <tool_response|> structural skips
type stateMachine struct {
	status         parsers.Channel
	specialMarkers map[string]bool
	tokenMode      bool

	// Tool-call accumulation across tokens.
	toolCallBuf    strings.Builder
	inToolCall     bool
	toolCallDone   bool
	emittedFrame   bool
	toolCallDeltas []parsers.ResponseToolCallDelta
	startedCalls   []parsers.ResponseToolCallDelta
	scan           delimiterScan
	nameStart      int

	// A decoded piece can end mid-marker or span multiple channels.
	pending         string
	results         []parsers.Result
	awaitingChannel bool
}

const channelClose = "<channel|>"

var gemmaMarkers = []string{"<|channel>", channelClose, "<tool_call>", "</tool_call>", "<|tool_call>", "<tool_call|>", "<|tool_response>", "<tool_response|>", gemmaQuote}

// ReasoningPrefixes lists assistant prefixes that open reasoning.
func (*stateMachine) ReasoningPrefixes() []string { return []string{"<|channel>thought"} }

// ReasoningEndMarker returns the closer only after the channel name.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.status == parsers.ChannelReasoning && !sm.awaitingChannel {
		return channelClose
	}
	return ""
}

// Reset returns the stateMachine to its initial state for reuse on a new
// request.
func (sm *stateMachine) Reset() {
	sm.status = parsers.ChannelAnswer
	sm.tokenMode = false
	sm.pending = ""
	sm.results = nil
	sm.toolCallBuf.Reset()
	sm.inToolCall = false
	sm.toolCallDone = false
	sm.emittedFrame = false
	sm.awaitingChannel = false
	sm.toolCallDeltas = nil
	sm.startedCalls = nil
	sm.scan = delimiterScan{}
	sm.nameStart = 0
}

// SetTokenVocabulary resolves native framing without changing text-only callers.
func (sm *stateMachine) SetTokenVocabulary(isSpecial func(string) bool) {
	sm.specialMarkers = make(map[string]bool)
	for _, marker := range gemmaMarkers {
		sm.specialMarkers[marker] = isSpecial(marker)
	}
}

// ClassifyToken requires complete native tokens for dedicated framing. Quote
// provenance survives the text-only final-parser boundary in a private buffer.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	sm.tokenMode = true
	return sm.classify(content, special && sm.specialMarkers[content]), false
}

// Classify classifies a single decoded token's content.
//
// Behavior is undefined if Classify is called after a previous call returned
// eog=true. Reset must be invoked between requests.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	return sm.classify(content, false), false
}

func (sm *stateMachine) classify(content string, dedicated bool) parsers.Result {
	if dedicated {
		sm.literal(sm.pending)
		sm.pending = ""
		sm.marker(content)
		return sm.pop()
	}

	content = sm.pending + content
	sm.pending = ""
	for content != "" {
		if sm.awaitingChannel {
			const label = "thought"
			if len(content) < len(label) && strings.HasPrefix(label, content) {
				sm.pending = content
				break
			}
			sm.awaitingChannel = false
			content = strings.TrimPrefix(content, label)
		}

		marker, at := sm.nextMarker(content)
		sm.literal(content[:at])
		if marker == "" {
			sm.pending = content[at:]
			break
		}
		sm.marker(marker)
		content = content[at+len(marker):]
	}
	return sm.pop()
}

// nextMarker stops at a possible incomplete suffix but never assembles a
// dedicated control from ordinary text.
func (sm *stateMachine) nextMarker(content string) (string, int) {
	for i := range len(content) {
		if content[i] != '<' {
			continue
		}
		for _, marker := range gemmaMarkers {
			if sm.tokenMode && sm.specialMarkers[marker] {
				continue
			}
			if strings.HasPrefix(content[i:], marker) {
				return marker, i
			}
			if strings.HasPrefix(marker, content[i:]) {
				return "", i
			}
		}
	}
	return "", len(content)
}

func (sm *stateMachine) pop() parsers.Result {
	if len(sm.results) == 0 {
		return parsers.Result{}
	}
	r := sm.results[0]
	sm.results[0] = parsers.Result{}
	if len(sm.results) == 1 {
		sm.results = sm.results[:0]
	} else {
		sm.results = sm.results[1:]
	}
	return r
}

func (sm *stateMachine) literal(content string) {
	if content == "" {
		return
	}
	if sm.inToolCall {
		if sm.tokenMode {
			content = strings.ReplaceAll(content, "\x00", "\x000")
		}
		sm.toolCallBuf.WriteString(content)
		sm.updateToolCallDeltas()
		return
	}

	r := parsers.Result{Channel: sm.status, Content: content}
	if sm.toolCallDone {
		r.Content = strings.TrimLeft(content, " \t\r\n")
		if r.Content == "" {
			return
		}
		sm.toolCallDone = false
		if sm.tokenMode {
			r.Literal, r.LiteralSet = content, true
			r.Content = "<unexpected-content-after-tool>" + strings.ReplaceAll(r.Content, "\x00", "\x000")
		}
	}
	sm.results = append(sm.results, r)
}

func (sm *stateMachine) marker(marker string) {
	sm.awaitingChannel = false
	if sm.inToolCall {
		switch marker {
		case "</tool_call>", "<tool_call|>":
			sm.results = append(sm.results, sm.flushToolCall())
			sm.toolCallDone = true
		case gemmaQuote:
			if sm.tokenMode {
				marker = tokenQuote
			}
			sm.toolCallBuf.WriteString(marker)
			sm.updateToolCallDeltas()
		default:
			sm.literal(marker)
		}
		return
	}

	switch marker {
	case "<tool_call>", "<|tool_call>":
		sm.status = parsers.ChannelTool
		sm.toolCallDone = false
		sm.inToolCall = true
		sm.toolCallBuf.Reset()
		return
	}
	if sm.toolCallDone {
		sm.literal(marker)
		return
	}

	switch marker {
	case "<|channel>":
		sm.status = parsers.ChannelReasoning
		sm.awaitingChannel = true
	case channelClose:
		sm.status = parsers.ChannelAnswer
	case "<tool_call|>", "<|tool_response>", "<tool_response|>":
		// Structural markers outside tool-call accumulation; skip silently.
	default:
		sm.literal(marker)
	}
}

// ToolCallDeltas drains OpenAI-compatible tool-call activity deltas.
func (sm *stateMachine) ToolCallDeltas() []parsers.ResponseToolCallDelta {
	deltas := sm.toolCallDeltas
	sm.toolCallDeltas = nil
	return deltas
}

// StartedToolCalls returns all tool-call identities emitted for this request.
func (sm *stateMachine) StartedToolCalls() []parsers.ResponseToolCallDelta { return sm.startedCalls }

func (sm *stateMachine) updateToolCallDeltas() {
	quote := gemmaQuote
	if sm.tokenMode {
		quote = tokenQuote
	}
	const prefix = "call:"
	body := sm.toolCallBuf.String()
	scan := &sm.scan
	if len(scan.stack) != 0 && !scan.advance(body, quote) {
		return
	}
	for scan.pos < len(body) {
		if sm.nameStart == 0 {
			at := strings.Index(body[scan.pos:], prefix)
			if at == -1 {
				// Only a split prefix can still match in the inspected suffix.
				scan.pos = max(scan.pos, len(body)-len(prefix)+1)
				return
			}
			scan.pos += at + len(prefix)
			sm.nameStart = scan.pos
		}

		at := strings.IndexByte(body[scan.pos:], '{')
		if at == -1 {
			scan.pos = len(body)
			return
		}
		scan.pos += at
		if name := strings.TrimSpace(body[sm.nameStart:scan.pos]); name != "" {
			delta := parsers.ResponseToolCallDelta{ID: newToolCallID(), Index: len(sm.startedCalls), Type: "function", Function: parsers.ResponseToolCallDeltaFunction{Name: name}}
			sm.toolCallDeltas = append(sm.toolCallDeltas, delta)
			sm.startedCalls = append(sm.startedCalls, delta)
		}
		sm.nameStart = 0
		if !scan.advance(body, quote) {
			return
		}
	}
}

// Flush drains tool-call content held while waiting for a closing marker.
func (sm *stateMachine) Flush() parsers.Result {
	if sm.pending != "" {
		sm.literal(sm.pending)
		sm.pending = ""
	}
	if len(sm.results) > 0 {
		return sm.pop()
	}
	if !sm.inToolCall {
		return parsers.Result{}
	}

	return sm.flushToolCall()
}

func (sm *stateMachine) flushToolCall() parsers.Result {
	body := sm.toolCallBuf.String()
	content := strings.Trim(body, "\n")
	sm.toolCallBuf.Reset()
	sm.scan = delimiterScan{}
	sm.nameStart = 0
	sm.inToolCall = false
	if strings.TrimSpace(content) == "" {
		content += "<empty-tool-call>"
	}
	if sm.tokenMode {
		body = decodeTokenText(body)
	}
	// Text-only callers receive a plain first body, but still need a
	// boundary before each sibling to prevent cross-frame repairs.
	if sm.tokenMode || sm.emittedFrame {
		content = tokenToolPrefix + content
	}
	sm.emittedFrame = true

	return parsers.Result{Channel: parsers.ChannelTool, Content: content + "\n", Literal: body, LiteralSet: true}
}
