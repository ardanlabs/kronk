package dflash2

import (
	"math"
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func testSelector(width, topK int, vocab int32) *Resources {
	r := Resources{width: width, topK: topK, nVocab: vocab, blocks: make([]Proposal, 2), weights: make([]float64, topK)}
	return &r
}

func BenchmarkSelectLattice(b *testing.B) {
	const count, width, topK = 3, 2304, 16
	lattice := make([]float32, (count+1)*width)
	for i := range count {
		row := lattice[(i+1)*width:]
		for k := range topK {
			row[k] = float32((k*7+3)%topK + 1)
			for j := range topK {
				row[topK+j*topK+k] = float32((k+j+i)%topK) / 4
			}
		}
	}
	for _, tt := range []struct {
		name        string
		temperature float32
	}{{"greedy", 0}, {"sampled", 0.7}} {
		b.Run(tt.name, func(b *testing.B) {
			r := testSelector(width, topK, 200058)
			r.eog = []llama.Token{100, 101}
			b.ReportAllocs()
			for b.Loop() {
				got, err := r.selectLattice(0, lattice, count, tt.temperature, func() float64 { return 0.37 })
				if err != nil || len(got.Candidates) != count {
					b.Fatalf("proposal: got %v/%v, want %d tokens", got, err, count)
				}
			}
		})
	}
}

func TestGreedyLattice(t *testing.T) {
	// The anchor is not a proposal. Row 2 must follow candidate index 1
	// from row 1, not its independently largest score (50). Padding is unused.
	lattice := []float32{
		99, 99, 99, 99, 99, 99, 99, 99,
		6, 2, -4, 3, -4, 3, 99, 99,
		7, 1, 50, 0, -2, 8, 99, 99,
		4, 0, 0, 50, 9, 9, 99, 99,
	}
	want := []llama.Token{2, 1, 4}
	got, err := testSelector(8, 2, 8).selectLattice(0, lattice, 3, 0, nil)
	if err != nil || !slices.Equal(got.Candidates, want) || got.Distributions != nil {
		t.Fatalf("conditional proposal: got %v/%v, want %v", got, err, want)
	}
	clear(lattice)
	if !slices.Equal(got.Candidates, want) {
		t.Errorf("copied proposal: got %v, want %v", got, want)
	}
}

func TestSelectorEOGAndSequenceReuse(t *testing.T) {
	r := testSelector(6, 2, 8)
	r.eog = []llama.Token{6}
	lattice := []float32{
		0, 0, 0, 0, 0, 0,
		6, 2, 1, 0, 0, 0,
		7, 1, 1, 0, 0, 1,
	}
	draws := 0
	sampled, err := r.selectLattice(0, lattice, 2, 1, func() float64 { draws++; return 0.9 })
	if err != nil || draws != 2 || !slices.Equal(sampled.Candidates, []llama.Token{6, 7}) || len(sampled.Distributions) != 2 {
		t.Fatalf("sampled EOG: got %+v/%v with %d draws, want both rows", sampled, err, draws)
	}
	first := slices.Clone(sampled.Distributions[0])
	other, err := r.selectLattice(1, lattice[:12], 1, 0.5, func() float64 { return 0 })
	if err != nil || !slices.Equal(other.Candidates, []llama.Token{2}) || !slices.Equal(sampled.Distributions[0], first) || sampled.Candidates[0] != 6 {
		t.Fatalf("second sequence: got %+v/%v, first proposal now %+v", other, err, sampled)
	}
	greedy, err := r.selectLattice(0, lattice, 2, 0, nil)
	if err != nil || !slices.Equal(greedy.Candidates, []llama.Token{6}) || greedy.Distributions != nil {
		t.Fatalf("greedy EOG: got %+v/%v, want only the terminal candidate", greedy, err)
	}
	for _, target := range []llama.Token{6, 3} {
		got := speculation.VerifyMatches(speculation.MatchInput{Candidates: greedy.Candidates,
			Sample: func(int) llama.Token { return target },
			Accept: func(_ int, token llama.Token) bool { return token != 6 },
		})
		want := speculation.MatchResult{Drafted: 1, Accepted: 1}
		if target != 6 {
			want = speculation.MatchResult{Drafted: 1, Complete: true, Bonus: target}
		}
		if got != want {
			t.Errorf("target %d: got %+v, want %+v", target, got, want)
		}
	}
	short, err := r.selectLattice(0, lattice[:12], 1, math.SmallestNonzeroFloat32, func() float64 { return 0 })
	if err != nil || len(short.Distributions) != 1 || !slices.Equal(short.Distributions[0], []llama.DraftCandidate{{Tok: 6, Prob: 1}}) {
		t.Fatalf("reused distribution: got %+v/%v, want only token 6", short, err)
	}
}

func TestGreedyLatticeRejectsMalformedOutput(t *testing.T) {
	for _, tt := range []struct {
		name  string
		index int
		value float32
	}{
		{"negative token", 6, -1}, {"fractional token", 6, 1.5},
		{"token outside vocabulary", 7, 8}, {"NaN token", 7, float32(math.NaN())},
		{"infinite token", 6, float32(math.Inf(1))},
		{"duplicate token", 7, 3},
		{"NaN score", 8, float32(math.NaN())}, {"infinite score", 9, float32(math.Inf(-1))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lattice := []float32{0, 0, 0, 0, 0, 0, 3, 5, 2, 1, 2, 1}
			lattice[tt.index] = tt.value
			if got, err := testSelector(6, 2, 8).selectLattice(0, lattice, 1, 0, nil); err == nil || got.Candidates != nil || got.Distributions != nil {
				t.Errorf("malformed output: got %v/%v, want nil/error", got, err)
			}
		})
	}
	if _, err := testSelector(6, 2, 8).selectLattice(0, nil, 1, 0, nil); err == nil {
		t.Error("missing lattice: got nil error")
	}
	if _, err := testSelector(5, 2, 8).selectLattice(0, make([]float32, 10), 1, 0, nil); err == nil {
		t.Error("short stride: got nil error")
	}
}

