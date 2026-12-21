package dflash2

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestControllerGenerationPolicy(t *testing.T) {
	for _, tt := range []struct {
		name, reason string
		temperature  float32
		media        bool
		incompatible bool
		limit        int
	}{
		{name: "greedy", limit: 2},
		{name: "media", media: true, limit: 2, reason: "unsupported-media"},
		{name: "sampler", incompatible: true, limit: 2, reason: "unsupported-sampling"},
		{name: "sampled", temperature: 0.7, limit: 2},
		{name: "no room"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := controllerHost{input: GenerationInput{Temperature: tt.temperature, HasMedia: tt.media,
				SamplingCompatible: !tt.incompatible, MaxDraft: tt.limit}}
			h.input.Generate = func(count int) (Proposal, error) {
				if count != 2 || tt.reason != "" {
					t.Fatalf("unsupported proposal: got count %d for %s", count, tt.name)
				}
				return Proposal{Candidates: []llama.Token{7, 2}}, nil
			}
			c := New(&h)
			if err := c.StartRequest(0); err != nil || c.DisableReason(0) != tt.reason {
				t.Fatalf("before prefill: got %v/%q, want reason %q", err, c.DisableReason(0), tt.reason)
			}
			generation, err := c.PlanGeneration(0)
			var want []llama.Token
			if tt.reason == "" && tt.limit > 0 {
				want = []llama.Token{7, 2}
			}
			if err != nil || !slices.Equal(generation.Candidates, want) || c.DisableReason(0) != tt.reason {
				t.Fatalf("proposal: got %+v/%v reason %q, want %v reason %q", generation, err, c.DisableReason(0), want, tt.reason)
			}
			// Slot reuse must clear fallback policy without retaining proposals.
			h.input.Temperature, h.input.HasMedia, h.input.SamplingCompatible, h.input.MaxDraft = 0, false, true, 0
			if err := c.StartRequest(0); err != nil || c.DisableReason(0) != "" {
				t.Fatalf("request reset: got %v/%q", err, c.DisableReason(0))
			}
		})
	}
	failure := errors.New("suffix cleanup failed")
	h := controllerHost{input: GenerationInput{SamplingCompatible: true, MaxDraft: 1,
		Generate: func(int) (Proposal, error) { return Proposal{}, failure }}}
	if _, err := New(&h).PlanGeneration(0); !errors.Is(err, failure) {
		t.Errorf("uncertain native state: got %v, want wrapped failure", err)
	}
}

func TestControllerSharedVerification(t *testing.T) {
	for _, tt := range []struct {
		name   string
		target []llama.Token
		stop   int
		want   []llama.Token
	}{
		{"first rejection", []llama.Token{9}, 0, []llama.Token{9}},
		{"middle rejection", []llama.Token{2, 9}, 0, []llama.Token{2, 9}},
		{"last rejection", []llama.Token{2, 3, 9}, 0, []llama.Token{2, 3, 9}},
		{"all accepted and bonus", []llama.Token{2, 3, 4, 9}, 0, []llama.Token{2, 3, 4, 9}},
		{"stop during verification", []llama.Token{2, 3, 4, 9}, 2, []llama.Token{2, 3}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := controllerHost{target: tt.target, stop: tt.stop, results: make([]speculation.MatchResult, 3), output: make([][]llama.Token, 3)}
			c := New(&h)
			c.AfterTargetDecode(nil)
			// Slot 0 is ordinary and clears native output on completion. Both
			// speculative slots must consume their target rows before that.
			if h.lateSync || len(h.failures) != 3 {
				t.Fatalf("expected all three feature handoffs before target mutation, got %+v, late=%t", h.failures, h.lateSync)
			}
			for _, slot := range []int{1, 2} {
				if got, want := h.failures[slot].Rows, 1+h.results[slot].Accepted; got != want {
					t.Errorf("slot %d: got %d rows, want %d", slot, got, want)
				}
				if !slices.Equal(h.output[slot], tt.want) {
					t.Errorf("slot %d output: got %v, want %v", slot, h.output[slot], tt.want)
				}
				if c.DisableReason(slot) != "accepted-prefix-unavailable" {
					t.Errorf("failed feature capture reason: got %q", c.DisableReason(slot))
				}
			}
		})
	}
}

