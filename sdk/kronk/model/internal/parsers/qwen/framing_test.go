package qwen

import (
	"slices"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

type framePiece struct {
	text   string
	native bool
}

func collectFrames(t *testing.T, sm *stateMachine, pieces ...framePiece) (string, string) {
	t.Helper()
	sm.Reset()
	var content, literal strings.Builder
	collect := func(r parsers.Result) {
		if r.Channel != parsers.ChannelTool {
			return
		}
		content.WriteString(r.Content)
		if r.LiteralSet {
			if r.Content == r.Literal {
				t.Fatal("unexpected literal override for unchanged content")
			}
			literal.WriteString(r.Literal)
			return
		}
		literal.WriteString(r.Content)
	}
	for _, p := range pieces {
		r, eog := sm.ClassifyToken(p.text, p.native)
		if eog {
			t.Fatal("unexpected EOG")
		}
		collect(r)
	}
	for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
		collect(r)
	}
	return strings.TrimSuffix(content.String(), "\n"), literal.String()
}

func TestFragmentedNameTiming(t *testing.T) {
	var sm stateMachine
	sm.Reset()
	for i, prefix := range []string{
		`<tool_call>{"arguments":{"name":"wrong","s":"\"}</tool_call>"},"na\u006de" : ".f\u006fo"`,
		`<tool_call><function=foo>`,
	} {
		for j := range len(prefix) {
			sm.Classify(prefix[j : j+1])
			got := sm.ToolCallDeltas()
			if j < len(prefix)-1 {
				if len(got) != 0 {
					t.Fatalf("byte %d: unexpected starts %+v", j, got)
				}
				continue
			}
			if len(got) != 1 || got[0].Index != i || got[0].Function.Name != "foo" {
				t.Fatalf("frame %d: got %+v, want foo at closing byte", i, got)
			}
		}
		if i == 0 {
			sm.Classify(`}</tool_call>`)
		}
	}
	sm.Reset()
	sm.Classify(`<tool_call><function=broken</tool`)
	sm.Classify(`_call>`)
	if got := sm.StartedToolCalls(); len(got) != 0 {
		t.Fatalf("incomplete name: got %+v, want no starts", got)
	}
}

func TestResultQueueReuse(t *testing.T) {
	var sm stateMachine
	sm.Reset()
	if n := testing.AllocsPerRun(100, func() { sm.Classify("text") }); n != 0 {
		t.Fatalf("plain token: got %v allocations, want zero", n)
	}
	for range 2 {
		first, _ := sm.Classify("a<think>b</think>c")
		second, _ := sm.Classify("d")
		if first.Content != "a" || second.Content != "b" || sm.Flush().Content != "c" || sm.Flush().Content != "d" || sm.Flush() != (parsers.Result{}) {
			t.Fatal("results not drained in order")
		}
	}
	sm.Classify("a<think>b</think>c")
	sm.Reset()
	if sm.Flush() != (parsers.Result{}) {
		t.Fatal("reset retained queue")
	}
}

func TestToolFrameBoundaries(t *testing.T) {
	const body = `{"name":"run","arguments":{}}`
	const call = "<tool_call>" + body + "</tool_call>"
	for _, tt := range []struct {
		name, input, literal string
		starts, valid        int
	}{
		{"split object", `<tool_call>{"name":"run",</tool_call><tool_call>"arguments":{}}</tool_call>`, "{\"name\":\"run\",\n\"arguments\":{}}\n", 1, 0},
		{"split XML", `<tool_call><function=run></tool_call><tool_call></function></tool_call>`, "<function=run>\n</function>\n", 1, 0},
		{"empty first", "<tool_call></tool_call>" + call, body + "\n", 1, 0},
		{"LF last", call + "<tool_call>\n\n</tool_call>", body + "\n", 1, 0},
		{"opener at length", "<tool_call>", "", 0, 0},
		{"empty", "<tool_call></tool_call>", "", 0, 0},
		{"bare continuation", call + " \n" + body, body + "\n" + body, 1, 0},
		{"wrapped siblings", call + call, body + "\n" + body + "\n", 2, 2},
		{"one wrapper", "<tool_call>" + body + body + "</tool_call>", body + body + "\n", 1, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var sm stateMachine
			for split := range len(tt.input) + 1 {
				content, literal := collectFrames(t, &sm, framePiece{tt.input[:split], false}, framePiece{tt.input[split:], false})
				if content == "" || literal != tt.literal || len(sm.StartedToolCalls()) != tt.starts {
					t.Fatalf("split %d: got evidence %q, literal %q, starts %v; want nonempty evidence, %q, %d starts", split, content, literal, sm.StartedToolCalls(), tt.literal, tt.starts)
				}
				calls := Parser{}.ToolCall(t.Context(), nil, content)
				if tt.valid == 0 {
					if len(calls) != 1 || calls[0].Status == 0 || calls[0].Function.Name != "" {
						t.Fatalf("split %d: got %+v, want one failed call", split, calls)
					}
					continue
				}
				if len(calls) != tt.valid || calls[0].Status != 0 {
					t.Fatalf("split %d: got %+v, want %d valid calls", split, calls, tt.valid)
				}
			}
		})
	}
}

