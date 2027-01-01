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
		for _, marker := range []string{start, message, eom, eot} {
			if strings.HasPrefix(input, marker) {
				sm.control(marker)
				input = input[len(marker):]
				continue pieces
			}
			if strings.HasPrefix(marker, input) {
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
		if sm.channel == parsers.ChannelTool {
			sm.text(token)
		} else if sm.header.Len() > 0 {
			sm.drainHeader(token, false)
		}
		sm.channel = parsers.ChannelNone
		if token == eot {
			sm.state = frameEnded
		} else if sm.state == frameInitial {
			sm.state = frameProtocol
		}
	default:
		sm.text(token)
	}
}

func (sm *stateMachine) Flush() parsers.Result {
	pending := sm.pending
	sm.pending = ""
	if sm.header.Len() > 0 {
		sm.drainHeader(pending, true)
	} else if pending != "" && (sm.channel != parsers.ChannelNone || sm.state == frameInitial) {
		sm.text(pending)
	}
	return sm.output.Pop()
}

func recipient(raw string) (string, bool) {
	h := strings.TrimSpace(raw)
	name, ok := strings.CutPrefix(h, "assistant to=")
	if !ok {
		name, ok = strings.CutPrefix(h, "to=")
	}
	if !ok || name == "" || strings.ContainsAny(name, invalidRecipientChars) {
		return "", false
	}
	return name, true
}

func (sm *stateMachine) drainHeader(tail string, literalTail bool) {
	raw := sm.header.String()
	sm.header.Reset()
	if name, ok := recipient(raw); ok {
		switch name {
		case "self", "user", "commentary":
			return
		default:
			sm.output.Append(parsers.Result{Channel: parsers.ChannelTool, Content: start + "assistant to=" + name + tail})
			return
		}
	}
	if sm.state != frameInitial {
		return
	}
	if literalTail {
		raw += tail
	}
	if raw != "" {
		sm.output.Append(parsers.Result{Channel: parsers.ChannelAnswer, Content: raw})
	}
}
