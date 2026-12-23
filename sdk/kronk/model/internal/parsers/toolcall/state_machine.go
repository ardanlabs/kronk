package toolcall

import (
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

const thinkClose = "</think>"

var openMarkers = []string{"<tool_call>", "<|tool_call>"}
var closeMarkers = []string{"</tool_call>", "<tool_call|>"}

// stateMachine incrementally extracts marked JSON tool calls.
type stateMachine struct {
	// Vocabulary policy is slot-owned and survives request resets.
	specialMarkers map[string]bool

	status   parsers.Channel
	pending  string
	tool     strings.Builder
	inTool   bool
	toolDone bool
	inString bool
	escape   bool
	queue    parsers.ResultQueue
}

// ReasoningPrefixes lists assistant prefixes that open reasoning.
func (*stateMachine) ReasoningPrefixes() []string { return []string{"<think>"} }

// ReasoningEndMarker returns the closer only while reasoning is open.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.status == parsers.ChannelReasoning {
		return thinkClose
	}
	return ""
}

func (sm *stateMachine) Reset() {
	*sm = stateMachine{status: parsers.ChannelAnswer, specialMarkers: sm.specialMarkers}
}

func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	return sm.classify(content, false, false)
}

// SetTokenVocabulary resolves dedicated markers while preserving ordinary-text
// framing for templates such as Ripple's and the shared reasoning spellings.
func (sm *stateMachine) SetTokenVocabulary(isSpecial func(string) bool) {
	sm.specialMarkers = make(map[string]bool)
	for _, markers := range [][]string{openMarkers, closeMarkers, {"<think>", thinkClose}} {
		for _, marker := range markers {
			sm.specialMarkers[marker] = isSpecial(marker)
		}
	}
}

// ClassifyToken requires complete special-token provenance for dedicated markers.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	return sm.classify(content, true, special)
}

func (sm *stateMachine) classify(content string, tokenAware, special bool) (parsers.Result, bool) {
	tokenStart, tokenLen := len(sm.pending), len(content)
	sm.pending += content
	totalLen := len(sm.pending)
	markerAt := func(marker string) bool {
		return !tokenAware || !sm.specialMarkers[marker] ||
			(special && totalLen-len(sm.pending) == tokenStart && len(marker) == tokenLen)
	}
	for sm.pending != "" {
		if sm.inTool {
			marker, partial := matchingMarker(sm.pending, closeMarkers, markerAt)
			if !sm.inString && marker != "" {
				sm.pending = sm.pending[len(marker):]
				body := sm.tool.String()
				sm.tool.Reset()
				sm.inTool = false
				sm.toolDone = true
				literal := body
				if strings.Trim(body, " \t\r\n") == "" {
					body = "<empty-tool-call>"
				} else if !completeObjectSequence(body) {
					body += "<invalid-tool-call-boundary>"
				}
				sm.queue.Append(toolResult(body+"\n", literal))
				continue
			}
			if !sm.inString && partial {
				break
			}
			sm.consumeToolByte(sm.pending[0])
			sm.pending = sm.pending[1:]
			continue
		}

		marker := sm.scanText(markerAt)
		if marker == "" {
			break
		}
		sm.pending = sm.pending[len(marker):]
		switch marker {
		case "<think>":
			sm.status = parsers.ChannelReasoning
		case thinkClose:
			sm.status = parsers.ChannelAnswer
		default:
			sm.beginTool()
		}
	}

	return sm.queue.Pop(), false
}

// scanText keeps false prefixes in one span. Advance pending to each candidate
// so markerAt sees its original byte offset, including a previous token's tail.
func (sm *stateMachine) scanText(markerAt func(string) bool) string {
	if sm.toolDone {
		sm.pending = strings.TrimLeft(sm.pending, " \t\r\n")
		if sm.pending == "" {
			return ""
		}
		marker, partial := matchingMarker(sm.pending, openMarkers, markerAt)
		if marker == "" && !partial {
			sm.queue.Append(toolResult("<unexpected-content-after-tool>"+sm.pending, sm.pending))
			sm.pending = ""
		}
		return marker
	}

	text := sm.pending
	var marker string
	for sm.pending != "" {
		at := strings.IndexByte(sm.pending, '<')
		if at < 0 {
			sm.pending = ""
			break
		}
		sm.pending = sm.pending[at:]
		var partial bool
		marker, partial = matchingMarker(sm.pending, openMarkers, markerAt)
		if marker == "" && !partial {
			marker, partial = matchingMarker(sm.pending, []string{"<think>", thinkClose}, markerAt)
		}
		if marker != "" || partial {
			break
		}
		sm.pending = sm.pending[1:]
	}
	if n := len(text) - len(sm.pending); n > 0 {
		sm.queue.Append(parsers.Result{Channel: sm.status, Content: text[:n]})
	}
	return marker
}

func completeObjectSequence(body string) bool {
	remaining := strings.TrimLeft(body, " \t\r\n")
	if remaining == "" {
		return false
	}
	for remaining != "" {
		end := findJSONObjectEnd(remaining)
		if end < 0 {
			return false
		}
		remaining = strings.TrimLeft(remaining[end:], " \t\r\n")
	}
	return true
}

func matchingMarker(s string, markers []string, markerAt func(string) bool) (string, bool) {
	for _, marker := range markers {
		if markerAt(marker) && strings.HasPrefix(s, marker) {
			return marker, false
		}
	}
	for _, marker := range markers {
		if markerAt(marker) && strings.HasPrefix(marker, s) {
			return "", true
		}
	}
	return "", false
}

func (sm *stateMachine) beginTool() {
	sm.inTool = true
	sm.toolDone = false
	sm.tool.Reset()
	sm.inString = false
	sm.escape = false
	sm.status = parsers.ChannelTool
}

func (sm *stateMachine) consumeToolByte(c byte) {
	sm.tool.WriteByte(c)
	if sm.escape {
		sm.escape = false
		return
	}
	if sm.inString && c == '\\' {
		sm.escape = true
		return
	}
	if c == '"' {
		sm.inString = !sm.inString
		return
	}
	if sm.inString {
		return
	}
}

func toolResult(content, literal string) parsers.Result {
	return parsers.Result{Channel: parsers.ChannelTool, Content: content, Literal: literal, LiteralSet: true}
}

// Flush emits incomplete framing as invalid tool-channel evidence.
func (sm *stateMachine) Flush() parsers.Result {
	if result := sm.queue.Pop(); result != (parsers.Result{}) {
		return result
	}
	if !sm.inTool {
		if sm.pending != "" {
			content := sm.pending
			sm.pending = ""
			if sm.toolDone {
				return toolResult("<unexpected-content-after-tool>"+content, content)
			}
			return parsers.Result{Channel: sm.status, Content: content}
		}
		return parsers.Result{}
	}
	body := sm.tool.String() + sm.pending
	sm.tool.Reset()
	sm.pending = ""
	sm.inTool = false
	if body == "" {
		return toolResult("<tool_call>", "")
	}
	return toolResult(body+"<missing-tool-call-close>", body)
}
