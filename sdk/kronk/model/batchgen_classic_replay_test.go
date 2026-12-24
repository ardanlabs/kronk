package model

import (
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	classicengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/classic"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestClassicReplayBeforeProposal(t *testing.T) {
	tests := []struct {
		name     string
		accepted int
		skips    int
		wantKV   []llama.Token
	}{
		{name: "full acceptance", accepted: 2, wantKV: []llama.Token{'X', 'A', 'B', 'C'}},
		{name: "first rejection", wantKV: []llama.Token{'X', 'C'}},
		{name: "last rejection", accepted: 1, wantKV: []llama.Token{'X', 'A', 'C'}},
		{name: "skips then probe", accepted: 1, skips: 31, wantKV: []llama.Token{'X', 'A', 'C'}},
		{name: "full acceptance then skips", accepted: 2, skips: 31, wantKV: []llama.Token{'X', 'A', 'B', 'C'}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const base = 100
			s := &slot{job: &chatJob{ctx: t.Context()}, prefillDone: true, nPast: base, draftNPast: base, sampled: 'X'}
			s.classic.Reset()
			e := batchEngine{
				model: &Model{log: applog.DiscardLogger, draft: &classicDrafter{c: &draftCore{nDraft: 2}},
					cfg: Config{PtrContextWindow: new(512), nBatch: 8}},
				slots: []*slot{s},
			}
			input, err := e.ClassicGenerationInput(0)
			if err != nil {
				t.Fatal(err)
			}

			var kv []llama.Token
			decode := func(token llama.Token) {
				if want := llama.Pos(base + len(kv)); s.draftNPast != want {
					t.Fatalf("decode %d at %d, want %d", token, s.draftNPast, want)
				}
				kv = append(kv, token)
				s.draftNPast++
			}
			input.Replay = func(tokens []llama.Token) error {
				for _, token := range tokens {
					decode(token)
				}
				return nil
			}
			draws := 0
			input.Generate = func(count int) (classicengine.GenerationResult, error) {
				if s.draftNPast != s.nPast {
					t.Errorf("proposal starts at %d, want %d", s.draftNPast, s.nPast)
				}
				s.classic.DraftStartPosition = s.draftNPast
				token := s.sampled
				var candidates []llama.Token
				for range count {
					decode(token)
					token = llama.Token('A' + draws)
					draws++
					candidates = append(candidates, token)
				}
				return classicengine.GenerationResult{Candidates: candidates}, nil
			}
			first, err := classicengine.Generate(input)
			if err != nil {
				t.Fatal(err)
			}
			s.specDraftTokens = first.Candidates
			// Simulate native suffix removal before finalizing the retained rows.
			s.draftNPast = classicengine.DraftKeepPosition(base, s.draftNPast, tt.accepted)
			kv = kv[:s.draftNPast-base]
			plan := classicengine.FinalizePlan{Accepted: tt.accepted, Drafted: len(first.Candidates)}
			if err := e.RollbackClassicDraft(0, plan); err != nil {
				t.Fatal(err)
			}
			clear(first.Candidates)
			s.nPast = specAcceptedNPast(base, tt.accepted)
			s.sampled = 'C'
			input.MaxDraft = 1
			if tt.skips > 0 {
				s.classic.AcceptanceEMA = 0.1
			}
			want := slices.Clone(tt.wantKV)
			for i := range tt.skips {
				if _, err := classicengine.Generate(input); err != nil {
					t.Fatal(err)
				}
				s.nPast++
				e.recordOrdinaryDecoded(s)
				s.sampled = llama.Token(1000 + i)
				want = append(want, s.sampled)
			}
			if draws != 2 || len(kv) != min(1+tt.accepted, 2) {
				t.Fatalf("before probe: got %d draws, KV %v, want two draws and only retained rows", draws, kv)
			}
			if _, err := classicengine.Generate(input); err != nil {
				t.Fatal(err)
			}
			if draws != 3 || !slices.Equal(kv, want) {
				t.Errorf("got %d draws, KV %v, want three draws, KV %v", draws, kv, want)
			}
		})
	}
}

func TestClassicReplayFailureAndReuse(t *testing.T) {
	// A logical batch with no native handle fails after staging. Verify the
	// exact inputs and that neither the private end nor sampling advances.
	batch := &extendedBatch{capacity: 2}
	s := &slot{job: &chatJob{ctx: t.Context()}, seqIDs: []llama.SeqId{7}, prefillDone: true, nPast: 9, draftNPast: 9, sampled: 'X'}
	s.classic.Reset()
	e := batchEngine{
		model: &Model{draft: &classicDrafter{c: &draftCore{nDraft: 1, batch: batch}},
			cfg: Config{PtrContextWindow: new(512), nBatch: 8}},
		slots: []*slot{s},
	}
	e.recordOrdinaryDecoded(s) // Already decoded by a zero-candidate draft.
	for _, token := range []llama.Token{'A', 'B', 'C'} {
		s.nPast++
		s.sampled = token
		e.recordOrdinaryDecoded(s)
	}
	input, err := e.ClassicGenerationInput(0)
	if err != nil {
		t.Fatal(err)
	}
	draws := 0
	input.Generate = func(count int) (classicengine.GenerationResult, error) {
		draws += count
		return classicengine.GenerationResult{}, nil
	}
	if _, err := classicengine.Generate(input); err == nil || draws != 0 || s.draftNPast != 9 {
		t.Fatalf("got error %v, %d draws, end %d, want error, no draws, end 9", err, draws, s.draftNPast)
	}
	if !batch.outputFreeText() || batch.len() != 2 {
		t.Fatalf("got %+v, want two output-free inputs", batch.entries)
	}
	for i, row := range batch.entries {
		if row.sequenceID != 7 || row.positions[0] != llama.Pos(9+i) || row.token != llama.Token('A'+i) {
			t.Errorf("row %d: got %+v, want sequence 7 token %d at %d", i, row, 'A'+i, 9+i)
		}
	}
	s.reset()
	if _, err := classicengine.Generate(input); err != nil || draws != 1 {
		t.Errorf("after reset: got error %v, %d draws, want no replay and one draw", err, draws)
	}
}
