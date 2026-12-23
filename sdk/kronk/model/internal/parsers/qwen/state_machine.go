package qwen

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

// stateMachine is a per-slot streaming state machine for Qwen models. It
// recognizes:
//
//   - <think>…</think>       reasoning wrap
//   - <tool_call>…</tool_call> JSON envelope (also <|tool_call>/<tool_call|>)
//   - <function=name>…</function> direct XML format (Qwen-Coder)
//
// The split-tag lookahead handles tokenizers that fragment "<function=" into
// "<", "f", "function", "=", etc.
type stateMachine struct {
	status parsers.Channel

	// Vocabulary policy survives Reset; request state never does.
	specialMarkers map[string]bool

	// Tool-call accumulation across tokens.
	toolCallBuf  strings.Builder
	inToolCall   bool
	wrappedTool  bool
	frame        toolFrame
	toolCallDone bool // After a complete call; whitespace and another opener avoid EOG.

	// Retain only a possible delimiter prefix and up to two separator newlines.
	// A decoded piece can cross channels; queue its results in emission order.
	pending string
	results parsers.ResultQueue

	// OpenAI-compatible activity deltas for tool-call starts.
	toolCallDeltas []parsers.ResponseToolCallDelta
	startedCalls   []parsers.ResponseToolCallDelta
	deltaCallID    string
	deltaCallIndex int
}

const thinkClose = "</think>"

// ReasoningPrefixes lists assistant prefixes that open reasoning.
func (*stateMachine) ReasoningPrefixes() []string { return []string{"<think>"} }

// ReasoningEndMarker returns the closer only while reasoning is open.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.status == parsers.ChannelReasoning {
		return thinkClose
	}
	return ""
}

// Reset returns the stateMachine to its initial state for reuse on a new
// request.
func (sm *stateMachine) Reset() {
	sm.status = parsers.ChannelAnswer
	sm.toolCallBuf.Reset()
	sm.inToolCall = false
	sm.wrappedTool = false
	sm.frame = toolFrame{}
	sm.toolCallDone = false
	sm.pending = ""
	sm.results = parsers.ResultQueue{}
	sm.toolCallDeltas = nil
	sm.startedCalls = nil
	sm.deltaCallID = ""
	sm.deltaCallIndex = 0
}

// Classify classifies a single decoded token's content.
//
// Behavior is undefined if Classify is called after a previous call returned
// eog=true. Reset must be invoked between requests.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	sm.consume(content, false, false)
	return sm.results.Pop(), false
}

// SetTokenVocabulary resolves framing once per slot. Qwen XML tags may be
// ordinary text, whereas LFM3 also gives those tags dedicated tokens.
func (sm *stateMachine) SetTokenVocabulary(isSpecial func(string) bool) {
	sm.specialMarkers = make(map[string]bool)
	for _, marker := range []string{"<think>", thinkClose, "<tool_call>", "</tool_call>", "<|tool_call>", "<tool_call|>", "<function=", "</function>"} {
		sm.specialMarkers[marker] = isSpecial(marker)
	}
}

// ClassifyToken recognizes dedicated framing only as a complete special token.
// Delimiters absent from the special vocabulary retain text-based matching.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	sm.consume(content, true, special)
	return sm.results.Pop(), false
}

