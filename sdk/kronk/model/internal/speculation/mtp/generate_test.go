package mtp

import (
	"errors"
	"slices"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

type draftHost struct {
	Host
	inputs     []DraftInput
	batch      DraftBatch
	disabled   []int
	cleanupErr error
}

func (h *draftHost) SlotCount() int                            { return len(h.inputs) }
func (*draftHost) SlotActive(int) bool                         { return true }
func (h *draftHost) MTPDraftInput(slot int) (DraftInput, bool) { return h.inputs[slot], true }
func (h *draftHost) MTPDraftBatch() DraftBatch                 { return h.batch }
func (*draftHost) CommitMTPDraft(int, DraftResult)             {}
func (h *draftHost) DisableMTP(slot int, _, _ string, _ int, _ error) error {
	h.disabled = append(h.disabled, slot)
	return h.cleanupErr
}

func TestDraftDepths(t *testing.T) {
	for _, tt := range []struct {
		name      string
		fixed     bool
		positions []llama.Pos
		past      llama.Pos
	}{
		{"own KV", false, []llama.Pos{4, 7, 8, 9}, 10},
		{"shared KV", true, []llama.Pos{4, 7, 7, 7}, 7},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := draftHost{inputs: []DraftInput{
				{Token: 10, Position: 4, Hidden: []float32{10}, SeqIDs: []llama.SeqId{6}, Count: 3},
				{}, // Ordinary generation still needs one target row.
				{Token: 20, Position: 7, Hidden: []float32{20}, SeqIDs: []llama.SeqId{3}, Count: 4},
			}}
			var positions []llama.Pos
			var widths []int
			var tokens, outputs []llama.Token
			h.batch = DraftBatch{
				TargetSpace: 7, FixedPosition: tt.fixed,
				Clear: func() error { tokens = tokens[:0]; return nil },
				Add: func(token llama.Token, pos llama.Pos, ids []llama.SeqId, hidden []float32) error {
					wantID := llama.SeqId(3)
					if token == 10 {
						wantID = 6
					}
					if ids[0] != wantID || hidden[0] != float32(token) {
						t.Fatalf("token %d: got sequence %v hidden %v, want %d and %d", token, ids, hidden, wantID, token)
					}
					positions = append(positions, pos)
					tokens = append(tokens, token)
					return nil
				},
				Decode: func() error {
					widths = append(widths, len(tokens))
					outputs = append(outputs[:0], tokens...)
					return nil
				},
				Sample:     func(row int32) llama.Token { return outputs[row] + 1 },
				NextHidden: func(row int32) []float32 { return []float32{float32(outputs[row] + 1)} },
				IsEOG:      func(token llama.Token) bool { return token == 11 },
			}
			c := New(&h)
			c.Prepare()
			if !slices.Equal(widths, []int{2, 1, 1}) || !slices.Equal(positions, tt.positions) {
				t.Fatalf("widths/positions: got %v/%v, want [2 1 1]/%v", widths, positions, tt.positions)
			}
			first, last := c.drafts[0].result, c.drafts[2].result
			if !slices.Equal(first.Candidates, []llama.Token{11}) || !slices.Equal(last.Candidates, []llama.Token{21, 22, 23}) || last.Position != tt.past {
				t.Errorf("got %+v and %+v, want [11] and [21 22 23] ending at %d", first, last, tt.past)
			}
			if first.BatchedTokens != 1 || last.BatchedTokens != 1 || first.DecodesSaved+last.DecodesSaved != 1 {
				t.Errorf("got %+v and %+v, want two batched tokens and one saved decode", first, last)
			}
			h.batch.TargetSpace = 3
			c.Prepare()
			if len(widths) != 3 || len(c.drafts[2].result.Candidates) != 0 {
				t.Error("reused proposals or submitted a draft without target space")
			}
		})
	}
}

func TestDraftFailureAfterPeerStops(t *testing.T) {
	done := make(chan struct{})
	failure := errors.New("decode failed")
	h := draftHost{cleanupErr: errors.New("cleanup failed"), inputs: []DraftInput{
		{Count: 1, Hidden: []float32{1}},
		{Count: 3, Hidden: []float32{2}, Done: done},
		{Count: 3, Hidden: []float32{3}},
		{Count: 2, Hidden: []float32{4}},
	}}
	depth := 0
	h.batch = DraftBatch{
		TargetSpace: 16,
		Clear:       func() error { return nil },
		Add:         func(llama.Token, llama.Pos, []llama.SeqId, []float32) error { return nil },
		Decode: func() error {
			depth++
			if depth == 1 {
				close(done)
				return nil
			}
			return failure
		},
		Sample:     func(row int32) llama.Token { return 10 + llama.Token(row) },
		NextHidden: func(int32) []float32 { return []float32{1} },
		IsEOG:      func(llama.Token) bool { return false },
	}
	c := New(&h)
	c.Prepare()
	if !slices.Equal(h.disabled, []int{2, 3}) {
		t.Fatalf("disabled slots: got %v, want [2 3]", h.disabled)
	}
	for _, slot := range h.disabled {
		got, err := c.PlanGeneration(slot)
		if len(got.Candidates) != 0 || !errors.Is(err, failure) || !errors.Is(err, h.cleanupErr) {
			t.Errorf("slot %d: got %+v, %v, want no prefix and both errors", slot, got, err)
		}
	}
	got, err := c.PlanGeneration(0)
	if err != nil || !slices.Equal(got.Candidates, []llama.Token{10}) {
		t.Errorf("completed peer: got %+v, %v, want [10]", got, err)
	}
}
