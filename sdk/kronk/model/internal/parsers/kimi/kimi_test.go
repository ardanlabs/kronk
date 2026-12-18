package kimi

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

func TestReasoningEndMarker(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	ender := sm.(parsers.ReasoningEnder)
	if got := ender.ReasoningPrefixes(); len(got) != 1 || got[0] != thinkOpen {
		t.Errorf("prefixes: got %q, want [%s]", got, thinkOpen)
	}
	for _, tc := range []struct{ input, want string }{
		{thinkOpen, thinkClose}, {closeToken, thinkClose}, {"think", thinkClose}, {sepToken, ""},
		{thinkOpen, thinkClose}, {responseOpen, ""},
		{thinkOpen, thinkClose}, {openToken, ""}, {"tools" + sepToken, ""},
	} {
		sm.Classify(tc.input)
		if got := ender.ReasoningEndMarker(); got != tc.want {
			t.Errorf("after %q: got %q, want %q", tc.input, got, tc.want)
		}
	}
	sm.Reset()
	sm.Classify(thinkOpen)
	sm.Reset()
	if got := ender.ReasoningEndMarker(); got != "" {
		t.Errorf("after reset: got %q, want empty", got)
	}
}

func TestNewClaimsKimiK3(t *testing.T) {
	constructedTemplate := `{{- '<|open|>' + tag -}}{{- '<|sep|>' -}}
{{- '<|close|>' + tag + '<|sep|>' -}}
{{- otag('response') -}}{{- otag('tools') -}}{{- otag('call', attrs) -}}`

	tests := []struct {
		name string
		fp   parsers.Fingerprint
		want bool
	}{
		{"constructed-template", parsers.Fingerprint{ChatTemplate: constructedTemplate}, true},
		{"upstream-macro-template", parsers.Fingerprint{ChatTemplate: strings.ReplaceAll(constructedTemplate, "otag(", "open_tag(")}, true},
		{"literal-template", parsers.Fingerprint{ChatTemplate: thinkOpen + responseOpen + toolsOpen}, true},
		{"architecture", parsers.Fingerprint{Architecture: "kimi-k3"}, true},
		{"architecture-case", parsers.Fingerprint{Architecture: "KimiK3"}, true},
		{"k31-architecture", parsers.Fingerprint{Architecture: "kimi-k31"}, true},
		{"k31-model-name", parsers.Fingerprint{ModelName: "Moonshot-Kimi-K3.1"}, true},
		{"model-name", parsers.Fingerprint{ModelName: "Moonshot-Kimi-K3-Instruct"}, true},
		{"k2-architecture", parsers.Fingerprint{Architecture: "kimi-k2"}, false},
		{"k2-model-name", parsers.Fingerprint{ModelName: "Kimi-K2-Instruct"}, false},
		{"k25-model-name", parsers.Fingerprint{ModelName: "Kimi-K2.5"}, false},
		{"incomplete-template", parsers.Fingerprint{ChatTemplate: thinkOpen + responseOpen}, false},
		{"unrelated", parsers.Fingerprint{Architecture: "llama", ModelName: "Llama-3"}, false},
		{"empty", parsers.Fingerprint{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok := New(tt.fp)
			if ok != tt.want {
				t.Errorf("New(%+v) ok = %v, want %v", tt.fp, ok, tt.want)
			}
		})
	}
}

func TestStateMachineReasoningResponseAndTools(t *testing.T) {
	sm := Parser{}.NewStateMachine()

	assertResult(t, sm, thinkOpen, parsers.ChannelNone, "", false)
	assertResult(t, sm, "plan", parsers.ChannelReasoning, "plan", false)
	assertResult(t, sm, thinkClose, parsers.ChannelNone, "", false)
	assertResult(t, sm, responseOpen, parsers.ChannelNone, "", false)
	assertResult(t, sm, "answer", parsers.ChannelAnswer, "answer", false)
	assertResult(t, sm, responseClose, parsers.ChannelNone, "", false)
	assertResult(t, sm, toolsOpen, parsers.ChannelNone, "", false)
	assertResult(t, sm, callOpen, parsers.ChannelNone, "", false)
}

