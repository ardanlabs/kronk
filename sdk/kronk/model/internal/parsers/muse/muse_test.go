package muse

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

const lookup = `<|start|>assistant to=geo.lookup<|message|><atem:function_calls>
<atem:invoke name="geo.lookup">
<atem:parameter name="city"> A & <B> </atem:parameter>
<atem:parameter name="id">9007199254740993</atem:parameter>
</atem:invoke>
</atem:function_calls>`

func TestRecipientSplits(t *testing.T) {
	const frames = lookup + "<|eom|>" + lookup + "<|eot|>"
	const turn = " to=self<|message|>Plan<|eom|><|start|>assistant to=user<|message|>Checking<|eom|>" + frames
	var sm stateMachine
	for split := range len(turn) + 1 {
		sm.Reset()
		got := make(map[parsers.Channel]string)
		for i, part := range []string{turn[:split], turn[split:]} {
			r, ended := sm.Classify(part)
			if ended != (i == 1 || split == len(turn)) {
				t.Fatalf("split %d: unexpected end of turn %v", split, ended)
			}
			got[r.Channel] += r.Content
		}
		for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
			got[r.Channel] += r.Content
		}
		if got[parsers.ChannelReasoning] != "Plan" || got[parsers.ChannelAnswer] != "Checking" || got[parsers.ChannelTool] != frames {
			t.Fatalf("split %d: got %q, want separate reasoning, answer and calls", split, got)
		}
	}
}

func TestCommentaryBeforeTool(t *testing.T) {
	const body = `<atem:function_calls>
<atem:invoke name="skill">
<atem:parameter name="id">use-modern-go</atem:parameter>
</atem:invoke>
</atem:function_calls>`
	var sm stateMachine
	got := make(map[parsers.Channel]string)
	for _, piece := range []string{
		" to=self", message, "Plan", eom,
		start, "assistant to=", "commentary", message, "Loading the skill.", eom,
		start, "assistant to=skill", message, body,
	} {
		r, _ := sm.ClassifyToken(piece, piece == message || piece == eom || piece == start)
		got[r.Channel] += r.Content
	}
	sm.ConsumeVocabEOG(eot)
	for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
		got[r.Channel] += r.Content
	}
	if got[parsers.ChannelReasoning] != "Plan" || got[parsers.ChannelAnswer] != "Loading the skill." {
		t.Fatalf("unexpected recipient channels: %q", got)
	}
	calls := (parser{}).ToolCall(t.Context(), nil, got[parsers.ChannelTool])
	if len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Name != "skill" || calls[0].Function.Arguments["id"] != "use-modern-go" {
		t.Fatalf("got %+v, want one skill call for use-modern-go", calls)
	}
}

func TestNativeTokens(t *testing.T) {
	var sm stateMachine
	sm.ClassifyToken(" to=self", false)
	sm.ClassifyToken(message, true)
	if sm.ReasoningEndMarker() != eom {
		t.Fatal("missing reasoning closer")
	}
	if r, end := sm.ClassifyToken(eot, false); end || r.Channel != parsers.ChannelReasoning || r.Content != eot {
		t.Fatalf("literal marker: got %+v, end %t", r, end)
	}
	sm.ClassifyToken(eom, true)
	sm.ClassifyToken(start, true)
	sm.ClassifyToken("assistant", false)
	sm.ClassifyToken(message, true)
	if r, end := sm.ClassifyToken("42", false); end || r.Channel != parsers.ChannelAnswer || r.Content != "42" {
		t.Fatalf("implicit recipient: got %+v, end %t", r, end)
	}
	sm.Reset()
	r, _ := sm.Classify(lookup)
	sm.ConsumeVocabEOG(eot)
	if got := r.Content + sm.Flush().Content; got != lookup+eot {
		t.Fatalf("native tool frame: got %q", got)
	}
}

