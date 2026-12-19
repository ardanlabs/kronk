package mtp

import (
	"errors"
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestRollbackDraft(t *testing.T) {
	for _, tt := range []struct {
		name              string
		drafted, accepted int
		base, wantPast    llama.Pos
		wantReplay        bool
		batched           bool
	}{
		{"one proposal rejected", 1, 0, 7, 8, false, false},
		{"first rejected", 3, 0, 7, 8, false, false},
		{"batched first rejected", 3, 0, 7, 7, true, true},
		{"partial acceptance", 3, 2, 7, 7, true, false},
		{"full acceptance", 3, 3, 7, 7, true, false},
		{"unaligned draft", 3, 0, 9, 7, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rows := []float32{31, 32, 41, 42, 51, 52, 61, 62}[:2*(1+tt.accepted)]
			s := SlotState{PendingHidden: []float32{11, 12}, VerifyHidden: rows, MirrorDecodesSkipped: 2}
			s.BatchedBase = tt.batched
			s.TrackTargetRange(speculation.TargetRange{Start: 4, Count: int32(1 + tt.drafted), BasePos: tt.base})
			past := 7 + llama.Pos(tt.drafted)
			var removed []llama.Pos
			got, err := s.RollbackDraft(FinalizePlan{Drafted: tt.drafted, Accepted: tt.accepted}, past, func(from, to llama.Pos) error {
				removed = append(removed, from, to)
				return nil
			})
			if err != nil || got != tt.wantPast || s.HasTargetRows != tt.wantReplay {
				t.Fatalf("past/replay: got %d/%t, %v, want %d/%t", got, s.HasTargetRows, err, tt.wantPast, tt.wantReplay)
			}
			var wantRemoved []llama.Pos
			if tt.wantPast < past {
				wantRemoved = []llama.Pos{tt.wantPast, past}
			}
			if !slices.Equal(removed, wantRemoved) {
				t.Errorf("removed ranges: got %v, want %v", removed, wantRemoved)
			}
			if tt.wantReplay {
				if s.MirrorDecodesSkipped != 2 {
					t.Errorf("skipped mirror decodes: got %d, want 2", s.MirrorDecodesSkipped)
				}
				if !slices.Equal(s.VerifyHidden, rows) || !slices.Equal(s.PendingHidden, []float32{11, 12}) {
					t.Errorf("replay inputs changed: %+v", s)
				}
				return
			}
			clear(rows)
			if s.MirrorDecodesSkipped != 3 {
				t.Errorf("skipped mirror decodes: got %d, want 3", s.MirrorDecodesSkipped)
			}
			if len(s.VerifyHidden) != 0 || !slices.Equal(s.CheckpointState(2), []float32{31, 32}) {
				t.Errorf("checkpoint after rejection: got %+v, want pending [31 32]", s)
			}
		})
	}
}

func TestRollbackDraftRemovalFailure(t *testing.T) {
	s := SlotState{PendingHidden: []float32{11}, VerifyHidden: []float32{31}}
	s.TrackTargetRange(speculation.TargetRange{BasePos: 7, Count: 4})
	failure := errors.New("suffix removal failed")
	past, err := s.RollbackDraft(FinalizePlan{Drafted: 3}, 10, func(llama.Pos, llama.Pos) error { return failure })
	if !errors.Is(err, failure) || past != 10 || !s.HasTargetRows || s.MirrorDecodesSkipped != 0 || !slices.Equal(s.PendingHidden, []float32{11}) {
		t.Errorf("failed rollback published a new boundary: past %d, state %+v, err %v", past, s, err)
	}
}