func TestStateMachineEveryThinkOpenerSplit(t *testing.T) {
	for splitAt := 1; splitAt < len(thinkOpen); splitAt++ {
		t.Run(fmt.Sprintf("split-%d", splitAt), func(t *testing.T) {
			sm := Parser{}.NewStateMachine()
			assertResult(t, sm, thinkOpen[:splitAt], parsers.ChannelNone, "", false)
			assertResult(t, sm, thinkOpen[splitAt:], parsers.ChannelNone, "", false)
			assertResult(t, sm, "plan", parsers.ChannelReasoning, "plan", false)
		})
	}
}

func TestStateMachineSplitToolsBlock(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	fragments := []string{"\n<|op", "en|>tools", sepToken, callOpen, ` tool="ping" index="1"`, sepToken, callClose, toolsClose}

	var tool strings.Builder
	for _, fragment := range fragments {
		result, eog := sm.Classify(fragment)
		if eog {
			t.Fatalf("Classify(%q) returned unexpected EOG", fragment)
		}
		if result.Channel == parsers.ChannelTool {
			tool.WriteString(result.Content)
		}
	}

	if got := tool.String(); !strings.HasPrefix(got, toolsOpen) || !strings.HasSuffix(got, toolsClose) {
		t.Errorf("tool content = %q, want complete Kimi tools block", got)
	}
}

func TestStateMachineMultipleToolBlocks(t *testing.T) {
	first := toolsOpen + callOpen + ` tool="first" index="1"` + sepToken + callClose + toolsClose
	second := toolsOpen + callOpen + ` tool="second" index="1"` + sepToken + callClose + toolsClose

	for _, tt := range []struct {
		name   string
		tokens []string
	}{
		{"one-token", []string{first + second}},
		{"separate-tokens", []string{first, second}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sm := Parser{}.NewStateMachine()
			streamer := sm.(parsers.ToolCallDeltaStreamer)
			var content strings.Builder
			for _, token := range tt.tokens {
				result, _ := sm.Classify(token)
				content.WriteString(result.Content)
			}

			calls := Parser{}.ToolCall(t.Context(), nil, content.String())
			if len(calls) != 2 || calls[0].Function.Name != "first" || calls[1].Function.Name != "second" {
				t.Fatalf("ToolCall: got %+v, want complete calls [first second]", calls)
			}
			deltas := streamer.ToolCallDeltas()
			if len(deltas) != 2 || deltas[0].Index != 0 || deltas[1].Index != 1 ||
				deltas[0].ID == "" || deltas[1].ID == "" || deltas[0].ID == deltas[1].ID {
				t.Errorf("ToolCallDeltas: got %+v, want distinct calls at indexes 0 and 1", deltas)
			}
		})
	}
}

func TestStateMachinePreservesMalformedPostToolContent(t *testing.T) {
	first := toolsOpen + callOpen + ` tool="write_file" index="1"` + sepToken + callClose + toolsClose
	second := toolsOpen + callOpen + ` tool="bash" index="1"` + sepToken + callClose + toolsClose

	for _, tt := range []struct {
		name string
		tail []string
	}{
		{name: "whole", tail: []string{argumentClose + callClose + toolsClose}},
		{name: "split", tail: []string{"<|cl", "ose|>argument" + callClose + toolsClose}},
		{name: "prefixed", tail: []string{"unexpected" + argumentClose + callClose + toolsClose}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sm := Parser{}.NewStateMachine()
			var aggregate strings.Builder
			for _, token := range append([]string{first, second}, tt.tail...) {
				result, _ := sm.Classify(token)
				if result.Channel == parsers.ChannelTool {
					aggregate.WriteString(result.Content)
				}
			}
			calls := Parser{}.ToolCall(t.Context(), nil, aggregate.String())
			if len(calls) != 1 || calls[0].Status == 0 || calls[0].Function.Name != "" {
				t.Fatalf("ToolCall: got %+v, want one non-executable failed call", calls)
			}
		})
	}
}

