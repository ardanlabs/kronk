package dflash2

import (
	"errors"
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// Resources owns the companion model, independent context/KV, injection batch,
// and copied target features. CtxOther borrows target tensors, not target KV.
// Exported handles are borrowed views; Free is their only cleanup owner.
type Resources struct {
	Model     llama.Model
	Context   llama.Context
	Memory    llama.Memory
	target    llama.Context
	batch     llama.BatchExt
	layers    []int32
	width     int
	chunk     int
	features  []float32
	rows      int
	sequences []sequence
	mask      llama.Token
	proposals int
	topK      int
}

type sequence struct {
	next     llama.Pos
	disabled bool
}

// NextPosition returns the first accepted position not yet injected.
func (r *Resources) NextPosition(seq llama.SeqId) llama.Pos {
	return r.sequences[seq].next
}

// CheckpointReady certifies accepted host and independent native coverage at
// position. DFlash2 needs no auxiliary vector alongside the serialized KV.
func (r *Resources) CheckpointReady(seq llama.SeqId, position llama.Pos) bool {
	if seq < 0 || int(seq) >= len(r.sequences) || position <= 0 {
		return false
	}
	s := &r.sequences[seq]
	if s.disabled || s.next != position {
		return false
	}
	last, err := llama.MemorySeqPosMax(r.Memory, seq)
	return err == nil && last == position-1
}

// RestoreCheckpoint adopts restored independent KV only at the exact accepted
// boundary. No disabled flag or coverage from the prior occupant survives.
func (r *Resources) RestoreCheckpoint(seq llama.SeqId, position llama.Pos) bool {
	if seq < 0 || int(seq) >= len(r.sequences) || position <= 0 {
		return false
	}
	last, err := llama.MemorySeqPosMax(r.Memory, seq)
	if err != nil || last != position-1 {
		return false
	}
	r.sequences[seq] = sequence{next: position}
	return true
}

// ClearCheckpoint invalidates host coverage after independent native memory
// has been removed. Other sequences and borrowed target resources are untouched.
func (r *Resources) ClearCheckpoint(seq llama.SeqId) {
	r.sequences[seq] = sequence{}
}

// Reset removes only this sequence's independent KV and accepted coverage.
// A failed removal leaves the sequence disabled until a successful reset.
func (r *Resources) Reset(seq llama.SeqId) error {
	if seq < 0 || int(seq) >= len(r.sequences) {
		return fmt.Errorf("DFlash2 reset: invalid sequence %d", seq)
	}
	r.sequences[seq].disabled = true
	removed, err := llama.MemorySeqRm(r.Memory, seq, -1, -1)
	if err != nil {
		return fmt.Errorf("DFlash2 reset sequence %d: %w", seq, err)
	}
	if !removed {
		return fmt.Errorf("DFlash2 reset sequence %d: native memory removal failed", seq)
	}
	r.ClearCheckpoint(seq)
	return nil
}

// Free unregisters extraction before releasing sidecar resources. It is safe
// after partial initialization and never frees the borrowed target handles.
func (r *Resources) Free() error {
	var errs []error
	if r.target != 0 && len(r.layers) > 0 {
		errs = append(errs, llama.Synchronize(r.target))
		for _, layer := range r.layers {
			errs = append(errs, llama.SetEmbeddingsLayerInp(r.target, uint32(layer), false))
		}
	}
	if r.Context != 0 {
		errs = append(errs, llama.Synchronize(r.Context))
	}
	if r.batch != 0 {
		errs = append(errs, llama.BatchExtFree(r.batch))
	}
	if r.Context != 0 {
		errs = append(errs, llama.Free(r.Context))
	}
	if r.Model != 0 {
		errs = append(errs, llama.ModelFree(r.Model))
	}
	*r = Resources{}
	return errors.Join(errs...)
}

// FeatureRow maps an actual target batch row to an accepted sequence position.
type FeatureRow struct {
	Row      int
	Sequence llama.SeqId
	Position llama.Pos
}

// Capture copies all extraction layers in metadata order. The caller keeps the
// target decode lock until these borrowed native rows have been copied.
func (r *Resources) Capture(rows int) error {
	r.rows = 0
	if rows <= 0 || r.width <= 0 || len(r.layers) == 0 || rows > len(r.features)/len(r.layers)/r.width {
		return fmt.Errorf("DFlash2 capture: invalid target row count %d", rows)
	}
	if err := llama.Synchronize(r.target); err != nil {
		return fmt.Errorf("DFlash2 synchronize target: %w", err)
	}
	for k, layer := range r.layers {
		values, err := llama.GetEmbeddingsLayerInp(r.target, uint32(layer), rows, r.width)
		if err != nil {
			return fmt.Errorf("DFlash2 capture layer %d: %w", layer, err)
		}
		for row := range rows {
			copy(r.features[(row*len(r.layers)+k)*r.width:], values[row*r.width:(row+1)*r.width])
		}
	}
	r.rows = rows
	return nil
}

// Synchronize injects copied accepted rows at their actual sequence positions.
// Missing prefixes are errors, not permission to inject a suffix as a prefix.
// No Markov output or algorithm-state vector is retained by DFlash2.
func (r *Resources) Synchronize(rows []FeatureRow) (err error) {
	if len(rows) == 0 {
		return nil
	}
	seq := rows[0].Sequence
	if seq < 0 || int(seq) >= len(r.sequences) {
		return fmt.Errorf("DFlash2 sync: invalid sequence %d", seq)
	}
	s := &r.sequences[seq]
	defer func() {
		if err != nil {
			s.disabled = true
		}
	}()
	if s.disabled {
		return fmt.Errorf("DFlash2 sync: sequence %d requires reset", seq)
	}
	for i, row := range rows {
		if row.Sequence != seq || row.Row < 0 || row.Row >= r.rows || row.Position != s.next+llama.Pos(i) {
			return fmt.Errorf("DFlash2 sync: row %d sequence %d position %d does not extend sequence %d at %d", row.Row, row.Sequence, row.Position, seq, s.next+llama.Pos(i))
		}
	}
	width := len(r.layers) * r.width
	for start := 0; start < len(rows); start += r.chunk {
		chunk := rows[start:min(start+r.chunk, len(rows))]
		if err := llama.BatchExtClear(r.batch); err != nil {
			return fmt.Errorf("DFlash2 injection batch: %w", err)
		}
		for _, row := range chunk {
			values := r.features[row.Row*width : (row.Row+1)*width]
			idx, err := llama.BatchExtAddEmbd(r.batch, seq, values, width)
			if err != nil {
				return fmt.Errorf("DFlash2 feature row %d: %w", row.Row, err)
			}
			if err := llama.BatchExtSetPos(r.batch, idx, row.Position, row.Position, row.Position, 0); err != nil {
				return fmt.Errorf("DFlash2 feature position %d: %w", row.Position, err)
			}
		}
		code, err := llama.Process(r.Context, llama.ProcessTypeDecode, r.batch)
		if err != nil {
			return fmt.Errorf("DFlash2 injection decode: %w", err)
		}
		if code != 0 {
			return fmt.Errorf("DFlash2 injection decode returned %d", code)
		}
		if err := llama.Synchronize(r.Context); err != nil {
			return fmt.Errorf("DFlash2 synchronize injection: %w", err)
		}
		s.next = chunk[len(chunk)-1].Position + 1
	}
	return nil
}
