package decision

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ardanlabs/jinja"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestOmniMediaOrder(t *testing.T) {
	tmpl, err := jinja.Compile(`{% for image in images %}{{ image }}{% endfor %}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		protocol string
		want     [][]byte
	}{
		{"cloudflare-clef-omni", [][]byte{{1}, {2}, {3}, {11}, {12}}},
		{"lfm3-d1-omni", [][]byte{{1}, {11}, {2}, {12}, {3}}},
	} {
		t.Run(tt.protocol, func(t *testing.T) {
			req := DecisionRequest{Images: [][]byte{{1}}, Files: [][]byte{{11}, {2}, {12}, {3}}, Questions: []DecisionQuestion{
				DecisionQuestionChoice("q", "Which?", DecisionQuestionOpt("A", nil), DecisionQuestionOpt("B", nil)),
			}}
			stop := errors.New("reached projector")
			r := Runtime{Protocol: tt.protocol, MediaMarker: func() string { return "<media>" }, IsAudio: func(file []byte) bool { return file[0] > 10 }}
			r.PrepareMedia = func(_ context.Context, prompt string, files [][]byte) ([]PrefixRow, int, error) {
				if prompt != strings.Repeat("<media>", 5) || !reflect.DeepEqual(files, tt.want) {
					t.Errorf("projector got %q %v, want five markers and %v", prompt, files, tt.want)
				}
				return nil, 0, stop
			}
			template := systemOneTemplate{tmpl: tmpl}
			var p Protocol = &clefProtocol{runtime: &r, template: template}
			if tt.protocol == "lfm3-d1-omni" {
				runner := finalTokenRunner{runtime: &r, template: template, encode: func(text string, _ bool) []llama.Token { return []llama.Token{llama.Token(text[0])} }}
				p = &lfm3D1OmniProtocol{lfm3D1Protocol{finalTokenRunner: runner, breaker: strings.NewReplacer()}}
			}
			if _, err := p.Decide(t.Context(), req); !errors.Is(err, stop) {
				t.Fatalf("Decide: got %v, want projector call", err)
			}
			if !reflect.DeepEqual(req.Images, [][]byte{{1}}) || !reflect.DeepEqual(req.Files, [][]byte{{11}, {2}, {12}, {3}}) {
				t.Errorf("caller media changed: %v %v", req.Images, req.Files)
			}
		})
	}
}

func TestLFM3PackedScopes(t *testing.T) {
	const head = "<|startoftext|><|im_start|>user\n"
	tmpl, err := jinja.Compile(head + `{{ instructions }}!`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name          string
		count, window int
		sets          []int
	}{
		{"full", 16, 40, []int{16}},
		{"restart", 17, 40, []int{16, 1}},
		{"exact", 3, 7, []int{3}},
		{"one over", 3, 6, []int{2, 1}},
		{"merged boundary", 2, 7, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var req DecisionRequest
			var questions []finalTokenQuestion
			for i := range tt.count {
				id := string(rune('a' + i))
				req.Questions = append(req.Questions, DecisionQuestionNoul(id, id, nil))
				questions = append(questions, finalTokenQuestion{values: D{"instructions": id}, options: []systemOneOption{{name: "true"}, {name: "false"}}, groups: [][]llama.Token{{1}, {2}}})
			}
			encode := func(text string, _ bool) []llama.Token {
				suffix, full := strings.CutPrefix(text, head)
				tokens := []llama.Token{llama.Token(suffix[0]), '!'}
				if !full {
					return tokens
				}
				if tt.sets == nil {
					tokens[0] = 999
				}
				return append([]llama.Token{0}, tokens...)
			}
			r := Runtime{AttentionScopes: true, ContextWindow: tt.window, Protocol: "lfm3-d1"}
			r.Run = func(_ context.Context, work []Work) ([][][]float32, error) {
				if len(work) != len(tt.sets) {
					t.Fatalf("got %d sets, want %v", len(work), tt.sets)
				}
				out := make([][][]float32, len(work))
				var offset int
				for i, w := range work {
					want := []int32{0}
					if len(w.Readouts) != tt.sets[i] {
						t.Fatalf("set %d: got %d readouts, want %d", i, len(w.Readouts), tt.sets[i])
					}
					for j, readout := range w.Readouts {
						want = append(want, int32(j+1), int32(j+1))
						if readout.Position != 2*j+2 || w.Tokens[2*j+1] != llama.Token('a'+offset) || !slices.Equal(readout.Candidates, []llama.Token{1, 2}) {
							t.Fatalf("question %d: wrong readout or tokens: %+v", offset, w)
						}
						out[i] = append(out[i], []float32{float32(offset % 2), 0})
						offset++
					}
					if !slices.Equal(w.AttentionScopes, want) {
						t.Errorf("set %d scopes: got %v, want %v", i, w.AttentionScopes, want)
					}
				}
				return out, nil
			}
			p := lfm3D1Protocol{runtime: &r, template: systemOneTemplate{tmpl: tmpl}, encode: encode}
			resp, err := p.runQuestions(t.Context(), req, questions)
			if tt.sets == nil {
				if err == nil {
					t.Fatal("accepted mismatched first question tokens")
				}
				return
			}
			if err != nil || resp.Usage.InputTokens != tt.count*2+len(tt.sets) {
				t.Fatalf("usage: %+v, error: %v", resp.Usage, err)
			}
			for i, q := range req.Questions {
				if got, want := resp.Answers[q.ID].Noul, []float64{.5, .7311}[i%2]; got != want {
					t.Errorf("question %d: got %g, want %g", i, got, want)
				}
			}
		})
	}
}
