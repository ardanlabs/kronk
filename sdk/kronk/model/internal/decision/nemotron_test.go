package decision

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/ardanlabs/jinja"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestNemotronLimits(t *testing.T) {
	const protocol = "nvidia-nemotron-decision"
	questions := make([]DecisionQuestion, 513)
	for i := range questions {
		questions[i] = DecisionQuestionNoul(strconv.Itoa(i), nil, nil)
	}
	check := func(name string, qs []DecisionQuestion, valid bool) {
		t.Helper()
		err := ValidateRequest(DecisionRequest{Questions: qs}, name)
		if (err == nil) != valid || err != nil && !errors.Is(err, ErrDecisionRequest) {
			t.Errorf("%s: got %v, want valid=%t", name, err, valid)
		}
	}
	check(protocol, questions[:512], true)
	check(protocol, questions, false)
	options := make([]DecisionOption, 257)
	for i := range options {
		options[i] = DecisionQuestionOpt(strconv.Itoa(i), i)
	}
	for _, n := range []int{1, 2, 255, 256, 257} {
		choice := DecisionQuestionChoice("q", "pick", options[:n]...)
		score := DecisionQuestionScore("q", "rate", make([]any, n)...)
		check(protocol, []DecisionQuestion{choice}, n >= 2 && n <= 256)
		check(protocol, []DecisionQuestion{score}, n >= 2 && n <= 256)
		check("openjev", []DecisionQuestion{choice}, n <= 255)
	}
	label := func(i uint32) (string, error) { return string(rune(1024 + i)), nil }
	encode := func(s string) []llama.Token { return []llama.Token{llama.Token([]rune(s)[0])} }
	tokens, _, err := readDecisionLabels(modelprofile.DecisionContractFor(protocol).MaxChoiceOptions, label, encode)
	if err != nil || len(tokens) != 256 || tokens[255] != 1279 {
		t.Fatalf("labels: got %d tokens, %v, want 256 ending at 1279", len(tokens), err)
	}
	for _, bad := range [][]llama.Token{{1, 2}, {1}, nil} {
		if _, _, err := readDecisionLabels(2, label, func(string) []llama.Token { return bad }); err == nil {
			t.Errorf("accepted invalid label encoding %v", bad)
		}
	}
}

func TestNemotronPrompts(t *testing.T) {
	for _, separator := range []llama.Token{101, llama.TokenNull} {
		var contents []string
		r := Runtime{Protocol: "nvidia-nemotron-decision"}
		p := nemotronProtocol{
			runtime: &r,
			labels:  []string{"A", "B", "C"}, candidates: []llama.Token{1065, 1066, 1067},
			mask: 100, separator: separator, limit: 5, control: map[llama.Token]string{100: "<SPECIAL_100>"},
			question: nemotronPart{after: []llama.Token{100}},

			encode: func(text string, special bool) []llama.Token {
				if !special {
					if text != "<SPECIAL_100>" {
						t.Fatalf("literal: got %q", text)
					}
					return []llama.Token{8, 9}
				}
				contents = append(contents, text)
				if text == `{"state": {"z": "<SPECIAL_100>", "a": true}` {
					return []llama.Token{100}
				}
				return []llama.Token{7}
			}}
		r.Run = func(_ context.Context, work []Work) ([][][]float32, error) {
			want := []llama.Token{7, 100}
			if separator == 101 {
				want = []llama.Token{8, 9, 101, 7, 100}
			}
			for i, w := range work {
				candidates := []llama.Token{1065, 1066}
				if i == 1 {
					candidates = append(candidates, 1067)
				}
				if !slices.Equal(w.Tokens, want) || len(w.Readouts) != 1 || w.Readouts[0].Position != len(want)-1 || !slices.Equal(w.Readouts[0].Candidates, candidates) {
					t.Fatalf("work[%d]: got %+v, want %v with final candidates %v", i, w, want, candidates)
				}
			}
			return [][][]float32{{{0, 1}}, {{0, 0, 1}}, {{0, 1}}}, nil
		}
		req := DecisionRequest{State: DecisionState(DecisionStateData("z", "<SPECIAL_100>"), DecisionStateData("a", true)), Questions: []DecisionQuestion{
			DecisionQuestionChoice("pick", "Which?", DecisionQuestionOpt("z", 1), DecisionQuestionOpt("<B>", 2)),
			DecisionQuestionScore("rate", "How?", "low", "mid", "high"),
			DecisionQuestionNoul("yes", nil, &DecisionNoulCriteria{True: "yes"}),
		}}
		resp, err := validatedDeciderRequest(t.Context(), &r, &p, req)
		if err != nil {
			t.Fatal(err)
		}
		state := `{"state": {"z": "<SPECIAL_100>", "a": true}`
		if separator == 101 {
			if len(contents) != 4 || contents[0] != state {
				t.Fatalf("state: got %q, want one separate prefix", contents)
			}
			contents, state = contents[1:], ""
		}
		want := []string{
			state + `, "question": "Which?", "options": [{"code": "A", "label": "z", "meaning": 1}, {"code": "B", "label": "<B>", "meaning": 2}]}`,
			state + `, "question": "How?", "options": [{"code": "A", "label": "0", "meaning": "low"}, {"code": "B", "label": "1", "meaning": "mid"}, {"code": "C", "label": "2", "meaning": "high"}]}`,
			state + `, "question": null, "options": [{"code": "A", "label": "false", "meaning": "No, the condition does not hold."}, {"code": "B", "label": "true", "meaning": "yes"}]}`,
		}
		if !slices.Equal(contents, want) {
			t.Errorf("content: got %q, want %q", contents, want)
		}
		if a := resp.Answers["pick"]; a.Choice != "<B>" || a.Confidence != .4621 || a.Probabilities["<B>"] != .7311 {
			t.Errorf("choice: %+v", a)
		}
		if a := resp.Answers["rate"]; a.Score != 1.3642 || a.Legend["2"] != "high" {
			t.Errorf("score: %+v", a)
		}
		if a := resp.Answers["yes"]; a.Noul != .7311 {
			t.Errorf("noul: %+v", a)
		}
	}
}

func TestNemotronInvalidPrompt(t *testing.T) {
	p := nemotronProtocol{mask: 100, separator: llama.TokenNull, limit: 1, labels: []string{"A", "B"}, candidates: []llama.Token{1, 2},
		encode: func(string, bool) []llama.Token { return []llama.Token{7} }}
	q := DecisionQuestionNoul("q", nil, nil)
	for _, tail := range [][]llama.Token{nil, {100, 100}, {100, 7}} {
		p.question.after = tail
		if _, _, err := p.prepare(q, "", nil); err == nil || errors.Is(err, ErrDecisionBudget) {
			t.Errorf("accepted malformed mask placement %v: %v", tail, err)
		}
	}
	p.question.after = []llama.Token{100}
	if _, _, err := p.prepare(q, "", nil); !errors.Is(err, ErrDecisionBudget) {
		t.Errorf("over budget: got %v", err)
	}
	for _, source := range []string{"missing", "{{ decision_content }}{{ decision_content }}"} {
		tmpl, err := jinja.Compile(source)
		if err != nil {
			t.Fatal(err)
		}
		p.template = systemOneTemplate{tmpl: tmpl}
		if _, err := p.templatePart("full"); err == nil {
			t.Errorf("accepted template %q", source)
		}
	}
}
