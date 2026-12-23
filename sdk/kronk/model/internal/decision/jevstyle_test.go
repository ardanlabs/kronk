package decision

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestJevStyleRenderer(t *testing.T) {
	next := llama.Token(10)
	encode := func(text string) []llama.Token {
		result := make([]llama.Token, len([]rune(text)))
		for i := range result {
			result[i] = next
			next++
		}
		return result
	}
	renderer := jevStyleRenderer{encode: encode, maxLen: 1_000, headMax: 500}

	got, err := renderer.render(renderer.stateTokens("customer is angry"), DecisionQuestionChoice(
		"route",
		"Where should this go?",
		DecisionQuestionOpt("billing", "money"),
		DecisionQuestionOpt("support", nil),
	))
	if err != nil {
		t.Fatal(err)
	}
	if got.names[0] != "billing" || got.names[1] != "support" {
		t.Fatalf("names: got %v", got.names)
	}
	if len(got.work.Readouts) != 2 {
		t.Fatalf("readouts: got %d, want 2", len(got.work.Readouts))
	}
	for i, readout := range got.work.Readouts {
		if got.work.Tokens[readout.Position] != jevStyleSlotToken {
			t.Fatalf("readout[%d] token: got %d, want %d", i, got.work.Tokens[readout.Position], jevStyleSlotToken)
		}
		if !reflect.DeepEqual(readout.Candidates, []llama.Token{jevStyleYesToken, jevStyleNoToken}) {
			t.Fatalf("readout[%d] candidates: got %v", i, readout.Candidates)
		}
	}
	if got.work.PrefixLen <= 0 || got.headTokens <= 0 || got.work.PrefixLen+got.headTokens != len(got.work.Tokens) {
		t.Fatalf("token accounting: prefix=%d head=%d total=%d", got.work.PrefixLen, got.headTokens, len(got.work.Tokens))
	}
}

func TestJevStyleSharedState(t *testing.T) {
	req := DecisionRequest{State: "shared", Questions: []DecisionQuestion{
		DecisionQuestionNoul("a", "first?", nil),
		DecisionQuestionNoul("b", "second?", nil),
	}}
	for _, stop := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var states, heads int
		encode := func(text string) []llama.Token {
			switch {
			case text == "shared":
				states++
				return []llama.Token{10}
			case strings.HasPrefix(text, "Question "):
				heads++
				if stop {
					cancel()
				}
				return []llama.Token{llama.Token(heads)}
			}
			return []llama.Token{0}
		}
		run := func(ctx context.Context, work []Work) ([][][]float32, error) {
			if stop || len(work) != 2 {
				t.Fatalf("run: canceled=%v, got %d questions, want two uncanceled questions", stop, len(work))
			}
			for i, w := range work {
				if w.PrefixLen != 3 || w.Tokens[1] != 10 || w.Tokens[3] != llama.Token(i+1) {
					t.Fatalf("question %d: got prefix length %d, tokens %v", i, w.PrefixLen, w.Tokens)
				}
			}
			return [][][]float32{{{1, 0}, {0, 1}}, {{0, 1}, {1, 0}}}, nil
		}
		p := jevStyleProtocol{runtime: &Runtime{Run: run}, renderer: jevStyleRenderer{encode: encode, maxLen: 100, headMax: 50}}
		resp, err := p.Decide(ctx, req)
		if states != 1 {
			t.Fatalf("state encodes: got %d, want 1", states)
		}
		if stop {
			if !errors.Is(err, context.Canceled) || heads != 1 {
				t.Fatalf("got %d heads, %v, want cancellation after first head", heads, err)
			}
			continue
		}
		if err != nil || resp.Answers["a"].Noul >= .5 || resp.Answers["b"].Noul <= .5 {
			t.Fatalf("got %+v, %v, want opposite answers", resp, err)
		}
	}
}

func TestJevStyleAnswers(t *testing.T) {
	probabilities, err := jevStyleSoftmax([]float64{-1, 2, 0})
	if err != nil {
		t.Fatal(err)
	}
	if slicesMaxIndex(probabilities) != 1 {
		t.Fatalf("winner: got %d, want 1", slicesMaxIndex(probabilities))
	}

	noul := answerJevStyleQuestion(DecisionQuestionNoul("q", "true?", nil), []string{"false", "true"}, []float64{0.2, 0.8})
	if math.Abs(noul.Noul-0.8) > 1e-12 {
		t.Fatalf("noul: got %v, want 0.8", noul.Noul)
	}
}

