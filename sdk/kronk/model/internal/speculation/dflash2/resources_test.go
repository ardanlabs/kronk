package dflash2

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestDeviceCaptureBounds(t *testing.T) {
	r := Resources{deviceRows: true, targetBatch: 7, chunk: 2}
	for _, n := range []int{7, 8, 1, 0, -1} {
		err := r.Capture(n)
		if n > 0 && n <= 7 {
			if err != nil || r.rows != n {
				t.Fatalf("capture %d: got %d rows, %v", n, r.rows, err)
			}
			continue
		}
		if err == nil || r.rows != 0 {
			t.Fatalf("capture %d: got %d rows, %v, want no usable rows and an error", n, r.rows, err)
		}
	}
}

func TestCaptureLayers(t *testing.T) {
	for _, tt := range []struct {
		name        string
		first, last []float32
		wantErr     string
	}{
		{"missing first", nil, nil, "layer 5: got 0 values, want 2 rows"},
		{"missing later", []float32{1, 2, 3, 4}, nil, "layer 48: got 0 values, want 2 rows"},
		{"short later", []float32{1, 2, 3, 4}, []float32{5, 6}, "layer 48: got 2 values, want 2 rows"},
		{"complete", []float32{1, 2, 3, 4}, []float32{5, 6, 7, 8}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := Resources{width: 2, layers: []int32{5, 48}, features: make([]float32, 8), sequences: make([]sequence, 1)}
			err := r.captureLayers(2, func(_ llama.Context, layer uint32, _, _ int) ([]float32, error) {
				if layer == 5 {
					return tt.first, nil
				}
				return tt.last, nil
			})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || r.rows != 0 {
					t.Fatalf("capture: got %v with %d rows, want %q with no usable rows", err, r.rows, tt.wantErr)
				}
				input := SyncInput{Resources: &r, Sequences: []SequenceInput{{Rows: []FeatureRow{{Row: 0}}}}}
				if got := input.synchronize(err, nil, r.inject); len(got) != 1 || !errors.Is(got[0].Err, err) || !r.sequences[0].disabled {
					t.Fatalf("partial batch: got %+v, want disabled sequence with capture error", got)
				}
				return
			}
			if err != nil || r.rows != 2 || !slices.Equal(r.features, []float32{1, 2, 5, 6, 3, 4, 7, 8}) {
				t.Fatalf("capture: got %v, %d rows, %v, want two interleaved rows", err, r.rows, r.features)
			}
		})
	}
}

func TestSynchronizeRejectsIncompleteCoverage(t *testing.T) {
	for _, tt := range []struct {
		name string
		rows []FeatureRow
	}{
		{"missing prefix", []FeatureRow{{Row: 0, Sequence: 0, Position: 2}}},
		{"gap", []FeatureRow{{Row: 0, Position: 0}, {Row: 1, Position: 2}}},
		{"repeated position", []FeatureRow{{Row: 0, Position: 0}, {Row: 1, Position: 0}}},
		{"mixed sequences", []FeatureRow{{Row: 0, Position: 0}, {Row: 1, Sequence: 1, Position: 1}}},
		{"uncaptured row", []FeatureRow{{Row: 2, Position: 0}}},
		{"negative row", []FeatureRow{{Row: -1, Position: 0}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// No native handles: the entire contribution must be validated before
			// any injection, even when its first row is valid.
			r := Resources{rows: 2, sequences: []sequence{{}, {next: 7}}}
			input := SyncInput{Resources: &r, Sequences: []SequenceInput{{Rows: tt.rows}}}
			if got := input.synchronize(nil, nil, r.inject); len(got) != 1 || !r.sequences[0].disabled {
				t.Fatalf("invalid accepted coverage: got %+v, want disabled sequence", got)
			}
			if got := r.NextPosition(0); got != 0 {
				t.Errorf("failed contribution advanced coverage: got %d, want 0", got)
			}
			if got := r.NextPosition(1); got != 7 {
				t.Errorf("other sequence coverage: got %d, want 7", got)
			}
			// A later valid-looking suffix must not recover ambiguous KV.
			input.Sequences[0].Rows = []FeatureRow{{Row: 0, Position: 0}}
			if got := input.synchronize(nil, nil, r.inject); len(got) != 0 || r.NextPosition(0) != 0 {
				t.Error("failed sequence retried another contribution without reset")
			}
		})
	}
}

