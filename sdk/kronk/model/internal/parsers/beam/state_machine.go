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
	header   string
	tooling  string
	channel  parsers.Channel
	inHeader bool
	output   []parsers.Result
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
	sm.input += content
	eog := sm.consume(false)
	return sm.pop(), eog
}

// ConsumeVocabEOG retains native end markers for tool-frame validation.
func (sm *stateMachine) ConsumeVocabEOG(content string) {
	sm.input += content
	sm.consume(false)
}

func (sm *stateMachine) consume(flush bool) bool {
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

		idx, marker := nextFrame(sm.input)
		if sm.channel == parsers.ChannelTool {
			idx, marker = toolBoundary(sm.input)
			if idx < 0 {
				if flush {
					sm.tooling += sm.input
					sm.input = ""
				}
				return false
			}
		} else if idx < 0 {
			keep := 0
			if !flush {
				for _, candidate := range frameMarkers {
					for n := 1; n < len(candidate) && n <= len(sm.input); n++ {
						if strings.HasSuffix(sm.input, candidate[:n]) {
							keep = max(keep, n)
						}
					}
				}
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
			sm.output = append(sm.output, parsers.Result{Channel: parsers.ChannelTool, Content: sm.tooling})
			sm.tooling = ""
		}
		sm.input = sm.input[len(marker):]
		sm.channel = parsers.ChannelNone
		sm.header = ""
		sm.inHeader = true
		if marker != startMarker && marker != endMarker {
			if strings.TrimSpace(sm.input) != "" {
				sm.output = append(sm.output, parsers.Result{Channel: parsers.ChannelTool, Content: sm.input})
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
		sm.output = append(sm.output, parsers.Result{Channel: sm.channel, Content: text})
	}
}

func (sm *stateMachine) pop() parsers.Result {
	if len(sm.output) == 0 {
		return parsers.Result{}
	}
	r := sm.output[0]
	sm.output = sm.output[1:]
	return r
}

// Flush drains queued channels and preserves truncated tool output as a failure.
func (sm *stateMachine) Flush() parsers.Result {
	if len(sm.output) > 0 {
		return sm.pop()
	}
	sm.consume(true)
	if sm.tooling != "" {
		sm.output = append(sm.output, parsers.Result{Channel: parsers.ChannelTool, Content: sm.tooling})
		sm.tooling = ""
	}
	return sm.pop()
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

// toolBoundary skips raw parameter values: inline Harmony text is data, not
// framing. Missing parameter closers are accepted only at newline boundaries,
// matching the native Harmony XML parser.
func toolBoundary(body string) (int, string) {
	remaining := strings.TrimLeft(body, " \t\r\n")
	for strings.HasPrefix(remaining, parameterOpen) {
		_, _, tail, err := splitParameter(remaining)
		if err != nil {
			return -1, ""
		}
		remaining = strings.TrimLeft(tail, " \t\r\n")
	}
	idx, marker := nextFrame(remaining)
	if idx < 0 {
		return -1, ""
	}
	return len(body) - len(remaining) + idx, marker
}
