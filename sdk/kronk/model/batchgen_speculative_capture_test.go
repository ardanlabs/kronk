package model

import (
	"slices"
	"testing"

	classicengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/classic"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestCaptureDraftLaw(t *testing.T) {
	for _, tt := range []struct {
		name string
		ids  []llama.Token
		p    []float32
		want []llama.DraftCandidate
	}{
		{"masked", []llama.Token{2, 1, 0}, []float32{0.25, 0, 0.75}, []llama.DraftCandidate{{Tok: 2, Prob: 0.25}, {Tok: 0, Prob: 0.75}}},
		{"unavailable", nil, nil, nil},
		{"missing probability", []llama.Token{0, 1}, []float32{1}, nil},
		{"missing ID", []llama.Token{0}, []float32{1, 0}, nil},
		{"partial mass", []llama.Token{0}, []float32{0.5}, nil},
		{"all masked", []llama.Token{0, 1}, []float32{0, 0}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Simulate reuse of a row that supported this token last round.
			q := captureDraftLaw([]llama.DraftCandidate{{Tok: 0, Prob: 1}}, tt.ids, tt.p)
			if !slices.Equal(q, tt.want) {
				t.Errorf("law: got %v, want %v", q, tt.want)
			}
			if tt.want != nil {
				return
			}
			draws := 0
			got := classicengine.Verify(classicengine.VerifyInput{
				State:         new(classicengine.SlotState),
				Candidates:    []llama.Token{0},
				Distributions: [][]llama.DraftCandidate{q},
				Target: func(int) classicengine.Target {
					return classicengine.Target{Probabilities: []float32{0.5, 0.5}}
				},
				Accept: func(int, llama.Token, bool) bool { t.Fatal("unexpected acceptance"); return false },
				Random: func() float64 { draws++; return 0.75 },
			})
			if !got.Complete || got.Bonus != 1 || draws != 1 {
				t.Errorf("fallback: got %+v after %d draws, want token 1 after one target draw", got, draws)
			}
		})
	}
}

func TestCaptureDraftToken(t *testing.T) {
	const eog llama.Token = 1
	for _, tt := range []struct {
		name      string
		token     llama.Token
		p         []float32
		want      classicengine.VerifyResult
		wantDraws int
	}{
		{"ordinary", 0, []float32{0.5, 0.5}, classicengine.VerifyResult{Drafted: 1, Accepted: 1, Complete: true, Bonus: 2}, 0},
		{"accepted EOG", eog, []float32{0.5, 0.5}, classicengine.VerifyResult{Drafted: 1, Accepted: 1}, 0},
		{"rejected EOG", eog, []float32{0.75, 0.25}, classicengine.VerifyResult{Drafted: 1, Complete: true, Bonus: 0}, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for prefix := range 2 {
				tokens := make([]llama.Token, prefix+1)
				laws := make([][]llama.DraftCandidate, len(tokens))
				if prefix == 1 {
					laws[0] = []llama.DraftCandidate{{Tok: 0, Prob: 1}}
				}
				laws[prefix] = captureDraftLaw(nil, []llama.Token{0, eog}, []float32{0.5, 0.5})
				n, stop := captureDraftToken(tokens, prefix, tt.token, false, tt.token == eog)
				if n != prefix+1 || stop != (tt.token == eog) || tokens[prefix] != tt.token {
					t.Fatalf("prefix %d: got %v, stop=%t, want proposal %d, stop=%t", prefix, tokens[:n], stop, tt.token, tt.token == eog)
				}
				draws := 0
				var accepted []llama.Token
				got := classicengine.Verify(classicengine.VerifyInput{
					State: new(classicengine.SlotState), Candidates: tokens[:n], Distributions: laws[:n],
					Target: func(i int) classicengine.Target {
						switch {
						case i < prefix:
							return classicengine.Target{Probabilities: []float32{1, 0}}
						case i == prefix:
							return classicengine.Target{Probabilities: tt.p}
						default:
							return classicengine.Target{Token: 2}
						}
					},
					Accept: func(_ int, token llama.Token, _ bool) bool {
						accepted = append(accepted, token)
						return token != eog
					},
					// Reject at p/q = 0.5. A fresh target draw would return
					// EOG again, but only token 0 has positive residual.
					Random: func() float64 { draws++; return 0.875 },
				})
				want := tt.want
				want.Accepted += prefix
				want.Drafted += prefix
				if got != want || draws != tt.wantDraws || !slices.Equal(accepted, tokens[:want.Accepted]) {
					t.Errorf("prefix %d: got %+v, accepted %v, %d draws; want %+v, accepted %v, %d draws", prefix, got, accepted, draws, want, tokens[:want.Accepted], tt.wantDraws)
				}
			}
		})
	}

	if n, stop := captureDraftToken(make([]llama.Token, 1), 0, eog, true, true); n != 0 || !stop {
		t.Errorf("greedy EOG: got n=%d stop=%t, want n=0 stop=true", n, stop)
	}
}