func (sm *stateMachine) consume(content string, tokenAware, special bool) {
	tokenStart, tokenLen := len(sm.pending), len(content)
	markerAt := func(marker string, offset int) bool {
		// Only native controls can interrupt a quoted JSON string.
		if tokenAware && sm.specialMarkers[marker] {
			return special && offset == tokenStart && len(marker) == tokenLen
		}
		return !sm.inToolCall || !sm.frame.quoted
	}
	content = sm.pending + content
	sm.pending = ""
	for content != "" {
		if sm.inToolCall {
			previousLen := sm.toolCallBuf.Len()
			sm.toolCallBuf.WriteString(content)
			accumulated := sm.toolCallBuf.String()
			markers := []string{"</function>"}
			if sm.wrappedTool {
				markers = []string{"</tool_call>", "<tool_call|>"}
			}
			// Check at '>' so a split closer needs no replay of quoted bytes.
			end, closer := 0, ""
			for i := previousLen; i < len(accumulated) && closer == ""; i++ {
				if sm.wrappedTool {
					sm.frame.advance(accumulated[i])
				}
				if accumulated[i] != '>' && accumulated[i] != '=' {
					continue
				}
				if sm.frame.first != '{' && tokenAware {
					marker := "</function>"
					if accumulated[i] == '=' {
						marker = "<function="
					}
					offset := i + 1 - len(marker)
					if sm.specialMarkers[marker] && strings.HasSuffix(accumulated[:i+1], marker) && !markerAt(marker, offset-previousLen) {
						sm.frame.literalXML = append(sm.frame.literalXML, offset)
					}
				}
				if accumulated[i] != '>' {
					continue
				}
				for _, marker := range markers {
					offset := i + 1 - len(marker)
					if strings.HasSuffix(accumulated[:i+1], marker) && markerAt(marker, offset-previousLen) {
						end, closer = offset, marker
						break
					}
				}
			}
			if closer == "" {
				sm.updateToolCallDeltas()
				return
			}
			payloadEnd := end
			if !sm.wrappedTool {
				payloadEnd += len(closer)
			}
			sm.toolCallBuf.Reset()
			sm.toolCallBuf.WriteString(accumulated[:payloadEnd])
			sm.updateToolCallDeltas()
			sm.results.Push(sm.completeToolCall())
			tokenStart -= end + len(closer) - previousLen
			content = accumulated[end+len(closer):]
			continue
		}

		markers := []string{"<tool_call>", "<|tool_call>", "<function=", "<think>", thinkClose}
		if sm.status == parsers.ChannelTool {
			markers = markers[:3]
		}
		if sm.toolCallDone {
			trimmed := strings.TrimLeft(content, " \t\r\n")
			tokenStart -= len(content) - len(trimmed)
			content = trimmed
		}
		matched := false
		for i := 0; i < len(content); i++ {
			for _, marker := range markers {
				if !markerAt(marker, i) {
					continue
				}
				if strings.HasPrefix(content[i:], marker) {
					before := content[:i]
					// Consume only the template's exact newline separators,
					// not arbitrary trailing whitespace or extra blank lines.
					if marker == thinkClose && sm.status == parsers.ChannelReasoning {
						before = strings.TrimSuffix(before, "\n")
					} else if sm.status == parsers.ChannelAnswer && marker != "<think>" && marker != thinkClose {
						before = strings.TrimSuffix(strings.TrimSuffix(before, "\n"), "\n")
					}
					sm.emit(before)
					tokenStart -= i + len(marker)
					content = content[i+len(marker):]
					switch marker {
					case "<think>":
						sm.status = parsers.ChannelReasoning
					case thinkClose:
						sm.status = parsers.ChannelAnswer
					case "<function=":
						sm.startToolCall(false, marker)
					default:
						sm.startToolCall(true, "")
					}
					matched = true
					break
				}
				if strings.HasPrefix(marker, content[i:]) {
					sm.retain(content, i)
					return
				}
			}
			if matched {
				break
			}
			// Once tooling starts, unexpected continuation belongs to the
			// tool parser, not answer text. Never discard a failed prefix.
			if sm.status == parsers.ChannelTool {
				// A bare object or ordinary dedicated opener could otherwise
				// parse as another sibling after concatenation.
				if content[0] == '{' || (content[0] == '<' && tokenAware && sm.specialMarkers["<function="]) {
					sm.results.Push(toolResult("!"+content, content))
				} else {
					sm.emit(content)
				}
				sm.toolCallDone = false
				return
			}
		}
		if !matched {
			sm.retain(content, len(content))
			return
		}
	}
}

// toolFrame tracks quotes only in JSON envelopes. Wrapped XML parameter
// values may contain unmatched quotes without affecting their delimiters.
type toolFrame struct {
	discovery  nameDiscovery
	first      byte
	quoted     bool
	escaped    bool
	literalXML []int // Offsets of ordinary spellings of dedicated XML controls.
}