func TestRepeatedMessageInInvocation(t *testing.T) {
	// Muse emitted the recipient separator in place of the closing quote
	// and angle bracket. The following parameter still belongs to the tool.
	const body = `<atem:function_calls>
<atem:invoke name="skill<|message|><atem:parameter name="id">use-modern-go</atem:parameter>
</atem:invoke>
</atem:function_calls>`
	var sm stateMachine
	var buf strings.Builder
	for _, piece := range []string{" to=skill", message, `<atem:function_calls>` + "\n", `<atem:invoke name="`, "skill", message,
		`<atem:parameter name="id">use-modern-go</atem:parameter>`, "\n</atem:invoke>\n</atem:function_calls>"} {
		r, end := sm.ClassifyToken(piece, piece == message)
		if end || r.Channel != parsers.ChannelNone && r.Channel != parsers.ChannelTool {
			t.Fatalf("piece %q escaped tool channel: %+v, end %t", piece, r, end)
		}
		buf.WriteString(r.Content)
	}
	sm.ConsumeVocabEOG(eot)
	buf.WriteString(sm.Flush().Content)
	const frame = start + "assistant to=skill" + message + body + eot
	if buf.String() != frame {
		t.Fatalf("buffered frame: got %q, want %q", buf.String(), frame)
	}
	p := parser{}
	calls := p.ToolCall(t.Context(), nil, frame)
	if len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Name != "skill" || calls[0].Function.Arguments["id"] != "use-modern-go" {
		t.Fatalf("got %+v, want one skill call with id use-modern-go", calls)
	}
	for _, bad := range []string{
		strings.Replace(frame, "to=skill", "to=other", 1),
		strings.Replace(frame, "</atem:parameter>", "", 1),
		strings.TrimSuffix(frame, eot),
	} {
		if calls := p.ToolCall(t.Context(), nil, bad); len(calls) != 1 || calls[0].Status != 2 {
			t.Fatalf("accepted malformed frame %q: %+v", bad, calls)
		}
	}
}

func TestRepeatedToolNamespace(t *testing.T) {
	const frame = `<|start|>assistant to=glob<|message|><atem:function_calls>
<atem:invoke name="glob.glob">
<atem:parameter name="pattern">tictactoe/*</atem:parameter>
</atem:invoke>
</atem:function_calls><|eot|>`
	glob := parsers.D{"function": parsers.D{"name": "glob"}}
	dotted := parsers.D{"function": parsers.D{"name": "glob.glob"}}
	p := parser{}
	for _, tc := range []struct {
		name  string
		input string
		tools []parsers.D
		want  string
	}{
		{"OpenCode glob", frame, []parsers.D{glob}, "glob"},
		{"no declarations", frame, nil, ""},
		{"wrong declaration", frame, []parsers.D{dotted}, ""},
		{"ambiguous", frame, []parsers.D{glob, dotted}, ""},
		{"other function", strings.Replace(frame, "glob.glob", "glob.read", 1), []parsers.D{glob}, ""},
		{"exact dotted name", strings.Replace(frame, "to=glob", "to=glob.glob", 1), []parsers.D{glob, dotted}, "glob.glob"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := p.ToolCallWithSchema(t.Context(), nil, tc.input, tc.tools)
			if len(calls) != 1 {
				t.Fatalf("got %d calls, want 1", len(calls))
			}
			call := calls[0]
			if tc.want == "" {
				if call.Status != 2 {
					t.Errorf("accepted mismatched invocation: %+v", call)
				}
				return
			}
			if call.Status != 0 || call.Function.Name != tc.want || call.Function.Arguments["pattern"] != "tictactoe/*" {
				t.Errorf("got %+v, want %s with original pattern", call, tc.want)
			}
		})
	}
}

func TestATEM(t *testing.T) {
	p := parser{}
	tools := []parsers.D{{"function": parsers.D{"name": "geo.lookup", "parameters": parsers.D{"properties": parsers.D{"id": parsers.D{"type": "integer"}}}}}}
	const first = lookup + eom
	calls := p.ToolCallWithSchema(t.Context(), nil, first+lookup+eot, tools)
	if len(calls) != 2 || calls[0].ID == calls[1].ID {
		t.Fatalf("got %+v, want two distinct calls", calls)
	}
	for _, call := range calls {
		args := call.Function.Arguments
		if call.Status != 0 || call.Function.Name != "geo.lookup" || args["city"] != " A & <B> " || args["id"] != json.Number("9007199254740993") {
			t.Fatalf("unexpected call %+v", call)
		}
	}
	for _, bad := range []string{lookup, strings.Replace(lookup, "to=geo.lookup", "to=other", 1) + eot, strings.Replace(lookup, `name="id"`, `name="city"`, 1) + eot, lookup + eot + lookup + eot} {
		calls := p.ToolCall(t.Context(), nil, first+bad)
		if len(calls) != 1 || calls[0].Status != 2 || calls[0].Raw != first+bad {
			t.Fatalf("got %+v, want atomic failure", calls)
		}
	}
}
