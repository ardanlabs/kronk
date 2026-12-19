package mtp

import (
	"errors"
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

type mirrorHost struct {
	Host
	rows       []float32
	widths     []int
	results    [3]SyncResult
	rolledBack int
}

func (*mirrorHost) SlotCount() int              { return 3 }
func (*mirrorHost) SlotActive(int) bool         { return true }
func (*mirrorHost) HasPendingFinalize(int) bool { return true }
func (*mirrorHost) SpeculativeFinalizePlan(slot int) (FinalizePlan, bool) {
	return FinalizePlan{Drafted: 3, Accepted: []int{2, 0, 3}[slot]}, true
}
func (*mirrorHost) RollbackSpeculativeTarget(int, FinalizePlan) (bool, error) { return false, nil }
func (h *mirrorHost) RollbackMTPDraft(int, FinalizePlan) error {
	h.rolledBack++
	return nil
}
func (h *mirrorHost) MTPSyncInput(slot, count int) (SyncInput, error) {
	base := float32(10 * (slot + 1))
	return SyncInput{
		RowCount: count, ChunkSize: 8, EmbeddingSize: 1,
		PendingHidden: []float32{base}, HiddenRows: []float32{base + 1, base + 2, base + 3, base + 4}[:count],
		NextPosition: llama.Pos(100*slot + count),
		StageMirror: func(start, end int, hidden ShiftedRows, first bool) error {
			if h.rolledBack != 3 {
				return errors.New("mirror staged before peer rollback")
			}
			if first {
				h.rows = h.rows[:0]
			}
			for i := start; i < end; i++ {
				h.rows = append(h.rows, hidden.At(i)...)
			}
			return nil
		},
		DecodeMirror: func() error { h.widths = append(h.widths, len(h.rows)); return nil },
	}, nil
}
func (h *mirrorHost) CommitMTPSync(slot int, result SyncResult)                 { h.results[slot] = result }
func (*mirrorHost) CompleteSpeculativeFinalize(int, []byte, FinalizePlan, bool) {}

func TestFinalizeAcceptedPrefixes(t *testing.T) {
	var h mirrorHost
	New(&h).finalize(nil)
	want := []float32{10, 11, 12, 20, 30, 31, 32, 33}
	if !slices.Equal(h.widths, []int{8}) || !slices.Equal(h.rows, want) {
		t.Fatalf("mirror widths/rows: got %v/%v, want [8]/%v", h.widths, h.rows, want)
	}
	for i, rows := range []int{3, 1, 4} {
		r := h.results[i]
		if !r.Active || r.Position != llama.Pos(100*i+rows) || !slices.Equal(r.PendingHidden, []float32{float32(10*(i+1) + rows)}) {
			t.Errorf("slot %d: wrong continuation %+v", i, r)
		}
		if r.BatchedMirrorRows != rows || r.MirrorDecodesSaved != min(i, 1) {
			t.Errorf("slot %d: wrong mirror counters %+v", i, r)
		}
	}
}

func TestMirrorBatchFailureIsolation(t *testing.T) {
	failure := errors.New("mirror failure")
	for _, phase := range []string{"stage", "decode", "read"} {
		t.Run(phase, func(t *testing.T) {
			var staged, widths []int
			group := make([]finalization, 3)
			for i := range group {
				group[i].input = SyncInput{
					RowCount: 1, ChunkSize: 2, EmbeddingSize: 1,
					StageMirror: func(_, _ int, _ ShiftedRows, first bool) error {
						if first {
							staged = staged[:0]
						}
						staged = append(staged, i)
						if phase == "stage" && i == 1 {
							return failure
						}
						return nil
					},
					DecodeMirror: func() error {
						widths = append(widths, len(staged))
						if phase == "decode" && i == 0 {
							return failure
						}
						return nil
					},
					ReadDeviceLastRow: func(out []float32) error {
						if phase == "read" && i == 1 {
							return failure
						}
						out[0] = float32(i + 1)
						return nil
					},
				}
			}
			mirrorPrefixes(group)
			wantWidths := []int{2, 1}
			if phase == "stage" {
				wantWidths[0] = 1
			}
			if !slices.Equal(widths, wantWidths) {
				t.Errorf("decode widths: got %v, want %v", widths, wantWidths)
			}
			for i, p := range group {
				failed := i == 1 || (phase == "decode" && i == 0)
				if errors.Is(p.err, failure) != failed || p.result.Active == failed {
					t.Errorf("slot %d: got result %+v err %v, want failed=%t", i, p.result, p.err, failed)
				}
			}
		})
	}
}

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