func TestProposalCount(t *testing.T) {
	for _, tt := range []struct {
		name                                     string
		requested, limit, batch, ubatch, context int
		position                                 llama.Pos
		want                                     int
	}{
		{"trained", 99, 7, 256, 256, 1024, 24, 7},
		{"configured", 7, 3, 256, 256, 1024, 24, 3},
		{"requested", 2, 7, 256, 256, 1024, 24, 2},
		{"logical", 7, 7, 4, 256, 1024, 24, 3},
		{"physical", 7, 7, 256, 3, 1024, 24, 2},
		{"context", 7, 7, 256, 256, 28, 24, 3},
		{"anchor only", 7, 7, 256, 256, 25, 24, 0},
		{"negative", -1, 7, 256, 256, 1024, 24, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := proposalCount(tt.requested, tt.limit, min(tt.batch, tt.ubatch), tt.context, tt.position); got != tt.want {
				t.Errorf("proposal count: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestGenerateRejectsUnusablePrefix(t *testing.T) {
	r := Resources{sequences: []sequence{{}, {next: 7}}}
	if _, err := r.Generate(-1, 0, 1, 3, 0, nil); err == nil {
		t.Fatal("invalid sequence: got nil error")
	}
	if _, err := r.Generate(0, 0, 2, 3, 0, nil); err == nil || !r.sequences[0].disabled {
		t.Fatal("missing accepted prefix did not disable sequence")
	}
	if got := r.NextPosition(1); got != 7 || r.sequences[1].disabled {
		t.Errorf("other sequence changed: got %+v, want enabled position 7", r.sequences[1])
	}
}

func TestSampledLattice(t *testing.T) {
	for _, tt := range []struct {
		name        string
		temperature float32
		firstDraw   float64
		want        []llama.Token
		laws        [][]llama.DraftCandidate
	}{
		{"non-argmax predecessor", 1, 0.9, []llama.Token{6, 7}, [][]llama.DraftCandidate{
			{{Tok: 2, Prob: 0.8}, {Tok: 6, Prob: 0.2}},
			{{Tok: 1, Prob: 0.1}, {Tok: 7, Prob: 0.9}},
		}},
		{"other conditional row", 1, 0.1, []llama.Token{2, 1}, [][]llama.DraftCandidate{
			{{Tok: 2, Prob: 0.8}, {Tok: 6, Prob: 0.2}},
			{{Tok: 1, Prob: 0.75}, {Tok: 7, Prob: 0.25}},
		}},
		{"temperature scaling", 2, 0.7, []llama.Token{6, 7}, [][]llama.DraftCandidate{
			{{Tok: 2, Prob: 2.0 / 3}, {Tok: 6, Prob: 1.0 / 3}},
			{{Tok: 1, Prob: 0.25}, {Tok: 7, Prob: 0.75}},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Row 1 has odds 4:1; row 2 has odds 9:1 or 1:3,
			// depending on the original index selected from row 1.
			lattice := []float32{
				99, 99, 99, 99, 99, 99,
				6, 2, 0, float32(math.Log(4)), 0, 0,
				7, 1, float32(math.Log(9)), 0, 0, float32(math.Log(3)),
			}
			draws := 0
			got, err := testSelector(6, 2, 8).selectLattice(0, lattice, 2, tt.temperature, func() float64 {
				draws++
				if draws == 1 {
					return tt.firstDraw
				}
				return 0.5
			})
			if err != nil || !slices.Equal(got.Candidates, tt.want) || len(got.Distributions) != len(tt.laws) {
				t.Fatalf("proposal: got %+v/%v, want %v with conditional laws", got, err, tt.want)
			}
			clear(lattice)
			for i, want := range tt.laws {
				q := got.Distributions[i]
				if len(q) != len(want) {
					t.Fatalf("row %d: got %v, want %v", i, q, want)
				}
				for k, candidate := range q {
					if candidate.Tok != want[k].Tok || math.Abs(float64(candidate.Prob-want[k].Prob)) > 0.000001 {
						t.Errorf("row %d candidate %d: got %+v, want %+v", i, k, candidate, want[k])
					}
				}
			}
			if draws != 2 || !slices.Equal(got.Candidates, tt.want) {
				t.Errorf("copied proposal/draws: got %v/%d, want %v/2", got.Candidates, draws, tt.want)
			}
		})
	}
}

func TestSelectorRoundedMass(t *testing.T) {
	// Inkling's 16 candidates round to either side of one. The native walk
	// keeps the original argmax if the draw falls beyond the last interval.
	tokens := []float32{9, 1, 2, 3, 4, 5, 6, 7, 8, 10, 11, 12, 13, 14, 15, 16}
	for _, tt := range []struct {
		name  string
		score float32
		want  llama.Token
	}{
		{"below one keeps argmax", 2, 9},
		{"above one reaches last token", 1, 16},
	} {
		t.Run(tt.name, func(t *testing.T) {
			scores := make([]float32, len(tokens))
			scores[0] = tt.score
			r := testSelector(2304, len(tokens), 200058)
			token, q, err := r.selectRow(tokens, scores, 1, func() float64 { return math.Nextafter(1, 0) }, nil)
			if err != nil || token != tt.want || len(q) != len(tokens) {
				t.Fatalf("draw: got %d/%v with %d entries, want %d with 16 entries", token, err, len(q), tt.want)
			}
			var total float64
			for _, candidate := range q {
				total += float64(candidate.Prob)
			}
			if tt.want == 9 && total >= 1 || tt.want == 16 && total <= 1 {
				t.Errorf("unexpected rounding direction: total %g", total)
			}
		})
	}
}

func TestSampledLatticeBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name string
		draw float64
		want llama.Token
	}{
		{"zero", 0, 2},
		{"below CDF boundary", math.Nextafter(0.5, 0), 2},
		{"at CDF boundary", 0.5, 6},
		{"above CDF boundary", math.Nextafter(0.5, 1), 6},
		{"near one", math.Nextafter(1, 0), 6},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lattice := []float32{0, 0, 0, 0, 0, 0, 6, 2, 1000, 1000, 0, 0}
			got, err := testSelector(6, 2, 8).selectLattice(0, lattice, 1, 0.7, func() float64 { return tt.draw })
			if err != nil || !slices.Equal(got.Candidates, []llama.Token{tt.want}) {
				t.Fatalf("boundary proposal: got %+v/%v, want %d", got, err, tt.want)
			}
		})
	}
	// Subtraction must not overflow float32, and underflowed mass is omitted.
	lattice := []float32{0, 0, 0, 0, 0, 0, 6, 2, -math.MaxFloat32, math.MaxFloat32, 0, 0}
	r := testSelector(6, 2, 8)
	got, err := r.selectLattice(0, lattice, 1, math.SmallestNonzeroFloat32, func() float64 { return 0 })
	if err != nil || !slices.Equal(got.Candidates, []llama.Token{2}) || len(got.Distributions) != 1 ||
		!slices.Equal(got.Distributions[0], []llama.DraftCandidate{{Tok: 2, Prob: 1}}) {
		t.Fatalf("underflow: got %+v/%v, want token 2 with mass one", got, err)
	}
	for _, draw := range []float64{-0.1, 1, math.NaN(), math.Inf(1)} {
		if _, err := r.selectLattice(0, lattice, 1, 1, func() float64 { return draw }); err == nil {
			t.Errorf("invalid draw %g: got nil error", draw)
		}
	}
}
