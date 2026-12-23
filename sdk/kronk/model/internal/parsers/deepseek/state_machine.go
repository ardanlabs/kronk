package deepseek

import (
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

// stateMachine classifies DeepSeek reasoning, answer, and DSML tool output.
// The pending prefix can belong to a reasoning tag or either DSML opener.
type stateMachine struct {
	status  parsers.Channel
	markers dsmlMarkers
	special map[string]bool

	pending       string
	toolCallBuf   strings.Builder
	inToolCall    bool
	afterToolCall bool
	malformedTool bool

	toolCallDeltas []parsers.ResponseToolCallDelta
	startedCalls   []parsers.ResponseToolCallDelta
	scanAt         int
	inInvoke       bool
	output         []parsers.Result
}

const (
	thinkOpen  = "<think>"
	thinkClose = "</think>"
)

// ReasoningPrefixes lists assistant prefixes that open reasoning.
func (*stateMachine) ReasoningPrefixes() []string { return []string{thinkOpen} }

// ReasoningEndMarker excludes DSML blocks, which retain the preceding status.
// A partial reasoning closer must stay active for reasoning-budget tracking.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.status == parsers.ChannelReasoning && !sm.inToolCall && !sm.afterToolCall && !sm.malformedTool &&
		(strings.HasPrefix(thinkClose, sm.pending) || strings.HasPrefix(thinkOpen, sm.pending)) {
		return thinkClose
	}
	return ""
}

// Reset returns the stateMachine to its initial state for reuse.
func (sm *stateMachine) Reset() {
	sm.status = parsers.ChannelAnswer
	sm.markers = dsmlMarkers{}
	sm.pending = ""
	sm.toolCallBuf.Reset()
	sm.inToolCall = false
	sm.afterToolCall = false
	sm.malformedTool = false
	sm.toolCallDeltas = nil
	sm.startedCalls = nil
	sm.scanAt = 0
	sm.inInvoke = false
	sm.output = nil
}

// SetTokenVocabulary records which reasoning markers require native controls.
func (sm *stateMachine) SetTokenVocabulary(isSpecial func(string) bool) {
	sm.special = map[string]bool{thinkOpen: isSpecial(thinkOpen), thinkClose: isSpecial(thinkClose)}
}

// ClassifyToken matches dedicated reasoning tags only as complete special tokens.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	available := [4]string{toolCallsOpen, toolCallsOpenV41}
	markers := available[:2]
	for _, marker := range [...]string{thinkOpen, thinkClose} {
		if !sm.special[marker] || special && content == marker {
			markers = append(markers, marker)
		}
	}
	return sm.classify(content, markers)
}

// Classify recognizes text markers and synthetic reasoning prefixes.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	return sm.classify(content, []string{toolCallsOpen, toolCallsOpenV41, thinkOpen, thinkClose})
}

func (sm *stateMachine) classify(content string, markers []string) (parsers.Result, bool) {
	content = sm.pending + content
	sm.pending = ""
	switch {
	case sm.malformedTool:
		sm.enqueue(parsers.Result{Channel: parsers.ChannelTool, Content: content})
	case sm.inToolCall, sm.afterToolCall:
		sm.bufferToolContent(content)
	default:
		sm.classifyContent(content, markers)
	}

	return sm.popOutput(), false
}

// Flush drains queued content, unresolved marker prefixes and incomplete tools.
func (sm *stateMachine) Flush() parsers.Result {
	if result := sm.popOutput(); result != (parsers.Result{}) {
		return result
	}

	if sm.inToolCall {
		content := sm.toolCallBuf.String()
		sm.toolCallBuf.Reset()
		sm.inToolCall = false
		return parsers.Result{Channel: parsers.ChannelTool, Content: content}
	}
	if sm.pending == "" {
		return parsers.Result{}
	}

	channel := sm.status
	if sm.afterToolCall {
		channel = parsers.ChannelTool
		sm.afterToolCall = false
	}
	result := parsers.Result{Channel: channel, Content: sm.pending}
	sm.pending = ""

	return result
}

// ToolCallDeltas drains tool-call activity deltas discovered since the last
// call.
func (sm *stateMachine) ToolCallDeltas() []parsers.ResponseToolCallDelta {
	deltas := sm.toolCallDeltas
	sm.toolCallDeltas = nil
	return deltas
}

// StartedToolCalls returns all tool-call identities discovered in this request.
func (sm *stateMachine) StartedToolCalls() []parsers.ResponseToolCallDelta {
	return sm.startedCalls
}

