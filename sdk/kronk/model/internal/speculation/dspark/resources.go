package dspark

import (
	"errors"
	"fmt"
	"math"

	yzmaspec "github.com/hybridgroup/yzma/exp/speculative"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Resources owns the sidecar model, independent context/KV, injection batch,
// feature handoff, and position-tagged Markov states. Target handles and
// the embedding/output tensors linked through CtxOther are borrowed. Exported
// native handles are borrowed views; Free is their only cleanup owner.
type Resources struct {
	Model       llama.Model
	Context     llama.Context
	Memory      llama.Memory
	target      llama.Context
	targetBatch int
	deviceRows  bool
	batch       llama.BatchExt
	layers      []int32
	width       int
	nBatch      int
	nUBatch     int
	nCtxSeq     int
	vocab       llama.Vocab
	nVocab      int32
	features    []float32
	rows        int
	sequences   []sequence
	blockState  []float32
	seen        []uint64
	mask        llama.Token
	proposals   int
}

type sequence struct {
	next     llama.Pos
	state    []float32
	proposal Proposal
	disabled bool
}

func newSequence(width int) sequence {
	return sequence{state: make([]float32, width)}
}

func (s *sequence) reset() {
	s.next = 0
	s.disabled = false
	clear(s.state)
}

func (s *sequence) store(pos llama.Pos, state []float32) {
	copy(s.state, state)
	s.next = pos + 1
}

// NextPosition returns the first position not yet injected for a sequence.
func (r *Resources) NextPosition(seq llama.SeqId) llama.Pos {
	return r.sequences[seq].next
}

// CheckpointState returns the borrowed Markov vector paired with the exact
// accepted prefix. It is valid until the next update or reset of this sequence.
func (r *Resources) CheckpointState(seq llama.SeqId, position llama.Pos) []float32 {
	s := &r.sequences[seq]
	if s.disabled || position <= 0 || s.next != position {
		return nil
	}
	return s.state
}

// CanResume requires both the Markov vector and native KV at the exact
// accepted boundary. Neither one alone can reconstruct the other.
func (r *Resources) CanResume(seq llama.SeqId, position llama.Pos) bool {
	if len(r.CheckpointState(seq, position)) == 0 {
		return false
	}
	last, err := llama.MemorySeqPosMax(r.Memory, seq)
	return err == nil && last == position-1
}

// RestoreCheckpoint restores the Markov vector only when the independent native
// KV ends at the same accepted boundary.
func (r *Resources) RestoreCheckpoint(seq llama.SeqId, position llama.Pos, state []float32) bool {
	if position <= 0 || len(state) != r.width {
		return false
	}
	for _, value := range state {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
	}
	last, err := llama.MemorySeqPosMax(r.Memory, seq)
	if err != nil || last != position-1 {
		return false
	}
	s := &r.sequences[seq]
	s.store(position-1, state)
	s.disabled = false
	return true
}

// ClearCheckpoint invalidates the host state for a sequence whose native memory
// has already been removed. It does not touch other sequences or target memory.
func (r *Resources) ClearCheckpoint(seq llama.SeqId) {
	r.sequences[seq].reset()
}

// Reset removes only the selected sidecar sequence and invalidates its Markov
// states. It never clears shared target tensors or target KV.
func (r *Resources) Reset(seq llama.SeqId) error {
	removed, err := llama.MemorySeqRm(r.Memory, seq, -1, -1)
	if err != nil {
		return fmt.Errorf("DSpark reset sequence %d: %w", seq, err)
	}
	if !removed {
		return fmt.Errorf("DSpark reset sequence %d: native memory removal failed", seq)
	}
	r.ClearCheckpoint(seq)
	return nil
}

// Free drains the reader before detaching the target's borrowed feature buffer.
// It is safe after a partial load and never frees the borrowed target.
func (r *Resources) Free() error {
	var errs []error
	if r.deviceRows {
		errs = append(errs, llama.Synchronize(r.Context))
	}
	if r.target != 0 {
		errs = append(errs, llama.Synchronize(r.target))
		if r.deviceRows {
			llama.SetEmbeddingsLayerInpDev(r.target, false)
		}
		for _, layer := range r.layers {
			errs = append(errs, llama.SetEmbeddingsLayerInp(r.target, uint32(layer), false))
		}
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

// FeatureRow maps one actual target batch row to an accepted sequence position.
// Interleaved sequences need not occupy contiguous ranges in the target batch.
type FeatureRow struct {
	Row      int
	Sequence llama.SeqId
	Position llama.Pos
}

// DeviceRows reports whether injection borrows the target's native rows.
func (r *Resources) DeviceRows() bool { return r.deviceRows }

// Capture borrows device rows or copies host layers in metadata order. The
// caller synchronizes the target first and consumes all borrowed rows before
// submitting another target decode, including recovery of a rejected suffix.
func (r *Resources) Capture(rows int) error {
	r.rows = 0
	if rows <= 0 || rows > r.targetBatch {
		return fmt.Errorf("DSpark capture: invalid target row count %d", rows)
	}
	if r.deviceRows {
		r.rows = rows
		return nil
	}
	for k, layer := range r.layers {
		values, err := llama.GetEmbeddingsLayerInp(r.target, uint32(layer), rows, r.width)
		if err != nil {
			return fmt.Errorf("DSpark capture layer %d: %w", layer, err)
		}
		if len(values) != rows*r.width {
			return fmt.Errorf("DSpark capture layer %d: missing %d rows", layer, rows)
		}
		copyLayer(r.features, values, rows, r.width, len(r.layers), k)
	}
	r.rows = rows
	return nil
}

func copyLayer(out, values []float32, rows, width, layers, layer int) {
	for row := range rows {
		copy(out[(row*layers+layer)*width:], values[row*width:(row+1)*width])
	}
}

func (r *Resources) validateRows(seq llama.SeqId, rows []FeatureRow) error {
	if seq < 0 || int(seq) >= len(r.sequences) {
		return fmt.Errorf("DSpark sync: invalid sequence %d", seq)
	}
	s := &r.sequences[seq]
	for i, row := range rows {
		if row.Sequence != seq || row.Row < 0 || row.Row >= r.rows || row.Position != s.next+llama.Pos(i) {
			return fmt.Errorf("DSpark sync: row %d sequence %d position %d does not extend sequence %d at %d", row.Row, row.Sequence, row.Position, seq, s.next+llama.Pos(i))
		}
	}
	return nil
}

// inject stages each sequence contiguously so native sequence splitting
// preserves the order of dense NextN rows, even for unequal prefixes.
func (r *Resources) inject(group []SequenceInput) ([]float32, error) {
	if err := llama.BatchExtClear(r.batch); err != nil {
		return nil, fmt.Errorf("DSpark injection batch: %w", err)
	}
	width := len(r.layers) * r.width
	var count int
	for _, input := range group {
		seq := input.Sequence
		count += len(input.Rows)
		for _, row := range input.Rows {
			var idx int32
			var err error
			if r.deviceRows {
				idx, err = llama.BatchExtAddEmbdRow(r.batch, seq, int32(row.Row))
			} else {
				values := r.features[row.Row*width : (row.Row+1)*width]
				idx, err = llama.BatchExtAddEmbd(r.batch, seq, values, width)
			}
			if err != nil {
				return nil, fmt.Errorf("DSpark feature row %d: %w", row.Row, err)
			}
			if err := llama.BatchExtSetPos(r.batch, idx, row.Position, row.Position, row.Position, 0); err != nil {
				return nil, fmt.Errorf("DSpark feature position %d: %w", row.Position, err)
			}
		}
	}
	return r.decode("injection", count)
}

// decode drains even a failed submission before the caller can release target
// rows or remove provisional KV. NextN rows are borrowed until the next decode
// or synchronization on this context.
func (r *Resources) decode(phase string, count int) ([]float32, error) {
	code, err := llama.Process(r.Context, llama.ProcessTypeDecode, r.batch)
	syncErr := llama.Synchronize(r.Context)
	if err != nil {
		return nil, fmt.Errorf("DSpark %s decode: %w", phase, errors.Join(err, syncErr))
	}
	if code != 0 {
		return nil, errors.Join(fmt.Errorf("DSpark %s decode returned %d", phase, code), syncErr)
	}
	if syncErr != nil {
		return nil, fmt.Errorf("DSpark %s synchronize: %w", phase, syncErr)
	}
	states := yzmaspec.GetEmbeddingsNextN(r.Context, count, r.width)
	if len(states) != count*r.width {
		return nil, fmt.Errorf("DSpark %s: missing NextN rows (expected %d)", phase, count)
	}
	return states, nil
}
