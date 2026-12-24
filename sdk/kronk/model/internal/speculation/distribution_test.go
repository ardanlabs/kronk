package speculation

import (
	"math"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func BenchmarkResidualDraw(b *testing.B) {
	p := make([]float32, 200058)
	indices := make([]int, 20)
	for i := range indices {
		indices[i] = i * 2
		p[i*2] = 0.05
	}
	q := make([]llama.DraftCandidate, 64)
	for i := range q {
		q[i] = llama.DraftCandidate{Tok: llama.Token(i + 16), Prob: 1.0 / 64}
	}
	target := DistributionTarget{Probabilities: p, Survivors: indices}
	input := DistributionInput{Random: func() float64 { return 0.9 }}
	for b.Loop() {
		sampleProbabilities(input, target, q)
	}
}

func BenchmarkDenseResidualDraw(b *testing.B) {
	p := make([]float32, 200058)
	for i := range p {
		p[i] = 1 / float32(len(p))
	}
	q := make([]llama.DraftCandidate, 16)
	for i := range q {
		q[i] = llama.DraftCandidate{Tok: llama.Token(i * 12000), Prob: 1.0 / 16}
	}
	target := DistributionTarget{Probabilities: p}
	input := DistributionInput{Random: func() float64 { return 0.5 }}
	for b.Loop() {
		sampleProbabilities(input, target, q)
	}
}

func TestDenseResidualOrder(t *testing.T) {
	// Rejection of token 3 leaves five equal masses: two inside the draft
	// in proposal order, then three in the gaps in token order.
	for _, order := range [][]llama.Token{{1, 4}, {4, 1}} {
		q := []llama.DraftCandidate{{Tok: order[0], Prob: 0.125}, {Tok: 3, Prob: 0.75}, {Tok: order[1], Prob: 0.125}}
		for i, want := range []llama.Token{order[0], order[1], 0, 2, 5} {
			draws := 0
			got := VerifyDistribution(DistributionInput{
				Candidates: []llama.Token{3}, Distributions: [][]llama.DraftCandidate{q},
				Target: func(int) DistributionTarget {
					return DistributionTarget{Probabilities: []float32{0.125, 0.25, 0.125, 0.125, 0.25, 0.125}}
				},
				Accept: func(int, llama.Token, bool) bool { t.Fatal("unexpected acceptance"); return false },
				Random: func() float64 {
					draws++
					if draws == 1 {
						return 0.9
					}
					return (float64(i) + 0.5) / 5
				},
			})
			if !got.Complete || got.Bonus != want || draws != 2 {
				t.Errorf("order %v cell %d: got %+v and %d draws, want token %d and two draws", order, i, got, draws, want)
			}
		}
	}
}

func TestVerifyDistributionMaskedResidual(t *testing.T) {
	// A is always rejected. B and C each own half the residual, even
	// when the backend retains B's ID with a zero probability.
	for _, tt := range []struct {
		name      string
		q         []llama.DraftCandidate
		survivors []int
	}{
		{"compact", []llama.DraftCandidate{{Tok: 0, Prob: 1}}, []int{1, 2}},
		{"masked survivors", []llama.DraftCandidate{{Tok: 0, Prob: 1}, {Tok: 1}}, []int{1, 2}},
		{"masked unsorted dense", []llama.DraftCandidate{{Tok: 1}, {Tok: 0, Prob: 1}}, nil},
		{"masked sorted dense", []llama.DraftCandidate{{Tok: 0, Prob: 1}, {Tok: 2}}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, draw := range []float64{0.4, 0.6} {
				got := VerifyDistribution(DistributionInput{
					Candidates:    []llama.Token{0},
					Distributions: [][]llama.DraftCandidate{tt.q},
					Target: func(int) DistributionTarget {
						return DistributionTarget{Probabilities: []float32{0, 0.5, 0.5, 0, 0, 0}, Survivors: tt.survivors}
					},
					Accept: func(int, llama.Token, bool) bool { t.Fatal("unexpected acceptance"); return false },
					Random: func() float64 { return draw },
				})
				want := llama.Token(1)
				if draw >= 0.5 {
					want = 2
				}
				if !got.Complete || got.Bonus != want {
					t.Errorf("draw %.1f: got %+v, want replacement %d", draw, got, want)
				}
			}
		})
	}
}

