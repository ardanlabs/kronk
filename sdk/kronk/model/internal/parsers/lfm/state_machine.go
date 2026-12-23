package lfm

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"uuid"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

type stateMachine struct {
	// Vocabulary policy belongs to the slot and survives request resets.
	specialMarkers map[string]bool
	toolDone       bool
	tokenAware     bool

	channel parsers.Channel
	pending string
	tool    strings.Builder
	inTool  bool
	quote   byte
	escaped bool
	queue   parsers.ResultQueue

	deltas    []parsers.ResponseToolCallDelta
	started   []parsers.ResponseToolCallDelta
	seen      int
	discovery callDiscovery
	callBase  int // Ordinal of the first call in the current wrapper.
}

// ReasoningPrefixes lists assistant prefixes that open reasoning.
func (*stateMachine) ReasoningPrefixes() []string { return []string{thinkOpen} }

// ReasoningEndMarker excludes tool payloads, which retain the preceding channel.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.channel == parsers.ChannelReasoning && !sm.inTool && !sm.toolDone {
		return thinkClose
	}
	return ""
}

// Reset returns the state machine to its initial state.
func (sm *stateMachine) Reset() {
	sm.toolDone = false
	sm.tokenAware = false
	sm.channel = parsers.ChannelAnswer
	sm.pending = ""
	sm.tool.Reset()
	sm.inTool = false
	sm.quote = 0
	sm.escaped = false
	sm.queue = parsers.ResultQueue{}
	sm.deltas = nil
	sm.started = nil
	sm.seen = 0
	sm.discovery = callDiscovery{}
	sm.callBase = 0
}

// Classify classifies one decoded output fragment.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	return sm.classify(content, false, false)
}

// SetTokenVocabulary resolves which framing markers require native provenance.
func (sm *stateMachine) SetTokenVocabulary(isSpecial func(string) bool) {
	sm.specialMarkers = make(map[string]bool)
	for _, marker := range []string{toolOpen, toolClose, thinkOpen, thinkClose} {
		sm.specialMarkers[marker] = isSpecial(marker)
	}
}

// ClassifyToken accepts dedicated markers only as complete special tokens.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	return sm.classify(content, true, special)
}

func (sm *stateMachine) classify(content string, tokenAware, special bool) (parsers.Result, bool) {
	sm.tokenAware = tokenAware
	text := sm.pending + content
	tokenStart, totalLen := len(sm.pending), len(text)
	markerAt := func(marker string, pos int) bool {
		return !tokenAware || !sm.specialMarkers[marker] ||
			(special && pos == tokenStart && len(marker) == len(content))
	}
	sm.process(text, tokenAware, func(marker string, pos, remaining int) bool {
		if pos < 0 {
			return !tokenAware || !sm.specialMarkers[marker]
		}
		return markerAt(marker, totalLen-remaining+pos)
	})
	return sm.queue.Pop(), false
}

func (sm *stateMachine) process(text string, tokenAware bool, markerAt func(string, int, int) bool) {
	sm.pending = ""
	for text != "" {
		if sm.inTool {
			closeAt, safeAt, ok := sm.toolCloser(text, markerAt)
			if !ok {
				sm.tool.WriteString(text[:safeAt])
				sm.pending = text[safeAt:]
				sm.updateDeltas(sm.tool.String())
				return
			}
			sm.tool.WriteString(text[:closeAt])
			body := sm.tool.String()
			sm.updateDeltas(body)
			literal := toolOpen + body + toolClose
			content := literal
			// Reserve every sibling, including calls without a start delta.
			calls, err := parseToolPayloadStrict(body)
			sm.callBase += max(len(calls), sm.seen)
			if tokenAware && err != nil {
				content = toolOpen + "<invalid-tool-payload>" + body + toolClose
			}
			sm.enqueue(toolResult(content, literal))
			sm.tool.Reset()
			sm.inTool = false
			sm.toolDone = true
			sm.quote = 0
			sm.escaped = false
			text = text[closeAt+len(toolClose):]
			continue
		}

		at, marker := nextMarker(text, markerAt)
		if marker == "" {
			at = partialMarkerSuffix(text, markerAt)
			if at < 0 {
				at = len(text)
			}
			sm.enqueueText(text[:at], tokenAware)
			sm.pending = text[at:]
			return
		}
		sm.enqueueText(text[:at], tokenAware)
		if tokenAware && sm.toolDone && marker != toolOpen {
			sm.enqueue(toolResult("<unexpected-content-after-tool>"+marker, marker))
		}
		text = text[at+len(marker):]
		switch marker {
		case thinkOpen:
			sm.channel = parsers.ChannelReasoning
		case thinkClose:
			sm.channel = parsers.ChannelAnswer
		case toolOpen:
			sm.inTool = true
			sm.toolDone = false
			sm.seen = 0
			sm.discovery = callDiscovery{}
		}
	}
}

