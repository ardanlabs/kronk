package model

import (
	"context"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.opentelemetry.io/otel/trace"
)

func TestTextPrefillHandsOffRemainingBudgetInRotation(t *testing.T) {
	cfg := Config{nBatch: 10, PtrPrefillBatchSize: new(8), PtrPrefillBatchSizeWhileGenerating: new(5)}
	e := batchEngine{model: &Model{cfg: cfg}, batch: &extendedBatch{capacity: 10}, prefillNext: 3}
	e.speculation = speculation.NewDisabled(&e)
	for i, tokens := range [][]llama.Token{{11, 12}, nil, {21, 22, 23, 24}, {31}} {
		e.slots = append(e.slots, &slot{
			id: i, active: true, job: &chatJob{ctx: t.Context()}, span: trace.SpanFromContext(t.Context()),
			seqIDs: []llama.SeqId{llama.SeqId(i)}, prefillTokens: tokens, prefillDone: i == 1, iBatch: -1,
		})
	}
	if _, err := e.batch.addToken(99, 7, []llama.SeqId{1}, extendedBatchOutputLogits); err != nil {
		t.Fatal(err)
	}

	var p batchPrefill
	e.stageTextPrefill(&p, false)
	if e.batch.len() != 6 || e.prefillNext != 3 || e.slots[3].nPast != 0 || e.slots[2].nPrefilled != 0 {
		t.Fatalf("expected one generation row and five staged text rows without committed progress, got %d rows, cursor %d", e.batch.len(), e.prefillNext)
	}
	e.commitBatch(t.Context(), &p, time.Now())
	if e.slots[3].iBatch != 1 || e.slots[0].iBatch != 3 || e.slots[2].iBatch != -1 || e.slots[2].nPrefilled != 2 || e.prefillNext != 2 {
		t.Fatalf("logits rows: got %d/%d/%d, want 1/3/-1; slot 2 progress %d, cursor %d, want 2 and 2", e.slots[3].iBatch, e.slots[0].iBatch, e.slots[2].iBatch, e.slots[2].nPrefilled, e.prefillNext)
	}

	e.batch.clear()
	p = batchPrefill{}
	e.stageTextPrefill(&p, false)
	e.commitBatch(t.Context(), &p, time.Now())
	if e.batch.len() != 2 || e.slots[2].nPast != 4 || e.slots[2].iBatch != 1 || e.prefillNext != 3 {
		t.Fatalf("expected slot 2 to finish once and rotate to 3, got %d rows, cursor %d", e.batch.len(), e.prefillNext)
	}
}

func TestNextPrefillSlotStartsAtCursorAndSkipsIneligibleSlots(t *testing.T) {
	e := batchEngine{
		prefillNext: 2,
		slots: []*slot{
			{id: 0, active: true, prefillTokens: []llama.Token{1}},
			{id: 1, active: false, prefillTokens: []llama.Token{1}},
			{id: 2, active: true},
			{id: 3, active: true, prefillTokens: []llama.Token{1}},
		},
	}

	s, idx := e.nextPrefillSlot()
	if s == nil {
		t.Fatal("nextPrefillSlot() slot = nil, want slot 3")
	}
	if idx != 3 || s.id != 3 {
		t.Errorf("nextPrefillSlot() = slot %d at %d, want slot 3 at 3", s.id, idx)
	}

	e.prefillNext = 0
	s, idx = e.nextPrefillSlot()
	if s == nil {
		t.Fatal("nextPrefillSlot() after wrap slot = nil, want slot 0")
	}
	if idx != 0 || s.id != 0 {
		t.Errorf("nextPrefillSlot() after wrap = slot %d at %d, want slot 0 at 0", s.id, idx)
	}
}

func TestNextPrefillSlotReturnsNone(t *testing.T) {
	e := batchEngine{slots: []*slot{{active: true}, {active: false, prefillTokens: []llama.Token{1}}}}

	s, idx := e.nextPrefillSlot()
	if s != nil || idx != -1 {
		t.Errorf("nextPrefillSlot() = (%v, %d), want (nil, -1)", s, idx)
	}
}

func TestPrefillSlotIDsReturnsEveryEligibleSlot(t *testing.T) {
	e := batchEngine{slots: []*slot{
		{id: 0, active: true, prefillTokens: []llama.Token{1}},
		{id: 1, active: true},
		{id: 2, active: false, prefillTokens: []llama.Token{1}},
		{id: 3, active: true, prefillTokens: []llama.Token{1}},
	}}

	got := e.prefillSlotIDs()
	if len(got) != 2 || got[0] != 0 || got[1] != 3 {
		t.Errorf("prefillSlotIDs() = %v, want [0 3]", got)
	}
}