func TestVerifyDistributionTargetPrecision(t *testing.T) {
	// Each middle token has less than half a float32 ULP at 0.5.
	p := make([]float32, 65538)
	p[0], p[len(p)-1] = 0.5, 0.4990234375
	for i := 1; i < len(p)-1; i++ {
		p[i] = 0x1p-26
	}
	for _, tt := range []struct {
		draw float64
		want llama.Token
	}{
		{math.Nextafter(0.5, 0), 0},
		{0.5 + 0x1p-11, 32769},
		{math.Nextafter(0.5+0x1p-10, 0), 65536},
		{0.5 + 0x1p-10, 65537},
	} {
		got := VerifyDistribution(DistributionInput{
			Target: func(int) DistributionTarget { return DistributionTarget{Probabilities: p} },
			Accept: func(int, llama.Token, bool) bool { return true },
			Random: func() float64 { return tt.draw },
		})
		if got.Bonus != tt.want {
			t.Errorf("draw %.17g: got %d, want %d", tt.draw, got.Bonus, tt.want)
		}
	}
}

func TestVerifyDistributionRepresentedResidual(t *testing.T) {
	// Token 0 loses two ULPs, but rounding leaves only one ULP of
	// represented positive residual. The missing mass is not a token.
	const ulp = 0x1p-25
	for _, tt := range []struct {
		name string
		p    []float32
		q    []llama.DraftCandidate
		draw float64
		want llama.Token
	}{
		{"inside only", []float32{0.5 - 2*ulp, 0.25 + ulp, 0.25}, []llama.DraftCandidate{{Tok: 0, Prob: 0.5}, {Tok: 1, Prob: 0.25}, {Tok: 2, Prob: 0.25}}, 0.75, 1},
		{"outside only", []float32{0.5 - 2*ulp, 0.5, 0, ulp}, []llama.DraftCandidate{{Tok: 0, Prob: 0.5}, {Tok: 1, Prob: 0.5}}, 0.75, 3},
		{"disjoint", []float32{0, 0.25, 0, 0.75}, []llama.DraftCandidate{{Tok: 0, Prob: 1}}, 0.25, 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			draws := 0
			got := VerifyDistribution(DistributionInput{
				Candidates: []llama.Token{0}, Distributions: [][]llama.DraftCandidate{tt.q},
				Target: func(int) DistributionTarget { return DistributionTarget{Probabilities: tt.p} },
				Accept: func(int, llama.Token, bool) bool { t.Fatal("unexpected acceptance"); return false },
				Random: func() float64 {
					draws++
					if draws == 1 {
						return math.Nextafter(1, 0)
					}
					return tt.draw
				},
			})
			if got.Bonus != tt.want || draws != 2 {
				t.Errorf("got token %d after %d draws, want %d after 2 draws", got.Bonus, draws, tt.want)
			}
		})
	}
}

func TestVerifyDistributionAcceptanceBoundaries(t *testing.T) {
	// p=(1/4,3/8,1/8,1/4), q=(3/4,1/4,0,0).
	// Candidate 0 accepts below 1/3; candidate 1 always accepts (p/q=3/2).
	tests := []struct {
		name      string
		candidate llama.Token
		draw      float64
		accepted  int
		calls     int
	}{
		{name: "zero", draw: 0, accepted: 1, calls: 1},
		{name: "below ratio", draw: math.Nextafter(1.0/3, 0), accepted: 1, calls: 1},
		{name: "at ratio", draw: 1.0 / 3, calls: 2},
		{name: "above ratio", draw: math.Nextafter(1.0/3, 1), calls: 2},
		{name: "near one", draw: math.Nextafter(1, 0), calls: 2},
		{name: "ratio exceeds one", candidate: 1, accepted: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			accepted := 0
			rows := 0
			got := VerifyDistribution(DistributionInput{
				Candidates:    []llama.Token{tt.candidate},
				Distributions: [][]llama.DraftCandidate{{{Tok: 0, Prob: 0.75}, {Tok: 1, Prob: 0.25}}},
				Target: func(index int) DistributionTarget {
					if index != rows {
						t.Fatalf("Target index: got %d, want %d", index, rows)
					}
					rows++
					if index == 1 {
						return DistributionTarget{Token: 7, SamplerAccepted: true}
					}
					return DistributionTarget{Probabilities: []float32{0.25, 0.375, 0.125, 0.25}, SamplerAccepted: true}
				},
				Accept: func(index int, token llama.Token, samplerAccepted bool) bool {
					accepted++
					if index != 0 || token != tt.candidate || !samplerAccepted {
						t.Errorf("Accept: got (%d, %d, %t), want (0, %d, true)", index, token, samplerAccepted, tt.candidate)
					}
					return true
				},
				Random: func() float64 {
					calls++
					if calls == 1 {
						return tt.draw
					}
					return 0.75
				},
			})
			want := DistributionResult{Drafted: 1, Complete: true, Bonus: 3}
			if tt.accepted == 1 {
				want.Accepted = 1
				want.Bonus = 7
				want.SamplerAccepted = true
			}
			if got != want || accepted != tt.accepted || calls != tt.calls || rows != 1+tt.accepted {
				t.Errorf("got (%+v, accepted=%d, draws=%d, rows=%d), want (%+v, accepted=%d, draws=%d, rows=%d)", got, accepted, calls, rows, want, tt.accepted, tt.calls, 1+tt.accepted)
			}
		})
	}
}