func (sm *stateMachine) toolCloser(text string, markerAt func(string, int, int) bool) (int, int, bool) {
	for pos := 0; pos < len(text); pos++ {
		ch := text[pos]
		if sm.quote != 0 {
			if sm.escaped {
				sm.escaped = false
			} else if ch == '\\' {
				sm.escaped = true
			} else if ch == sm.quote {
				sm.quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			sm.quote = ch
			continue
		}
		if markerAt(toolClose, pos, len(text)) && strings.HasPrefix(text[pos:], toolClose) {
			return pos, pos, true
		}
	}
	if sm.quote != 0 || !markerAt(toolClose, -1, len(text)) {
		return 0, len(text), false
	}
	return 0, partialSuffix(text, toolClose), false
}

func (sm *stateMachine) enqueueText(content string, tokenAware bool) {
	if tokenAware && sm.toolDone {
		if strings.TrimSpace(content) != "" {
			sm.enqueue(toolResult("<unexpected-content-after-tool>"+content, content))
		}
		return
	}
	sm.enqueue(parsers.Result{Channel: sm.channel, Content: content})
}

func toolResult(content, literal string) parsers.Result {
	return parsers.Result{Channel: parsers.ChannelTool, Content: content, Literal: literal, LiteralSet: true}
}

func (sm *stateMachine) enqueue(result parsers.Result) {
	if result.Content == "" {
		return
	}
	sm.queue.Append(result)
}

// Flush drains queued content or an incomplete marker or tool block.
func (sm *stateMachine) Flush() parsers.Result {
	if result := sm.queue.Pop(); result != (parsers.Result{}) {
		return result
	}
	if sm.inTool {
		literal := toolOpen + sm.tool.String() + sm.pending
		content := literal
		if sm.tokenAware {
			content += "<missing-tool-close>"
		}
		sm.tool.Reset()
		sm.pending = ""
		sm.inTool = false
		sm.quote = 0
		sm.escaped = false
		return toolResult(content, literal)
	}
	if sm.pending == "" {
		return parsers.Result{}
	}
	content := sm.pending
	sm.pending = ""
	if sm.tokenAware && sm.toolDone {
		return toolResult("<unexpected-content-after-tool>"+content, content)
	}
	return parsers.Result{Channel: sm.channel, Content: content}
}

// ToolCallDeltas drains tool-call start deltas found by the latest classification.
func (sm *stateMachine) ToolCallDeltas() []parsers.ResponseToolCallDelta {
	deltas := sm.deltas
	sm.deltas = nil
	return deltas
}

// StartedToolCalls returns all tool calls announced for this request.
func (sm *stateMachine) StartedToolCalls() []parsers.ResponseToolCallDelta { return sm.started }

func (sm *stateMachine) updateDeltas(content string) {
	for _, callName := range sm.discovery.names(content) {
		delta := parsers.ResponseToolCallDelta{ID: "call_" + uuid.New().String(), Index: sm.callBase + sm.seen, Type: "function", Function: parsers.ResponseToolCallDeltaFunction{Name: callName}}
		sm.deltas = append(sm.deltas, delta)
		sm.started = append(sm.started, delta)
		sm.seen++
	}
}

// JSON starts wait for the entire value. Python starts fire as soon as the
// opening parenthesis arrives, even if the identifier spanned several pieces.
type callDiscovery struct {
	start, pos           int
	json, python         bool
	frame                parsers.JSONFrame
	depth                int
	quote                byte
	escaped, expectCall  bool
	identStart, identEnd int
}

func (d *callDiscovery) names(content string) []string {
	if !d.json && !d.python {
		body := strings.TrimLeftFunc(content[d.start:], unicode.IsSpace)
		d.start = len(content) - len(body)
		if body == "" || !utf8.FullRuneInString(body) {
			return nil
		}
		d.pos = max(d.pos, d.start)
		if body[0] == '[' {
			d.pos = skipWhitespace(content, max(d.pos, d.start+1))
			if d.pos == len(content) {
				return nil
			}
			d.depth = 1
		}
		d.json = content[d.pos] == '{'
		d.python = !d.json
		d.expectCall = true
	}
	if d.json {
		body := content[d.start:]
		end := d.frame.End(body)
		if end == 0 {
			return nil
		}
		var value any
		decoder := json.NewDecoder(strings.NewReader(body[:end]))
		decoder.UseNumber()
		if decoder.Decode(&value) != nil {
			return nil
		}
		var names []string
		collectJSONNames(value, &names)
		return names
	}
	return d.pythonNames(content)
}

func collectJSONNames(value any, names *[]string) {
	items := []any{value}
	if array, ok := value.([]any); ok {
		items = array
	}
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, nameOK := object["name"].(string)
		_, argsOK := object["arguments"].(map[string]any)
		if nameOK && name != "" && argsOK {
			*names = append(*names, name)
		}
	}
}

