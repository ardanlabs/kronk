package kimi

import (
	"slices"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

func TestFinalControls(t *testing.T) {
	const block = toolsOpen + callOpen + ` tool="ping" index="1"` + sepToken + callClose + toolsClose
	const prefix = thinkOpen + "plan" + thinkClose + "answer"
	for _, tt := range []struct {
		name, tail, answer, tools string
		eog                       bool
	}{
		{"answer", "", "answer", "", false},
		{"partial", "<|op", "answer<|op", "", false},
		{"tools", "\n" + block, "answer\n", block, false},
		{"eom", endOfMessage, "answer", "", true},
		{"tools-eom", "\n" + block + messageClose + endOfMessage, "answer\n", block, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := prefix + tt.tail
			for split := range len(input) + 1 {
				sm := Parser{}.NewStateMachine()
				var got [4]string
				var eog bool
				for _, piece := range []string{input[:split], input[split:]} {
					if piece == "" {
						continue
					}
					r, end := sm.Classify(piece)
					got[r.Channel] += r.Content
					if end {
						eog = true
						break
					}
				}
				f := sm.(parsers.StateMachineFlusher)
				for r := f.Flush(); r != (parsers.Result{}); r = f.Flush() {
					got[r.Channel] += r.Content
				}
				want := [4]string{parsers.ChannelReasoning: "plan", parsers.ChannelAnswer: tt.answer, parsers.ChannelTool: tt.tools}
				if got != want || eog != tt.eog {
					t.Fatalf("split %d: got %q, EOG %v, want %q, EOG %v", split, got, eog, want, tt.eog)
				}
			}
		})
	}
}

func TestStructuralStarts(t *testing.T) {
	const first = toolsOpen + callOpen + ` tool="echo" index="1"` + sepToken
	const literal = callOpen + ` tool="ping" index="9"` + sepToken
	const second = callOpen + ` tool="done" index="2"` + sepToken
	for _, tt := range []struct{ name, value, between string }{
		{"literal", literal, "\n"},
		{"siblings", "hello", toolsClose + toolsOpen},
	} {
		t.Run(tt.name, func(t *testing.T) {
			header := first + argumentOpen + ` key="text" type="string"` + sepToken + tt.value + argumentClose + callClose + tt.between + second
			input := header + callClose + toolsClose
			for split := range len(input) + 1 {
				var sm stateMachine
				sm.Reset()
				a, _ := sm.Classify(input[:split])
				deltas := sm.ToolCallDeltas()
				want := 0
				if split >= len(first) {
					want++
				}
				if split >= len(header) {
					want++
				}
				if len(deltas) != want {
					t.Fatalf("split %d: got starts %+v, want %d", split, deltas, want)
				}
				b, _ := sm.Classify(input[split:])
				deltas = append(deltas, sm.ToolCallDeltas()...)
				calls := parseTools(a.Content + b.Content + sm.Flush().Content)
				if len(calls) != 2 || calls[0].Function.Arguments["text"] != tt.value || len(deltas) != 2 || !slices.Equal(deltas, sm.StartedToolCalls()) {
					t.Fatalf("split %d: got calls %+v, starts %+v, want echo(%q), done", split, calls, deltas, tt.value)
				}
				for i, name := range []string{"echo", "done"} {
					if deltas[i].Index != i || deltas[i].Function.Name != name || calls[i].Function.Name != name {
						t.Fatalf("split %d: got %+v and %+v, want %d %s", split, deltas[i], calls[i], i, name)
					}
				}
			}
		})
	}
}

func TestCallDiscoveryAfterWhitespace(t *testing.T) {
	const header = callOpen + ` tool="echo" index="1"` + sepToken
	const argument = argumentOpen + ` key="text" type="string"` + sepToken
	var sm stateMachine
	for _, space := range []string{strings.Repeat(" \t\r\n", 1024), ""} {
		sm.Reset()
		sm.Classify(toolsOpen + space + header + argument)
		if got := sm.ToolCallDeltas(); len(got) != 1 || got[0].Function.Name != "echo" || got[0].Index != 0 {
			t.Fatalf("got starts %+v, want echo at index 0", got)
		}
		for range 64 {
			sm.Classify(header)
			if want := len(toolsOpen) + len(space); sm.nextCall != want {
				t.Fatalf("got discovery offset %d, want %d", sm.nextCall, want)
			}
		}
		r, _ := sm.Classify(argumentClose + callClose + toolsClose)
		if got := sm.ToolCallDeltas(); len(got) != 0 {
			t.Fatalf("literal tags produced starts %+v", got)
		}
		if calls := parseTools(r.Content); len(calls) != 1 || calls[0].Function.Arguments["text"] != strings.Repeat(header, 64) {
			t.Fatal("literal call tags not preserved")
		}
	}
}

