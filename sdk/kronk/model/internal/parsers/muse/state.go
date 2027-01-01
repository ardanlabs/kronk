package muse

import (
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

const (
	start   = "<|start|>"
	message = "<|message|>"
	eom     = "<|eom|>"
	eot     = "<|eot|>"
)

type frameState uint8

const (
	frameInitial frameState = iota
	frameProtocol
	frameEnded
)

type stateMachine struct {
	header  strings.Builder
	channel parsers.Channel
	pending string
	output  parsers.ResultQueue
	state   frameState
}

func (sm *stateMachine) Reset() { *sm = stateMachine{} }

func (*stateMachine) ReasoningPrefixes() []string { return []string{"assistant to=self" + message} }

func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.channel == parsers.ChannelReasoning {
		return eom
	}
	return ""
}

// Classify handles text replay, including pieces split inside control markers.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	input := sm.pending + content
	sm.pending = ""
pieces:
	for input != "" && sm.state != frameEnded {
		before, after, found := strings.Cut(input, "<")
		sm.text(before)
		if !found {
			break
		}
		input = input[len(before):]
		// A replay can end with a cut separator followed by an explicit
		// end marker. Keep the prefix out of the recipient in that case.
		candidate := input
		if i := strings.IndexByte(after, '<'); i >= 0 {
			candidate = input[:i+1]
		}
		for _, marker := range []string{start, message, eom, eot} {
			if strings.HasPrefix(input, marker) {
				sm.control(marker)
				input = input[len(marker):]
				continue pieces
			}
			if !strings.HasPrefix(marker, candidate) {
				continue
			}
			rest := input[len(candidate):]
			switch {
			case strings.HasPrefix(rest, eom), strings.HasPrefix(rest, eot):
				sm.pending = candidate
				input = rest
				continue pieces
			case strings.HasPrefix(eom, rest), strings.HasPrefix(eot, rest):
				sm.pending = input
				return sm.output.Pop(), false
			}
		}
		sm.text("<")
		input = after
	}
	return sm.output.Pop(), sm.state == frameEnded
}

// Native control tokens are distinct from literal marker text in payloads.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	if special {
		sm.control(content)
	} else {
		sm.text(content)
	}
	return sm.output.Pop(), sm.state == frameEnded
}

// IsFramingToken identifies native delimiters whose cut prefixes must not
// become part of a pending recipient when a request stop fires.
func (sm *stateMachine) IsFramingToken(token string) bool {
	switch token {
	case start, message, eom, eot:
		return sm.channel == parsers.ChannelNone
	}
	return false
}

func (sm *stateMachine) ConsumeVocabEOG(content string) {
	if content == eot {
		sm.control(content)
	}
}

func (sm *stateMachine) text(s string) {
	if s == "" {
		return
	}
	if sm.channel == parsers.ChannelNone {
		sm.header.WriteString(s)
		// A grammar can start the answer without a recipient header.
		h := strings.TrimSpace(sm.header.String())
		if strings.HasPrefix("assistant to=", h) || strings.HasPrefix(h, "assistant to=") ||
			strings.HasPrefix("to=", h) || strings.HasPrefix(h, "to=") {
			return
		}
		sm.channel = parsers.ChannelAnswer
		s = sm.header.String()
		sm.header.Reset()
	}
	sm.output.Append(parsers.Result{Channel: sm.channel, Content: s})
}

func (sm *stateMachine) control(token string) {
	switch token {
	case start:
		sm.header.Reset()
		sm.channel = parsers.ChannelNone
		sm.state = frameProtocol
	case message:
		// Only a recipient header can open a channel. Keep repeated markers
		// in the tool body for validation instead of streaming it as text.
		if sm.channel == parsers.ChannelTool {
			sm.text(token)
			return
		}
		h := strings.TrimSpace(strings.TrimPrefix(sm.header.String(), "assistant"))
		sm.header.Reset()
		sm.state = frameProtocol
		switch h {
		case "to=self":
			sm.channel = parsers.ChannelReasoning
		case "", "to=user", "to=commentary":
			sm.channel = parsers.ChannelAnswer
		default:
			sm.channel = parsers.ChannelTool
			sm.text(start + "assistant " + h + message)
		}
	case eom, eot:
		sm.drain(token)
		sm.channel = parsers.ChannelNone
		switch {
		case token == eot:
			sm.state = frameEnded
		case sm.state == frameInitial:
			sm.state = frameProtocol
		}
	default:
		sm.text(token)
	}
}

func (sm *stateMachine) Flush() parsers.Result {
	sm.drain("")
	return sm.output.Pop()
}

// drain resolves a possible marker prefix in the channel that received it,
// before an end marker closes the frame. Only tool validation needs the end.
func (sm *stateMachine) drain(end string) {
	pending := sm.pending
	sm.pending = ""
	if sm.channel != parsers.ChannelNone {
		sm.text(pending)
		if sm.channel == parsers.ChannelTool {
			sm.text(end)
		}
		return
	}

	raw := sm.header.String()
	sm.header.Reset()
	h := strings.TrimPrefix(strings.TrimSpace(raw), "assistant ")
	name, ok := strings.CutPrefix(h, "to=")
	switch {
	case !ok || name == "" || strings.ContainsAny(name, invalidRecipientChars):
		// Only the first frame can be a grammar answer without a header.
		if sm.state == frameInitial && (raw != "" || pending != "") {
			sm.output.Append(parsers.Result{Channel: parsers.ChannelAnswer, Content: raw + pending})
		}
	case name == "self" || name == "user" || name == "commentary":
		return
	default:
		// The canonical incomplete frame must fail validation. With tools
		// disabled, render only the bytes the model supplied as text.
		sm.output.Append(parsers.Result{
			Channel:    parsers.ChannelTool,
			Content:    start + "assistant " + h + pending + end,
			Literal:    raw + pending,
			LiteralSet: true,
		})
	}
}