func TestControllerRequestTimings(t *testing.T) {
	h := controllerHost{target: []llama.Token{9}, results: make([]speculation.MatchResult, 3), output: make([][]llama.Token, 3)}
	c := New(&h)
	c.AfterTargetDecode(nil)
	h.mutated = false
	c.AfterTargetDecode(nil)
	if got := c.Timings(0); got != (Timings{}) {
		t.Errorf("ordinary slot: got %+v, want no speculative timings", got)
	}
	if err := c.StartRequest(1); err != nil {
		t.Fatal(err)
	}
	if got := c.Timings(1); got != (Timings{}) {
		t.Errorf("reused slot: got %+v, want reset timings", got)
	}
	if got := c.Timings(2); got.Rounds != 2 || got.TargetDecode != 14*time.Millisecond {
		t.Errorf("peer: got %+v, want two 7ms target decodes", got)
	}
}

func TestControllerIncompleteAcceptedRows(t *testing.T) {
	h := controllerHost{target: []llama.Token{2, 3, 9}, shortRows: true,
		results: make([]speculation.MatchResult, 2), output: make([][]llama.Token, 2)}
	c := New(&h)
	c.AfterTargetDecode(nil)
	if !slices.Equal(h.output[1], []llama.Token{2, 3, 9}) || c.DisableReason(1) != "accepted-prefix-unavailable" {
		t.Fatalf("finalize: got %v/%q, want target output with drafting disabled", h.output[1], c.DisableReason(1))
	}
	if !slices.Equal(h.phases, []string{"ordinary", "finalize"}) {
		t.Fatalf("sync failures: got %v, want ordinary and finalize", h.phases)
	}
	if got := h.failures[1]; got.Slot != 1 || got.Sequence != 1 || got.Rows != 2 || !strings.Contains(got.Err.Error(), "got 2 rows for 2 accepted tokens") {
		t.Errorf("missing accepted row diagnostic: %+v", got)
	}
}

func TestControllerPrefillFallback(t *testing.T) {
	h := controllerHost{input: GenerationInput{SamplingCompatible: false}}
	c := New(&h)
	if err := c.StartRequest(0); err != nil {
		t.Fatal(err)
	}
	if err := c.AfterPrefill(0, speculation.Prefill{Start: 1, Count: 2}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.phases, []string{"prefill"}) || h.failures[0].Rows != 2 || c.DisableReason(0) != "unsupported-sampling" {
		t.Fatalf("checkpoint failure: got %v/%v/%q, want prefill failure without losing sampler reason", h.phases, h.failures, c.DisableReason(0))
	}
}

func TestControllerDistributionVerification(t *testing.T) {
	for _, tt := range []struct {
		name     string
		rejectAt int
		stop     int
		accepted int
		want     []llama.Token
	}{
		{"first rejection", 0, 0, 0, []llama.Token{8}},
		{"middle rejection", 1, 0, 1, []llama.Token{2, 8}},
		{"last rejection", 2, 0, 2, []llama.Token{2, 3, 8}},
		{"all accepted and bonus", -1, 0, 3, []llama.Token{2, 3, 4, 9}},
		{"stop during verification", -1, 2, 2, []llama.Token{2, 3}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := controllerHost{rejectAt: tt.rejectAt, stop: tt.stop,
				results: make([]speculation.MatchResult, 3), output: make([][]llama.Token, 3),
				input: GenerationInput{Temperature: 0.7, SamplingCompatible: true, MaxDraft: 3,
					Generate: func(int) (Proposal, error) {
						return Proposal{Candidates: []llama.Token{2, 3, 4}, Distributions: [][]llama.DraftCandidate{
							{{Tok: 0, Prob: 0.25}, {Tok: 2, Prob: 0.75}},
							{{Tok: 0, Prob: 0.25}, {Tok: 3, Prob: 0.75}},
							{{Tok: 0, Prob: 0.25}, {Tok: 4, Prob: 0.75}},
						}}, nil
					}}}
			c := New(&h)
			for _, slot := range []int{1, 2} {
				if _, err := c.PlanGeneration(slot); err != nil {
					t.Fatal(err)
				}
			}
			c.AfterTargetDecode(nil)
			for _, slot := range []int{1, 2} {
				if !slices.Equal(h.output[slot], tt.want) || h.results[slot].Accepted != tt.accepted {
					t.Errorf("slot %d: got output %v accepted %d, want %v accepted %d",
						slot, h.output[slot], h.results[slot].Accepted, tt.want, tt.accepted)
				}
			}
		})
	}
}

// Unused host operations deliberately panic through the embedded interface.
type controllerHost struct {
	Host
	input     GenerationInput
	target    []llama.Token
	stop      int
	rejectAt  int
	mutated   bool
	lateSync  bool
	results   []speculation.MatchResult
	output    [][]llama.Token
	shortRows bool
	phases    []string
	failures  []SyncResult
}

