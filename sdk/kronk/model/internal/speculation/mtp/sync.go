package mtp

import (
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// SyncInput describes a completed target contribution. The host retains its
// token/embedding rows and explicit positions; MTP owns the hidden-state shift.
// NextPosition is the logical continuation position, not an embedding-row count.
// The host's rows and HiddenRows must remain valid until Synchronize returns.
type SyncInput struct {
	RowCount      int
	HiddenRows    []float32
	PendingHidden []float32
	NextPosition  llama.Pos
	EmbeddingSize int
	ChunkSize     int
	SharedKV      bool
	// ReadDeviceLastRow selects device replay. Only the final target row
	// needs to survive in host memory for continuation and checkpoints.
	ReadDeviceLastRow func(out []float32) error
	// StageMirror appends [start,end) with sequence-local shifted states.
	// The first contribution clears the native batch before appending.
	StageMirror  func(start, end int, hidden ShiftedRows, first bool) error
	DecodeMirror func() error
}

// ShiftedRows borrows the pending row and, for host replay, dense target rows.
type ShiftedRows struct {
	pending []float32
	rows    []float32
}

// At returns the read-only hidden input for a token indexed across all chunks.
func (s ShiftedRows) At(i int) []float32 {
	if i == 0 {
		return s.pending
	}
	width := len(s.pending)
	return s.rows[(i-1)*width : i*width]
}

// SyncResult contains MTP state after target synchronization.
type SyncResult struct {
	PendingHidden      []float32
	Position           llama.Pos
	Active             bool
	BatchedMirrorRows  int
	MirrorDecodesSaved int
}

// Synchronize advances the MTP view after target decoding.
func Synchronize(input SyncInput) (SyncResult, error) {
	nRows := input.RowCount
	if nRows == 0 {
		return SyncResult{}, nil
	}
	hidden, err := input.shiftedRows()
	if err != nil {
		return SyncResult{}, err
	}
	if !input.SharedKV {
		for start := 0; start < nRows; start += input.ChunkSize {
			end := min(start+input.ChunkSize, nRows)
			if err := input.StageMirror(start, end, hidden, true); err != nil {
				return SyncResult{}, err
			}
			if err := input.DecodeMirror(); err != nil {
				return SyncResult{}, err
			}
		}
	}
	return input.continuation(hidden.pending)
}

func (input SyncInput) shiftedRows() (ShiftedRows, error) {
	nRows := input.RowCount
	// Shared-KV verification supplies just the pending row. Prefill may
	// instead supply the complete dense view of the target contribution.
	compact := input.SharedKV && len(input.HiddenRows) == input.EmbeddingSize
	if nRows < 0 || input.EmbeddingSize <= 0 || (input.ReadDeviceLastRow == nil && !compact && len(input.HiddenRows) != nRows*input.EmbeddingSize) {
		return ShiftedRows{}, fmt.Errorf("synchronizing MTP: got %d hidden values for %d rows with embedding size %d", len(input.HiddenRows), nRows, input.EmbeddingSize)
	}
	if !input.SharedKV && input.ChunkSize <= 0 {
		return ShiftedRows{}, fmt.Errorf("synchronizing MTP: invalid chunk size %d", input.ChunkSize)
	}

	pending := input.PendingHidden
	if cap(pending) < input.EmbeddingSize {
		pending = make([]float32, input.EmbeddingSize)
	} else if len(pending) != input.EmbeddingSize {
		// A reset slot retains capacity but has no preceding target row.
		pending = pending[:input.EmbeddingSize]
		clear(pending)
	}

	return ShiftedRows{pending: pending, rows: input.HiddenRows}, nil
}

func (input SyncInput) continuation(pending []float32) (SyncResult, error) {
	if input.ReadDeviceLastRow != nil {
		if err := input.ReadDeviceLastRow(pending); err != nil {
			return SyncResult{}, err
		}
	} else {
		copy(pending, input.HiddenRows[len(input.HiddenRows)-input.EmbeddingSize:])
	}

	return SyncResult{PendingHidden: pending, Position: input.NextPosition, Active: true}, nil
}
