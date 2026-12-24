package model

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	classicengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/classic"
	mtpengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/mtp"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestSlotResetClearsPerRequestLifecycleState(t *testing.T) {
	resident := &residentSequence{}
	logprobs := []*ContentLogprob{{}}
	s := slot{
		id: 3, seqID: 3, seqIDs: []llama.SeqId{3},
		resident:            resident,
		draftCachedTokens:   []llama.Token{7, 8},
		active:              true,
		job:                 &chatJob{},
		stopUTF8Logprobs:    logprobs,
		specPendingFinalize: true,
		useMRoPE:            true,
		startTime:           time.Now(),
		specSnapshot:        []byte{1},
		mtp: mtpengine.SlotState{
			PendingHidden: []float32{1},
			VerifyHidden:  []float32{2},
		},
		reusedPromptTokens: 42,
		classic: classicengine.SlotState{
			AcceptanceEMA: 0.17,
			ProbeTick:     31,
		},
	}

	s.finalContent.WriteString("previous request")
	s.reset()

	if s.id != 3 || s.seqID != 3 || !slices.Equal(s.seqIDs, []llama.SeqId{3}) || s.resident != resident || !slices.Equal(s.draftCachedTokens, []llama.Token{7, 8}) {
		t.Error("reset discarded slot identity or resident sequence state")
	}
	if s.active || s.job != nil || s.iBatch != -1 || s.specPendingFinalize || s.useMRoPE || s.finalContent.Len() != 0 {
		t.Error("reset retained request state")
	}
	if len(s.stopUTF8Logprobs) != 0 || logprobs[0] != nil || cap(s.specSnapshot) == 0 || cap(s.mtp.PendingHidden) == 0 {
		t.Error("reset should retain scratch capacity without retaining logprob pointers")
	}
	if !s.startTime.IsZero() {
		t.Errorf("startTime = %v, want zero time", s.startTime)
	}
	if len(s.specSnapshot) != 0 {
		t.Errorf("len(specSnapshot) = %d, want 0", len(s.specSnapshot))
	}
	if len(s.mtp.PendingHidden) != 0 {
		t.Errorf("len(pendingH) = %d, want 0", len(s.mtp.PendingHidden))
	}
	if len(s.mtp.VerifyHidden) != 0 {
		t.Errorf("len(verifyHidden) = %d, want 0", len(s.mtp.VerifyHidden))
	}
	if s.reusedPromptTokens != 0 {
		t.Errorf("reusedPromptTokens = %d, want 0", s.reusedPromptTokens)
	}
	if s.classic.AcceptanceEMA != 1.0 {
		t.Errorf("classic.AcceptanceEMA = %f, want 1.0", s.classic.AcceptanceEMA)
	}
	if s.classic.ProbeTick != 0 {
		t.Errorf("classic.ProbeTick = %d, want 0", s.classic.ProbeTick)
	}
}