func (d *callDiscovery) pythonNames(content string) []string {
	var names []string
	for ; d.pos < len(content); d.pos++ {
		ch := content[d.pos]
		if d.quote != 0 {
			switch {
			case d.escaped:
				d.escaped = false
			case ch == '\\':
				d.escaped = true
			case ch == d.quote:
				d.quote = 0
			}
			continue
		}
		if d.identEnd != 0 {
			switch {
			case d.pos == d.identEnd && isIdent(ch):
				d.identEnd++
				continue
			case strings.ContainsRune(" \t\r\n", rune(ch)):
				continue
			case ch == '(':
				names = append(names, content[d.identStart:d.identEnd])
				d.expectCall = false
			}
			d.identEnd = 0
		} else if d.expectCall && (d.depth == 0 || d.depth == 1) && isIdentStart(ch) {
			d.identStart, d.identEnd = d.pos, d.pos+1
			continue
		}
		switch ch {
		case '\'', '"':
			d.quote = ch
		case '(', '[', '{':
			d.depth++
		case ')', '}', ']':
			d.depth--
		case ',':
			if d.depth == 1 || d.depth == 0 {
				d.expectCall = true
			}
		}
	}
	return names
}

func skipString(content string, pos int) int {
	quote := content[pos]
	for pos++; pos < len(content); pos++ {
		if content[pos] == '\\' {
			pos++
			continue
		}
		if content[pos] == quote {
			return pos + 1
		}
	}
	return pos
}

func nextMarker(content string, markerAt func(string, int, int) bool) (int, string) {
	at := len(content)
	var found string
	for _, marker := range []string{toolOpen, thinkOpen, thinkClose} {
		if pos := strings.Index(content, marker); pos >= 0 && pos < at && markerAt(marker, pos, len(content)) {
			at, found = pos, marker
		}
	}
	return at, found
}

func partialSuffix(content, marker string) int {
	for i := range content {
		if strings.HasPrefix(marker, content[i:]) {
			return i
		}
	}
	return len(content)
}

func partialMarkerSuffix(content string, markerAt func(string, int, int) bool) int {
	at := len(content)
	for _, marker := range []string{toolOpen, thinkOpen, thinkClose} {
		if markerAt(marker, -1, len(content)) {
			at = min(at, partialSuffix(content, marker))
		}
	}
	if at == len(content) {
		return -1
	}
	return at
}
