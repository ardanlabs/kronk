package model

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
)

// withCleanRegistry saves and restores the package-level registry so each
// test starts from a known empty state without leaking factories into
// neighboring tests.
func withCleanRegistry(t *testing.T) {
	t.Helper()
	saved := registeredParsers
	registeredParsers = nil
	t.Cleanup(func() {
		registeredParsers = saved
	})
}

// fakeParser is a minimal custom Parser used to verify registry dispatch.
type fakeParser struct {
	name string
}

func (f fakeParser) Name() string                  { return f.name }
func (f fakeParser) NewStateMachine() StateMachine { return nil }
func (f fakeParser) ToolCall(_ context.Context, _ applog.Logger, _ string) []ResponseToolCall {
	return nil
}

// claimingFactory builds a factory that claims a fingerprint when its match
// substring appears in the model name (or returns false for "" match).
func claimingFactory(name, match string) ParserFactory {
	return func(fp Fingerprint) (Parser, bool) {
		if match != "" && containsLower(fp.ModelName, match) {
			return fakeParser{name: name}, true
		}
		return nil, false
	}
}

// catchAllFactory always claims; used to exercise the standard-parser
// fallback path.
func catchAllFactory(name string) ParserFactory {
	return func(_ Fingerprint) (Parser, bool) {
		return fakeParser{name: name}, true
	}
}