func TestNeedsTargetSpecSnapshot(t *testing.T) {
	tests := []struct {
		name          string
		memory        modelprofile.MemorySemantics
		rollbackDepth uint32
		draftCount    int
		want          bool
	}{
		{"attention target", modelprofile.MemoryAttention, 0, 2, false},
		{"recurrent native rollback covers draft", modelprofile.MemoryRecurrent, 2, 2, false},
		{"recurrent native rollback is insufficient", modelprofile.MemoryRecurrent, 1, 2, true},
		{"recurrent rollback unavailable", modelprofile.MemoryRecurrent, 0, 2, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := needsTargetSpecSnapshot(tt.memory, tt.rollbackDepth, tt.draftCount)
			if got != tt.want {
				t.Errorf("needsTargetSpecSnapshot() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestClassicSamplingEligibility(t *testing.T) {
	for _, tt := range []struct {
		name                  string
		vocab                 int
		k                     int32
		greedy, penalty, want bool
	}{
		{"probe limit", 150000, 131072, false, false, true},
		{"above probe", 150000, 131073, false, false, false},
		{"vocabulary limit", 32000, 32000, false, false, true},
		{"above vocabulary", 32000, 32001, false, false, false},
		{"maximum", 150000, 2147483647, false, false, false},
		{"disabled", 32000, 0, false, false, true},
		{"greedy", 32000, 131073, true, false, true},
		{"penalty", 32000, 40, false, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := Params{TopK: tt.k, Temperature: 0.7, RepeatPenalty: DefRepeatPenalty}
			if tt.greedy {
				p.Temperature = 0
			}
			if tt.penalty {
				p.RepeatPenalty = 1.1
			}
			s := &slot{job: &chatJob{params: p}, prefillDone: true, draftPrefillNeeded: true}
			m := &Model{draft: &classicDrafter{c: &draftCore{targetProbs: make([]float32, tt.vocab)}}}
			m.cfg.speculationPlan.Source = speculationSourceClassic
			e := batchEngine{model: m, slots: []*slot{s}}
			if got := e.SlotNeedsDraftPrefill(0); got != tt.want {
				t.Errorf("prefill: got %t, want %t", got, tt.want)
			}
			s.draftPrefillNeeded, s.draftNPast = false, 10
			if got := e.CanSpeculate(0); got != tt.want {
				t.Errorf("generation: got %t, want %t", got, tt.want)
			}
		})
	}
}

func TestIndependentDraftSamplingSupported(t *testing.T) {
	tests := []struct {
		name   string
		params Params
		want   bool
	}{
		{name: "ordinary sampling", params: Params{RepeatPenalty: DefRepeatPenalty}, want: true},
		{name: "grammar", params: Params{RepeatPenalty: DefRepeatPenalty, Grammar: `root ::= "ok"`}},
		{name: "repeat penalty", params: Params{RepeatPenalty: 1.1}},
		{name: "frequency penalty", params: Params{RepeatPenalty: DefRepeatPenalty, FrequencyPenalty: 0.2}},
		{name: "presence penalty", params: Params{RepeatPenalty: DefRepeatPenalty, PresencePenalty: 0.2}},
		{name: "DRY", params: Params{RepeatPenalty: DefRepeatPenalty, DryMultiplier: 1.0}},
		{name: "XTC", params: Params{RepeatPenalty: DefRepeatPenalty, XtcProbability: 0.5}},
		{name: "adaptive P", params: Params{RepeatPenalty: DefRepeatPenalty, AdaptivePTarget: 0.9}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := independentDraftSamplingSupported(tt.params); got != tt.want {
				t.Errorf("independentDraftSamplingSupported() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestCommitSpeculativeReturnsRequiredSnapshotFailure(t *testing.T) {
	s := &slot{
		seqID: 7,
		job:   &chatJob{ctx: t.Context()},
	}
	e := batchEngine{
		model: &Model{
			log:       applog.DiscardLogger,
			modelInfo: ModelInfo{profile: modelprofile.Profile{MemorySemantics: modelprofile.MemoryRecurrent}},
		},
		slots: []*slot{s},
	}

	err := e.CommitSpeculative(0, []llama.Token{1}, speculation.TargetRange{})
	if err == nil {
		t.Fatal("CommitSpeculative() error = nil, want snapshot failure")
	}
	if len(s.specSnapshot) != 0 {
		t.Errorf("snapshot length: got %d, want 0", len(s.specSnapshot))
	}
}

func TestMaxDraftForSlot(t *testing.T) {
	e := batchEngine{model: &Model{cfg: Config{PtrContextWindow: new(10)}}, batch: &extendedBatch{}}

	tests := []struct {
		name             string
		nPast            llama.Pos
		configured       int
		maxTokens        int
		reasonTokens     int
		completionTokens int
		trayRows         int
		want             int
	}{
		{name: "full draft fits", nPast: 5, configured: 3, maxTokens: 100, want: 3},
		{name: "draft capped at two-cell context reserve", nPast: 7, configured: 3, maxTokens: 100, want: 1},
		{name: "context reserve exhausted", nPast: 8, configured: 3, maxTokens: 100, want: 0},
		{name: "window exhausted", nPast: 10, configured: 3, maxTokens: 100, want: 0},
		{name: "draft capped at remaining budget", nPast: 1, configured: 3, maxTokens: 5, completionTokens: 3, want: 1},
		{name: "reasoning and completion share budget", nPast: 1, configured: 3, maxTokens: 5, reasonTokens: 2, completionTokens: 2, want: 0},
		{name: "last output token reserved for target", nPast: 1, configured: 3, maxTokens: 5, completionTokens: 4, want: 0},
		{name: "shared tray reserves anchor", nPast: 1, configured: 3, maxTokens: 100, trayRows: 2, want: 1},
		{name: "shared tray only fits anchor", nPast: 1, configured: 3, maxTokens: 100, trayRows: 3, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e.model.cfg.nBatch = 4
			e.batch.entries = make([]extendedBatchEntry, tt.trayRows)
			s := slot{
				nPast:            tt.nPast,
				reasonTokens:     tt.reasonTokens,
				completionTokens: tt.completionTokens,
				job:              &chatJob{params: Params{MaxTokens: tt.maxTokens}},
			}
			got := e.maxDraftForSlot(&s, tt.configured)
			if got != tt.want {
				t.Errorf("maxDraftForSlot() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestContextOutputBudget(t *testing.T) {
	tests := []struct {
		name               string
		promptTokens       int
		requestedMaxTokens int
		contextWindow      int
		wantMaxTokens      int
		wantOK             bool
	}{
		{"requested budget fits", 4096, 2048, 8192, 2048, true},
		{"requested budget clamped", 7000, 2048, 8192, 1192, true},
		{"one token remains", 8191, 2048, 8192, 1, true},
		{"prompt fills window", 8192, 2048, 8192, 0, false},
		{"prompt exceeds window", 8193, 2048, 8192, 0, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotMaxTokens, gotOK := contextOutputBudget(tt.promptTokens, tt.requestedMaxTokens, tt.contextWindow)
			if gotMaxTokens != tt.wantMaxTokens || gotOK != tt.wantOK {
				t.Errorf("contextOutputBudget() = (%d, %t), want (%d, %t)", gotMaxTokens, gotOK, tt.wantMaxTokens, tt.wantOK)
			}
		})
	}
}

func TestApplyContextTokenBudgetClampsRequest(t *testing.T) {
	contextWindow := 8192
	logged := false
	e := batchEngine{
		model: &Model{
			cfg: Config{PtrContextWindow: &contextWindow},
			log: func(_ context.Context, msg string, args ...any) {
				if msg == "start-slot" {
					logged = true
				}
			},
		},
	}
	s := slot{
		nPrompt: 7000,
		job: &chatJob{
			ctx:    context.Background(),
			params: Params{MaxTokens: 2048},
		},
	}

	if !e.applyContextTokenBudget(&s, "start-slot") {
		t.Fatal("applyContextTokenBudget() = false, want true")
	}
	if s.job.params.MaxTokens != 1192 {
		t.Errorf("MaxTokens = %d, want 1192", s.job.params.MaxTokens)
	}
	if !logged {
		t.Error("clamp log not emitted")
	}
}

func TestSpecAcceptedNPast(t *testing.T) {
	tests := []struct {
		name     string
		basePast llama.Pos
		accepted int
		want     llama.Pos
	}{
		{"no accepted drafts", 100, 0, 101},
		{"first draft accepted", 100, 1, 102},
		{"both drafts accepted", 100, 2, 103},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := specAcceptedNPast(tt.basePast, tt.accepted); got != tt.want {
				t.Errorf("specAcceptedNPast(%d, %d) = %d, want %d", tt.basePast, tt.accepted, got, tt.want)
			}
		})
	}
}

func TestStageSpeculativeRestoreBatchUsesOriginalBaseAndLastOutput(t *testing.T) {
	tests := []struct {
		name     string
		accepted int
		want     []llama.Token
	}{
		{name: "base only", accepted: 0, want: []llama.Token{10}},
		{name: "accepted prefix", accepted: 2, want: []llama.Token{10, 21, 22}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			batch := extendedBatch{capacity: 4}
			if err := stageSpeculativeRestoreBatch(&batch, 10, 100, []llama.Token{21, 22, 23}, tt.accepted, []llama.SeqId{3}); err != nil {
				t.Fatalf("stageSpeculativeRestoreBatch: %v", err)
			}

			got, ok := batch.tokens(0, batch.len())
			if !ok || !slices.Equal(got, tt.want) {
				t.Fatalf("tokens = %v, %t, want %v, true", got, ok, tt.want)
			}
			for i, entry := range batch.entries {
				if entry.positions[0] != llama.Pos(100+i) {
					t.Errorf("entry %d position = %d, want %d", i, entry.positions[0], 100+i)
				}
				wantOutput := extendedBatchOutputNone
				if i == batch.len()-1 {
					wantOutput = extendedBatchOutputLogits
				}
				if entry.output != wantOutput {
					t.Errorf("entry %d output = %d, want %d", i, entry.output.value, wantOutput.value)
				}
			}
		})
	}
}
