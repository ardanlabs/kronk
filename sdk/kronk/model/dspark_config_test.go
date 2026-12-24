package model

import (
	"maps"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	dsparkengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dspark"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestDSparkFeatureSequenceMapping(t *testing.T) {
	entries := []extendedBatchEntry{
		{hasToken: true, sequenceID: 1, positionCount: 1, positions: [4]llama.Pos{12}},
		{hasToken: true, sequenceID: 0, positionCount: 1, positions: [4]llama.Pos{3}},
		{hasToken: true, sequenceID: 1, positionCount: 1, positions: [4]llama.Pos{13}},
		{hasToken: true, sequenceID: 2, extraSequenceIDs: []llama.SeqId{0}, positionCount: 1, positions: [4]llama.Pos{4}},
	}
	mapping := make([]dsparkengine.SequenceInput, 3)
	dsparkFeatureRows(mapping, entries)
	want := []dsparkengine.FeatureRow{{Row: 1, Sequence: 0, Position: 3}, {Row: 3, Sequence: 0, Position: 4}}
	if !reflect.DeepEqual(mapping[0].Rows, want) || !reflect.DeepEqual(mapping[1].Rows, []dsparkengine.FeatureRow{
		{Row: 0, Sequence: 1, Position: 12}, {Row: 2, Sequence: 1, Position: 13},
	}) || !reflect.DeepEqual(mapping[2].Rows, []dsparkengine.FeatureRow{{Row: 3, Sequence: 2, Position: 4}}) {
		t.Fatalf("incorrect interleaved or shared rows: %+v", mapping)
	}
	clear(mapping)
	entries[1].hasToken = false
	dsparkFeatureRows(mapping, entries)
	if mapping[0].RowError == nil || len(mapping[0].Rows) != 0 || len(mapping[1].Rows) != 2 || len(mapping[2].Rows) != 1 {
		t.Fatalf("non-text row was not isolated: %+v", mapping)
	}
}

func TestDSparkKeepsPromptButSkipsUnsupportedGeneration(t *testing.T) {
	d := &dsparkDrafter{c: &draftCore{nDraft: 3}}
	e := batchEngine{model: &Model{draft: d}, batch: &extendedBatch{}}
	for i := range 2 {
		job := &chatJob{params: Params{RepeatPenalty: DefRepeatPenalty, MaxTokens: 1}}
		e.slots = append(e.slots, &slot{id: i, seqID: llama.SeqId(i), active: true, job: job})
		e.batch.entries = append(e.batch.entries, extendedBatchEntry{hasToken: true, sequenceID: llama.SeqId(i), positionCount: 1})
	}
	e.slots[0].job.params.FrequencyPenalty = 1
	e.speculation = dsparkengine.New(&e)
	for i := range e.slots {
		if err := e.speculation.StartRequest(i); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...int) {
		t.Helper()
		e.WithDSparkTarget(func(input dsparkengine.SyncInput) {
			var got []int
			for _, seq := range input.Sequences {
				got = append(got, seq.Rows[0].Row)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("captured rows: got %v, want %v", got, want)
			}
		})
	}
	check(0, 1)
	e.slots[0].prefillDone = true
	e.slots[1].prefillDone = true
	check(1)
	e.slots[1].active = false
	check()
}

