package kimi

import (
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

// A Kimi tag is assembled from separate open/close, name and separator
// components. Only the components with dedicated tokens require provenance.
type stateMachine struct {
	special        map[string]bool
	status         parsers.Channel
	prefix         string
	tag            strings.Builder
	results        []parsers.Result
	tools          strings.Builder
	encoded        bool
	inTools        bool
	nextCall       int // First non-space byte after toolsOpen or callClose.
	messageClosed  bool
	malformedTool  bool
	toolCallDeltas []parsers.ResponseToolCallDelta
	startedCalls   []parsers.ResponseToolCallDelta
}

var components = [...]string{openToken, closeToken, sepToken, endOfMessage}

// SetTokenVocabulary resolves dedicated components once per slot.
func (sm *stateMachine) SetTokenVocabulary(isSpecial func(string) bool) {
	sm.special = make(map[string]bool)
	for _, component := range components {
		if isSpecial(component) {
			sm.special[component] = true
		}
	}
}

// ReasoningPrefixes lists assistant prefixes that open reasoning.
func (*stateMachine) ReasoningPrefixes() []string { return []string{thinkOpen} }

// ReasoningEndMarker permits completion only outside unrelated tags.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.status == parsers.ChannelReasoning && strings.HasPrefix(thinkClose, sm.tag.String()+sm.prefix) {
		return thinkClose
	}
	return ""
}

// Reset retains the vocabulary but clears all request state.
func (sm *stateMachine) Reset() {
	*sm = stateMachine{status: parsers.ChannelAnswer, special: sm.special}
}

// Classify accepts text framing, including synthetic reasoning prefixes.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	return sm.classify(content, nil)
}

// ClassifyToken accepts a dedicated component only as one complete special token.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	if special && sm.special[content] {
		sm.text(sm.prefix)
		sm.prefix = ""
		if content == endOfMessage {
			sm.drainTag()
			return sm.pop(), true
		}
		eog := sm.component(content, "")
		return sm.pop(), eog
	}
	return sm.classify(content, sm.special)
}

// Consume the entire piece before returning its first result. A single piece
// may cross several channels, even when no more tokens follow it.
func (sm *stateMachine) classify(content string, dedicated map[string]bool) (parsers.Result, bool) {
	content = sm.prefix + content
	sm.prefix = ""
	start := 0
	for i := 0; i < len(content); i++ {
		if content[i] != '<' {
			continue
		}
		for _, marker := range components {
			if dedicated[marker] {
				continue
			}
			if strings.HasPrefix(marker, content[i:]) && len(content)-i < len(marker) {
				sm.text(content[start:i])
				sm.prefix = content[i:]
				return sm.pop(), false
			}
			if strings.HasPrefix(content[i:], marker) {
				sm.text(content[start:i])
				start = i + len(marker)
				if sm.component(marker, content[start:]) {
					return sm.pop(), true
				}
				i = start - 1
				break
			}
		}
	}
	sm.text(content[start:])
	return sm.pop(), false
}

func (sm *stateMachine) text(content string) {
	if content == "" {
		return
	}
	if sm.status == parsers.ChannelTool && sm.encoded {
		content = escapeText.Replace(content)
	}
	if sm.tag.Len() != 0 {
		sm.tag.WriteString(content)
		return
	}
	sm.data(content)
}

func (sm *stateMachine) data(content string) {
	switch {
	case sm.inTools:
		sm.tools.WriteString(content)
	case sm.status == parsers.ChannelTool:
		// Once tools close, only whitespace, another block or a message
		// trailer is valid. Keep bad tails so final decoding fails closed.
		if !sm.malformedTool && strings.Trim(content, " \t\r\n") == "" {
			return
		}
		sm.malformedTool = true
		sm.emitTool(content)
	default:
		sm.results = append(sm.results, parsers.Result{Channel: sm.status, Content: content})
	}
}

