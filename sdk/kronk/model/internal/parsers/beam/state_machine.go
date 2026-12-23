package beam

import (
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

const (
	startMarker   = "<|start|>"
	endMarker     = "<|end|>"
	messageMarker = "<|message|>"
	parameterOpen = "<rfl:parameter name=\""
	parameterEnd  = "\n</rfl:parameter>"
)

var frameMarkers = []string{
	startMarker, endMarker, "<|call|>", "<|return|>",
	"<|endoftext|>", "<|im_end|>", "<|fim_pad|>", "<|repo_name|>", "<|file_sep|>",
}

// stateMachine retains complete native tool frames until final validation.
// Ordinary reasoning and answer text can be emitted as soon as it arrives.
type stateMachine struct {
	input    string
	pending  strings.Builder
	scanner  toolScanner
	header   string
	tooling  string
	channel  parsers.Channel
	inHeader bool
	output   parsers.ResultQueue
}

// ReasoningPrefixes excludes assistant headers with tool recipients.
func (*stateMachine) ReasoningPrefixes() []string {
	return []string{"assistant<|channel|>analysis<|message|>"}
}

// ReasoningEndMarker ends only recipient-free analysis messages.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.channel == parsers.ChannelReasoning {
		return endMarker
	}
	return ""
}

// Reset restores the assistant prefix left open by Beam's generation prompt.
func (sm *stateMachine) Reset() {
	*sm = stateMachine{header: "assistant", inHeader: true}
}

// Classify consumes a decoded piece, independent of tokenizer boundaries.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	eog := sm.consume(content, false)
	return sm.output.Pop(), eog
}

// ConsumeVocabEOG retains native end markers for tool-frame validation.
func (sm *stateMachine) ConsumeVocabEOG(content string) {
	sm.consume(content, false)
}

func (sm *stateMachine) consume(content string, flush bool) bool {
	// Stream complete pieces directly. Only grow a buffer when an earlier
	// piece left a suffix, and release it once that suffix is consumed.
	if sm.input == "" {
		sm.input = content
	} else if content != "" {
		if sm.pending.Len() == 0 {
			sm.pending.WriteString(sm.input)
		}
		sm.pending.WriteString(content)
		sm.input = sm.pending.String()
	}
	defer func() {
		if len(sm.input) != sm.pending.Len() {
			sm.pending.Reset()
		}
	}()

	for sm.input != "" {
		if sm.inHeader {
			// A full assistant prefix is also accepted, for replayed output.
			if strings.HasPrefix(sm.input, startMarker) {
				sm.header = ""
				sm.input = sm.input[len(startMarker):]
			}
			idx := strings.Index(sm.input, messageMarker)
			if idx < 0 {
				// As in llama.cpp, unchanneled output is answer text. Do not
				// reinterpret an incomplete recipient header as an answer.
				if at, marker := nextFrame(sm.input); !flush && (at < 0 || marker == startMarker) {
					return false
				}
				if recipientPrefix(sm.header + sm.input) {
					if flush {
						sm.tooling = startMarker + sm.header + sm.input
						sm.header, sm.input = "", ""
					}
					return false
				}
				sm.channel = parsers.ChannelAnswer
				sm.inHeader = false
				continue
			}
			sm.header += sm.input[:idx]
			sm.input = sm.input[idx+len(messageMarker):]
			sm.inHeader = false
			_, channel, err := parseHeader(sm.header)
			sm.channel = channel
			if err != nil && strings.Contains(sm.header, " to=") {
				sm.channel = parsers.ChannelTool
			}
			if sm.channel == parsers.ChannelTool {
				sm.tooling = startMarker + sm.header + messageMarker
			}
			continue
		}

		var idx int
		var marker string
		if sm.channel == parsers.ChannelTool {
			idx, marker = sm.scanner.boundary(sm.input)
			if idx < 0 {
				if flush {
					sm.tooling += sm.input
					sm.input = ""
					sm.scanner = toolScanner{}
				}
				return false
			}
			sm.scanner = toolScanner{}
		} else {
			idx, marker = nextFrame(sm.input)
		}
		if idx < 0 {
			keep := 0
			if !flush {
				keep = partialFrame(sm.input)
			}
			sm.emit(sm.input[:len(sm.input)-keep])
			sm.input = sm.input[len(sm.input)-keep:]
			return false
		}

		sm.emit(sm.input[:idx])
		sm.input = sm.input[idx:]
		if sm.channel == parsers.ChannelTool {
			if marker != startMarker {
				sm.tooling += marker
			}
			sm.output.Push(parsers.Result{Channel: parsers.ChannelTool, Content: sm.tooling})
			sm.tooling = ""
		}
		sm.input = sm.input[len(marker):]
		sm.channel = parsers.ChannelNone
		sm.header = ""
		sm.inHeader = true
		if marker != startMarker && marker != endMarker {
			if strings.TrimSpace(sm.input) != "" {
				sm.output.Push(parsers.Result{Channel: parsers.ChannelTool, Content: sm.input})
			}
			sm.input = ""
			return true
		}
	}
	return false
}