func TestVerifyDistributionResidualBoundaries(t *testing.T) {
	// Positive p-q is (0,1/8,1/8,1/4), total 1/2. Its normalized
	// law is (0,1/4,1/4,1/2): both tokens 2 and 3 are outside q support.
	tests := []struct {
		name string
		draw float64
		want llama.Token
	}{
		{name: "start", draw: 0, want: 1},
		{name: "below sparse boundary", draw: math.Nextafter(0.25, 0), want: 1},
		{name: "at sparse boundary", draw: 0.25, want: 2},
		{name: "above sparse boundary", draw: math.Nextafter(0.25, 1), want: 2},
		{name: "below outside boundary", draw: math.Nextafter(0.5, 0), want: 2},
		{name: "at outside boundary", draw: 0.5, want: 3},
		{name: "above outside boundary", draw: math.Nextafter(0.5, 1), want: 3},
		{name: "end", draw: math.Nextafter(1, 0), want: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			draws := 0
			got := VerifyDistribution(DistributionInput{
				Candidates:    []llama.Token{0},
				Distributions: [][]llama.DraftCandidate{{{Tok: 0, Prob: 0.75}, {Tok: 1, Prob: 0.25}}},
				Target: func(index int) DistributionTarget {
					if index != 0 {
						t.Fatalf("Target index: got %d, want 0", index)
					}
					return DistributionTarget{Probabilities: []float32{0.25, 0.375, 0.125, 0.25}, SamplerAccepted: true}
				},
				Accept: func(int, llama.Token, bool) bool { t.Fatal("unexpected Accept"); return false },
				Random: func() float64 {
					draws++
					if draws == 1 {
						return 0.9
					}
					return tt.draw
				},
			})
			want := DistributionResult{Drafted: 1, Bonus: tt.want, Complete: true}
			if got != want || draws != 2 {
				t.Errorf("got (%+v, draws=%d), want (%+v, draws=2)", got, draws, want)
			}
		})
	}
}

func TestVerifyDistributionAsymmetricMass(t *testing.T) {
	// Enumerate equal-mass cells, not seeded samples. Proposal cells have mass
	// 1/4, acceptance cells 1/3, residual cells 1/4. Independent calculation:
	// accepted mass=(1/4,1/4,0,0), rejected mass=1/2;
	// residual=(0,1/4,1/4,1/2), yielding p=(1/4,3/8,1/8,1/4).
	// This checks this exact law; it is not a general distributional proof.
	var counts [4]int
	for _, candidate := range []llama.Token{0, 0, 0, 1} {
		for _, acceptance := range []float64{1.0 / 6, 0.5, 5.0 / 6} {
			for _, residual := range []float64{0.125, 0.375, 0.625, 0.875} {
				draws := 0
				got := VerifyDistribution(DistributionInput{
					Candidates:    []llama.Token{candidate},
					Distributions: [][]llama.DraftCandidate{{{Tok: 0, Prob: 0.75}, {Tok: 1, Prob: 0.25}}},
					Target: func(index int) DistributionTarget {
						if index == 1 {
							return DistributionTarget{Token: 7}
						}
						return DistributionTarget{Probabilities: []float32{0.25, 0.375, 0.125, 0.25}}
					},
					Accept: func(int, llama.Token, bool) bool { return true },
					Random: func() float64 {
						draws++
						if draws == 1 {
							return acceptance
						}
						return residual
					},
				})
				token := got.Bonus
				if got.Accepted == 1 {
					token = candidate
				}
				counts[token]++
			}
		}
	}
	if want := [4]int{12, 18, 6, 12}; counts != want {
		t.Errorf("counts: got %v, want %v", counts, want)
	}
}