func (sm *stateMachine) component(marker, tail string) bool {
	if sm.malformedTool {
		sm.text(marker)
		return false
	}
	if marker == sepToken && sm.tag.Len() != 0 {
		sm.tag.WriteString(marker)
		tag := sm.tag.String()
		sm.tag.Reset()
		sm.classifyTag(tag)
		return false
	}
	sm.drainTag()
	switch marker {
	case openToken, closeToken:
		sm.tag.WriteString(marker)
	case endOfMessage:
		// Text-mode EOM inside a tool argument is payload, not a trailer.
		if sm.status != parsers.ChannelTool || !sm.inTools && strings.TrimSpace(tail) == "" {
			return true
		}
		sm.data(marker)
	default:
		sm.data(marker)
	}
	return false
}

func (sm *stateMachine) drainTag() {
	if sm.tag.Len() != 0 {
		sm.data(sm.tag.String())
		sm.tag.Reset()
	}
}

func (sm *stateMachine) classifyTag(tag string) {
	if sm.inTools {
		start := sm.tools.Len()
		sm.tools.WriteString(tag)
		switch {
		case tag == toolsClose:
			sm.inTools = false
			sm.emitTool(sm.tools.String())
			sm.tools.Reset()
		case tag == callClose:
			sm.nextCall = sm.tools.Len()
		case hasKimiElementPrefix(tag, callOpen):
			// Remember the first candidate. Literal call tags in its arguments
			// must not rescan the whitespace before it or announce another call.
			sm.nextCall = skipSpace(sm.tools.String(), sm.nextCall)
			if sm.nextCall != start {
				return
			}
			attrs, err := parseElementAttributes(tag, callOpen, sepToken, "tool", "index")
			if err == nil {
				sm.addToolCallDelta(decodeText(attrs["tool"], sm.encoded))
			}
		}
		return
	}

	if sm.status == parsers.ChannelTool {
		switch {
		case !sm.messageClosed && tag == messageClose:
			sm.messageClosed = true
		case !sm.messageClosed && tag == toolsOpen:
			sm.inTools = true
			sm.tools.WriteString(tag)
			sm.nextCall = sm.tools.Len()
		default:
			sm.data(tag)
		}
		return
	}

	switch tag {
	case thinkOpen:
		sm.status = parsers.ChannelReasoning
	case thinkClose, responseOpen, responseClose:
		sm.status = parsers.ChannelAnswer
	case toolsOpen:
		sm.status = parsers.ChannelTool
		sm.inTools = true
		sm.encoded = len(sm.special) != 0
		sm.tools.WriteString(tag)
		sm.nextCall = sm.tools.Len()
	}
}

func (sm *stateMachine) emitTool(content string) {
	r := parsers.Result{Channel: parsers.ChannelTool, Content: content}
	if sm.encoded {
		r.Literal = decodeText(content, true)
		r.LiteralSet = true
		if !sm.malformedTool {
			r.Content = tokenToolPrefix + content
		}
	}
	sm.results = append(sm.results, r)
}

func (sm *stateMachine) pop() parsers.Result {
	if len(sm.results) == 0 {
		return parsers.Result{}
	}
	r := sm.results[0]
	if len(sm.results) == 1 {
		sm.results[0] = parsers.Result{}
		sm.results = sm.results[:0]
		return r
	}
	sm.results = sm.results[1:]
	// Keep adjacent complete blocks together as in the original text API,
	// but never attach a partial or malformed tail to the completed result.
	if r.Channel == parsers.ChannelTool && strings.HasSuffix(r.Content, toolsClose) && strings.HasSuffix(sm.results[0].Content, toolsClose) {
		var content, literal strings.Builder
		content.WriteString(r.Content)
		literal.WriteString(r.Literal)
		for len(sm.results) != 0 && strings.HasSuffix(sm.results[0].Content, toolsClose) {
			content.WriteString(sm.results[0].Content)
			literal.WriteString(sm.results[0].Literal)
			sm.results = sm.results[1:]
		}
		r.Content = content.String()
		r.Literal = literal.String()
	}
	return r
}

// Flush drains queued results before releasing genuinely incomplete framing.
func (sm *stateMachine) Flush() parsers.Result {
	if len(sm.results) != 0 {
		return sm.pop()
	}
	sm.text(sm.prefix)
	sm.prefix = ""
	sm.drainTag()
	if sm.inTools {
		sm.emitTool(sm.tools.String())
		sm.tools.Reset()
		sm.inTools = false
	}
	return sm.pop()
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