func TestAcceptedInjectionGroups(t *testing.T) {
	for _, tt := range []struct {
		name      string
		limit     int
		failFirst bool
		want      []int
		wantSaved int
	}{
		{"one submission", 10, false, []int{10}, 3},
		{"two full groups", 5, false, []int{5, 5}, 2},
		{"partial native failure", 5, true, []int{5, 5}, 1},
		{"individual and shared", 4, false, []int{4, 3, 3}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := Resources{chunk: tt.limit, rows: 16, sequences: make([]sequence, 4)}
			input := SyncInput{Resources: &r}
			for i, indices := range [][]int{{0, 4, 8, 12}, {1}, {2, 6}, {3, 7, 11}} {
				id := llama.SeqId(3 - i)
				r.sequences[id].next = llama.Pos(10 * i)
				seq := SequenceInput{Slot: i, Sequence: id}
				for j, row := range indices {
					seq.Rows = append(seq.Rows, FeatureRow{Row: row, Sequence: id, Position: llama.Pos(10*i + j)})
				}
				input.Sequences = append(input.Sequences, seq)
			}
			var calls, indices []int
			var timings [4]Timings
			failure := errors.New("partial KV write")
			results := input.synchronize(nil, timings[:], func(group []SequenceInput) error {
				start := len(indices)
				for _, seq := range group {
					if r.NextPosition(seq.Sequence) != llama.Pos(10*seq.Slot) {
						t.Fatal("coverage advanced before injection")
					}
					for _, row := range seq.Rows {
						indices = append(indices, row.Row)
					}
				}
				calls = append(calls, len(indices)-start)
				if tt.failFirst && len(calls) == 1 {
					return failure
				}
				return nil
			})
			if !slices.Equal(calls, tt.want) || !slices.Equal(indices, []int{0, 4, 8, 12, 1, 2, 6, 3, 7, 11}) {
				t.Fatalf("submissions: got %v with rows %v, want %v in sequence order", calls, indices, tt.want)
			}
			var saved, failed int
			for i, count := range []int{4, 1, 2, 3} {
				s := r.sequences[3-i]
				if tt.failFirst && i < 2 {
					failed++
					if !s.disabled || s.next != llama.Pos(10*i) || timings[i] != (Timings{}) || len(results) <= i || results[i].Slot != i || !errors.Is(results[i].Err, failure) {
						t.Fatalf("failed slot %d: got %+v, %+v, %+v", i, s, timings[i], results)
					}
					continue
				}
				if s.disabled || s.next != llama.Pos(10*i+count) {
					t.Errorf("slot %d: got %+v, want coverage %d", i, s, 10*i+count)
				}
				saved += timings[i].InjectionDecodesSaved
				if tt.limit != 4 && (timings[i].BatchedInjections != 1 || timings[i].BatchedInjectionRows != count) {
					t.Errorf("slot %d: got %+v, want one group with %d rows", i, timings[i], count)
				}
			}
			if len(results) != failed || saved != tt.wantSaved {
				t.Errorf("failures/saved submissions: got %d/%d, want %d/%d", len(results), saved, failed, tt.wantSaved)
			}
		})
	}
}

func TestInvalidPrefixDoesNotDisablePeers(t *testing.T) {
	r := Resources{chunk: 2, rows: 3, sequences: make([]sequence, 3)}
	input := SyncInput{Resources: &r, Sequences: []SequenceInput{
		{Slot: 0, Sequence: 0, Rows: []FeatureRow{{Row: 0}}},
		{Slot: 1, Sequence: 1, Rows: []FeatureRow{{Row: 1, Sequence: 1, Position: 5}}},
		{Slot: 2, Sequence: 2, Rows: []FeatureRow{{Row: 2, Sequence: 2}}},
	}}
	results := input.synchronize(nil, nil, func(group []SequenceInput) error {
		if len(group) != 2 || group[0].Sequence != 0 || group[1].Sequence != 2 {
			t.Fatalf("submission: got %+v, want sequences 0 and 2", group)
		}
		return nil
	})
	if len(results) != 1 || results[0].Slot != 1 || !slices.Equal(r.sequences, []sequence{{next: 1}, {disabled: true}, {next: 1}}) {
		t.Fatalf("got %+v, %+v, want only slot 1 disabled", results, r.sequences)
	}
}

