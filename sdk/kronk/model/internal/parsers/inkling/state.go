package inkling

import (
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

type stateMachine struct {
	input   strings.Builder
	channel parsers.Channel
	output  parsers.ResultQueue
	ended   bool
	// Tool frames stay in input until EOG or Flush. The cursor scans only new
	// bytes, ignoring marker-like strings in JSON, including escaped quotes.
	cursor  int
	quoted  bool
	escaped bool
}

// ReasoningPrefixes lists assistant prefixes that open reasoning.
func (*stateMachine) ReasoningPrefixes() []string { return []string{thinking} }

// ReasoningEndMarker ends the thinking message without ending sampling.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.channel == parsers.ChannelReasoning {
		return endMessage
	}
	return ""
}

// Reset discards every retained byte and queued channel from the previous turn.
func (sm *stateMachine) Reset() { *sm = stateMachine{} }

// Classify consumes a piece independently of tokenizer boundaries.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	sm.input.WriteString(content)
	sm.consume(false)
	return sm.output.Pop(), sm.ended
}

// ClassifyToken recognizes message framing only as complete special tokens.
// Ordinary marker spellings remain payload, including inside tool arguments.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	framing := special && slices.Contains([]string{messageModel, thinking, text, invoke, endMessage, endSampling}, content)
	if framing && content == endSampling {
		sm.ConsumeVocabEOG(content)
		return sm.output.Pop(), sm.ended
	}
	if framing && !(sm.channel == parsers.ChannelTool && sm.quoted) {
		return sm.Classify(content)
	}
	switch sm.channel {
	case parsers.ChannelAnswer, parsers.ChannelReasoning:
		sm.emit(sm.channel, content)
	default:
		sm.appendTokenText(content)
	}
	return sm.output.Pop(), sm.ended
}

// appendTokenText keeps literal '<' out of the buffered frame syntax. In JSON
// strings the Unicode escape preserves the argument value; outside JSON it is
// invalid, so ordinary text cannot forge a tool frame or its terminators.
func (sm *stateMachine) appendTokenText(content string) {
	for content != "" {
		prefix, tail, found := strings.Cut(content, "<")
		sm.input.WriteString(prefix)
		if sm.channel == parsers.ChannelTool {
			sm.scanTools()
		}
		if !found {
			return
		}
		literal := `\u003c`
		if sm.escaped {
			// Do not repair an invalid JSON escape such as \< into a
			// valid escaped backslash followed by the letters u003c.
			literal = "<"
		}
		sm.input.WriteString(literal)
		if sm.channel == parsers.ChannelTool {
			sm.scanTools()
		}
		content = tail
	}
}

// ConsumeVocabEOG retains the native turn terminator for final validation.
func (sm *stateMachine) ConsumeVocabEOG(content string) {
	sm.input.WriteString(content)
	if content == endSampling && sm.channel == parsers.ChannelTool {
		// Native token identity is authoritative even with truncated JSON.
		sm.emit(parsers.ChannelTool, sm.input.String())
		sm.input.Reset()
		sm.ended = true
		return
	}
	sm.consume(false)
}

func (sm *stateMachine) consume(flush bool) {
	input := sm.input.String()
	for input != "" && !sm.ended {
		switch sm.channel {
		case parsers.ChannelNone:
			at, marker := nextMarker(input, thinking, text, invoke, endSampling)
			if at < 0 {
				if flush && strings.TrimSpace(input) != "" && input != messageModel {
					sm.emit(parsers.ChannelTool, input)
					input = ""
				}
				sm.retain(input)
				return
			}
			if marker == endSampling {
				if strings.TrimSpace(input[:at]) != "" {
					sm.emit(parsers.ChannelTool, input[:at])
				}
				input = input[at+len(marker):]
				sm.ended = true
				continue
			}
			if marker == invoke {
				// Accept the open assistant header used by earlier Inkling
				// templates, as well as Inkling 2's complete message prefix.
				if !strings.HasPrefix(input, messageModel) {
					sm.input.Reset()
					sm.input.WriteString(messageModel)
					sm.input.WriteString(input)
					input = sm.input.String()
				}
				sm.channel = parsers.ChannelTool
				continue
			}
			input = input[at+len(marker):]
			sm.channel = parsers.ChannelAnswer
			if marker == thinking {
				sm.channel = parsers.ChannelReasoning
			}
		case parsers.ChannelTool:
			sm.retain(input)
			sm.scanTools()
			if flush && !sm.ended {
				sm.emit(parsers.ChannelTool, input)
				sm.input.Reset()
			}
			return
		default:
			at, marker := nextMarker(input, endMessage, endSampling)
			if at < 0 {
				keep := 0
				if !flush {
					keep = max(partialSuffix(input, endMessage), partialSuffix(input, endSampling))
				}
				sm.emit(sm.channel, input[:len(input)-keep])
				sm.retain(input[len(input)-keep:])
				return
			}
			sm.emit(sm.channel, input[:at])
			input = input[at+len(marker):]
			sm.channel = parsers.ChannelNone
			sm.ended = marker == endSampling
		}
	}
	if sm.ended && input != "" {
		// Do not silently discard malformed continuations after a terminator.
		sm.emit(parsers.ChannelTool, input)
	}
	sm.input.Reset()
}

// retain drops consumed channels without recopying an unfinished frame.
func (sm *stateMachine) retain(suffix string) {
	if len(suffix) != sm.input.Len() {
		sm.input.Reset()
		sm.input.WriteString(suffix)
	}
}

func (sm *stateMachine) scanTools() {
	input := sm.input.String()
	for sm.cursor < len(input) {
		c := input[sm.cursor]
		if !sm.quoted && c == '<' {
			rest := input[sm.cursor:]
			if strings.HasPrefix(rest, endSampling) {
				sm.emit(parsers.ChannelTool, input)
				sm.input.Reset()
				sm.ended = true
				return
			}
			if strings.HasPrefix(endSampling, rest) {
				return
			}
		}
		switch {
		case sm.escaped:
			sm.escaped = false
		case sm.quoted && c == '\\':
			sm.escaped = true
		case c == '"':
			sm.quoted = !sm.quoted
		}
		sm.cursor++
	}
}

func (sm *stateMachine) emit(channel parsers.Channel, content string) {
	if content != "" {
		sm.output.Push(parsers.Result{Channel: channel, Content: content})
	}
}

// Flush drains trailing channels, including malformed or truncated tool frames.
func (sm *stateMachine) Flush() parsers.Result {
	if r := sm.output.Pop(); r != (parsers.Result{}) {
		return r
	}
	sm.consume(true)
	return sm.output.Pop()
}

func nextMarker(s string, markers ...string) (int, string) {
	idx, marker := -1, ""
	for _, candidate := range markers {
		if at := strings.Index(s, candidate); at >= 0 && (idx < 0 || at < idx) {
			idx, marker = at, candidate
		}
	}
	return idx, marker
}

func partialSuffix(s, marker string) int {
	for n := min(len(s), len(marker)-1); n > 0; n-- {
		if strings.HasSuffix(s, marker[:n]) {
			return n
		}
	}
	return 0
}