func TestDSparkSelectionCompatibility(t *testing.T) {
	targetMetadata := map[string]any{
		"general.architecture": "inkling2_loop", "inkling2_loop.embedding_length": uint32(2304),
		"inkling2_loop.block_count":          uint32(24),
		"inkling2_loop.attention.head_count": uint32(8), "inkling2_loop.attention.head_count_kv": uint32(2),
		"inkling2_loop.attention.key_length": uint32(128), "inkling2_loop.attention.value_length": uint32(128),
		"inkling2_loop.attention.sliding_window":         uint32(128),
		"inkling2_loop.attention.sliding_window_pattern": "[" + strings.Repeat("false ", 24) + "]",
		"inkling2_loop.shortconv.l_cache":                uint32(3), "inkling2_loop.attn_res.block_size": uint32(6),
		"inkling2_loop.loop.start": uint32(6), "inkling2_loop.loop.end": uint32(18),
		"inkling2_loop.loop.count": uint32(3), "inkling2_loop.loop.gate_rank": uint32(64),
		"tokenizer.ggml.model": "bpe", "tokenizer.ggml.tokens": "[alpha beta gamma]",
	}
	draftMetadata := map[string]any{
		"general.architecture": "dflash", "dflash.embedding_length": uint32(2304),
		"dflash.block_count": uint32(3), "dflash.attention.head_count": uint32(24),
		"dflash.attention.head_count_kv": uint32(8), "dflash.attention.key_length": uint32(128),
		"dflash.attention.value_length": uint32(128),
		"dflash.block_size":             uint32(8), "dflash.target_layers": "[5 23 41 48]",
		"dflash.sample_from_anchor": "false", "dflash.has_markov_context": "true",
		"dflash.has_confidence_head": "false",
		"tokenizer.ggml.model":       "bpe", "tokenizer.ggml.tokens": "[alpha beta gamma]",
		"tokenizer.ggml.mask_token_id": uint32(0),
	}
	for _, tt := range []struct {
		name, key          string
		value              any
		nDraft, wantNDraft int
		wantErr            string
	}{
		{"terminal layer and default count", "", nil, 0, 3, ""},
		{"layer input", "dflash.target_feature_tap", "layer_input", 0, 3, ""},
		{"attention input", "dflash.target_feature_tap", "attn_input", 0, 0, "target_feature_tap"},
		{"default capped at trained limit", "dflash.block_size", uint32(3), 0, 2, ""},
		{"override below trained limit", "", nil, 2, 2, ""},
		{"override above default", "", nil, 5, 5, ""},
		{"override capped at trained limit", "", nil, 12, 7, ""},
		{"trained bound before row sizing", "", nil, math.MaxInt, 7, ""},
		{"trained limit is metadata driven", "dflash.block_size", uint32(5), 12, 4, ""},
		{"not an MTP head", "general.architecture", "qwen35", 0, 0, "unsupported target/DSpark architectures"},
		{"width mismatch", "dflash.embedding_length", uint32(2048), 0, 0, "does not match target width"},
		{"token order mismatch", "tokenizer.ggml.tokens", "[beta alpha gamma]", 0, 0, "tokenizer metadata"},
		{"missing tokenizer", "tokenizer.ggml.tokens", nil, 0, 0, "tokenizer metadata"},
		{"missing mask", "tokenizer.ggml.mask_token_id", nil, 0, 0, "mask token ID"},
		{"out of range layer", "dflash.target_layers", "[5 49]", 0, 0, "invalid or duplicate"},
		{"duplicate layer", "dflash.target_layers", "[5 23 5]", 0, 0, "invalid or duplicate"},
		{"negative layer", "dflash.target_layers", "[-1 5]", 0, 0, "invalid or duplicate"},
		{"empty layers", "dflash.target_layers", "[]", 0, 0, "DSpark target layers"},
		{"causal graph unsupported", "dflash.attention.causal", "true", 0, 0, "noncausal"},
		{"anchor sampling unsupported", "dflash.sample_from_anchor", "true", 0, 0, "sample_from_anchor"},
		{"confidence graph unsupported", "dflash.has_confidence_head", "true", 0, 0, "has_confidence_head"},
		{"missing Markov context", "dflash.has_markov_context", nil, 0, 0, "has_markov_context"},
		{"anchor only block", "dflash.block_size", uint32(1), 0, 0, "trained block size"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			target, draft := filepath.Join(dir, "target.gguf"), filepath.Join(dir, "companion.gguf")
			metadata := maps.Clone(draftMetadata)
			if tt.key != "" {
				metadata[tt.key] = tt.value
				if tt.value == nil {
					delete(metadata, tt.key)
				}
			}
			writeTestGGUF(t, target, targetMetadata)
			writeTestGGUF(t, draft, metadata)
			cfg := NewConfig(WithModelFiles([]string{target}), WithDrafterFile(draft))
			if tt.nDraft > 0 {
				cfg.PtrDraftModel = &DraftModelConfig{NDraft: tt.nDraft}
			}
			prepared, err := ResolveCompanionConfig(t.Context(), nil, cfg)
			plan := prepared.speculationPlan
			wantSource := internalspec.SourceDSpark
			if tt.wantErr != "" {
				wantSource = internalspec.SourceNone
			}
			wantRows := 1
			if tt.wantErr == "" {
				wantRows += tt.wantNDraft
			}
			if err != nil || plan.Source != wantSource || plan.Active() != (tt.wantErr == "") || plan.LoadMTP || plan.RowsPerSequence() != wantRows {
				t.Fatalf("auto plan = %+v, %v, want %s with %d rows", plan, err, wantSource, wantRows)
			}
			if got := RecurrentStateCopies(prepared, false); got != int64(wantRows) {
				t.Errorf("auto rollback rows: got %d, want %d", got, wantRows)
			}
			if tt.wantErr == "" && plan.NDraft != tt.wantNDraft {
				t.Errorf("NDraft = %d, want %d", plan.NDraft, tt.wantNDraft)
			}
			if tt.wantErr == "" && tt.nDraft == 0 {
				cfg.PtrDraftModel = &DraftModelConfig{}
				zero, err := resolveSpeculationPlan(t.Context(), nil, cfg)
				if err != nil || zero.NDraft != tt.wantNDraft {
					t.Errorf("zero override: got %d, %v, want %d", zero.NDraft, err, tt.wantNDraft)
				}
			}
			for _, mode := range []SpeculationMode{SpeculationAuto, SpeculationDisabled, SpeculationMTP, SpeculationDSpark, SpeculationClassic} {
				cfg.Speculation = mode
				memory, err := CompanionMemory(cfg, vram.Config{ContextWindow: 128, Slots: 2, NBatch: 17, NUBatch: 7, BytesPerElement: 2})
				if err != nil {
					t.Fatal(err)
				}
				wantMemory := (mode == SpeculationAuto || mode == SpeculationDSpark) && tt.wantErr == ""
				if (memory.UnifiedFootprint() > 0) != wantMemory {
					t.Errorf("%s DSpark budget: got %d, want allocated=%t", mode, memory.UnifiedFootprint(), wantMemory)
				}
			}
			cfg.Speculation = SpeculationDSpark
			prepared, err = ResolveCompanionConfig(t.Context(), nil, cfg)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("explicit DSpark error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			explicit := prepared.speculationPlan
			if err != nil || !explicit.Active() || explicit.NDraft != tt.wantNDraft {
				t.Errorf("explicit DSpark plan = %+v, %v", explicit, err)
			}
			memory, err := CompanionMemory(prepared, vram.Config{ContextWindow: 128, Slots: 2, NBatch: 17, NUBatch: 7, BytesPerElement: 2})
			if err != nil || memory.UnifiedFootprint() <= 0 {
				t.Errorf("prepared DSpark budget: got %d, %v, want independent companion memory", memory.UnifiedFootprint(), err)
			}
			if got := RecurrentStateCopies(cfg, false); got != int64(wantRows) {
				t.Errorf("target rollback rows: got %d, want %d", got, wantRows)
			}
			if tt.nDraft == math.MaxInt {
				last := (math.MaxInt32 - cfg.BatchBaseSize()) / wantRows
				for _, slots := range []int{last, last + 1, math.MaxInt/2 + 1} {
					cfg.PtrNSeqMax = new(slots)
					m := Model{cfg: cfg}
					if err := m.prepareModelConfig(t.Context()); (err != nil) != (slots > last) {
						t.Errorf("direct preparation with %d slots: got %v, wantErr %t", slots, err, slots > last)
					}
					if _, err := ResolveCompanionConfig(t.Context(), nil, cfg); (err != nil) != (slots > last) {
						t.Errorf("pool preparation with %d slots: got %v, wantErr %t", slots, err, slots > last)
					}
				}
			}
			cfg.Speculation = SpeculationDFlash2
			if _, err := resolveSpeculationPlan(t.Context(), nil, cfg); err == nil || !strings.Contains(err.Error(), "has_markov_context") {
				t.Errorf("DFlash2 accepted DSpark metadata: got %v, want Markov rejection", err)
			}
		})
	}
}

