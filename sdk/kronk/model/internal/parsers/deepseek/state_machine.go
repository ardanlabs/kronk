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
	detectedCalls  int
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
	sm.detectedCalls = 0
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
	case sm.inToolCall:
		sm.enqueue(sm.bufferToolContent(content))
	case sm.afterToolCall:
		content = strings.TrimLeft(content, " \t\r\n")
		switch {
		case strings.HasPrefix(content, toolCallsOpen), strings.HasPrefix(content, toolCallsOpenV41):
			sm.startToolCall(content)
			sm.enqueue(sm.completeBufferedTool())
		case strings.HasPrefix(toolCallsOpen, content), strings.HasPrefix(toolCallsOpenV41, content):
			sm.pending = content
		default:
			sm.afterToolCall = false
			sm.malformedTool = true
			sm.enqueue(parsers.Result{Channel: parsers.ChannelTool, Content: content})
		}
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
				sm.startToolCall(tail)
				sm.enqueue(sm.completeBufferedTool())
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

func (sm *stateMachine) startToolCall(content string) {
	sm.inToolCall = true
	sm.afterToolCall = false
	sm.markers = markersFor(content)
	sm.toolCallBuf.Reset()
	sm.toolCallBuf.WriteString(content)
	sm.detectedCalls = 0
	sm.updateToolCallDeltas()
}

func (sm *stateMachine) bufferToolContent(content string) parsers.Result {
	sm.toolCallBuf.WriteString(content)
	sm.updateToolCallDeltas()
	return sm.completeBufferedTool()
}

func (sm *stateMachine) completeBufferedTool() parsers.Result {
	content := sm.toolCallBuf.String()
	closeAt := strings.LastIndex(content, sm.markers.toolCallsClose)
	if closeAt == -1 {
		return parsers.Result{}
	}

	end := closeAt + len(sm.markers.toolCallsClose)
	complete := content[:end]
	remainder := content[end:]
	sm.toolCallBuf.Reset()
	sm.toolCallBuf.WriteString(remainder)
	sm.inToolCall = remainder != ""
	sm.afterToolCall = remainder == ""
	sm.detectedCalls = countInvokeOpeners(remainder, sm.markers.invokeOpen)
	return parsers.Result{Channel: parsers.ChannelTool, Content: complete}
}

func countInvokeOpeners(content, marker string) int {
	count := 0
	for offset := 0; ; count++ {
		invokeAt := strings.Index(content[offset:], marker)
		if invokeAt == -1 {
			return count
		}
		offset += invokeAt + len(marker)
	}
}

func (sm *stateMachine) updateToolCallDeltas() {
	content := sm.toolCallBuf.String()
	offset := 0
	seen := 0
	for {
		invokeAt := strings.Index(content[offset:], sm.markers.invokeOpen)
		if invokeAt == -1 {
			return
		}
		invokeAt += offset
		openerEnd := strings.IndexByte(content[invokeAt:], '>')
		if openerEnd == -1 {
			return
		}
		openerEnd += invokeAt
		if seen >= sm.detectedCalls {
			attributes, err := parseElementAttributes(content[invokeAt:openerEnd+1], sm.markers.invokeOpen, ">", "name")
			if err == nil {
				sm.addToolCallDelta(attributes["name"])
			}
		}
		seen++
		offset = openerEnd + 1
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
	sm.detectedCalls++
}
