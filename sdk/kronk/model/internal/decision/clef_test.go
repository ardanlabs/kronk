package decision

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/ardanlabs/jinja"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestClefJointSpans(t *testing.T) {
	// Exercise the protocol boundary without loading a model. Adjacent options
	// have the same role but must remain distinct spans in the native batch.
	tmpl, err := jinja.Compile(`{{ state }}{% for q in questions %}{{ sep }}{{ mark_question }}{{ q.instructions }}{% for o in q.options %}{{ sep }}{{ mark_option }}{{ o.key }}{% endfor %}{% endfor %}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, protocol := range []string{"clef", "cloudflare-clef-omni"} {
		t.Run(protocol, func(t *testing.T) {
			runtime := Runtime{Protocol: protocol, ContextWindow: 4096}
			runtime.Run = func(_ context.Context, work []Work) ([][][]float32, error) {
				if len(work) != 1 {
					t.Fatalf("work count: got %d, want 1", len(work))
				}
				wantSpans := []int32{0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7}
				wantTypes := []llama.PoolSpanType{llama.PoolSpanTypeDecisionQuestionChoice, llama.PoolSpanTypeDecisionOption, llama.PoolSpanTypeDecisionOption, llama.PoolSpanTypeDecisionQuestionScore, llama.PoolSpanTypeDecisionOption, llama.PoolSpanTypeDecisionOption, llama.PoolSpanTypeDecisionOption}
				if !slices.Equal(work[0].PoolSpans, wantSpans) || !slices.Equal(work[0].PoolSpanTypes, wantTypes) || work[0].JointScores != 5 {
					t.Fatalf("joint plan: got %+v, want spans %v and types %v", work[0], wantSpans, wantTypes)
				}
				return [][][]float32{{{0, 2, 0, 0, 2}}}, nil
			}
			p := clefProtocol{runtime: &runtime, template: systemOneTemplate{tmpl: tmpl}, encode: func(string) []llama.Token { return []llama.Token{11, 12} }}
			resp, err := p.Decide(t.Context(), DecisionRequest{State: "state", Questions: []DecisionQuestion{
				DecisionQuestionChoice("route", "Where?", DecisionQuestionOpt("z", nil), DecisionQuestionOpt("a", nil)),
				DecisionQuestionScore("level", "Rate?", "low", "middle", "high"),
			}})
			if err != nil {
				t.Fatal(err)
			}
			if got := resp.Answers["route"]; got.Choice != "z" || got.Probabilities["z"] != .8808 || got.Probabilities["a"] != .1192 {
				t.Errorf("choice: got %+v, want sorted option scores mapped to z=.8808/a=.1192", got)
			}
			if got := resp.Answers["level"]; got.Probabilities["2"] != .787 || got.Probabilities["0"] != .1065 {
				t.Errorf("score: got %+v, want high=.787/low=.1065", got)
			}
			if got := p.SupportsAudio(); got != (protocol == "cloudflare-clef-omni") {
				t.Errorf("audio support: got %t for %s", got, protocol)
			}
			_, err = p.Decide(t.Context(), DecisionRequest{Questions: []DecisionQuestion{DecisionQuestionNoul("q", DecisionAudioInstructions{Data: []byte("audio")}, nil)}})
			if !errors.Is(err, ErrDecisionRequest) {
				t.Errorf("spoken instructions: got %v, want ErrDecisionRequest", err)
			}
		})
	}
}

func TestClefTemplateUsesCompactJSON(t *testing.T) {
	tmpl, err := jinja.Compile(`{{ value if value is string else value | tojson(separators=[',', ':']) }}`)
	if err != nil {
		t.Fatalf("compile Clef value template: %v", err)
	}

	tests := []struct {
		name  string
		value any
		want  string
	}{
		{
			"structured value",
			map[string]any{"z": "comma, space and colon: space", "a": []any{1, 2}},
			`{"a":[1,2],"z":"comma, space and colon: space"}`,
		},
		{"string value", `{"a": 1}`, `{"a": 1}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tmpl.Render(D{"value": tt.value})
			if err != nil {
				t.Fatalf("render Clef value: %v", err)
			}
			if got != tt.want {
				t.Fatalf("rendered value: got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReplaceDecisionTemplateText(t *testing.T) {
	value := map[string]any{
		"text": "before <<clef: after",
		"nested": []any{
			map[string]any{"text": "<<clef:option>>"},
		},
	}
	want := map[string]any{
		"text": "before <<clef  after",
		"nested": []any{
			map[string]any{"text": "<<clef option>>"},
		},
	}
	if got := replaceDecisionTemplateText(value, clefMarker, "<<clef "); !reflect.DeepEqual(got, want) {
		t.Fatalf("replace marker: got %#v, want %#v", got, want)
	}
}
