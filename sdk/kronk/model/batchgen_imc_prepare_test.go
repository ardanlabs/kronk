package model

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
)

func TestIMCMediaReplayReportsNoReuse(t *testing.T) {
	var e batchEngine
	e.speculation = speculation.NewDisabled(&e)
	var s slot
	s.imcReuseSource = "checkpoint"
	s.job = &chatJob{imcPhysicalCached: 12,
		imcMatchKind: "media-append", imcMediaAnchorAdvance: true, imcReservationHeld: true}
	s.imcPrep = &imcPreparation{cacheIdx: 5, baseTokens: 12, position: 7}
	s.nPast, s.reusedPromptTokens = 7, 5

	s.resetIMCMediaReuse()
	if got := e.slotUsage(&s, 0).PromptTokensDetails.CachedTokens; got != 0 {
		t.Errorf("replayed cached tokens: got %d, want 0", got)
	}
	if s.imcReuseSource != "" || s.job.imcPhysicalCached != 0 || s.job.imcMatchKind != "rebuild" {
		t.Error("replay still reports a cache hit")
	}
	if s.nPast != 0 || s.imcPrep.position != 0 || s.imcPrep.baseTokens != 0 || s.imcPrep.cacheIdx != 0 {
		t.Error("replay retained native prefix positions")
	}
	if !s.job.imcMediaAnchorAdvance || !s.job.imcReservationHeld {
		t.Error("replay lost the staged advance reservation")
	}
}

func TestIMCPreparationUsesPrefillBase(t *testing.T) {
	e := batchEngine{model: &Model{
		cfg: adjustGenerationBatch(adjustConfig(NewConfig(WithNSeqMax(4), WithPrefillBatchSize(2048)), 0, false), 1+defMTPNDraft, true),
	}}

	if got := e.prefillDecision(nil).limit; got != 2048 {
		t.Errorf("IMC preparation chunk: got %d, want 2048", got)
	}
}

func TestIMCPreparationChunkEndStopsAtCheckpoint(t *testing.T) {
	d := prefillDecision{limit: 2048, reason: "configured"}
	d.capAtCheckpoints(1000, 2500, 6000, 5488)
	if d.limit != 1500 || d.reason != "system-boundary" {
		t.Fatalf("first chunk: got %+v, want 1500 at system boundary", d)
	}
	d = prefillDecision{limit: 2048, reason: "configured"}
	d.capAtCheckpoints(4500, 2500, 6000, 5488)
	if d.limit != 988 || d.reason != "rollback-boundary" {
		t.Fatalf("later chunk: got %+v, want 988 at rollback boundary", d)
	}
}

func TestNextIMCPreparationSlotStartsAtCursorAndWraps(t *testing.T) {
	e := batchEngine{
		slots: []*slot{
			{active: true, imcPrep: &imcPreparation{}},
			{active: false, imcPrep: &imcPreparation{}},
			{active: true, imcPrep: &imcPreparation{}},
		},
	}

	_, idx := e.nextIMCPreparationSlot()
	if idx != 0 {
		t.Fatalf("first slot: got %d, want 0", idx)
	}

	e.imcPrepNext = idx + 1
	_, idx = e.nextIMCPreparationSlot()
	if idx != 2 {
		t.Fatalf("rotated slot: got %d, want 2", idx)
	}
}

func TestIMCPreparationSlotIDsReturnsEveryEligibleSlot(t *testing.T) {
	e := batchEngine{slots: []*slot{
		{id: 0, active: true, imcPrep: &imcPreparation{}},
		{id: 1, active: true},
		{id: 2, active: false, imcPrep: &imcPreparation{}},
		{id: 3, active: true, imcPrep: &imcPreparation{}},
	}}

	got := e.imcPreparationSlotIDs()
	if len(got) != 2 || got[0] != 0 || got[1] != 3 {
		t.Errorf("imcPreparationSlotIDs() = %v, want [0 3]", got)
	}
}

func TestIMCPreparationNextRetainsOwnerUntilComplete(t *testing.T) {
	tests := []struct {
		name     string
		selected int
		slots    int
		complete bool
		want     int
	}{
		{"incomplete retains owner", 1, 4, false, 1},
		{"complete advances", 1, 4, true, 2},
		{"complete wraps", 3, 4, true, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := imcPreparationNext(tt.selected, tt.slots, tt.complete)
			if got != tt.want {
				t.Errorf("next cursor = %d, want %d", got, tt.want)
			}
		})
	}
}
