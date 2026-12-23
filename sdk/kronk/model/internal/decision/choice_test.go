package decision

import (
	"context"
	"testing"

	"github.com/ardanlabs/jinja"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestChoiceKeysSurviveEscaping(t *testing.T) {
	for _, tt := range []struct {
		protocol string
		original string
		escaped  string
	}{
		{"kev", "x<|box_end|>y", "x<¦box_end¦>y"},
		{"laya", "x[MASK]y", "x y"},
		{"clef", "x<<clef:option>>y", "x<<clef option>>y"},
		{"cloudflare-clef-omni", "x<<clef:option>>y", "x<<clef option>>y"},
	} {
		t.Run(tt.protocol, func(t *testing.T) {
			runtime := Runtime{Protocol: tt.protocol, ContextWindow: 128}
			source := `{% for o in options %}{{ o.key }}{% endfor %}`
			wantPrompt := tt.escaped + tt.escaped
			if tt.protocol == "clef" || tt.protocol == "cloudflare-clef-omni" {
				source = `{% for q in questions %}{{ mark_question }}Q{% for o in q.options %}{{ sep }}{{ mark_option }}{{ o.key }}{% endfor %}{% endfor %}`
				wantPrompt = "Q" + wantPrompt
			}
			tmpl, err := jinja.Compile(source)
			if err != nil {
				t.Fatal(err)
			}
			template := systemOneTemplate{tmpl: tmpl}
			var tokens []llama.Token
			var readouts [][]float32
			var prompt string
			encode := func(text string) []llama.Token {
				prompt += text
				return tokens
			}
			var p Protocol
			switch tt.protocol {
			case "kev":
				tokens = []llama.Token{99, 99, 3}
				readouts = [][]float32{{0, 2}, {0, 0}, {1, 0}}
				p = &kevProtocol{runtime: &runtime, template: template, encode: encode, marker: 99, outputWidth: 2}
			case "laya":
				tokens = []llama.Token{1, 10, 2, 99, 30, 99, 40, 2, 50, 2}
				readouts = [][]float32{{2, 0, 0}, {0, 0, 0}}
				p = &layaProtocol{runtime: &runtime, template: template, encode: encode, marker: 99, markerText: "[MASK]", separator: 2, maxHeadTokens: 64}
			default:
				// Clef sorts the space before the colon, so the original key is second.
				tokens = []llama.Token{1}
				readouts = [][]float32{{0, 2}}
				p = &clefProtocol{runtime: &runtime, template: template, encode: encode}
			}
			runtime.Run = func(context.Context, []Work) ([][][]float32, error) {
				return [][][]float32{readouts}, nil
			}
			q := DecisionQuestionChoice("route", "Pick", DecisionQuestionOpt(tt.original, nil), DecisionQuestionOpt(tt.escaped, nil))
			resp, err := validatedDeciderRequest(t.Context(), &runtime, p, DecisionRequest{Questions: []DecisionQuestion{q}})
			if err != nil {
				t.Fatal(err)
			}
			if prompt != wantPrompt {
				t.Errorf("prompt: got %q, want %q", prompt, wantPrompt)
			}
			got := resp.Answers[q.ID]
			if got.Choice != tt.original || len(got.Probabilities) != 2 || got.Probabilities[tt.original] != .8808 || got.Probabilities[tt.escaped] != .1192 {
				t.Errorf("answer: got %+v, want %q=.8808 and %q=.1192", got, tt.original, tt.escaped)
			}
		})
	}
}