func TestStateMachineEndOfMessageAfterTools(t *testing.T) {
	block := toolsOpen + callOpen + ` tool="ping" index="1"` + sepToken + callClose + toolsClose
	for _, marker := range []string{"<|end_of_msg|>", " \n<|end_of_msg|>"} {
		sm := Parser{}.NewStateMachine()
		result, _ := sm.Classify(block)
		if result.Channel != parsers.ChannelTool || result.Content != block {
			t.Fatalf("tool result = %+v, want complete block", result)
		}
		result, eog := sm.Classify(marker)
		if result != (parsers.Result{}) || !eog {
			t.Fatalf("end marker %q: got (%+v, %v), want empty EOG", marker, result, eog)
		}
	}

	sm := Parser{}.NewStateMachine()
	result, eog := sm.Classify(block + "<|end_of_msg|>")
	if result.Channel != parsers.ChannelTool || result.Content != block || eog {
		t.Fatalf("coalesced end marker: got (%+v, %v), want tool block without immediate EOG", result, eog)
	}
	if tail := sm.(parsers.StateMachineFlusher).Flush(); tail != (parsers.Result{}) {
		t.Fatalf("coalesced end marker Flush = %+v, want empty", tail)
	}
}

func TestStateMachineToolActivityAndCompleteRelease(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	streamer := sm.(parsers.ToolCallDeltaStreamer)
	first := callOpen + ` tool="weather" index="1"` + sepToken + callClose
	second := callOpen + ` tool="clock" index="2"` + sepToken + callClose
	block := toolsOpen + first + second + toolsClose

	for _, token := range []string{toolsOpen, "<|op", `en|>call tool="wea`, `ther" index="1"<|sep|>` + callClose, second} {
		assertResult(t, sm, token, parsers.ChannelNone, "", false)
	}
	deltas := streamer.ToolCallDeltas()
	if len(deltas) != 2 {
		t.Fatalf("ToolCallDeltas: got %d, want 2", len(deltas))
	}
	for i, wantName := range []string{"weather", "clock"} {
		if deltas[i].ID == "" || deltas[i].Index != i || deltas[i].Type != "function" ||
			deltas[i].Function.Name != wantName || deltas[i].Function.Arguments != "" {
			t.Errorf("delta %d: got %+v, want name %q at index %d", i, deltas[i], wantName, i)
		}
	}
	if got := streamer.ToolCallDeltas(); len(got) != 0 {
		t.Errorf("drained ToolCallDeltas: got %d, want 0", len(got))
	}
	assertResult(t, sm, toolsClose+"ignored", parsers.ChannelTool, block, false)
	remainder := sm.(parsers.StateMachineFlusher).Flush()
	if remainder.Channel != parsers.ChannelTool || remainder.Content != "ignored" {
		t.Fatalf("Flush malformed remainder: got %+v, want tool content %q", remainder, "ignored")
	}
	calls := Parser{}.ToolCall(t.Context(), nil, block+remainder.Content)
	if len(calls) != 1 || calls[0].Status == 0 || calls[0].Function.Name != "" {
		t.Fatalf("ToolCall malformed aggregate: got %+v, want one non-executable failed call", calls)
	}
	started := streamer.StartedToolCalls()
	if len(started) != 2 || started[0].ID != deltas[0].ID || started[1].ID != deltas[1].ID {
		t.Errorf("StartedToolCalls: got %+v, want delta identities", started)
	}
}

func TestStateMachineFlushAndResetToolBlock(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	partial := toolsOpen + callOpen + ` tool="ping" index="1"` + sepToken
	assertResult(t, sm, partial, parsers.ChannelNone, "", false)
	got := sm.(parsers.StateMachineFlusher).Flush()
	if got.Channel != parsers.ChannelTool || got.Content != partial {
		t.Errorf("Flush: got {%v %q}, want {%v %q}", got.Channel, got.Content, parsers.ChannelTool, partial)
	}

	sm.Reset()
	streamer := sm.(parsers.ToolCallDeltaStreamer)
	if len(streamer.ToolCallDeltas()) != 0 || len(streamer.StartedToolCalls()) != 0 {
		t.Error("Reset did not clear tool-call delta state")
	}
	assertResult(t, sm, "answer", parsers.ChannelAnswer, "answer", false)
}

func TestStateMachinePendingFalseAlarmAndReset(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	assertResult(t, sm, "<", parsers.ChannelNone, "", false)
	assertResult(t, sm, "not-kimi", parsers.ChannelAnswer, "<not-kimi", false)

	sm.Classify("<|op")
	sm.Reset()
	assertResult(t, sm, "answer", parsers.ChannelAnswer, "answer", false)
}

