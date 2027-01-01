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

func TestUnchanneledAndPrefixAnswers(t *testing.T) {
	answers := []string{
		"a",
		"as",
		"assistant",
		"assistant ",
		"assistant to",
		"assistant to=",
		"t",
		"to",
		"to=",
		" ",
		"\n",
		"to=alice, from=bob",
		" to=alice in the form.",
		"assistant to=alice\nbob",
		`to=a"b`,
		"to=a>b",
		"to=a<b",
	}

	var sm stateMachine
	for _, answer := range answers {
		for _, end := range []string{"", eom, eot} {
			wire := answer + end
			for split := range len(wire) + 1 {
				sm.Reset()
				got := make(map[parsers.Channel]string)
				for _, part := range []string{wire[:split], wire[split:]} {
					r, _ := sm.Classify(part)
					got[r.Channel] += r.Content
				}
				for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
					got[r.Channel] += r.Content
				}
				if got[parsers.ChannelAnswer] != answer || got[parsers.ChannelTool] != "" || got[parsers.ChannelReasoning] != "" {
					t.Fatalf("Classify %q split %d: got %+v, want only answer %q", wire, split, got, answer)
				}
			}

			// Native token path.
			sm.Reset()
			got := make(map[parsers.Channel]string)
			r, _ := sm.ClassifyToken(answer, false)
			got[r.Channel] += r.Content
			switch end {
			case eom:
				r, _ = sm.ClassifyToken(eom, true)
				got[r.Channel] += r.Content
			case eot:
				sm.ConsumeVocabEOG(eot)
			}
			for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
				got[r.Channel] += r.Content
			}
			if got[parsers.ChannelAnswer] != answer || got[parsers.ChannelTool] != "" || got[parsers.ChannelReasoning] != "" {
				t.Fatalf("ClassifyToken %q (end=%q): got %+v, want only answer %q", answer, end, got, answer)
			}
		}
	}

	// Empty input and Reset after buffered header must flush nothing.
	sm.Reset()
	if got := sm.Flush(); got != (parsers.Result{}) {
		t.Fatalf("empty Flush: got %+v, want zero Result", got)
	}
	sm.Classify("assistant to=")
	sm.Reset()
	if got := sm.Flush(); got != (parsers.Result{}) {
		t.Fatalf("Flush after Reset: got %+v, want zero Result", got)
	}
}

func TestTruncatedToolHeader(t *testing.T) {
	p := parser{}
	var sm stateMachine

	for _, wire := range []string{
		" to=geo.lookup",
		start + "assistant to=geo.lookup",
		" to=geo.lookup<|mes",
		" to=geo.lookup" + eot,
		start + "assistant to=geo.lookup" + eot,
	} {
		for split := range len(wire) + 1 {
			sm.Reset()
			got := make(map[parsers.Channel]string)
			for _, part := range []string{wire[:split], wire[split:]} {
				r, _ := sm.Classify(part)
				got[r.Channel] += r.Content
			}
			for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
				got[r.Channel] += r.Content
			}
			calls := p.ToolCall(t.Context(), nil, got[parsers.ChannelTool])
			if got[parsers.ChannelAnswer] != "" || got[parsers.ChannelTool] == "" || len(calls) != 1 || calls[0].Status != 2 {
				t.Fatalf("Classify %q split %d: got %+v, calls %+v, want failed tool", wire, split, got, calls)
			}
		}
	}

	// Native token path.
	for _, withEOT := range []bool{false, true} {
		sm.Reset()
		got := make(map[parsers.Channel]string)
		r, _ := sm.ClassifyToken(" to=geo.lookup", false)
		got[r.Channel] += r.Content
		if withEOT {
			sm.ConsumeVocabEOG(eot)
		}
		for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
			got[r.Channel] += r.Content
		}
		calls := p.ToolCall(t.Context(), nil, got[parsers.ChannelTool])
		if got[parsers.ChannelAnswer] != "" || got[parsers.ChannelTool] == "" || len(calls) != 1 || calls[0].Status != 2 {
			t.Fatalf("ClassifyToken (eot=%t): got %+v, calls %+v, want failed tool", withEOT, got, calls)
		}
	}
}