func (h *controllerHost) SlotCount() int {
	return max(1, len(h.results))
}

func (*controllerHost) SlotActive(int) bool                          { return true }
func (h *controllerHost) DFlash2GenerationInput(int) GenerationInput { return h.input }
func (*controllerHost) HasSpeculativeRound(slot int) bool            { return slot > 0 }
func (h *controllerHost) ProcessOrdinary(int, []byte)                { h.mutated = true }

func (h *controllerHost) LogDFlash2Sync(phase string, result SyncResult) {
	h.lateSync = h.lateSync || h.mutated
	h.phases = append(h.phases, phase)
	h.failures = append(h.failures, result)
}

func (h *controllerHost) WithDFlash2Target(consume func(SyncInput)) {
	// Missing extraction storage forces a safe capture failure before native
	// calls. Target verification must still finish and report fallback.
	r := Resources{sequences: make([]sequence, h.SlotCount())}
	input := SyncInput{Resources: &r, RowCount: 9, TargetDecode: 7 * time.Millisecond}
	for slot := range h.SlotCount() {
		rows := make([]FeatureRow, 4)
		if h.shortRows && slot == 1 {
			// Backing storage has room for stale rows beyond this contribution.
			rows = rows[:2]
		}
		for i := range rows {
			rows[i] = FeatureRow{Row: i, Sequence: llama.SeqId(slot), Position: llama.Pos(i)}
		}
		input.Sequences = append(input.Sequences, SequenceInput{Slot: slot, Sequence: llama.SeqId(slot), Rows: rows})
	}
	consume(input)
}

func (h *controllerHost) MatchVerifyInput(slot int, _ []byte) speculation.MatchInput {
	return speculation.MatchInput{Candidates: []llama.Token{2, 3, 4},
		Sample: func(index int) llama.Token {
			if h.mutated {
				return 99
			}
			return h.target[index]
		},
		Accept: func(_ int, token llama.Token) bool {
			h.output[slot] = append(h.output[slot], token)
			return h.stop == 0 || len(h.output[slot]) < h.stop
		},
	}
}

func (h *controllerHost) CommitMatchVerify(slot int, _ []byte, result speculation.MatchResult) {
	h.results[slot] = result
}

func (h *controllerHost) DistributionVerifyInput(slot int, _ []byte, distributions [][]llama.DraftCandidate) speculation.DistributionInput {
	return speculation.DistributionInput{Candidates: []llama.Token{2, 3, 4}, Distributions: distributions,
		Target: func(index int) speculation.DistributionTarget {
			if h.mutated {
				return speculation.DistributionTarget{Token: 99}
			}
			if index == 3 {
				return speculation.DistributionTarget{Token: 9}
			}
			p := make([]float32, 10)
			p[0], p[index+2] = 0.25, 0.75
			if index == h.rejectAt {
				// p/q=1/3 rejects at draw 1/2. The residual is
				// (token 0: 1/4, token 1: 1/4, token 8: 1/2).
				p[0], p[1], p[index+2], p[8] = 0.375, 0.125, 0.25, 0.25
			}
			return speculation.DistributionTarget{Probabilities: p}
		},
		Accept: func(_ int, token llama.Token, _ bool) bool {
			h.output[slot] = append(h.output[slot], token)
			return h.stop == 0 || len(h.output[slot]) < h.stop
		},
		Random: func() float64 { return 0.5 },
	}
}

func (h *controllerHost) CommitDistributionVerify(slot int, _ []byte, result speculation.DistributionResult) {
	h.results[slot] = speculation.MatchResult{
		Accepted: result.Accepted, Drafted: result.Drafted, Bonus: result.Bonus, Complete: result.Complete,
	}
}

func (h *controllerHost) SpeculativeFinalizePlan(slot int) (speculation.FinalizePlan, bool) {
	r := h.results[slot]
	return speculation.FinalizePlan{Accepted: r.Accepted, Drafted: r.Drafted}, true
}

func (h *controllerHost) RollbackSpeculativeTarget(int, speculation.FinalizePlan) (bool, error) {
	h.mutated = true
	return false, nil
}

func (h *controllerHost) CompleteSpeculativeFinalize(slot int, _ []byte, _ speculation.FinalizePlan, _ bool) {
	if r := h.results[slot]; r.Complete {
		h.output[slot] = append(h.output[slot], r.Bonus)
	}
}