func (sm *stateMachine) emit(text string) {
	if sm.channel == parsers.ChannelTool {
		sm.tooling += text
	} else if text != "" && sm.channel != parsers.ChannelNone {
		sm.output.Push(parsers.Result{Channel: sm.channel, Content: text})
	}
}

// Flush drains queued channels and preserves truncated tool output as a failure.
func (sm *stateMachine) Flush() parsers.Result {
	if r := sm.output.Pop(); r != (parsers.Result{}) {
		return r
	}
	sm.consume("", true)
	if sm.tooling != "" {
		sm.output.Push(parsers.Result{Channel: parsers.ChannelTool, Content: sm.tooling})
		sm.tooling = ""
	}
	return sm.output.Pop()
}

func recipientPrefix(header string) bool {
	role, _, _ := strings.Cut(header, "<")
	name, ok := strings.CutPrefix(role, "assistant to=")
	return ok && name != "" && !strings.ContainsAny(name, " \t\r\n>\"")
}

func nextFrame(s string) (int, string) {
	idx, marker := -1, ""
	for _, candidate := range frameMarkers {
		if at := strings.Index(s, candidate); at >= 0 && (idx < 0 || at < idx) {
			idx, marker = at, candidate
		}
	}
	return idx, marker
}

func partialFrame(input string) int {
	before, _, ok := strings.CutLast(input, "<")
	if !ok {
		return 0
	}
	suffix := input[len(before):]
	for _, marker := range frameMarkers {
		if strings.HasPrefix(marker, suffix) {
			return len(suffix)
		}
	}
	return 0
}

// toolScanner resumes at the first undecided byte of the growing tool body.
// Inline Harmony markers are data until a newline delimits the raw value.
type toolScanner struct {
	cursor   int
	keyStart int
	inValue  bool
	trailing bool
}

func (s *toolScanner) boundary(body string) (int, string) {
	for s.cursor < len(body) {
		rest := body[s.cursor:]
		switch {
		case s.keyStart != 0:
			at := strings.IndexAny(rest, "\"\n<>")
			if at < 0 {
				s.cursor = len(body)
				return -1, ""
			}
			s.cursor += at
			if s.cursor == s.keyStart || !strings.HasPrefix(body[s.cursor:], "\">\n") {
				return -1, ""
			}
			s.cursor += len("\">\n")
			s.keyStart = 0
			s.inValue = true
		case s.inValue:
			at, width := parameterDelimiter(rest)
			s.cursor += at + width
			if width == 0 {
				return -1, ""
			}
			s.inValue = false
		case s.trailing:
			at, marker := nextFrame(rest)
			if at >= 0 {
				return s.cursor + at, marker
			}
			s.cursor = len(body) - partialFrame(rest)
			return -1, ""
		default:
			rest = strings.TrimLeft(rest, " \t\r\n")
			s.cursor = len(body) - len(rest)
			switch {
			case strings.HasPrefix(rest, parameterOpen):
				s.cursor += len(parameterOpen)
				s.keyStart = s.cursor
			case strings.HasPrefix(parameterOpen, rest):
				return -1, ""
			default:
				s.trailing = true
			}
		}
	}
	return -1, ""
}
