package lfm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

func TestDetection(t *testing.T) {
	tests := []struct {
		name string
		fp   parsers.Fingerprint
		want bool
	}{
		{"markers", parsers.Fingerprint{ChatTemplate: toolOpen + " body " + toolClose}, true},
		{"architecture", parsers.Fingerprint{Architecture: "LFM2"}, true},
		{"model name", parsers.Fingerprint{ModelName: "Liquid-LFM2.5-1.2B"}, true},
		{"LFM3 XML protocol", parsers.Fingerprint{Architecture: "lfm3", ChatTemplate: "<tool_call><function=lookup><parameter=key>"}, false},
		{"unrelated", parsers.Fingerprint{Architecture: "llama"}, false},
		{"one marker", parsers.Fingerprint{ChatTemplate: toolOpen}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser, got := New(tt.fp)
			if got != tt.want {
				t.Fatalf("New claim: got %v, want %v", got, tt.want)
			}
			if got && parser.Name() != name {
				t.Errorf("Name: got %q, want %q", parser.Name(), name)
			}
		})
	}
}

func TestPythonToolCalls(t *testing.T) {
	input := `[get_weather(location="Paris", enabled="true", count=9223372036854775807, active=True, missing=None, json="{\"x\":1}", code="import (\"fmt\")", nested=[1, {"ok": false}]), second(text='a, b (c) \'quoted\'')]`
	calls := Parser{}.ToolCall(context.Background(), nil, input)
	if len(calls) != 2 {
		t.Fatalf("calls: got %d, want 2: %#v", len(calls), calls)
	}
	args := calls[0].Function.Arguments
	if args["enabled"] != "true" || args["json"] != `{"x":1}` || args["code"] != `import ("fmt")` {
		t.Errorf("quoted values were coerced: %#v", args)
	}
	if args["active"] != true || args["missing"] != nil {
		t.Errorf("bare scalar values: %#v", args)
	}
	if got, ok := args["count"].(json.Number); !ok || got.String() != "9223372036854775807" {
		t.Errorf("count: got %#v, want exact json.Number", args["count"])
	}
	nested, ok := args["nested"].([]any)
	if !ok || len(nested) != 2 {
		t.Errorf("nested: got %#v", args["nested"])
	}
	if calls[1].Function.Arguments["text"] != "a, b (c) 'quoted'" {
		t.Errorf("escaped text: got %#v", calls[1].Function.Arguments["text"])
	}
}

func TestUnbracketedCommaSeparatedPythonToolCalls(t *testing.T) {
	calls := Parser{}.ToolCall(context.Background(), nil, `first(x=1), second(y=2)`)
	if len(calls) != 2 || calls[0].Status != 0 || calls[1].Status != 0 {
		t.Fatalf("calls: got %#v, want two successful calls", calls)
	}
	if calls[0].Function.Name != "first" || calls[1].Function.Name != "second" {
		t.Errorf("names: got %q and %q, want first and second", calls[0].Function.Name, calls[1].Function.Name)
	}
}

func TestJSONToolCallsAndSerialization(t *testing.T) {
	input := `[{"name":"one","arguments":{"number":9007199254740993,"text":"42","object":{"x":true}}},{"name":"two","arguments":{"nil":null}}]`
	calls := Parser{}.ToolCall(context.Background(), nil, input)
	if len(calls) != 2 || calls[0].Function.Name != "one" || calls[1].Function.Name != "two" {
		t.Fatalf("calls: got %#v", calls)
	}
	if number, ok := calls[0].Function.Arguments["number"].(json.Number); !ok || number != "9007199254740993" {
		t.Errorf("number: got %#v", calls[0].Function.Arguments["number"])
	}
	if calls[0].Function.Arguments["text"] != "42" {
		t.Errorf("quoted number: got %#v", calls[0].Function.Arguments["text"])
	}
	data, err := json.Marshal(calls[0].Function.Arguments)
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	if !strings.HasPrefix(string(data), `"{`) || !strings.Contains(string(data), `\"number\":9007199254740993`) {
		t.Errorf("OpenAI arguments JSON: got %s", data)
	}
}

