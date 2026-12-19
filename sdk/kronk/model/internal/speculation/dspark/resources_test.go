package dspark

import (
	"errors"
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestAcceptedPrefixBatches(t *testing.T) {
	for _, tt := range []struct {
		name            string
		batch, physical int
		fail            int
		wantSizes       []int
		wantFailed      []int
	}{
		{"all slots", 10, 10, 0, []int{10}, nil},
		{"physical limit", 10, 5, 1, []int{5, 5}, []int{0, 1}},
		{"logical limit", 5, 10, 2, []int{5, 5}, []int{2, 3}},
		{"partial prefill", 10, 3, 2, []int{3, 1, 3, 3}, []int{0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := Resources{width: 2, rows: 10, nBatch: tt.batch, nUBatch: tt.physical}
			var inputs []SequenceInput
			for i, indices := range [][]int{{0, 4, 6, 8}, {1}, {2, 5}, {3, 7, 9}} {
				s := newSequence(2)
				s.next = llama.Pos(i + 10)
				r.sequences = append(r.sequences, s)
				seq := SequenceInput{Slot: i, Sequence: llama.SeqId(i)}
				for j, index := range indices {
					seq.Rows = append(seq.Rows, FeatureRow{Row: index, Sequence: seq.Sequence, Position: s.next + llama.Pos(j)})
				}
				inputs = append(inputs, seq)
			}
			var sizes []int
			failure := errors.New("partial decode")
			r.synchronize(inputs, func(group []SequenceInput) ([]float32, error) {
				var states []float32
				for _, seq := range group {
					for _, row := range seq.Rows {
						states = append(states, float32(row.Row), float32(row.Position))
					}
				}
				sizes = append(sizes, len(states)/2)
				if len(sizes) == tt.fail {
					return nil, failure
				}
				return states, nil
			})
			if !slices.Equal(sizes, tt.wantSizes) {
				t.Fatalf("submission sizes: got %v, want %v", sizes, tt.wantSizes)
			}
			for i, want := range [][]float32{{8, 13}, {1, 11}, {5, 13}, {9, 15}} {
				seq := inputs[i]
				if slices.Contains(tt.wantFailed, i) {
					if !errors.Is(seq.RowError, failure) || r.NextPosition(seq.Sequence) != llama.Pos(i+10) {
						t.Errorf("sequence %d: failed injection published a prefix or lost the failure", i)
					}
					continue
				}
				if got := r.CheckpointState(seq.Sequence, llama.Pos(want[1])+1); seq.RowError != nil || !slices.Equal(got, want) {
					t.Errorf("sequence %d: got %v, %v, want %v", i, got, seq.RowError, want)
				}
			}
		})
	}
}

func TestDeviceCaptureBounds(t *testing.T) {
	r := Resources{deviceRows: true, targetBatch: 7, nUBatch: 2}
	for _, rows := range []int{0, 8} {
		if err := r.Capture(7); err != nil || r.rows != 7 {
			t.Fatalf("logical batch: got %d rows, %v", r.rows, err)
		}
		if err := r.Capture(rows); err == nil || r.rows != 0 {
			t.Fatalf("invalid capture of %d left %d rows, %v", rows, r.rows, err)
		}
	}
}

func TestDeviceRowsConsumedBeforeRollback(t *testing.T) {
	h := replayHost{}
	New(&h).AfterTargetDecode(nil)
	if !slices.Equal(h.events, []int{1, 3, -1, -2}) {
		t.Fatalf("got %v, want both accepted prefixes (1, 3) before rollbacks (-1, -2)", h.events)
	}
}

type replayHost struct {
	Host
	events []int
}

func (*replayHost) SlotCount() int               { return 2 }
func (*replayHost) SlotActive(int) bool          { return true }
func (*replayHost) HasSpeculativeRound(int) bool { return true }
func (*replayHost) MatchVerifyInput(int, []byte) speculation.MatchInput {
	return speculation.MatchInput{Sample: func(int) llama.Token { return 1 }}
}
func (*replayHost) CommitMatchVerify(int, []byte, speculation.MatchResult) {}
func (*replayHost) SpeculativeFinalizePlan(slot int) (speculation.FinalizePlan, bool) {
	return speculation.FinalizePlan{Accepted: 2 * slot, Drafted: 2}, true
}
func (*replayHost) WithDSparkTarget(consume func(SyncInput)) {
	r := Resources{deviceRows: true, targetBatch: 6, sequences: make([]sequence, 2)}
	// Missing prefix positions stop injection before native submission while
	// still reporting exactly which rows the controller tried to consume.
	consume(SyncInput{Resources: &r, RowCount: 6, Sequences: []SequenceInput{
		{Slot: 0, Sequence: 0, Rows: []FeatureRow{{Position: 9}, {Row: 1}, {Row: 2}}},
		{Slot: 1, Sequence: 1, Rows: []FeatureRow{{Row: 3, Sequence: 1, Position: 5}, {Row: 4, Sequence: 1}, {Row: 5, Sequence: 1}}},
	}})
}
func (h *replayHost) LogDSparkSync(_ string, result SyncResult) {
	h.events = append(h.events, result.Rows)
}
func (h *replayHost) RollbackSpeculativeTarget(slot int, _ speculation.FinalizePlan) (bool, error) {
	h.events = append(h.events, -1-slot)
	return true, nil
}
func (*replayHost) CompleteSpeculativeFinalize(int, []byte, speculation.FinalizePlan, bool) {}

func TestCheckpointStatePositionAndSequenceIsolation(t *testing.T) {
	r := Resources{width: 2, sequences: []sequence{newSequence(2), newSequence(2)}}
	r.sequences[0].store(0, []float32{11, 13})
	r.sequences[1].store(0, []float32{71, 73})
	for pos := llama.Pos(1); pos <= 3; pos++ {
		r.sequences[0].store(pos, []float32{float32(pos), -float32(pos)})
	}
	if got := r.CheckpointState(1, 1); !slices.Equal(got, []float32{71, 73}) {
		t.Errorf("other sequence: got %v, want [71 73]", got)
	}
	if got := r.CheckpointState(0, 4); !slices.Equal(got, []float32{3, -3}) {
		t.Errorf("checkpoint at accepted boundary: got %v, want [3 -3]", got)
	}
	for _, position := range []llama.Pos{3, 5} {
		if got := r.CheckpointState(0, position); got != nil {
			t.Errorf("checkpoint at mismatched boundary %d: got %v, want nil", position, got)
		}
	}
	r.sequences[0].disabled = true
	if got := r.CheckpointState(0, 4); got != nil {
		t.Errorf("disabled checkpoint: got %v, want nil", got)
	}
	r.ClearCheckpoint(0)
	if r.CheckpointState(0, 0) != nil || r.NextPosition(0) != 0 || r.CheckpointState(1, 1) == nil {
		t.Fatal("reset retained stale state or changed another sequence")
	}
}

func TestSynchronizeRejectsMissingAcceptedPrefix(t *testing.T) {
	for _, rows := range [][]FeatureRow{
		{{Row: 0, Sequence: 0, Position: 3}},
		{{Row: 0, Sequence: 0, Position: 0}, {Row: 1, Sequence: 0, Position: 2}},
		{{Row: 0, Sequence: 0, Position: 0}, {Row: 1, Sequence: 1, Position: 1}},
		{{Row: 2, Sequence: 0, Position: 0}},
	} {
		r := Resources{rows: 2, sequences: []sequence{newSequence(2)}}
		inputs := []SequenceInput{{Rows: rows}}
		r.Synchronize(inputs)
		if inputs[0].RowError == nil {
			t.Fatalf("invalid accepted prefix %v was permitted", rows)
		}
		if r.NextPosition(0) != 0 || r.CheckpointState(0, 0) != nil {
			t.Fatalf("rejected prefix %v changed state", rows)
		}
	}
}
