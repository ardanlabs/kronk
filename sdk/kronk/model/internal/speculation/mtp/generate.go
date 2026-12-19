package mtp

import (
	"errors"
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// DraftInput supplies one generating slot's first token and proposal budget.
type DraftInput struct {
	Token      llama.Token
	Position   llama.Pos
	Hidden     []float32
	SeqIDs     []llama.SeqId
	Count      int
	Candidates []llama.Token
	Done       <-chan struct{}
}

// DraftBatch binds one native context to the current target batch. Add copies
// the borrowed hidden row before another output read can invalidate it.
type DraftBatch struct {
	TargetSpace   int
	FixedPosition bool
	Clear         func() error
	Add           func(llama.Token, llama.Pos, []llama.SeqId, []float32) error
	Decode        func() error
	Sample        func(int32) llama.Token
	NextHidden    func(int32) []float32
	IsEOG         func(llama.Token) bool
}

// DraftResult contains a single slot's proposals and tentative KV position.
type DraftResult struct {
	Candidates    []llama.Token
	Position      llama.Pos
	BatchedTokens int
	DecodesSaved  int
}

type draft struct {
	input  DraftInput
	result DraftResult
	row    int32
	err    error
}

// Prepare reserves a target base row for every ready slot, including ordinary
// generation. Only the remaining rows can be spent on speculative tokens.
func (c *Controller) Prepare() {
	clear(c.drafts)
	ready := 0
	hasDraft := false
	for slot := range c.drafts {
		if !c.host.SlotActive(slot) {
			continue
		}
		input, ok := c.host.MTPDraftInput(slot)
		if !ok {
			continue
		}
		ready++
		if input.Count == 0 || len(input.Hidden) == 0 {
			continue
		}
		hasDraft = true
		d := &c.drafts[slot]
		d.input = input
		d.result = DraftResult{Candidates: input.Candidates[:0], Position: input.Position}
	}
	if !hasDraft {
		return
	}
	batch := c.host.MTPDraftBatch()
	space := batch.TargetSpace - ready
	for space > 0 {
		if !c.stageDepth(batch, space) {
			return
		}
		if err := batch.Decode(); err != nil {
			c.disableDepth(fmt.Errorf("decoding MTP draft batch of %d rows: %w", len(c.active), err))
			return
		}
		c.sampleDepth(batch)
		space -= len(c.active)
	}
}

// stageDepth adds at most one row per sequence. A staging error leaves all
// other slots' previously decoded prefixes available for verification.
func (c *Controller) stageDepth(batch DraftBatch, space int) bool {
	c.active = c.active[:0]
	for slot := range c.drafts {
		d := &c.drafts[slot]
		if len(d.result.Candidates) >= d.input.Count {
			continue
		}
		// The engine releases canceled sequences before staging target rows.
		select {
		case <-d.input.Done:
			continue
		default:
		}
		hidden := d.input.Hidden
		if len(d.result.Candidates) > 0 {
			// Read the previous row, not the new compacted index.
			hidden = batch.NextHidden(d.row)
			if len(hidden) == 0 {
				d.input.Count = 0
				continue
			}
		}
		if len(c.active) == 0 {
			if err := batch.Clear(); err != nil {
				d.err = fmt.Errorf("clearing MTP draft batch: %w", err)
				d.result = DraftResult{}
				return false
			}
		}
		if err := batch.Add(d.input.Token, d.result.Position, d.input.SeqIDs, hidden); err != nil {
			d.err = fmt.Errorf("adding MTP draft slot %d at position %d: %w", slot, d.result.Position, err)
			d.result = DraftResult{}
			return false
		}
		c.active = append(c.active, slot)
		if len(c.active) == space {
			break
		}
	}
	return len(c.active) > 0
}

// A failed submission may have advanced any participating sequence. Discard
// their entire prefixes, never a finished peer's.
func (c *Controller) disableDepth(err error) {
	for _, slot := range c.active {
		d := &c.drafts[slot]
		d.result = DraftResult{}
		if cleanup := c.host.DisableMTP(slot, "draft-decode-error", "draft", 0, err); cleanup != nil {
			d.err = fmt.Errorf("disabling MTP after draft failure: %w", errors.Join(err, cleanup))
		}
	}
}

func (c *Controller) sampleDepth(batch DraftBatch) {
	for row, slot := range c.active {
		d := &c.drafts[slot]
		d.row = int32(row)
		token := batch.Sample(d.row)
		d.result.Candidates = append(d.result.Candidates, token)
		if !batch.FixedPosition {
			d.result.Position++
		}
		if len(c.active) > 1 {
			d.result.BatchedTokens++
			// Charge the submission to its first row so saved calls sum across slots.
			if row > 0 {
				d.result.DecodesSaved++
			}
		}
		if batch.IsEOG(token) {
			d.input.Count = 0
		}
		d.input.Token = token
	}
}