func TestMalformedToolCallsAreRetained(t *testing.T) {
	tests := []string{
		`[good(x=1), broken(x=)]`,
		`[broken(x=), good(x=1)]`,
		`[good(x=1), broken(x=), good2(x=2)]`,
		`[{"name":"bad","arguments":[]},{"name":"good","arguments":{}}]`,
		`[{"name":"good","arguments":{}},{"name":"bad","arguments":[]}]`,
		`[{"name":"good","arguments":{}},{"name":"bad","arguments":[]},{"name":"good2","arguments":{}}]`,
		`[{"name":"x","arguments":{}}] trailing`,
		`{"name":"x","arguments":[]}`,
		``,
		`[]`,
		`[ ]`,
		`junk f(x=1)`,
		`f(x=1) junk`,
		toolOpen + toolClose,
		toolOpen + `f(x=1)` + toolClose + `junk`,
	}
	for _, input := range tests {
		calls := Parser{}.ToolCall(context.Background(), nil, input)
		if len(calls) != 1 || calls[0].Status != parseErrorStatus || calls[0].Function.Name != "" || calls[0].Raw != input || calls[0].Error == "" {
			t.Errorf("failed call for %q: got %#v", input, calls)
		}
	}
}

func TestDuplicateKeysAreRejected(t *testing.T) {
	inputs := []string{
		`f(x=1, x=2)`,
		`f(x={"a":1,"a":2})`,
		`{"name":"f","arguments":{"x":1,"x":2}}`,
		`{"name":"f","arguments":{"nested":{"a":1,"\u0061":2}}}`,
	}
	for _, input := range inputs {
		calls := Parser{}.ToolCall(context.Background(), nil, input)
		if len(calls) != 1 || calls[0].Status != parseErrorStatus || calls[0].Raw != input {
			t.Errorf("ToolCall(%q): got %#v, want one atomic failure", input, calls)
		}
	}
}

func TestToolMarkerTextRemainsAString(t *testing.T) {
	calls := Parser{}.ToolCall(context.Background(), nil,
		`send(text="before <|tool_call_start|> after")`)
	if len(calls) != 1 || calls[0].Status != 0 {
		t.Fatalf("calls: got %#v, want one successful call", calls)
	}
	if got := calls[0].Function.Arguments["text"]; got != "before <|tool_call_start|> after" {
		t.Errorf("text: got %#v", got)
	}
}

func TestNativeMarkerWrappedCalls(t *testing.T) {
	input := toolOpen + `[one(x=1)]` + toolClose + toolOpen + `[two(x=2)]` + toolClose
	calls := Parser{}.ToolCall(context.Background(), nil, input)
	if len(calls) != 2 || calls[0].Function.Name != "one" || calls[1].Function.Name != "two" {
		t.Fatalf("calls: got %#v", calls)
	}
}

func TestClosingMarkerInsideArguments(t *testing.T) {
	inputs := []string{
		toolOpen + `send(text="before <|tool_call_end|> after")` + toolClose,
		toolOpen + `{"name":"send","arguments":{"text":"before <|tool_call_end|> after"}}` + toolClose,
		toolOpen + `send(text="escaped \"<|tool_call_end|>\" value")` + toolClose,
		toolOpen + `{"name":"send","arguments":{"text":"escaped \"<|tool_call_end|>\" value"}}` + toolClose,
	}
	for _, input := range inputs {
		calls := Parser{}.ToolCall(context.Background(), nil, input)
		if len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Name != "send" {
			t.Errorf("ToolCall(%q): got %#v, want one send call", input, calls)
		}
	}
}

func TestStateMachineAtEveryMarkerSplit(t *testing.T) {
	payload := `send(text="before <|tool_call_end|> after")`
	stream := toolOpen + payload + toolClose
	for split := range len(stream) + 1 {
		t.Run(fmt.Sprintf("split-%d", split), func(t *testing.T) {
			sm := Parser{}.NewStateMachine()
			var tooling strings.Builder
			for _, fragment := range []string{stream[:split], stream[split:]} {
				result, _ := sm.Classify(fragment)
				if result.Channel == parsers.ChannelTool {
					tooling.WriteString(result.Content)
				}
			}
			flusher := sm.(parsers.StateMachineFlusher)
			for result := flusher.Flush(); result != (parsers.Result{}); result = flusher.Flush() {
				if result.Channel == parsers.ChannelTool {
					tooling.WriteString(result.Content)
				}
			}
			calls := Parser{}.ToolCall(context.Background(), nil, tooling.String())
			if len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Arguments["text"] != "before <|tool_call_end|> after" {
				t.Errorf("split %d: content %q, calls %#v", split, tooling.String(), calls)
			}
			if got := flusher.Flush(); got != (parsers.Result{}) {
				t.Errorf("second drained Flush: got %#v", got)
			}
		})
	}
}