// containsLower is a tiny helper that mimics the lowercase-substring match
// each real parser does on the model name.
func containsLower(s, substr string) bool {
	if substr == "" {
		return false
	}
	// inline strings.Contains(strings.ToLower(s), substr) without imports
	for i := 0; i+len(substr) <= len(s); i++ {
		match := true
		for j := 0; j < len(substr); j++ {
			c := s[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != substr[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// TestRegisterParser_AppendsInOrder verifies registrations preserve order.
func TestRegisterParser_AppendsInOrder(t *testing.T) {
	withCleanRegistry(t)

	RegisterParser(claimingFactory("a", ""))
	RegisterParser(claimingFactory("b", ""))
	RegisterParser(claimingFactory("c", ""))

	if got := len(registeredParsers); got != 3 {
		t.Fatalf("len(registeredParsers) = %d, want 3", got)
	}
}

// TestSelectParser_FirstClaimerWins verifies registration order determines
// which parser is selected when multiple could claim.
func TestSelectParser_FirstClaimerWins(t *testing.T) {
	withCleanRegistry(t)

	// Both "qwen" and the catch-all would claim a Qwen model, but qwen is
	// registered first.
	RegisterParser(claimingFactory("qwen", "qwen"))
	RegisterParser(catchAllFactory("fallback"))

	got := selectParser(Fingerprint{ModelName: "Qwen3-Coder-30B"})
	if got == nil {
		t.Fatal("selectParser returned nil, want qwen")
	}
	if got.Name() != "qwen" {
		t.Errorf("selected = %q, want qwen", got.Name())
	}
}

// TestSelectParser_FallsThroughToCatchAll verifies an unknown model lands
// on the last-registered catch-all.
func TestSelectParser_FallsThroughToCatchAll(t *testing.T) {
	withCleanRegistry(t)

	RegisterParser(claimingFactory("qwen", "qwen"))
	RegisterParser(claimingFactory("mistral", "mistral"))
	RegisterParser(catchAllFactory("fallback"))

	got := selectParser(Fingerprint{ModelName: "Llama-3-8B-Instruct"})
	if got == nil {
		t.Fatal("selectParser returned nil, want fallback")
	}
	if got.Name() != "fallback" {
		t.Errorf("selected = %q, want fallback", got.Name())
	}
}

// TestSelectParser_CustomDeclinesUsesBuiltins verifies callers do not need
// to register the standard model-family parsers themselves.
func TestSelectParser_CustomDeclinesUsesBuiltins(t *testing.T) {
	withCleanRegistry(t)

	RegisterParser(claimingFactory("custom", "custom"))

	got := selectParser(Fingerprint{ChatTemplate: "<|python_tag|>"})
	if got == nil || got.Name() != "llama" {
		t.Errorf("selectParser: got %v, want built-in llama", got)
	}
}

// TestSelectParser_EmptyRegistry verifies an unknown model has a fallback
// even when the caller has registered no parsers.
func TestSelectParser_EmptyRegistry(t *testing.T) {
	withCleanRegistry(t)

	if got := selectParser(Fingerprint{}); got == nil || got.Name() != "fallback" {
		t.Errorf("selectParser: got %v, want built-in fallback", got)
	}
}

// TestSelectParser_RegistrationOrderMattersForOverlap verifies that if two
// factories both claim the same model, the earlier-registered one wins.
func TestSelectParser_RegistrationOrderMattersForOverlap(t *testing.T) {
	withCleanRegistry(t)

	// Both factories would claim "qwen-coder" — first wins.
	RegisterParser(claimingFactory("first", "qwen"))
	RegisterParser(claimingFactory("second", "qwen"))

	got := selectParser(Fingerprint{ModelName: "qwen-coder"})
	if got == nil {
		t.Fatal("selectParser returned nil")
	}
	if got.Name() != "first" {
		t.Errorf("selected = %q, want first", got.Name())
	}
}

func TestSelectParser_BuiltinPrecedence(t *testing.T) {
	withCleanRegistry(t)

	for _, tt := range []struct {
		name string
		fp   Fingerprint
		want string
	}{
		{"Inkling 2 architecture", Fingerprint{Architecture: "inkling2"}, "inkling"},
		{"Inkling 2 loop architecture", Fingerprint{Architecture: "inkling2_loop"}, "inkling"},
		{"Inkling protocol before Qwen", Fingerprint{Architecture: "qwen3", ChatTemplate: "<|message_model|><|content_text|><|content_model_end_sampling|>"}, "inkling"},
		{"Inkling protocol before Harmony", Fingerprint{ChatTemplate: "<|message_model|><|content_text|><|content_model_end_sampling|> <|channel|> <|constrain|>json"}, "inkling"},
		{"Inkling name alone is not a protocol", Fingerprint{ModelName: "Inkling-2-Mini"}, "fallback"},
		{"Muse architecture", Fingerprint{Architecture: "muse-glimmer"}, "muse-glimmer"},
		{"Muse recipient protocol", Fingerprint{ChatTemplate: "<|start|>assistant to=self<|message|> <atem:function_calls>"}, "muse-glimmer"},
		{"XML Harmony before Qwen", Fingerprint{Architecture: "qwen2", ChatTemplate: "<|channel|> <|constrain|>xml rfl:parameter"}, "beam"},
		{"JSON Harmony before Qwen", Fingerprint{Architecture: "qwen2", ChatTemplate: "<|channel|> <|constrain|>json"}, "gpt-oss"},
		{"Qwen lineage", Fingerprint{Architecture: "qwen3"}, "qwen"},
		{"unknown lineage", Fingerprint{Architecture: "unknown"}, "fallback"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := selectParser(tt.fp)
			if got == nil || got.Name() != tt.want {
				t.Fatalf("selectParser: got %v, want %s", got, tt.want)
			}
		})
	}
}

func TestBuiltinParser_SparkToolCalls(t *testing.T) {
	withCleanRegistry(t)
	p := selectParser(Fingerprint{Architecture: "spark2_5", ChatTemplate: "<|Bot|><tool_call><arg_key><arg_value></tool_call>"})
	sm := p.NewStateMachine()
	stream := sm.(ToolCallDeltaStreamer)
	tools := []D{
		{"type": "function", "function": D{"name": "get_time"}},
		{"type": "function", "function": D{"name": "lookup", "parameters": D{"properties": D{"number": D{"type": "integer"}}}}},
	}

	var buf strings.Builder
	for _, piece := range []string{"<tool_call>get_time</tool_", "call><tool_call>lookup<arg_", "key>number</arg_key><arg_value>73</arg_value></tool_call>"} {
		r, _ := sm.(TokenStateMachine).ClassifyToken(piece, false)
		buf.WriteString(r.Content)
	}

	calls := p.(ToolCallSchemaParser).ToolCallWithSchema(t.Context(), nil, buf.String(), tools)
	if len(calls) != 2 || calls[0].Function.Name != "get_time" || !reflect.DeepEqual(calls[0].Function.Arguments, ToolCallArguments{}) ||
		calls[1].Function.Name != "lookup" || calls[1].Function.Arguments["number"] != json.Number("73") {
		t.Fatalf("calls: got %+v, want get_time({}) then lookup with integer 73", calls)
	}
	starts := stream.ToolCallDeltas()
	if len(starts) != 2 || starts[0].Index != 0 || starts[0].Function.Name != "get_time" || starts[1].Index != 1 || starts[1].Function.Name != "lookup" {
		t.Errorf("stream: got %+v, want get_time then lookup", starts)
	}
	sm.Reset()
	sm.Classify("<tool_call>get_time")
	r := sm.(StateMachineFlusher).Flush()
	if invalid := p.ToolCall(t.Context(), nil, r.Content); len(invalid) != 1 || invalid[0].Status == 0 || len(stream.StartedToolCalls()) != 0 {
		t.Errorf("unclosed call: got %+v, want failure without a tool start", invalid)
	}
}

func TestBuiltinParser_PublicToolSchema(t *testing.T) {
	withCleanRegistry(t)
	parser := selectParser(Fingerprint{Architecture: "qwen3"})
	tools := []D{{"type": "function", "function": D{
		"name": "lookup", "parameters": D{"properties": D{
			"id": D{"type": "integer"}, "enabled": D{"type": "boolean"},
		}},
	}}}
	calls := parser.(ToolCallSchemaParser).ToolCallWithSchema(t.Context(), nil,
		"<function=lookup>\n<parameter=id>\n9007199254740993\n</parameter>\n<parameter=enabled>\ntrue\n</parameter>\n</function>", tools)
	if len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Name != "lookup" {
		t.Fatalf("ToolCallWithSchema: got %+v, want one valid lookup call", calls)
	}
	want := ToolCallArguments{"id": json.Number("9007199254740993"), "enabled": true}
	if !reflect.DeepEqual(calls[0].Function.Arguments, want) {
		t.Errorf("arguments: got %#v, want %#v", calls[0].Function.Arguments, want)
	}
	encoded, err := json.Marshal(calls[0].Function.Arguments)
	if err != nil || string(encoded) != `"{\"enabled\":true,\"id\":9007199254740993}"` {
		t.Errorf("argument wire encoding: got %s, %v, want JSON string with exact integer", encoded, err)
	}

	raw := `<tool_call>{"name":"lookup","arguments":[]}</tool_call>`
	failed := parser.ToolCall(t.Context(), nil, raw)
	if len(failed) != 1 || failed[0].Status != 2 || failed[0].Raw != raw || failed[0].Error == "" {
		t.Errorf("invalid call: got %+v, want retained raw output and parse error", failed)
	}

	sm := parser.NewStateMachine()
	sm.Classify(`<tool_call>{"name":"lookup","arguments":{}}`)
	streamer := sm.(ToolCallDeltaStreamer)
	deltas := streamer.ToolCallDeltas()
	if len(deltas) != 1 || deltas[0].ID == "" || deltas[0].Index != 0 || deltas[0].Type != "function" || deltas[0].Function.Name != "lookup" {
		t.Fatalf("tool deltas: got %+v, want lookup identity", deltas)
	}
	if started := streamer.StartedToolCalls(); !reflect.DeepEqual(started, deltas) {
		t.Errorf("started calls: got %+v, want %+v", started, deltas)
	}
	if got := streamer.ToolCallDeltas(); len(got) != 0 {
		t.Errorf("drained deltas: got %+v, want none", got)
	}
	sm.Reset()
	if got := streamer.StartedToolCalls(); len(got) != 0 {
		t.Errorf("started calls after reset: got %+v, want none", got)
	}
}

// TestBuiltinParser_BeamDecodedSchema exercises both document conversions
// before Beam interprets the XML parameter values.
func TestBuiltinParser_BeamDecodedSchema(t *testing.T) {
	withCleanRegistry(t)
	parser := selectParser(Fingerprint{Architecture: "beam", ChatTemplate: "<|channel|>"})
	const request = `{"tools":[{"type":"function","function":{
		"name":"lookup","parameters":{"type":"object","required":[],"properties":{
			"id":{"oneOf":[{"type":"string"},{"type":"integer"}]},
			"enabled":{"anyOf":[false,{"type":"boolean"},{"type":"string"}]},
			"empty":{"type":"array"},
			"items":{"anyOf":[{"type":"array"},{"type":"null"}]}
		}}
	}}]}`
	decode := func() D {
		var m map[string]any
		if err := json.Unmarshal([]byte(request), &m); err != nil {
			t.Fatal(err)
		}
		return MapToModelD(m)
	}
	doc := decode()
	before := decode()
	const frame = `<|start|>assistant to=lookup<|channel|>analysis <|constrain|>xml<|message|><rfl:parameter name="id">
9007199254740993
</rfl:parameter>
<rfl:parameter name="enabled">
true
</rfl:parameter>
<rfl:parameter name="empty">
[]
</rfl:parameter>
<rfl:parameter name="items">
[{"n":18446744073709551616},"two",false,null]
</rfl:parameter><|call|>`
	calls := parser.(ToolCallSchemaParser).ToolCallWithSchema(t.Context(), nil, frame, doc["tools"].([]D))
	if !reflect.DeepEqual(doc, before) {
		t.Errorf("request mutated: got %#v, want %#v", doc, before)
	}
	if len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Name != "lookup" {
		t.Fatalf("ToolCallWithSchema: got %+v, want one valid lookup call", calls)
	}
	want := ToolCallArguments{
		"id":      json.Number("9007199254740993"),
		"enabled": true,
		"empty":   []any{},
		"items":   []any{map[string]any{"n": json.Number("18446744073709551616")}, "two", false, nil},
	}
	if got := calls[0].Function.Arguments; !reflect.DeepEqual(got, want) {
		t.Errorf("arguments: got %#v, want %#v", got, want)
	}
}

func TestBuiltinParser_ResetPendingToolCall(t *testing.T) {
	withCleanRegistry(t)
	sm := selectParser(Fingerprint{Architecture: "qwen3"}).NewStateMachine()
	streamer := sm.(ToolCallDeltaStreamer)
	sm.Classify(`<tool_call>{"name":"old","arguments":{"key":"unfinished`)
	started := streamer.StartedToolCalls()
	if len(started) != 1 || started[0].ID == "" || started[0].Function.Name != "old" {
		t.Fatalf("started calls: got %+v, want old before reset", started)
	}
	oldID := started[0].ID

	// Reset before draining either the identity delta or the partial payload.
	sm.Reset()
	if got := streamer.ToolCallDeltas(); len(got) != 0 {
		t.Errorf("pending deltas after reset: got %+v, want none", got)
	}
	if got := streamer.StartedToolCalls(); len(got) != 0 {
		t.Errorf("started calls after reset: got %+v, want none", got)
	}
	if got := sm.(StateMachineFlusher).Flush(); got != (Result{}) {
		t.Errorf("flush after reset: got %+v, want no partial payload", got)
	}
	sm.Classify(`<tool_call>{"name":"fresh","arguments":{}}</tool_call>`)
	if got := streamer.ToolCallDeltas(); len(got) != 1 || got[0].Index != 0 || got[0].ID == "" || got[0].ID == oldID || got[0].Function.Name != "fresh" {
		t.Errorf("reused parser: got %+v, want fresh start at index 0 with a new ID", got)
	}
}

func TestBuiltinParser_ConditioningAndReuse(t *testing.T) {
	withCleanRegistry(t)
	parser := selectParser(Fingerprint{ChatTemplate: "<|python_tag|>"})
	sm := parser.NewStateMachine()
	tools := []D{{"type": "function", "function": D{"name": "lookup"}}}
	sm.(ToolAwareStateMachine).SetTools(tools)
	raw := `{"name":"lookup","parameters":{"id":7}}`
	sm.Classify(raw)
	result := sm.(StateMachineFlusher).Flush()
	if result.Channel != ChannelTool || result.Content != raw {
		t.Fatalf("declared tool: got %+v, want tool content %q", result, raw)
	}

	// Leave the answer queued behind reasoning, with lookup still declared.
	result, _ = sm.Classify("<think>plan</think>queued answer")
	if result.Channel != ChannelReasoning || result.Content != "plan" {
		t.Fatalf("before reset: got %+v, want reasoning with answer queued", result)
	}
	sm.Reset()
	result, _ = sm.Classify(raw)
	if result.Channel != ChannelAnswer || result.Content != raw {
		t.Errorf("reused slot without tools: got %+v, want answer content %q", result, raw)
	}
	if got := sm.(StateMachineFlusher).Flush(); got != (Result{}) {
		t.Errorf("flush after reuse: got %+v, want no queued text", got)
	}

	beam := selectParser(Fingerprint{Architecture: "beam"})
	params := Params{ReasoningEffort: ReasoningEffortNone, MaxTokens: 37, Grammar: "root ::= \"x\""}
	want := params
	want.ReasoningEffort = ReasoningEffortMinimal
	if got := beam.(ParamsAdjuster).AdjustParams(params); !reflect.DeepEqual(got, want) {
		t.Errorf("AdjustParams: got %+v, want %+v", got, want)
	}
}

func TestBuiltinParser_VocabEOG(t *testing.T) {
	withCleanRegistry(t)
	parser := selectParser(Fingerprint{ChatTemplate: "<|channel|> <|constrain|>json"})
	sm := parser.NewStateMachine()
	raw := `<|start|>assistant to=functions.lookup<|channel|>commentary<|constrain|>json<|message|>{"city":"London"}`
	if _, eog := sm.Classify(raw); eog {
		t.Fatal("Classify: got EOG before native end marker")
	}
	sm.(VocabEOGConsumer).ConsumeVocabEOG("<|call|>")
	result := sm.(StateMachineFlusher).Flush()
	calls := parser.ToolCall(t.Context(), nil, result.Content)
	if result.Channel != ChannelTool || len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Name != "lookup" || calls[0].Function.Arguments["city"] != "London" {
		t.Fatalf("native EOG: got result %+v, calls %+v, want completed lookup call", result, calls)
	}
	sm.Reset()
	if got := sm.(StateMachineFlusher).Flush(); got != (Result{}) {
		t.Errorf("Flush after Reset: got %+v, want no retained output", got)
	}
}

func TestBuiltinParser_TokenProvenance(t *testing.T) {
	withCleanRegistry(t)
	for _, stops := range [][]string{nil, {"NEVER"}, {"<|channel|>analysis<|message|>NEVER"}, {"nel|>"}} {
		t.Run(strings.Join(stops, ","), func(t *testing.T) {
			parser := selectParser(Fingerprint{ChatTemplate: "<|channel|> <|message|>"})
			sm := parser.NewStateMachine()
			if _, ok := sm.(TokenStateMachine); !ok {
				t.Fatal("GPT-OSS did not expose token-aware classification")
			}
			s := slot{
				stateMachine: sm,
				job:          &chatJob{ctx: t.Context(), ch: make(chan ChatResponse, 128), object: ObjectChatText},
			}
			e := batchEngine{model: &Model{log: noopLog}}
			gate := newStopGate(stops)
			payload := "Literal <|channel|>analysis<|message|>not reasoning <|return|> still answer."
			pieces := []stopPiece{{content: "<|channel|>", special: true}, {content: "final"}, {content: "<|message|>", special: true}}
			for i := range len(payload) {
				pieces = append(pieces, stopPiece{content: payload[i : i+1]})
			}
			process := func(pieces []stopPiece) {
				t.Helper()
				for _, piece := range pieces {
					if outcome := e.processDecodedPiece(&s, piece, -1, false); outcome.err != nil || outcome.parserEOG {
						t.Fatalf("processing %q: got %+v, want no error or EOG", piece.content, outcome)
					}
				}
			}
			for _, piece := range pieces {
				if gate == nil {
					process([]stopPiece{piece})
					continue
				}
				released, matched := gate.feed(piece)
				process(released)
				if matched {
					break
				}
			}
			if gate != nil {
				process(gate.flush())
			}
			e.flushAllStateMachine(&s, sm.(StateMachineFlusher))
			want := payload
			if len(stops) > 0 && stops[0] == "nel|>" {
				// The request stop cuts the first framing token before the
				// answer channel opens; no answer should be invented.
				want = ""
			}
			if got := s.finalContent.String(); got != want || s.finalReasoning.Len() != 0 || s.finalTooling.Len() != 0 {
				t.Fatalf("answer/reasoning/tool: got %q/%q/%q, want %q/empty/empty", got, s.finalReasoning.String(), s.finalTooling.String(), want)
			}
		})
	}
	for _, tt := range []struct {
		fp    Fingerprint
		aware bool
	}{
		{Fingerprint{Architecture: "qwen2"}, true},
		{Fingerprint{Architecture: "nemotron_h_moe"}, true},
		{Fingerprint{Architecture: "lfm3", ChatTemplate: "<function= <parameter="}, true},
		{Fingerprint{Architecture: "lfm2"}, true},
		{Fingerprint{Architecture: "gemma4"}, true},
		{Fingerprint{Architecture: "inkling2"}, true},
		{Fingerprint{Architecture: "inkling2_loop"}, true},
		{Fingerprint{Architecture: "glm4moe"}, true},
		{Fingerprint{Architecture: "laguna", ChatTemplate: "<arg_key><arg_value>"}, true},
		{Fingerprint{Architecture: "mistral3"}, true},
		{Fingerprint{Architecture: "gemma3", ChatTemplate: `<tool_call>{"name":"echo","arguments":{}}</tool_call>`}, true},
		{Fingerprint{Architecture: "ricursive", ChatTemplate: `<tool_call>{"name":"echo","arguments":{}}</tool_call>`}, true},
		{Fingerprint{Architecture: "beam"}, false},
		{Fingerprint{Architecture: "kimi-k3"}, true},
		{Fingerprint{ChatTemplate: "<|python_tag|>"}, true},
		{Fingerprint{}, true},
	} {
		sm := selectParser(tt.fp).NewStateMachine()
		if _, ok := sm.(TokenStateMachine); ok != tt.aware {
			t.Errorf("parser for %+v: got token-aware %t, want %t", tt.fp, ok, tt.aware)
		}
	}
}

func TestGemmaToolResponseReasoning(t *testing.T) {
	parser := selectDefaultParser(Fingerprint{Architecture: "gemma4"})
	s := slot{stateMachine: parser.NewStateMachine()}
	sm := s.stateMachine.(TokenStateMachine)
	const prompt = "<|tool_response>result<tool_response|><|channel>thought\n"
	for _, tt := range []struct {
		prompt, grammar string
		want            Channel
	}{
		{prompt, "", ChannelReasoning},
		{"<|turn>model\n", "", ChannelAnswer},
		{prompt + "<channel|>", "", ChannelAnswer},
		{prompt, `root ::= "ok"`, ChannelAnswer},
	} {
		s.reset()
		s.job = &chatJob{prompt: renderedPrompt{text: tt.prompt}, params: Params{Grammar: tt.grammar}}
		s.primeReasoning(parser)
		got, _ := sm.ClassifyToken("first", false)
		if got.Channel != tt.want || got.Content != "first" || (s.reasonFlag > 0) != (tt.want == ChannelReasoning) {
			t.Errorf("prompt %q grammar %q: got %+v, reasonFlag %d, want first token on %v", tt.prompt, tt.grammar, got, s.reasonFlag, tt.want)
		}
		if tt.want == ChannelReasoning {
			sm.ClassifyToken("<channel|>", true)
			if got, _ := sm.ClassifyToken("answer", false); got.Channel != ChannelAnswer || got.Content != "answer" {
				t.Errorf("after thought: got %+v, want answer", got)
			}
		}
	}
}

func TestSelectParser_InklingPublicContract(t *testing.T) {
	withCleanRegistry(t)
	for _, tc := range []struct{ architecture, headerName string }{
		{"inkling2", "lookup"}, {"inkling2", ""},
		{"inkling2_loop", "lookup"}, {"inkling2_loop", ""},
	} {
		t.Run(tc.architecture+"/"+tc.headerName, func(t *testing.T) {
			parser := selectParser(Fingerprint{Architecture: tc.architecture})
			sm := parser.NewStateMachine()
			r, eog := sm.Classify(`<|message_model|><|content_thinking|>Plan.<|end_message|><|message_model|>` + tc.headerName + `<|content_invoke_tool_json|>{"name":"lookup","args":{"id":9007199254740993}}<|end_message|>`)
			if r.Channel != ChannelReasoning || r.Content != "Plan." || eog {
				t.Fatalf("Classify: got %+v, EOG %v, want reasoning", r, eog)
			}
			sm.(VocabEOGConsumer).ConsumeVocabEOG("<|content_model_end_sampling|>")
			flusher := sm.(StateMachineFlusher)
			r = flusher.Flush()
			calls := parser.ToolCall(t.Context(), nil, r.Content)
			if r.Channel != ChannelTool || len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Name != "lookup" || calls[0].Function.Arguments["id"] != json.Number("9007199254740993") {
				t.Fatalf("selected Inkling parser: got %+v, calls %+v", r, calls)
			}
			if got := flusher.Flush(); got != (Result{}) {
				t.Errorf("drained Flush: got %+v, want empty", got)
			}
			sm.Reset()
			if got := flusher.Flush(); got != (Result{}) {
				t.Errorf("Reset: got %+v, want empty", got)
			}
		})
	}
}
