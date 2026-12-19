package mtp

import (
	"slices"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestSharedVerifyCheckpoint(t *testing.T) {
	rows := []float32{31, 32}
	input := SyncInput{RowCount: 3, HiddenRows: rows, EmbeddingSize: 2, NextPosition: 17, SharedKV: true}
	result, err := Synchronize(input)
	if err != nil {
		t.Fatal(err)
	}
	clear(rows)
	if !result.Active || result.Position != 17 || !slices.Equal(result.PendingHidden, []float32{31, 32}) {
		t.Errorf("shared verification: got %+v, want pending [31 32] at position 17", result)
	}
	input.SharedKV = false
	input.ChunkSize = 3
	if _, err := Synchronize(input); err == nil {
		t.Error("independent KV accepted a single hidden row for three tokens")
	}
}

func TestSynchronize(t *testing.T) {
	tests := []struct {
		name         string
		sharedKV     bool
		device       bool
		nextPosition llama.Pos
		wantHidden   []float32
	}{
		{"own KV mirrors shifted rows", false, false, 10, []float32{5, 6, 10, 11, 20, 21}},
		{"shared KV skips mirror", true, false, 10, nil},
		{"own KV logical position differs from row count", false, false, 19, []float32{5, 6, 10, 11, 20, 21}},
		{"shared KV logical position differs from row count", true, false, 19, nil},
		{"device rows mirror across chunks", false, true, 10, []float32{5, 6, 10, 11, 20, 21}},
		{"device rows preserve logical position", false, true, 19, []float32{5, 6, 10, 11, 20, 21}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mirrored []float32
			if !tt.sharedKV {
				mirrored = make([]float32, 6)
			}
			input := SyncInput{
				RowCount:      3,
				HiddenRows:    []float32{10, 11, 20, 21, 30, 31},
				PendingHidden: []float32{5, 6},
				NextPosition:  tt.nextPosition,
				EmbeddingSize: 2,
				ChunkSize:     2,
				SharedKV:      tt.sharedKV,
				DecodeMirror:  func() error { return nil },
				StageMirror: func(start, end int, hidden ShiftedRows, first bool) error {
					if !first {
						t.Fatal("independent chunks must start a fresh batch")
					}
					if tt.sharedKV {
						t.Fatal("shared KV must not replay rows")
					}
					for i := start; i < end; i++ {
						copy(mirrored[i*2:], hidden.At(i))
					}
					return nil
				},
			}
			if tt.device {
				input.HiddenRows = nil
				input.StageMirror = func(start, end int, hidden ShiftedRows, _ bool) error {
					deviceView := []float32{hidden.pending[0], hidden.pending[1], 10, 11, 20, 21}
					copy(mirrored[start*2:end*2], deviceView[start*2:end*2])
					return nil
				}
				input.ReadDeviceLastRow = func(out []float32) error {
					copy(out, []float32{30, 31})
					return nil
				}
			}
			result, err := Synchronize(input)
			if err != nil {
				t.Fatalf("Synchronize() error = %v, want nil", err)
			}
			if !slices.Equal(mirrored, tt.wantHidden) {
				t.Errorf("mirrored hidden rows = %v, want %v", mirrored, tt.wantHidden)
			}
			if want := []float32{30, 31}; !slices.Equal(result.PendingHidden, want) {
				t.Errorf("PendingHidden = %v, want %v", result.PendingHidden, want)
			}
			if result.Position != tt.nextPosition {
				t.Errorf("Position = %d, want %d", result.Position, tt.nextPosition)
			}
		})
	}
}

func TestSynchronizeResetSlot(t *testing.T) {
	stale := []float32{91, 92}
	rows := []float32{11, 12, 21, 22}
	result, err := Synchronize(SyncInput{
		RowCount: 2, EmbeddingSize: 2, ChunkSize: 1,
		PendingHidden: stale[:0], HiddenRows: rows,
		DecodeMirror: func() error { return nil },
		StageMirror: func(start, end int, hidden ShiftedRows, _ bool) error {
			want := [][]float32{{0, 0}, {11, 12}}
			if got := hidden.At(start); !slices.Equal(got, want[start]) {
				t.Errorf("row %d: got %v, want %v", start, got, want[start])
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	clear(rows)
	if !slices.Equal(result.PendingHidden, []float32{21, 22}) {
		t.Errorf("pending: got %v, want [21 22]", result.PendingHidden)
	}
}