func TestStartsAfterMultiCallWrapper(t *testing.T) {
	var sm stateMachine
	for _, last := range []string{"c", "b"} {
		for _, input := range []string{
			`<tool_call>{"name":"a","arguments":{"x":"1"}}{"name":"b","arguments":{"x":"2"}}</tool_call><tool_call>{"name":"` + last + `","arguments":{"x":"3"}}</tool_call>`,
			`<tool_call><function=a><parameter=x>1</parameter></function><function=b><parameter=x>2</parameter></function></tool_call><function=` + last + `><parameter=x>3</parameter></function>`,
		} {
			for split := range len(input) + 1 {
				content, _ := collectFrames(t, &sm, framePiece{input[:split], false}, framePiece{input[split:], false})
				starts := sm.ToolCallDeltas()
				if len(starts) != 2 || starts[0].Index != 0 || starts[0].Function.Name != "a" || starts[1].Index != 2 || starts[1].Function.Name != last {
					t.Fatalf("split %d: got starts %+v, want a:0 and %s:2", split, starts, last)
				}
				if starts[0].ID == "" || starts[1].ID == "" || starts[0].ID == starts[1].ID || !slices.Equal(starts, sm.StartedToolCalls()) {
					t.Fatalf("split %d: got deltas %+v and starts %+v, want stable distinct IDs", split, starts, sm.StartedToolCalls())
				}
				calls := Parser{}.ToolCall(t.Context(), nil, content)
				if len(calls) != 3 {
					t.Fatalf("split %d: got calls %+v, want 3", split, calls)
				}
				for i, name := range []string{"a", "b", last} {
					if calls[i].Function.Name != name || calls[i].Function.Arguments["x"] != []string{"1", "2", "3"}[i] {
						t.Fatalf("split %d: got calls %+v, want a(1), b(2), %s(3)", split, calls, last)
					}
				}
			}
		}
	}
}

func TestXMLTokenProvenance(t *testing.T) {
	const open, closeTag = "<function=", "</function>"
	var sm stateMachine
	sm.SetTokenVocabulary(func(marker string) bool { return marker == open || marker == closeTag })
	for _, tt := range []struct {
		name   string
		pieces []framePiece
		starts int
	}{
		{"ordinary EOF closers", []framePiece{{open, true}, {"echo></function><function=second></function>", false}}, 1},
		{"ordinary second opener", []framePiece{{open, true}, {"echo>", false}, {closeTag, true}, {"<function=second>", false}, {closeTag, true}}, 1},
		{"wrapped ordinary opener", []framePiece{{"<tool_call><function=echo>", false}, {closeTag, true}, {"</tool_call>", false}}, 0},
		{"wrapped ordinary closer", []framePiece{{"<tool_call>", false}, {open, true}, {"echo></function></tool_call>", false}}, 1},
		{"wrapped ordinary sibling", []framePiece{{"<tool_call>", false}, {open, true}, {"echo>", false}, {closeTag, true}, {"<function=second>", false}, {closeTag, true}, {"</tool_call>", false}}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var maxLen int
			for _, p := range tt.pieces {
				maxLen = max(maxLen, len(p.text))
			}
			for split := range maxLen + 1 {
				var pieces []framePiece
				for _, p := range tt.pieces {
					if p.native {
						pieces = append(pieces, p)
						continue
					}
					i := min(split, len(p.text))
					pieces = append(pieces, framePiece{p.text[:i], false}, framePiece{p.text[i:], false})
				}
				content, _ := collectFrames(t, &sm, pieces...)
				calls := Parser{}.ToolCallWithSchema(t.Context(), nil, content, nil)
				if len(sm.StartedToolCalls()) != tt.starts || len(calls) != 1 || calls[0].Status == 0 || calls[0].Function.Name != "" {
					t.Fatalf("split %d: got starts %v, calls %+v, want %d starts and one failed call", split, sm.StartedToolCalls(), calls, tt.starts)
				}
			}
		})
	}
	const value = "a</function><function=second><\x00/function>b"
	const payload = "echo><parameter=text>" + value + "</parameter>"
	for _, wrapper := range []bool{false, true} {
		pieces := []framePiece{{open, true}, {payload, false}, {closeTag, true}}
		if wrapper {
			pieces = append([]framePiece{{"<tool_call>", false}}, pieces...)
			pieces = append(pieces, framePiece{"</tool_call>", false})
		}
		content, literal := collectFrames(t, &sm, pieces...)
		calls := Parser{}.ToolCall(t.Context(), nil, content)
		if len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Arguments["text"] != value || literal != open+payload+closeTag+"\n" {
			t.Errorf("wrapped=%t: got %+v, literal %q, want echo(%q) and original XML", wrapper, calls, literal, value)
		}
	}
}

func TestXMLMixedVocabulary(t *testing.T) {
	const open, closeTag = "<function=", "</function>"
	for _, dedicated := range []string{open, closeTag} {
		var sm stateMachine
		sm.SetTokenVocabulary(func(marker string) bool { return marker == dedicated })
		for _, native := range []bool{false, true} {
			content, _ := collectFrames(t, &sm, framePiece{"<tool_call>", false}, framePiece{open, native && dedicated == open}, framePiece{"echo>", false}, framePiece{closeTag, native && dedicated == closeTag}, framePiece{"</tool_call>", false})
			calls := Parser{}.ToolCall(t.Context(), nil, content)
			if len(calls) != 1 || (calls[0].Status == 0) != native {
				t.Errorf("dedicated=%q native=%t: got %+v, want success only for native marker", dedicated, native, calls)
			}
		}
	}
}