func TestPrefillContributionSizeUsesSpaceRemainingAfterGenerationRows(t *testing.T) {
	tests := []struct {
		name               string
		remaining          int
		availableAfterRows int
		chunkLimit         int
		want               int
	}{
		{"non-MTP padded tray", 4096, 2050 - 1, 2048, 2048},
		{"MTP padded tray", 4096, 2056 - 4, 2048, 2048},
		{"explicit tray reduces prefill", 4096, 2048 - 4, 2048, 2044},
		{"remaining prompt limits prefill", 512, 2056 - 4, 2048, 512},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := prefillContributionSize(tt.remaining, tt.availableAfterRows, tt.chunkLimit)
			if got != tt.want {
				t.Errorf("prefill contribution: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestPrefillChunksWhilePeerGenerates(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tt := range []struct {
		name  string
		limit *int
		peer  *slot
		want  int
	}{
		{"single slot", new(2), nil, 5},
		{"peer prefilling", new(2), &slot{active: true, job: &chatJob{ctx: t.Context()}}, 5},
		{"peer generating", new(2), &slot{active: true, prefillDone: true, job: &chatJob{ctx: t.Context()}}, 2},
		{"peer finished", new(2), &slot{prefillDone: true}, 5},
		{"peer cancelled", new(2), &slot{active: true, prefillDone: true, job: &chatJob{ctx: cancelled}}, 5},
		{"unset follows prefill", nil, &slot{active: true, prefillDone: true, job: &chatJob{ctx: t.Context()}}, 5},
		{"cannot exceed prefill", new(9), &slot{active: true, prefillDone: true, job: &chatJob{ctx: t.Context()}}, 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := &slot{active: true, seqIDs: []llama.SeqId{0}, job: &chatJob{ctx: t.Context()}, prefillTokens: []llama.Token{11, 22, 33, 44, 55, 66}}
			cfg := NewConfig(WithPrefillBatchSize(5))
			cfg.PtrPrefillBatchSizeWhileGenerating = tt.limit
			cfg = adjustConfig(cfg, 0, false)
			e := batchEngine{model: &Model{cfg: cfg}, batch: &extendedBatch{capacity: 10}, slots: []*slot{s}, shutdownCh: make(chan struct{})}
			if tt.peer != nil {
				e.slots = append(e.slots, tt.peer)
			}
			e.speculation = speculation.NewDisabled(&e)
			pending, ok := e.addPrefillChunk(s, e.prefillDecision(s).limit)
			if !ok {
				t.Fatal("prefill contribution was not staged")
			}
			pending.commit()
			if e.batch.len() != tt.want || s.nPrefilled != tt.want {
				t.Errorf("prefill: got rows %d, progress %d, want %d", e.batch.len(), s.nPrefilled, tt.want)
			}
		})
	}
}

func TestPrefillDecisionCountsRunnableSlots(t *testing.T) {
	job := &chatJob{ctx: t.Context()}
	e := batchEngine{
		model:           &Model{cfg: NewConfig(WithPrefillBatchSize(2048), WithPrefillBatchSizeWhileGenerating(512))},
		batchAssembling: true,
		batchReleased:   []bool{false, false, false, false, true, false},
		slots: []*slot{
			{id: 0, active: true, job: job, imcPrep: &imcPreparation{}},
			{id: 1, active: true, job: job, prefillDone: true},
			{id: 2, active: true, job: job, prefillTokens: []llama.Token{1}},
			{id: 3}, {id: 4}, {id: 5, delivery: &slotDelivery{}},
		},
	}
	d := e.prefillDecision(e.slots[0])
	want := prefillDecision{configured: 2048, limit: 512, reason: "while-generating", available: 1, generating: 1, preparing: 2}
	if d != want {
		t.Fatalf("decision: got %+v, want %+v", d, want)
	}
	d.capAt(500, "batch-capacity")
	if d.limit != 500 || d.reason != "batch-capacity" {
		t.Errorf("limited decision: got %+v, want 500 at batch capacity", d)
	}
}

func TestCachedMediaSuffixUsesLogicalPositions(t *testing.T) {
	job := &chatJob{ctx: t.Context(), imcTokenPlan: true, imcPhysicalCached: 80, tailTokens: []llama.Token{11, 22, 33}, params: Params{MaxTokens: 50}}
	s := &slot{active: true, job: job, seqIDs: []llama.SeqId{0}, nPast: 17}
	e := batchEngine{model: &Model{cfg: Config{nBatch: 4, PtrContextWindow: new(100)}, log: applog.DiscardLogger}, batch: &extendedBatch{capacity: 4}, slots: []*slot{s}}
	e.speculation = speculation.NewDisabled(&e)
	if !e.startSlotTextMRoPE(s, job, 17) || !s.useMRoPE || s.nPrompt != 83 || s.nPast != 17 || s.prefillDone {
		t.Fatalf("suffix admission: got prompt %d, past %d, done %t; want 83, 17, false", s.nPrompt, s.nPast, s.prefillDone)
	}
	chunk, ok := e.addPrefillChunk(s, 2)
	if !ok || chunk.complete || chunk.nextPast != 19 || !e.batch.outputFreeText() || e.batch.entries[0].positions[0] != 17 {
		t.Fatal("expected an output-free partial chunk starting at logical position 17")
	}
	chunk.commit()
	e.batch.clear()
	if _, err := e.batch.addToken(44, 9, []llama.SeqId{1}, extendedBatchOutputLogits); err != nil {
		t.Fatal(err)
	}
	last, ok := e.addPrefillChunk(s, 2)
	if !ok || !last.complete || last.nextPast != 20 || last.outputIndex != 1 || e.batch.entries[1].positions[0] != 19 || e.batch.entries[1].output != extendedBatchOutputLogits {
		t.Fatal("expected resumed suffix logits after the peer row at logical position 19")
	}
}

func TestAddPrefillChunkStagesOnlyFinalPromptLogits(t *testing.T) {
	s := &slot{
		id:            0,
		active:        true,
		seqIDs:        []llama.SeqId{0},
		job:           &chatJob{ctx: t.Context()},
		span:          trace.SpanFromContext(t.Context()),
		prefillTokens: []llama.Token{11, 22, 33},
		nPast:         17,
		iBatch:        -1,
	}
	e := batchEngine{
		model:      &Model{cfg: Config{nBatch: 4}},
		batch:      &extendedBatch{capacity: 4},
		slots:      []*slot{s},
		shutdownCh: make(chan struct{}),
	}
	e.speculation = speculation.NewDisabled(&e)

	pending, ok := e.addPrefillChunk(s, 2)
	if !ok {
		t.Fatal("first addPrefillChunk returned false")
	}
	if e.batch.len() != 2 || s.nPrefilled != 0 || s.nPast != 17 || s.iBatch != -1 || len(s.prefillTokens) != 3 {
		t.Fatalf("staged prefill = rows %d, prefilled %d, past %d, index %d; want 2, 0, 17, -1",
			e.batch.len(), s.nPrefilled, s.nPast, s.iBatch)
	}
	for i, entry := range e.batch.entries {
		if entry.output != extendedBatchOutputNone {
			t.Fatalf("partial prefill entry %d output = %d, want none", i, entry.output.value)
		}
		if entry.positions[0] != llama.Pos(17+i) {
			t.Fatalf("partial prefill entry %d position = %d, want %d", i, entry.positions[0], 17+i)
		}
	}
	pending.commit()
	if s.nPrefilled != 2 || s.nPast != 19 || s.iBatch != -1 || len(s.prefillTokens) != 3 {
		t.Fatalf("committed partial prefill = prefilled %d, past %d, index %d, tokens %v; want 2, 19, -1, [11 22 33]",
			s.nPrefilled, s.nPast, s.iBatch, s.prefillTokens)
	}

	e.batch.clear()
	// Another slot's generation row precedes the final prefill row.
	if _, err := e.batch.addToken(44, 9, []llama.SeqId{1}, extendedBatchOutputLogits); err != nil {
		t.Fatal(err)
	}
	pending, ok = e.addPrefillChunk(s, 2)
	if !ok {
		t.Fatal("final addPrefillChunk returned false")
	}
	if e.batch.outputFreeText() || !pending.complete || pending.outputIndex != 1 || pending.nextPast != 20 {
		t.Fatalf("mixed tray pending progress = complete %t, index %d, past %d; want true, 1, 20",
			pending.complete, pending.outputIndex, pending.nextPast)
	}
	if s.nPrefilled != 2 || s.nPast != 19 || s.iBatch != -1 || len(s.prefillTokens) != 3 {
		t.Fatalf("final staging advanced slot: prefilled %d, past %d, index %d, tokens %v",
			s.nPrefilled, s.nPast, s.iBatch, s.prefillTokens)
	}
	// Discarding an unsubmitted tray must allow the same suffix to be staged
	// again, without skipping tokens or losing its logits row.
	e.batch.clear()
	pending, ok = e.addPrefillChunk(s, 2)
	if !ok {
		t.Fatal("restaging final addPrefillChunk returned false")
	}
	if got := e.batch.entries[0]; got.token != 33 || got.positions[0] != 19 || got.output != extendedBatchOutputLogits {
		t.Fatalf("restaged suffix = token %d, position %d, output %v; want 33, 19, logits", got.token, got.positions[0], got.output)
	}
	pending.commit()
	if e.batch.len() != 1 || s.nPrefilled != 3 || s.nPast != 20 || s.iBatch != 0 || s.prefillTokens != nil {
		t.Fatalf("completed prefill = rows %d, prefilled %d, past %d, index %d, tokens %v; want 1, 3, 20, 0, nil",
			e.batch.len(), s.nPrefilled, s.nPast, s.iBatch, s.prefillTokens)
	}
	if got := e.batch.entries[0].output; got != extendedBatchOutputLogits {
		t.Fatalf("final prefill output = %d, want logits", got.value)
	}
}