func (f *toolFrame) advance(c byte) {
	if f.first == 0 && c != ' ' && c != '\t' && c != '\r' && c != '\n' {
		f.first = c
	}
	if f.first != '{' {
		return
	}
	switch {
	case f.escaped:
		f.escaped = false
	case f.quoted && c == '\\':
		f.escaped = true
	case c == '"':
		f.quoted = !f.quoted
	}
}

func (sm *stateMachine) retain(content string, end int) {
	// A newline cannot be emitted until the following delimiter is known.
	for range 2 {
		if end > 0 && content[end-1] == '\n' {
			end--
		}
	}
	sm.emit(content[:end])
	sm.pending = content[end:]
}

func (sm *stateMachine) emit(content string) {
	if content != "" {
		sm.results.Push(parsers.Result{Channel: sm.status, Content: content})
	}
}

func (sm *stateMachine) startToolCall(wrapped bool, content string) {
	sm.status = parsers.ChannelTool
	sm.inToolCall = true
	sm.wrappedTool = wrapped
	sm.frame = toolFrame{}
	sm.toolCallDone = false
	sm.toolCallBuf.Reset()
	sm.toolCallBuf.WriteString(content)
	sm.deltaCallID = ""
	sm.updateToolCallDeltas()
	sm.results.Push(parsers.Result{Channel: parsers.ChannelTool})
}

func (sm *stateMachine) completeToolCall() parsers.Result {
	raw := sm.toolCallBuf.String()
	literal := strings.Trim(raw, "\n")
	if literal != "" {
		literal += "\n"
	}
	content := literal
	if len(sm.frame.literalXML) > 0 || (sm.frame.first != '{' && strings.Contains(raw, "<\x00")) {
		content = strings.Trim(sm.frame.escapeXML(raw), "\n") + "\n"
	}
	count := frameCallCount(content)
	if count == 0 {
		// Neither grammar accepts '!' between calls. A lone opener or
		// empty wrapper must also leave nonempty evidence at finish.
		content = "!" + content
		if sm.deltaCallID != "" {
			count = 1
		}
	}

	sm.toolCallBuf.Reset()
	sm.inToolCall = false
	sm.wrappedTool = false
	sm.toolCallDone = true
	// Only the first name streams, but every sibling occupies an index.
	sm.deltaCallIndex += count

	return toolResult(content, literal)
}

func toolResult(content, literal string) parsers.Result {
	result := parsers.Result{Channel: parsers.ChannelTool, Content: content}
	if literal != content {
		result.Literal = literal
		result.LiteralSet = true
	}
	return result
}

// frameCallCount returns zero for an empty or incomplete frame.
// JSON decoding and escape repair still belong to the terminal parser.
func frameCallCount(content string) int {
	content = strings.TrimLeft(content, " \t\r\n")
	if strings.HasPrefix(content, "<function=") {
		calls := parseQwenXML(content)
		if calls[0].Status != 0 {
			return 0
		}
		return len(calls)
	}
	count := 0
	for content != "" {
		if content[0] != '{' {
			return 0
		}
		end := findJSONObjectEnd(content)
		if end < 0 {
			return 0
		}
		count++
		content = strings.TrimLeft(content[end:], " \t\r\n")
	}
	return count
}

// escapeXML keeps ordinary marker text out of the terminal XML grammar. Quote
// an existing escape too, so arbitrary parameter text survives the round trip.
func (f *toolFrame) escapeXML(raw string) string {
	var escaped strings.Builder
	escaped.Grow(len(raw) + len(f.literalXML))
	start := 0
	for _, offset := range f.literalXML {
		escaped.WriteString(strings.ReplaceAll(raw[start:offset], "<\x00", "<\x00\x00"))
		escaped.WriteString("<\x00")
		start = offset + 1
	}
	escaped.WriteString(strings.ReplaceAll(raw[start:], "<\x00", "<\x00\x00"))
	return escaped.String()
}