func TestTruncatedProtocolHeadersNotLeaked(t *testing.T) {
	cases := []struct {
		name      string
		wire      string
		reasoning string
		answer    string
	}{
		{"start assistant", start + "assistant", "", ""},
		{"start self", start + "assistant to=self", "", ""},
		{"start user", start + "assistant to=user", "", ""},
		{"start commentary", start + "assistant to=commentary", "", ""},
		{"start partial marker", start + "<|mes", "", ""},
		{"initial self", " to=self", "", ""},
		{"initial user", " to=user", "", ""},
		{"initial commentary", " to=commentary", "", ""},
		{"initial assistant self", "assistant to=self", "", ""},
		{"initial self partial marker", " to=self<|mes", "", ""},
		{"initial user partial marker", " to=user<|mes", "", ""},
		{"initial commentary partial marker", " to=commentary<|mes", "", ""},
		{"initial self eot", " to=self" + eot, "", ""},
		{"initial user eot", " to=user" + eot, "", ""},
		{"initial commentary eot", " to=commentary" + eot, "", ""},
		{"initial self eom", " to=self" + eom, "", ""},
		{"initial user eom", " to=user" + eom, "", ""},
		{"initial commentary eom", " to=commentary" + eom, "", ""},
		{"eom newline eot", eom + "\n" + eot, "", ""},
		{"after reasoning start assistant", " to=self" + message + "Plan" + eom + start + "assistant", "Plan", ""},
		{"after reasoning newline eot", " to=self" + message + "Plan" + eom + "\n" + eot, "Plan", ""},
		{"after answer start self", " to=user" + message + "Hello" + eom + start + "assistant to=self", "", "Hello"},
	}

	var sm stateMachine
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for split := range len(tc.wire) + 1 {
				sm.Reset()
				got := make(map[parsers.Channel]string)
				for _, part := range []string{tc.wire[:split], tc.wire[split:]} {
					r, _ := sm.Classify(part)
					got[r.Channel] += r.Content
				}
				for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
					got[r.Channel] += r.Content
				}
				if got[parsers.ChannelReasoning] != tc.reasoning || got[parsers.ChannelAnswer] != tc.answer || got[parsers.ChannelTool] != "" {
					t.Fatalf("split %d: got %+v, want reasoning=%q answer=%q tool=\"\"", split, got, tc.reasoning, tc.answer)
				}
			}
		})
	}

	// Native token path for truncated protocol headers (with and without <|start|>).
	type tokenPiece struct {
		s       string
		special bool
	}
	tokenCases := []struct {
		name    string
		pieces  []tokenPiece
		withEOG bool
	}{
		{
			name:   "start self",
			pieces: []tokenPiece{{start, true}, {"assistant to=self", false}},
		},
		{
			name:   "initial self",
			pieces: []tokenPiece{{" to=self", false}},
		},
		{
			name:   "initial user",
			pieces: []tokenPiece{{" to=user", false}},
		},
		{
			name:   "initial commentary",
			pieces: []tokenPiece{{" to=commentary", false}},
		},
		{
			name:   "initial assistant self",
			pieces: []tokenPiece{{"assistant to=self", false}},
		},
		{
			name:    "initial self eog",
			pieces:  []tokenPiece{{" to=self", false}},
			withEOG: true,
		},
		{
			name:    "initial user eog",
			pieces:  []tokenPiece{{" to=user", false}},
			withEOG: true,
		},
		{
			name:    "initial commentary eog",
			pieces:  []tokenPiece{{" to=commentary", false}},
			withEOG: true,
		},
		{
			name:   "initial self eom",
			pieces: []tokenPiece{{" to=self", false}, {eom, true}},
		},
		{
			name:   "initial user eom",
			pieces: []tokenPiece{{" to=user", false}, {eom, true}},
		},
		{
			name:   "initial commentary eom",
			pieces: []tokenPiece{{" to=commentary", false}, {eom, true}},
		},
	}
	for _, tc := range tokenCases {
		t.Run("ClassifyToken/"+tc.name, func(t *testing.T) {
			sm.Reset()
			got := make(map[parsers.Channel]string)
			for _, piece := range tc.pieces {
				r, _ := sm.ClassifyToken(piece.s, piece.special)
				got[r.Channel] += r.Content
			}
			if tc.withEOG {
				sm.ConsumeVocabEOG(eot)
			}
			for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
				got[r.Channel] += r.Content
			}
			if got[parsers.ChannelReasoning] != "" || got[parsers.ChannelAnswer] != "" || got[parsers.ChannelTool] != "" {
				t.Fatalf("ClassifyToken %s: got %+v, want empty", tc.name, got)
			}
		})
	}
}

func TestHeaderTrailingWhitespace(t *testing.T) {
	var sm stateMachine
	for _, wire := range []string{
		"assistant to=self " + message + "Plan" + eom,
		"assistant to=self \n" + message + "Plan" + eom,
	} {
		for split := range len(wire) + 1 {
			sm.Reset()
			got := make(map[parsers.Channel]string)
			for _, part := range []string{wire[:split], wire[split:]} {
				r, _ := sm.Classify(part)
				got[r.Channel] += r.Content
			}
			for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
				got[r.Channel] += r.Content
			}
			if got[parsers.ChannelReasoning] != "Plan" || got[parsers.ChannelAnswer] != "" || got[parsers.ChannelTool] != "" {
				t.Fatalf("wire %q split %d: got %+v, want only reasoning \"Plan\"", wire, split, got)
			}
		}
	}

	toolWire := strings.Replace(lookup, "to=geo.lookup<|message|>", "to=geo.lookup \n<|message|>", 1) + eot
	sm.Reset()
	got := make(map[parsers.Channel]string)
	r, _ := sm.Classify(toolWire)
	got[r.Channel] += r.Content
	for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
		got[r.Channel] += r.Content
	}
	calls := (parser{}).ToolCall(t.Context(), nil, got[parsers.ChannelTool])
	if got[parsers.ChannelAnswer] != "" || len(calls) != 1 || calls[0].Status != 0 || calls[0].Function.Name != "geo.lookup" {
		t.Fatalf("tool header trailing whitespace: got %+v, calls %+v, want valid geo.lookup call", got, calls)
	}
}