func (sm *stateMachine) classifyContent(content string, markers []string) {
	start := 0
	for i := 0; i < len(content); i++ {
		if content[i] != '<' {
			continue
		}
		tail := content[i:]
		for _, marker := range markers {
			if !strings.HasPrefix(tail, marker) && !strings.HasPrefix(marker, tail) {
				continue
			}
			if start < i {
				sm.enqueue(parsers.Result{Channel: sm.status, Content: content[start:i]})
			}
			if len(tail) < len(marker) {
				sm.pending = tail
				return
			}
			switch marker {
			case thinkOpen:
				sm.status = parsers.ChannelReasoning
			case thinkClose:
				sm.status = parsers.ChannelAnswer
			default:
				sm.bufferToolContent(tail)
				return
			}
			start = i + len(marker)
			i = start - 1
			break
		}
	}
	if start < len(content) {
		sm.enqueue(parsers.Result{Channel: sm.status, Content: content[start:]})
	}
}

func (sm *stateMachine) enqueue(result parsers.Result) {
	if result != (parsers.Result{}) {
		sm.output = append(sm.output, result)
	}
}

func (sm *stateMachine) popOutput() parsers.Result {
	if len(sm.output) == 0 {
		return parsers.Result{}
	}

	result := sm.output[0]
	sm.output = sm.output[1:]
	return result
}

// Each complete block owns its dialect and discovery cursor. Return adjacent
// complete blocks together, but keep a partial sibling for the next piece.
func (sm *stateMachine) bufferToolContent(content string) {
	searchAt := 0
	if sm.inToolCall {
		// Only a split closer can begin before the new piece.
		searchAt = max(0, sm.toolCallBuf.Len()-len(sm.markers.toolCallsClose)+1)
		sm.toolCallBuf.WriteString(content)
		content = sm.toolCallBuf.String()
	}
	remaining := content
	complete := 0
	for remaining != "" {
		if !sm.inToolCall {
			remaining = strings.TrimLeft(remaining, " \t\r\n")
			sm.markers = markersFor(remaining)
			if !strings.HasPrefix(remaining, sm.markers.toolCallsOpen) {
				break
			}
			sm.inToolCall = true
			sm.afterToolCall = false
			sm.scanAt = len(sm.markers.toolCallsOpen)
			sm.inInvoke = false
		}

		closeAt := strings.Index(remaining[searchAt:], sm.markers.toolCallsClose)
		if closeAt == -1 {
			sm.updateToolCallDeltas(remaining)
			if sm.toolCallBuf.Len() == 0 {
				sm.toolCallBuf.WriteString(remaining)
			}
			break
		}
		closeAt += searchAt
		sm.updateToolCallDeltas(remaining[:closeAt])
		sm.toolCallBuf.Reset()
		sm.inToolCall = false
		sm.afterToolCall = true
		remaining = remaining[closeAt+len(sm.markers.toolCallsClose):]
		complete = len(content) - len(remaining)
		searchAt = 0
	}
	if complete != 0 {
		sm.enqueue(parsers.Result{Channel: parsers.ChannelTool, Content: content[:complete]})
	}
	if sm.inToolCall || remaining == "" {
		return
	}
	if strings.HasPrefix(toolCallsOpen, remaining) || strings.HasPrefix(toolCallsOpenV41, remaining) {
		sm.pending = remaining
		return
	}
	sm.afterToolCall = false
	sm.malformedTool = true
	sm.enqueue(parsers.Result{Channel: parsers.ChannelTool, Content: remaining})
}

// As in parseDSMLBody, only whitespace can precede the next invoke. Once
// announced, skip the whole body even if a parameter contains another opener.
func (sm *stateMachine) updateToolCallDeltas(block string) {
	for sm.scanAt < len(block) {
		if sm.inInvoke {
			_, rest, ok := strings.Cut(block[sm.scanAt:], sm.markers.invokeClose)
			if !ok {
				sm.scanAt = max(sm.scanAt, len(block)-len(sm.markers.invokeClose)+1)
				return
			}
			sm.scanAt = len(block) - len(rest)
			sm.inInvoke = false
		}
		sm.scanAt = skipDSMLSpace(block, sm.scanAt)
		tail := block[sm.scanAt:]
		if !hasDSMLElementPrefix(tail, sm.markers.invokeOpen) {
			return
		}
		end := strings.IndexByte(tail, '>')
		if end == -1 {
			return
		}
		attributes, err := parseElementAttributes(tail[:end+1], sm.markers.invokeOpen, ">", "name")
		if err != nil {
			return
		}
		sm.addToolCallDelta(attributes["name"])
		sm.scanAt += end + 1
		sm.inInvoke = true
	}
}

func (sm *stateMachine) addToolCallDelta(name string) {
	delta := parsers.ResponseToolCallDelta{
		ID:    newToolCallID(),
		Index: len(sm.startedCalls),
		Type:  "function",
		Function: parsers.ResponseToolCallDeltaFunction{
			Name: name,
		},
	}
	sm.toolCallDeltas = append(sm.toolCallDeltas, delta)
	sm.startedCalls = append(sm.startedCalls, delta)
}
