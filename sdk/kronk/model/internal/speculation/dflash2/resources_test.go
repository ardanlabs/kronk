package dflash2

import (
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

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
			if err := r.Synchronize(tt.rows); err == nil {
				t.Fatal("invalid accepted coverage: got nil error")
			}
			if got := r.NextPosition(0); got != 0 {
				t.Errorf("failed contribution advanced coverage: got %d, want 0", got)
			}
			if got := r.NextPosition(1); got != 7 {
				t.Errorf("other sequence coverage: got %d, want 7", got)
			}
			// A later valid-looking suffix must not recover ambiguous KV.
			if err := r.Synchronize([]FeatureRow{{Row: 0, Position: 0}}); err == nil {
				t.Error("failed sequence accepted another contribution without reset")
			}
		})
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