func TestVerifyDistributionZeroSupport(t *testing.T) {
	tests := []struct {
		name          string
		distributions [][]llama.DraftCandidate
		probabilities []float32
		want          llama.Token
	}{
		{name: "missing draft", probabilities: []float32{0.25, 0, 0.75}, want: 2},
		{name: "missing row", distributions: [][]llama.DraftCandidate{}, probabilities: []float32{0.25, 0, 0.75}, want: 2},
		{name: "empty row", distributions: [][]llama.DraftCandidate{{}}, probabilities: []float32{0.25, 0, 0.75}, want: 2},
		{name: "candidate absent", distributions: [][]llama.DraftCandidate{{{Tok: 1, Prob: 1}}}, probabilities: []float32{0.25, 0, 0.75}, want: 2},
		{name: "candidate zero", distributions: [][]llama.DraftCandidate{{{Tok: 0, Prob: 0}, {Tok: 1, Prob: 1}}}, probabilities: []float32{0.25, 0, 0.75}, want: 2},
		{name: "missing target", distributions: [][]llama.DraftCandidate{{{Tok: 0, Prob: 1}}}, want: 7},
		{name: "target zero at candidate", distributions: [][]llama.DraftCandidate{{{Tok: 0, Prob: 1}}}, probabilities: []float32{0, 0.25, 0.75}, want: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := VerifyDistribution(DistributionInput{
				Candidates:    []llama.Token{0},
				Distributions: tt.distributions,
				Target: func(index int) DistributionTarget {
					if index != 0 {
						t.Fatalf("Target index: got %d, want 0", index)
					}
					return DistributionTarget{Token: 7, Probabilities: tt.probabilities, SamplerAccepted: true}
				},
				Accept: func(int, llama.Token, bool) bool { t.Fatal("unexpected Accept"); return false },
				Random: func() float64 { return 0.5 },
			})
			want := DistributionResult{Drafted: 1, Bonus: tt.want, Complete: true, SamplerAccepted: tt.name != "target zero at candidate"}
			if got != want {
				t.Errorf("VerifyDistribution: got %+v, want %+v", got, want)
			}
		})
	}
}

func TestVerifyDistributionFullAcceptanceBonus(t *testing.T) {
	// All candidate ratios exceed one, so only one draw is needed for the
	// bonus. Enumerate every bonus CDF boundary of (1/8,0,3/8,1/2).
	tests := []struct {
		name string
		draw float32
		want llama.Token
	}{
		{name: "zero", draw: 0, want: 0},
		{name: "below first", draw: math.Nextafter32(0.125, 0), want: 0},
		{name: "at first skips zero", draw: 0.125, want: 2},
		{name: "above first", draw: math.Nextafter32(0.125, 1), want: 2},
		{name: "below second", draw: math.Nextafter32(0.5, 0), want: 2},
		{name: "at second", draw: 0.5, want: 3},
		{name: "above second", draw: math.Nextafter32(0.5, 1), want: 3},
		{name: "near one", draw: math.Nextafter32(1, 0), want: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, accepts, draws := 0, 0, 0
			got := VerifyDistribution(DistributionInput{
				Candidates: []llama.Token{0, 1},
				Distributions: [][]llama.DraftCandidate{
					{{Tok: 0, Prob: 0.25}, {Tok: 1, Prob: 0.75}},
					{{Tok: 0, Prob: 0.75}, {Tok: 1, Prob: 0.25}},
				},
				Target: func(index int) DistributionTarget {
					if index != rows {
						t.Fatalf("Target index: got %d, want %d", index, rows)
					}
					rows++
					if index == 2 {
						return DistributionTarget{Probabilities: []float32{0.125, 0, 0.375, 0.5}, SamplerAccepted: true}
					}
					return DistributionTarget{Probabilities: []float32{0.5, 0.5}, SamplerAccepted: index == 0}
				},
				Accept: func(index int, token llama.Token, samplerAccepted bool) bool {
					if index != accepts || token != llama.Token(index) || samplerAccepted != (index == 0) {
						t.Errorf("Accept: got (%d, %d, %t), want (%d, %d, %t)", index, token, samplerAccepted, accepts, accepts, index == 0)
					}
					accepts++
					return true
				},
				Random: func() float64 { draws++; return float64(tt.draw) },
			})
			want := DistributionResult{Accepted: 2, Drafted: 2, Bonus: tt.want, SamplerAccepted: true, Complete: true}
			if got != want || rows != 3 || accepts != 2 || draws != 1 {
				t.Errorf("got (%+v, rows=%d, accepts=%d, draws=%d), want (%+v, rows=3, accepts=2, draws=1)", got, rows, accepts, draws, want)
			}
		})
	}
}

func TestVerifyDistributionOutputStop(t *testing.T) {
	got := VerifyDistribution(DistributionInput{
		Candidates: []llama.Token{1, 2},
		Greedy:     true,
		Target: func(index int) DistributionTarget {
			if index != 0 {
				t.Fatalf("Target index: got %d, want 0", index)
			}
			return DistributionTarget{Token: 1, SamplerAccepted: true}
		},
		Accept: func(index int, token llama.Token, samplerAccepted bool) bool {
			if index != 0 || token != 1 || !samplerAccepted {
				t.Errorf("Accept: got (%d, %d, %t), want (0, 1, true)", index, token, samplerAccepted)
			}
			return false
		},
	})
	if want := (DistributionResult{Accepted: 1, Drafted: 2}); got != want {
		t.Errorf("VerifyDistribution: got %+v, want %+v", got, want)
	}
}