// ToolCallDeltas drains OpenAI-compatible tool-call deltas produced by the
// most recent Classify call.
func (sm *stateMachine) ToolCallDeltas() []parsers.ResponseToolCallDelta {
	deltas := sm.toolCallDeltas
	sm.toolCallDeltas = nil
	return deltas
}

// StartedToolCalls returns the tool-call identities emitted during the current
// request.
func (sm *stateMachine) StartedToolCalls() []parsers.ResponseToolCallDelta {
	return sm.startedCalls
}

func (sm *stateMachine) updateToolCallDeltas() {
	if sm.deltaCallID != "" || sm.frame.discovery.done {
		return
	}
	name := sm.frame.discovery.name(sm.toolCallBuf.String())
	if name == "" {
		return
	}
	if len(sm.frame.literalXML) != 0 && sm.frame.literalXML[0] == sm.frame.discovery.start {
		return
	}

	sm.deltaCallID = newToolCallID()
	delta := parsers.ResponseToolCallDelta{
		ID:    sm.deltaCallID,
		Index: sm.deltaCallIndex,
		Type:  "function",
		Function: parsers.ResponseToolCallDeltaFunction{
			Name: name,
		},
	}
	sm.toolCallDeltas = append(sm.toolCallDeltas, delta)
	sm.startedCalls = append(sm.startedCalls, delta)
}

// nameDiscovery resumes at the next uninspected byte. Unlike terminal parsing,
// discovery announces the first top-level name before its object closes.
type nameDiscovery struct {
	start, pos, depth, quoteStart             int
	quoted, escaped, nameKey, nameValue, done bool
}

func (d *nameDiscovery) name(content string) string {
	body := strings.TrimLeftFunc(content[d.start:], unicode.IsSpace)
	d.start = len(content) - len(body)
	if body == "" || !utf8.FullRuneInString(body) {
		return ""
	}
	if body[0] == '{' {
		return d.jsonName(body)
	}
	const prefix = "<function="
	if len(body) < len(prefix) {
		return ""
	}
	if !strings.HasPrefix(body, prefix) {
		d.done = true
		return ""
	}
	// Completing a split wrapper strips previously buffered closer bytes.
	if d.pos >= len(body) {
		return ""
	}
	end := strings.IndexByte(body[d.pos:], '>')
	if end < 0 {
		d.pos = len(body)
		return ""
	}
	d.done = true
	return strings.TrimSpace(body[len(prefix) : d.pos+end])
}

func (d *nameDiscovery) jsonName(body string) string {
	for ; d.pos < len(body); d.pos++ {
		c := body[d.pos]
		if d.quoted {
			switch {
			case d.escaped:
				d.escaped = false
			case c == '\\':
				d.escaped = true
			case c == '"':
				d.quoted = false
				if d.depth != 1 {
					continue
				}
				var text string
				if err := json.Unmarshal([]byte(body[d.quoteStart:d.pos+1]), &text); err != nil {
					d.done = true
					return ""
				}
				if d.nameValue {
					d.done = true
					return strings.TrimPrefix(text, ".")
				}
				d.nameKey = text == "name"
			}
			continue
		}
		if strings.ContainsRune(" \t\r\n", rune(c)) {
			continue
		}
		if d.nameValue && c != '"' {
			d.done = true
			return ""
		}
		switch c {
		case '{':
			d.depth++
		case '}':
			d.depth--
		case ':':
			d.nameValue = d.nameKey
		case '"':
			d.quoted = true
			d.quoteStart = d.pos
		}
		d.nameKey = false
	}
	return ""
}

// Flush drains queued channel transitions, then any unresolved delimiter prefix
// or tool call. At final EOF a partial delimiter is ordinary channel content.
func (sm *stateMachine) Flush() parsers.Result {
	if result := sm.results.Pop(); result != (parsers.Result{}) {
		return result
	}
	if sm.pending != "" {
		result := parsers.Result{Channel: sm.status, Content: sm.pending}
		sm.pending = ""
		return result
	}
	if sm.inToolCall {
		return sm.completeToolCall()
	}

	return parsers.Result{}
}