func TestPartialPrefillInjection(t *testing.T) {
	r := Resources{chunk: 2, rows: 3, sequences: make([]sequence, 1)}
	input := SyncInput{Resources: &r, Sequences: []SequenceInput{{Rows: []FeatureRow{{}, {Row: 1, Position: 1}, {Row: 2, Position: 2}}}}}
	var sizes []int
	results := input.synchronize(nil, nil, func(group []SequenceInput) error {
		sizes = append(sizes, len(group[0].Rows))
		if len(sizes) == 2 {
			return errors.New("last chunk failed")
		}
		return nil
	})
	if !slices.Equal(sizes, []int{2, 1}) || len(results) != 1 || !r.sequences[0].disabled || r.NextPosition(0) != 0 {
		t.Fatalf("partial prefill: got %v, %+v, %+v", sizes, results, r.sequences[0])
	}
}

func TestSynchronizeTargetCaptureFailureIsolation(t *testing.T) {
	r := Resources{sequences: []sequence{{}, {next: 7}}}
	input := SyncInput{Resources: &r, RowCount: 2, Sequences: []SequenceInput{
		{Slot: 4, Sequence: 0, Rows: []FeatureRow{{Row: 0, Position: 0}}},
		{Slot: 9, Sequence: 1},
	}}
	// Missing extraction storage rejects capture without entering native code.
	results := SynchronizeTarget(input)
	if len(results) != 1 || results[0].Slot != 4 || results[0].Sequence != 0 || results[0].Err == nil || results[0].NextPosition != 0 {
		t.Fatalf("capture failure: got %+v, want one failed slot 4 with unchanged coverage", results)
	}
	if r.NextPosition(1) != 7 {
		t.Errorf("noncontributing sequence coverage: got %d, want 7", r.NextPosition(1))
	}
	if results := SynchronizeTarget(input); len(results) != 0 {
		t.Errorf("disabled sequence retried: got %+v, want no handoffs", results)
	}
	// Only the disabled sequence has rows. The invalid extraction storage
	// would fail again if the idle peer caused another capture.
	r.rows = 2
	if err := input.capture(); err != nil || r.rows != 0 {
		t.Fatalf("unused capture: got %v with %d usable rows, want nil and no stale rows", err, r.rows)
	}
}

func TestFreeWithoutNativeResources(t *testing.T) {
	r := Resources{features: make([]float32, 24), sequences: make([]sequence, 2)}
	for range 2 {
		if err := r.Free(); err != nil {
			t.Fatalf("partial/repeated cleanup: got %v, want nil", err)
		}
	}
}

func TestCheckpointRejectsInvalidCoverage(t *testing.T) {
	for _, tt := range []struct {
		name     string
		position llama.Pos
		state    sequence
	}{
		{name: "empty boundary"},
		{name: "negative boundary", position: -1},
		{name: "missing prefix", position: 5},
		{name: "incomplete prefix", position: 5, state: sequence{next: 4}},
		{name: "newer prefix", position: 5, state: sequence{next: 6}},
		{name: "disabled prefix", position: 5, state: sequence{next: 5, disabled: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Host rejection must not inspect native memory or change coverage.
			r := Resources{sequences: []sequence{tt.state, {next: 9}}}
			if r.CheckpointReady(0, tt.position) {
				t.Fatal("invalid coverage was checkpointable")
			}
			if r.sequences[0] != tt.state || r.NextPosition(1) != 9 {
				t.Error("rejected checkpoint changed sequence coverage")
			}
		})
	}
}

func TestClearCheckpointIsolation(t *testing.T) {
	r := Resources{sequences: []sequence{{next: 5, disabled: true}, {next: 9}}}
	r.ClearCheckpoint(0)
	if r.NextPosition(0) != 0 || r.sequences[0].disabled {
		t.Error("cleared checkpoint retained previous occupant state")
	}
	if r.NextPosition(1) != 9 || r.sequences[1].disabled {
		t.Error("clearing checkpoint changed the other sequence")
	}
}