func TestStateMachineFlushPendingTag(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	assertResult(t, sm, thinkOpen, parsers.ChannelNone, "", false)
	assertResult(t, sm, "<|op", parsers.ChannelNone, "", false)

	flusher := sm.(parsers.StateMachineFlusher)
	got := flusher.Flush()
	if got.Channel != parsers.ChannelReasoning || got.Content != "<|op" {
		t.Errorf("Flush: got {%v %q}, want {%v %q}", got.Channel, got.Content, parsers.ChannelReasoning, "<|op")
	}
	if got := flusher.Flush(); got != (parsers.Result{}) {
		t.Errorf("second Flush: got %+v, want zero result", got)
	}
}

func TestToolMessageChunkBoundaries(t *testing.T) {
	parser := Parser{}
	prompt := `<|open|>message role="assistant"<|sep|><|open|>response<|sep|><|close|>response<|sep|><|open|>tools<|sep|><|open|>call tool="ping" index="1"<|sep|><|open|>argument key="text" type="string"<|sep|>hello<|close|>argument<|sep|><|close|>call<|sep|><|close|>tools<|sep|><|close|>message<|sep|><|end_of_msg|>`
	for size := 1; size <= len(prompt); size++ {
		t.Run(fmt.Sprintf("chunk-%d", size), func(t *testing.T) {
			calls := classifyToolChunks(t, parser, prompt, size)
			if len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Name != "ping" || calls[0].Function.Arguments["text"] != "hello" {
				t.Fatalf("ToolCall: got %+v, want executable ping(text=hello)", calls)
			}
		})
	}
}

func TestStateMachineToolTrailers(t *testing.T) {
	block := toolsOpen + callOpen + ` tool="ping" index="1"` + sepToken + callClose + toolsClose
	for _, tt := range []struct {
		name    string
		tail    string
		wantErr bool
	}{
		{name: "message-close", tail: messageClose},
		{name: "message-close-eom", tail: messageClose + endOfMessage},
		{name: "eom", tail: endOfMessage},
		{name: "whitespace", tail: " \n" + messageClose + "\t" + endOfMessage},
		{name: "garbage", tail: "unexpected", wantErr: true},
		{name: "argument-close", tail: argumentClose, wantErr: true},
		{name: "garbage-after-close", tail: messageClose + "unexpected", wantErr: true},
		{name: "duplicate-close", tail: messageClose + messageClose, wantErr: true},
		{name: "partial-close", tail: messageClose[:len(messageClose)-1], wantErr: true},
		{name: "partial-eom", tail: messageClose + "<|end_of_", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Vary chunk sizes, including fully coalesced tools and trailer.
			input := block + tt.tail
			for split := 1; split <= len(input); split++ {
				calls := classifyToolChunks(t, Parser{}, input, split)
				if len(calls) != 1 || (calls[0].Status != 0) != tt.wantErr {
					t.Fatalf("chunk size %d: got %+v, want error %v", split, calls, tt.wantErr)
				}
			}
		})
	}

	// Content in the same piece as EOM is still validated. Do not call the
	// state machine after it has already returned EOG on an earlier piece.
	input := block + messageClose + endOfMessage + "unexpected"
	calls := classifyToolChunks(t, Parser{}, input, len(input))
	if len(calls) != 1 || calls[0].Status == 0 {
		t.Fatalf("coalesced garbage after EOM: got %+v, want failed call", calls)
	}
}

func classifyToolChunks(t *testing.T, parser parsers.Parser, input string, size int) []parsers.ResponseToolCall {
	t.Helper()
	sm := parser.NewStateMachine()
	var tool strings.Builder
	for offset := 0; offset < len(input); offset += size {
		result, eog := sm.Classify(input[offset:min(offset+size, len(input))])
		if result.Channel == parsers.ChannelTool {
			tool.WriteString(result.Content)
		}
		if eog {
			break
		}
	}
	flusher := sm.(parsers.StateMachineFlusher)
	for result := flusher.Flush(); result != (parsers.Result{}); result = flusher.Flush() {
		if result.Channel == parsers.ChannelTool {
			tool.WriteString(result.Content)
		}
	}
	return parser.ToolCall(t.Context(), nil, tool.String())
}

func assertResult(t *testing.T, sm parsers.StateMachine, token string, channel parsers.Channel, content string, eog bool) {
	t.Helper()
	result, gotEOG := sm.Classify(token)
	if result.Channel != channel || result.Content != content || gotEOG != eog {
		t.Errorf("Classify(%q) = {%v %q}, %v; want {%v %q}, %v",
			token, result.Channel, result.Content, gotEOG, channel, content, eog)
	}
}