func TestStartsAfterMultiCallWrapper(t *testing.T) {
	var sm stateMachine
	for _, last := range []string{"c", "b"} {
		input := toolOpen + `{"name":"a","arguments":{"x":"1"}},{"name":"b","arguments":{"x":"2"}}` + toolClose + toolOpen + last + `(x="3")` + toolClose
		for _, tokenAware := range []bool{false, true} {
			for split := range len(input) + 1 {
				sm.Reset()
				first, _ := sm.classify(input[:split], tokenAware, false)
				starts := sm.ToolCallDeltas()
				second, _ := sm.classify(input[split:], tokenAware, false)
				starts = append(starts, sm.ToolCallDeltas()...)
				if len(starts) != 2 || starts[0].Index != 0 || starts[0].Function.Name != "a" || starts[1].Index != 2 || starts[1].Function.Name != last {
					t.Fatalf("split %d: got starts %+v, want a:0 and %s:2", split, starts, last)
				}
				if starts[0].ID == "" || starts[1].ID == "" || starts[0].ID == starts[1].ID || !slices.Equal(starts, sm.StartedToolCalls()) {
					t.Fatalf("split %d: got deltas %+v and starts %+v, want stable distinct IDs", split, starts, sm.StartedToolCalls())
				}
				calls := parseToolCalls(first.Content + second.Content)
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

func TestStateMachine(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	steps := []struct {
		input   string
		channel parsers.Channel
		content string
	}{
		{"<think>", parsers.ChannelNone, ""},
		{"reason", parsers.ChannelReasoning, "reason"},
		{"</think>", parsers.ChannelNone, ""},
		{"answer", parsers.ChannelAnswer, "answer"},
		{"<|tool_", parsers.ChannelNone, ""},
		{"call_start|>", parsers.ChannelNone, ""},
		{`[weather(city="Paris")]`, parsers.ChannelNone, ""},
		{toolClose, parsers.ChannelTool, toolOpen + `[weather(city="Paris")]` + toolClose},
		{"after", parsers.ChannelAnswer, "after"},
	}
	for _, step := range steps {
		got, eog := sm.Classify(step.input)
		if eog || got.Channel != step.channel || got.Content != step.content {
			t.Errorf("Classify(%q): got %#v, eog %v, want channel %v content %q", step.input, got, eog, step.channel, step.content)
		}
	}
	streamer := sm.(parsers.ToolCallDeltaStreamer)
	if got := streamer.ToolCallDeltas(); len(got) != 1 || got[0].Function.Name != "weather" {
		t.Errorf("deltas: got %#v", got)
	}
}

func TestFlushAndReset(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	sm.Classify(toolOpen)
	sm.Classify(`[unfinished(x=1)`)
	flusher := sm.(parsers.StateMachineFlusher)
	if got := flusher.Flush(); got.Channel != parsers.ChannelTool || got.Content != toolOpen+`[unfinished(x=1)` {
		t.Errorf("Flush: got %#v", got)
	}
	sm.Reset()
	if got := flusher.Flush(); got != (parsers.Result{}) {
		t.Errorf("Flush after Reset: got %#v", got)
	}
	if got := sm.(parsers.ToolCallDeltaStreamer).StartedToolCalls(); len(got) != 0 {
		t.Errorf("StartedToolCalls after Reset: got %#v", got)
	}
}

func TestFragmentedStartTiming(t *testing.T) {
	var sm stateMachine
	sm.Reset()
	index := 0
	for _, tt := range []struct {
		input string
		want  []string
	}{
		{toolOpen + `[  {"arguments":{"s":["\"}]" ]},"name":"one"},{"name":"two","arguments":{}}]`, []string{"one", "two"}},
		{toolClose + toolOpen + `[three  (`, []string{"three"}},
		{`s='\', fake()'), four(`, []string{"four"}},
		{`)]` + toolClose, nil},
	} {
		for i := range len(tt.input) {
			sm.Classify(tt.input[i : i+1])
			got := sm.ToolCallDeltas()
			if i < len(tt.input)-1 {
				if len(got) != 0 {
					t.Fatalf("byte %d: unexpected starts %+v", i, got)
				}
				continue
			}
			if len(got) != len(tt.want) {
				t.Fatalf("starts: got %+v, want %v", got, tt.want)
			}
			for j, name := range tt.want {
				if got[j].Index != index || got[j].Function.Name != name {
					t.Fatalf("start: got %+v, want %s at index %d", got[j], name, index)
				}
				index++
			}
		}
	}
}

func TestDeltaDetectionIsStructural(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"incomplete JSON object", `{"name":"bad","arguments":{"text":"helper()"}`, nil},
		{"incomplete JSON array", `[{"name":"bad","arguments":{"text":"helper()"}`, nil},
		{"Python nested-looking string", `[send(text="helper(x)")]`, []string{"send"}},
		{"JSON invalid name", `{"name":1,"arguments":{}}`, nil},
		{"JSON invalid arguments", `{"name":"bad","arguments":[]}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var discovery callDiscovery
			got := discovery.names(tt.input)
			if !slices.Equal(got, tt.want) {
				t.Errorf("names: got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMalformedNestedObjectAndOuterList(t *testing.T) {
	for _, input := range []string{`f(x={`, `f(x={   `, `[good(x=1)`} {
		calls := Parser{}.ToolCall(context.Background(), nil, input)
		last := calls[len(calls)-1]
		if last.Status != parseErrorStatus || last.Raw == "" || last.Error == "" {
			t.Errorf("ToolCall(%q): got %#v, want failure evidence", input, calls)
		}
	}
}

func TestPythonJSONNumbers(t *testing.T) {
	calls := Parser{}.ToolCall(context.Background(), nil, `f(x=1e9999)`)
	if got := calls[0].Function.Arguments["x"]; got != json.Number("1e9999") {
		t.Errorf("huge exponent: got %#v, want exact json.Number", got)
	}
	if _, err := json.Marshal(calls[0].Function.Arguments); err != nil {
		t.Fatalf("marshal accepted number: %v", err)
	}
	for _, number := range []string{"NaN", "Inf", "Infinity", "0x1p2", "1_000", "+1", "01", "00.1", "-01"} {
		calls := Parser{}.ToolCall(context.Background(), nil, "f(x="+number+")")
		if calls[len(calls)-1].Status != parseErrorStatus {
			t.Errorf("number %q: got %#v, want failure", number, calls)
		}
	}
}

func TestAttachedReasoningAndCoalescedTools(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	first, _ := sm.Classify("answer<think>reason</thi")
	second, _ := sm.Classify("nk>tail")
	third, _ := sm.Classify("")
	if first.Channel != parsers.ChannelAnswer || first.Content != "answer" ||
		second.Channel != parsers.ChannelReasoning || second.Content != "reason" ||
		third.Channel != parsers.ChannelAnswer || third.Content != "tail" {
		t.Fatalf("reasoning results: got %#v, %#v, %#v", first, second, third)
	}

	sm.Reset()
	fragment := toolOpen + `[one(x=1)]` + toolClose + toolOpen + `[two(x=2)]` + toolClose
	one, _ := sm.Classify(fragment)
	two := sm.(parsers.StateMachineFlusher).Flush()
	if one.Channel != parsers.ChannelTool || two != (parsers.Result{}) {
		t.Fatalf("tool results: got %#v, %#v", one, two)
	}
	calls := Parser{}.ToolCall(context.Background(), nil, one.Content)
	if len(calls) != 2 || calls[0].Function.Name != "one" || calls[1].Function.Name != "two" {
		t.Errorf("coalesced calls: got %#v", calls)
	}
}

func TestStateMachinePreservesToolBlockBoundaries(t *testing.T) {
	tests := []struct {
		name   string
		stream string
	}{
		{name: "malformed blocks cannot combine", stream: toolOpen + `f(x=` + toolClose + toolOpen + `1)` + toolClose},
		{name: "missing final closer", stream: toolOpen + `f()` + toolClose + toolOpen + `g()`},
		{name: "empty sibling", stream: toolOpen + `f()` + toolClose + toolOpen + toolClose + toolOpen + `g()` + toolClose},
		{name: "bare opener", stream: toolOpen},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sm := Parser{}.NewStateMachine()
			var tooling strings.Builder
			if result, _ := sm.Classify(tt.stream); result.Channel == parsers.ChannelTool {
				tooling.WriteString(result.Content)
			}
			for result := sm.(parsers.StateMachineFlusher).Flush(); result != (parsers.Result{}); result = sm.(parsers.StateMachineFlusher).Flush() {
				if result.Channel == parsers.ChannelTool {
					tooling.WriteString(result.Content)
				}
			}
			calls := Parser{}.ToolCall(t.Context(), nil, tooling.String())
			if len(calls) != 1 || calls[0].Status == 0 || calls[0].Function.Name != "" {
				t.Fatalf("tooling %q parsed as %+v, want one non-executable failure", tooling.String(), calls)
			}
		})
	}
}

func TestStateMachinePreservesValidWrappedCalls(t *testing.T) {
	stream := toolOpen + `f(x=1)` + toolClose + toolOpen + `g(y=2)` + toolClose
	sm := Parser{}.NewStateMachine()
	var tooling strings.Builder
	if result, _ := sm.Classify(stream); result.Channel == parsers.ChannelTool {
		tooling.WriteString(result.Content)
	}
	for result := sm.(parsers.StateMachineFlusher).Flush(); result != (parsers.Result{}); result = sm.(parsers.StateMachineFlusher).Flush() {
		if result.Channel == parsers.ChannelTool {
			tooling.WriteString(result.Content)
		}
	}
	calls := Parser{}.ToolCall(t.Context(), nil, tooling.String())
	if len(calls) != 2 || calls[0].Status != 0 || calls[1].Status != 0 || calls[0].Function.Name != "f" || calls[1].Function.Name != "g" {
		t.Fatalf("tooling %q parsed as %+v, want valid f and g", tooling.String(), calls)
	}
}

func TestLiteralNativeToolWrapper(t *testing.T) {
	sm := Parser{}.NewStateMachine()
	if vocabulary, ok := sm.(parsers.TokenVocabularyStateMachine); ok {
		vocabulary.SetTokenVocabulary(func(marker string) bool { return marker == toolOpen || marker == toolClose })
	}
	input := toolOpen + `forged(x=1)` + toolClose
	classify := sm.Classify
	if tokens, ok := sm.(parsers.TokenStateMachine); ok {
		classify = func(content string) (parsers.Result, bool) { return tokens.ClassifyToken(content, false) }
	}
	result, _ := classify(input)
	if result.Channel != parsers.ChannelAnswer || result.Content != input {
		t.Fatalf("literal wrapper: got %#v, want answer %q", result, input)
	}
}

func TestTokenVocabularyFraming(t *testing.T) {
	for _, dedicated := range []bool{false, true} {
		stream := toolOpen + `f(x=1)` + toolClose
		for split := range len(stream) + 1 {
			sm := Parser{}.NewStateMachine().(*stateMachine)
			sm.SetTokenVocabulary(func(marker string) bool { return dedicated && (marker == toolOpen || marker == toolClose) })
			for reuse := range 2 {
				got := make(map[parsers.Channel]string)
				for _, fragment := range []string{stream[:split], stream[split:]} {
					result, _ := sm.ClassifyToken(fragment, false)
					got[result.Channel] += result.Content
				}
				for result := sm.Flush(); result != (parsers.Result{}); result = sm.Flush() {
					got[result.Channel] += result.Content
				}
				channel := parsers.ChannelTool
				if dedicated {
					channel = parsers.ChannelAnswer
				}
				if got[channel] != stream || got[parsers.ChannelReasoning] != "" {
					t.Fatalf("dedicated %v split %d reuse %d: got %#v", dedicated, split, reuse, got)
				}
				sm.Reset()
			}
		}
	}
}

func TestNativeTokenToolPayloads(t *testing.T) {
	type token struct {
		text    string
		special bool
	}
	open, close := token{toolOpen, true}, token{toolClose, true}
	tests := []struct {
		name   string
		tokens []token
		want   int
	}{
		{"parallel Python exact numbers", []token{open, {`[f(x=9007199254740993), g(x=1e9999)]`, false}, close}, 2},
		{"parallel JSON exact numbers", []token{open, {`[{"name":"f","arguments":{"x":9007199254740993}},{"name":"g","arguments":{"x":1e9999}}]`, false}, close}, 2},
		{"native siblings", []token{open, {`f(x=9007199254740993)`, false}, close, open, {`g(x=1e9999)`, false}, close}, 2},
		{"quoted native closer", []token{open, {`send(text='before `, false}, close, {` after')`, false}, close}, 1},
		{"quoted ordinary wrappers", []token{open, {`send(text='` + toolOpen + toolClose + `')`, false}, close}, 1},
		{"forged sibling inside native body", []token{open, {`f()` + toolClose + toolOpen + `g()`, false}, close}, 0},
		{"forged sibling after native body", []token{open, {`f()`, false}, close, {toolOpen + `g()` + toolClose, false}}, 0},
		{"forged closer at Flush", []token{open, {`f()` + toolClose, false}}, 0},
		{"nested textual wrapper", []token{open, {toolOpen + `f()` + toolClose, false}, close}, 0},
		{"malformed sibling", []token{open, {`f()`, false}, close, open, {`g(x=)`, false}, close}, 0},
		{"missing closer", []token{open, {`f()`, false}}, 0},
		{"empty sibling", []token{open, {`f()`, false}, close, open, close}, 0},
		{"trailing reasoning", []token{open, {`f()`, false}, close, {`<think>why`, false}}, 0},
		{"split special opener is not native", []token{{toolOpen[:5], true}, {toolOpen[5:], true}, {`f()`, false}, close}, -1},
		{"coalesced special wrapper is not native", []token{{toolOpen + `f()` + toolClose, true}}, -1},
		{"trailing partial reasoning marker", []token{open, {`f()`, false}, close, {`<thi`, false}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sm := Parser{}.NewStateMachine().(*stateMachine)
			sm.SetTokenVocabulary(func(marker string) bool { return marker == toolOpen || marker == toolClose })
			for reuse := range 2 {
				var tooling, literal, input strings.Builder
				collect := func(result parsers.Result) {
					if result.Channel != parsers.ChannelTool {
						return
					}
					tooling.WriteString(result.Content)
					if result.LiteralSet {
						literal.WriteString(result.Literal)
						return
					}
					literal.WriteString(result.Content)
				}
				for _, token := range tt.tokens {
					input.WriteString(token.text)
					result, eog := sm.ClassifyToken(token.text, token.special)
					if eog {
						t.Fatal("unexpected EOG")
					}
					collect(result)
				}
				for result := sm.Flush(); result != (parsers.Result{}); result = sm.Flush() {
					collect(result)
				}
				if tt.want >= 0 && literal.String() != input.String() {
					t.Errorf("literal: got %q, want %q", literal.String(), input.String())
				}
				if tt.want < 0 {
					if tooling.Len() != 0 || len(sm.StartedToolCalls()) != 0 {
						t.Fatalf("non-native opener created tool activity: %q", tooling.String())
					}
				} else {
					calls := Parser{}.ToolCall(t.Context(), nil, tooling.String())
					if tt.want == 0 {
						if len(calls) != 1 || calls[0].Status != parseErrorStatus || calls[0].Function.Name != "" || calls[0].Raw != tooling.String() {
							t.Fatalf("reuse %d: got %#v, want atomic failure", reuse, calls)
						}
					} else {
						if len(calls) != tt.want || calls[0].Status != 0 {
							t.Fatalf("got %#v, want %d valid calls", calls, tt.want)
						}
						if tt.want == 2 && (calls[0].Function.Arguments["x"] != json.Number("9007199254740993") || calls[1].Function.Arguments["x"] != json.Number("1e9999")) {
							t.Fatalf("lost exact numbers: %#v", calls)
						}
						if tt.name == "quoted native closer" && calls[0].Function.Arguments["text"] != "before "+toolClose+" after" {
							t.Fatalf("lost quoted native marker: %#v", calls)
						}
						if tt.name == "quoted ordinary wrappers" && calls[0].Function.Arguments["text"] != toolOpen+toolClose {
							t.Fatalf("lost quoted ordinary markers: %#v", calls)
						}
					}
				}
				sm.Reset()
				if sm.Flush() != (parsers.Result{}) || len(sm.StartedToolCalls()) != 0 || len(sm.ToolCallDeltas()) != 0 {
					t.Fatal("Reset retained request state")
				}
			}
		})
	}
}

func TestTokenTextualReasoning(t *testing.T) {
	stream := `answer<think>reason</think>tail`
	for split := range len(stream) + 1 {
		sm := Parser{}.NewStateMachine().(*stateMachine)
		sm.SetTokenVocabulary(func(marker string) bool { return marker == toolOpen || marker == toolClose })
		got := make(map[parsers.Channel]string)
		for _, fragment := range []string{stream[:split], stream[split:]} {
			result, _ := sm.ClassifyToken(fragment, false)
			got[result.Channel] += result.Content
		}
		for result := sm.Flush(); result != (parsers.Result{}); result = sm.Flush() {
			got[result.Channel] += result.Content
		}
		if got[parsers.ChannelAnswer] != "answertail" || got[parsers.ChannelReasoning] != "reason" || got[parsers.ChannelTool] != "" {
			t.Fatalf("split %d: got %#v", split, got)
		}
	}
}