func TestMalformedProtocolRecipientNotLeaked(t *testing.T) {
	p := parser{}
	badSpace := strings.Replace(lookup, "to=geo.lookup", "to=geo lookup", 1)
	badAngle := strings.Replace(lookup, "to=geo.lookup", "to=geo<lookup", 1)
	badQuote := strings.Replace(lookup, "to=geo.lookup", `to=geo"lookup`, 1)

	cases := []struct {
		name      string
		wire      string
		reasoning string
		answer    string
		wantTool  string
	}{
		{
			name:     "space in recipient",
			wire:     badSpace + eot,
			wantTool: badSpace + eot,
		},
		{
			name:     "space in recipient without start",
			wire:     strings.TrimPrefix(badSpace, start+"assistant") + eot,
			wantTool: badSpace + eot,
		},
		{
			name:     "angle bracket in recipient",
			wire:     badAngle + eot,
			wantTool: badAngle + eot,
		},
		{
			name:     "angle bracket in recipient without start",
			wire:     strings.TrimPrefix(badAngle, start+"assistant") + eot,
			wantTool: badAngle + eot,
		},
		{
			name:     "quote in recipient",
			wire:     badQuote + eot,
			wantTool: badQuote + eot,
		},
		{
			name:     "quote in recipient without start",
			wire:     strings.TrimPrefix(badQuote, start+"assistant") + eot,
			wantTool: badQuote + eot,
		},
		{
			name:      "after reasoning and answer",
			wire:      " to=self" + message + "Plan" + eom + start + "assistant to=user" + message + "Checking" + eom + badSpace + eom + lookup + eot,
			reasoning: "Plan",
			answer:    "Checking",
			wantTool:  badSpace + eom + lookup + eot,
		},
		{
			name:      "truncated invalid recipient after start",
			wire:      start + "assistant to=geo lookup",
			reasoning: "",
			answer:    "",
			wantTool:  "",
		},
	}

	var sm stateMachine
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for split := range len(tc.wire) + 1 {
				sm.Reset()
				got := make(map[parsers.Channel]string)
				for _, part := range []string{tc.wire[:split], tc.wire[split:]} {
					r, _ := sm.Classify(part)
					got[r.Channel] += r.Content
				}
				for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
					got[r.Channel] += r.Content
				}
				if got[parsers.ChannelReasoning] != tc.reasoning || got[parsers.ChannelAnswer] != tc.answer || got[parsers.ChannelTool] != tc.wantTool {
					t.Fatalf("split %d: got %+v, want reasoning=%q answer=%q tool=%q", split, got, tc.reasoning, tc.answer, tc.wantTool)
				}
				if tc.wantTool != "" {
					calls := p.ToolCall(t.Context(), nil, got[parsers.ChannelTool])
					if len(calls) != 1 || calls[0].Status != 2 {
						t.Fatalf("split %d: got calls %+v, want failed tool call", split, calls)
					}
				}
			}
		})
	}

	// Native token path (with and without <|start|>).
	badBody := strings.TrimPrefix(badSpace, start+"assistant to=geo lookup"+message)
	for _, tc := range []struct {
		name   string
		pieces []struct {
			s       string
			special bool
		}
	}{
		{
			name: "with start",
			pieces: []struct {
				s       string
				special bool
			}{
				{start, true},
				{"assistant to=geo lookup", false},
				{message, true},
				{badBody, false},
			},
		},
		{
			name: "without start",
			pieces: []struct {
				s       string
				special bool
			}{
				{" to=geo lookup", false},
				{message, true},
				{badBody, false},
			},
		},
	} {
		t.Run("ClassifyToken/"+tc.name, func(t *testing.T) {
			sm.Reset()
			got := make(map[parsers.Channel]string)
			for _, piece := range tc.pieces {
				r, _ := sm.ClassifyToken(piece.s, piece.special)
				got[r.Channel] += r.Content
			}
			sm.ConsumeVocabEOG(eot)
			for r := sm.Flush(); r != (parsers.Result{}); r = sm.Flush() {
				got[r.Channel] += r.Content
			}
			if got[parsers.ChannelAnswer] != "" || got[parsers.ChannelTool] != badSpace+eot {
				t.Fatalf("ClassifyToken malformed recipient: got %+v, want tool=%q", got, badSpace+eot)
			}
			if calls := p.ToolCall(t.Context(), nil, got[parsers.ChannelTool]); len(calls) != 1 || calls[0].Status != 2 {
				t.Fatalf("ClassifyToken malformed recipient calls: got %+v, want failed tool call", calls)
			}
		})
	}
}