func TestDSparkMissingAndUnusedCompanions(t *testing.T) {
	target := filepath.Join(t.TempDir(), "target.gguf")
	writeTestGGUF(t, target, map[string]any{"general.architecture": "llama"})
	cfg := NewConfig(WithModelFiles([]string{target}), WithDrafterFile(filepath.Join(t.TempDir(), "missing.gguf")))
	for _, mode := range []SpeculationMode{SpeculationAuto, SpeculationDisabled, SpeculationMTP, SpeculationDSpark, SpeculationClassic} {
		cfg.Speculation = mode
		if mode == SpeculationClassic {
			cfg.PtrDraftModel = &DraftModelConfig{ModelFiles: []string{"classic.gguf"}}
		}
		plan, err := resolveSpeculationPlan(t.Context(), nil, cfg)
		switch mode {
		case SpeculationDSpark:
			if err == nil || !strings.Contains(err.Error(), "missing.gguf") {
				t.Fatalf("missing DSpark error = %v", err)
			}
		case SpeculationMTP:
			if err == nil || !strings.Contains(err.Error(), "no companion or embedded MTP") {
				t.Fatalf("MTP error = %v", err)
			}
		default:
			if err != nil || plan.Source == internalspec.SourceDSpark {
				t.Fatalf("%s plan = %+v, %v", mode, plan, err)
			}
		}
	}
	cfg.Speculation = SpeculationDSpark
	if _, err := resolveSpeculationPlan(t.Context(), nil, cfg); err == nil || !strings.Contains(err.Error(), "cannot use a separate draft model") {
		t.Fatalf("DSpark/classic conflict error = %v", err)
	}
}