func TestKevTextRenderingAndEscaping(t *testing.T) {
	got, err := decisionKevText(DecisionState(
		DecisionStateData("user", "Ada"),
		DecisionStateData("flags", []any{true, "<|box_end|>"}),
	))
	if err != nil {
		t.Fatal(err)
	}
	want := "user: Ada\nflags:\n  - True\n  - <¦box_end¦>"
	if got != want {
		t.Fatalf("Kev text:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestLayaFitTruncatesHeadAndPreservesState(t *testing.T) {
	p := layaProtocol{
		marker:        99,
		separator:     2,
		maxHeadTokens: 20,
	}
	tokens := []llama.Token{
		1,
		10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24,
		2,
		99, 30, 31, 32, 33, 34, 35,
		99, 40, 41, 42, 43, 44, 45,
		2, 50, 2,
	}

	got, markers, err := p.fit(tokens, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []llama.Token{
		1,
		10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21,
		2,
		99, 30, 31, 32,
		99, 40, 41, 42,
		2, 50, 2,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tokens: got %v, want %v", got, want)
	}
	if wantMarkers := []int{14, 18}; !reflect.DeepEqual(markers, wantMarkers) {
		t.Fatalf("markers: got %v, want %v", markers, wantMarkers)
	}
}

func TestLayaHeadTargets(t *testing.T) {
	p := layaProtocol{marker: 99, separator: 2, maxHeadTokens: 20}
	for _, tt := range []struct {
		name                            string
		question, options, wantQuestion int
	}{
		{"exact fit", 12, 2, 12},
		{"one over", 13, 2, 12},
		{"minimum question and option allocations", 12, 4, 8},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tokens := []llama.Token{1}
			for i := range tt.question {
				tokens = append(tokens, llama.Token(10+i))
			}
			want := append([]llama.Token(nil), tokens[:1+tt.wantQuestion]...)
			tokens = append(tokens, 2)
			want = append(want, 2)
			for i := range tt.options {
				option := []llama.Token{99, llama.Token(30 + i), 40, 41}
				tokens = append(tokens, option...)
				want = append(want, option...)
			}
			got, _, err := p.fit(append(tokens, 2, 50, 2), tt.options)
			want = append(want, 2, 50, 2)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("fit: got %v, %v, want %v", got, err, want)
			}
		})
	}
}

func TestDecisionTemperatureBuckets(t *testing.T) {
	tests := []struct {
		name     string
		protocol string
		options  int
		metadata map[string]string
		want     float64
	}{
		{
			name: "explicit protocol without metadata", protocol: "lfm3-d1", options: 2,
			metadata: map[string]string{"general.architecture": "lfm3", "lfm3.decision.temperature.choice": "0.1"},
			want:     float64(float32(0.1)),
		},
		{
			name: "override metadata precision", protocol: "lev", options: 2,
			metadata: map[string]string{"general.architecture": "qwen35", "qwen35.decision.type": "vllm-d3", "qwen35.decision.temperature.choice.small": "0.1"},
			want:     0.1,
		},
		{
			name:    "generic three to five",
			options: 4,
			metadata: map[string]string{
				"general.architecture":                   "qwen35",
				"qwen35.decision.temperature.choice.3_5": "0.25",
			},
			want: 0.25,
		},
		{
			name:     "lev mid",
			protocol: "lev",
			options:  9,
			metadata: map[string]string{
				"general.architecture":                   "qwen35",
				"qwen35.decision.temperature.choice.mid": "0.75",
			},
			want: 0.75,
		},
		{
			name:    "unbucketed fallback",
			options: 2,
			metadata: map[string]string{
				"general.architecture":               "qwen35",
				"qwen35.decision.temperature.choice": "1.25",
			},
			want: 1.25,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Runtime{Protocol: tt.protocol, Calibration: arch.Resolve(tt.metadata).Decision}
			question := DecisionQuestion{Type: DecisionQuestionTypeChoice, Options: make([]DecisionOption, tt.options)}
			got, err := decisionTemperature(&m, question)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("temperature: got %v, want %v", got, tt.want)
			}
		})
	}
}