func TestTokenControls(t *testing.T) {
	header := []string{openToken, "tools", sepToken, openToken, `call tool="ping" index="1"`, sepToken, openToken, `argument key="text" type="string"`, sepToken}
	trailer := []string{closeToken, "argument", sepToken, closeToken, "call", sepToken, closeToken, "tools", sepToken}
	start, end := strings.Join(header, ""), strings.Join(trailer, "")
	literal := "\x00l" + end + start + thinkClose + endOfMessage
	native := func(s string) bool { return s == openToken || s == closeToken || s == sepToken || s == endOfMessage }
	const nested = `call tool="other" index="2"`
	for _, tt := range []struct {
		name  string
		vocab func(string) bool
		value string
	}{
		{"native", native, literal},
		{"native-header", native, openToken + nested + sepToken},
		{"mixed", func(s string) bool { return s == closeToken }, end},
		{"text-header-native-close", func(s string) bool { return s == closeToken }, openToken + nested + sepToken},
		{"separator", func(s string) bool { return s == sepToken }, end},
		{"text", func(string) bool { return false }, "hello" + endOfMessage},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sm := Parser{}.NewStateMachine()
			v, ok := sm.(parsers.TokenVocabularyStateMachine)
			if !ok {
				t.Fatal("missing token vocabulary support")
			}
			v.SetTokenVocabulary(tt.vocab)
			for _, fragmented := range []bool{false, true} {
				sm.Reset()
				var answer, tools, original strings.Builder
				collect := func(r parsers.Result) {
					switch r.Channel {
					case parsers.ChannelAnswer:
						answer.WriteString(r.Content)
					case parsers.ChannelTool:
						tools.WriteString(r.Content)
						if r.LiteralSet {
							original.WriteString(r.Literal)
						} else {
							original.WriteString(r.Content)
						}
					case parsers.ChannelReasoning:
						t.Fatalf("unexpected reasoning: %q", r.Content)
					}
				}
				feed := func(content string, special bool) {
					pieces := []string{content}
					if fragmented && !special {
						pieces = strings.Split(content, "")
					}
					for _, piece := range pieces {
						r, end := sm.(parsers.TokenStateMachine).ClassifyToken(piece, special)
						if end {
							t.Fatalf("unexpected EOG after %q", piece)
						}
						collect(r)
					}
				}
				var wantAnswer string
				if tt.name == "native" {
					wantAnswer = thinkOpen + start + end + thinkClose + endOfMessage
					feed(wantAnswer, false)
				}
				for _, piece := range header {
					feed(piece, tt.vocab(piece))
				}
				streamer := sm.(parsers.ToolCallDeltaStreamer)
				if got := streamer.ToolCallDeltas(); len(got) != 1 || got[0].Function.Name != "ping" {
					t.Fatalf("before value: got %+v, want one ping", got)
				}
				if tt.name == "native-header" {
					feed(openToken, true)
					feed(nested, false)
					feed(sepToken, true)
				} else {
					feed(tt.value, false)
				}
				for _, piece := range trailer {
					feed(piece, tt.vocab(piece))
				}
				r, eog := sm.(parsers.TokenStateMachine).ClassifyToken(endOfMessage, tt.vocab(endOfMessage))
				if !eog {
					t.Fatal("missing EOG after tool trailer")
				}
				collect(r)
				f := sm.(parsers.StateMachineFlusher)
				for r := f.Flush(); r != (parsers.Result{}); r = f.Flush() {
					collect(r)
				}
				if answer.String() != wantAnswer || original.String() != start+tt.value+end {
					t.Fatalf("got answer %q, tools %q, want %q and %q", answer.String(), original.String(), wantAnswer, start+tt.value+end)
				}
				if got := streamer.StartedToolCalls(); len(got) != 1 || got[0].Function.Name != "ping" {
					t.Fatalf("got starts %+v, want one ping", got)
				}
				calls := Parser{}.ToolCall(t.Context(), nil, tools.String())
				if len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Arguments["text"] != tt.value {
					t.Fatalf("got %+v, want ping(%q)", calls, tt.value)
				}
			}
		})
	}
}
