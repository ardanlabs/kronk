package model

import (
	"errors"
	"maps"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestDFlash2SelectionCompatibility(t *testing.T) {
	targetMetadata := map[string]any{
		"general.architecture": "inkling2_loop", "inkling2_loop.embedding_length": uint32(2304),
		"inkling2_loop.block_count": uint32(24), "inkling2_loop.attention.head_count": uint32(8),
		"inkling2_loop.attention.head_count_kv": uint32(2), "inkling2_loop.attention.key_length": uint32(128),
		"inkling2_loop.attention.value_length": uint32(128), "inkling2_loop.attention.sliding_window": uint32(128),
		"inkling2_loop.attention.sliding_window_pattern": "[" + strings.Repeat("false ", 24) + "]",
		"inkling2_loop.shortconv.l_cache":                uint32(3), "inkling2_loop.attn_res.block_size": uint32(6),
		"inkling2_loop.loop.start": uint32(6), "inkling2_loop.loop.end": uint32(18),
		"inkling2_loop.loop.count": uint32(3), "inkling2_loop.loop.gate_rank": uint32(64),
		"tokenizer.ggml.model": "bpe", "tokenizer.ggml.tokens": "[alpha beta gamma]",
	}
	draftMetadata := map[string]any{
		"general.architecture": "dflash", "dflash.embedding_length": uint32(2304),
		"dflash.block_count": uint32(3), "dflash.attention.head_count": uint32(18),
		"dflash.attention.head_count_kv": uint32(2),
		"dflash.block_size":              uint32(8), "dflash.target_layers": "[5 23 41 48]",
		"dflash.selector_rank": uint32(256), "dflash.selector_top_k": uint32(3),
		"dflash.conv_kernel_size": uint32(2), "dflash.conv_group_size": uint32(16),
		"dflash.selector_softcap_after_correction": "true",
		"tokenizer.ggml.model":                     "bpe", "tokenizer.ggml.tokens": "[alpha beta gamma]",
		"tokenizer.ggml.mask_token_id": uint32(0),
	}
	for _, tt := range []struct {
		name, key, tensor string
		value             any
		dims              []int64
		requested, want   int
		wantErr           string
	}{
		{name: "default", want: 3},
		{name: "layer input", key: "dflash.target_feature_tap", value: "layer_input", want: 3},
		{name: "attention input", key: "dflash.target_feature_tap", value: "attn_input", wantErr: "target_feature_tap"},
		{name: "override below default", requested: 2, want: 2},
		{name: "override above default", requested: 5, want: 5},
		{name: "trained bound", requested: 12, want: 7},
		{name: "trained bound before row sizing", requested: math.MaxInt, want: 7},
		{name: "metadata driven bound", key: "dflash.block_size", value: uint32(3), requested: 12, want: 2},
		{name: "DSpark metadata", key: "dflash.has_markov_context", value: "true", wantErr: "has_markov_context"},
		{name: "DSpark tensors despite selector metadata", tensor: "markov_w1.weight", dims: []int64{1}, wantErr: "unqualified"},
		{name: "other companion", key: "general.architecture", value: "qwen35", wantErr: "architectures"},
		{name: "width mismatch", key: "dflash.embedding_length", value: uint32(2048), wantErr: "embedding width"},
		{name: "token order mismatch", key: "tokenizer.ggml.tokens", value: "[beta alpha gamma]", wantErr: "tokenizer metadata"},
		{name: "missing tokenizer", key: "tokenizer.ggml.tokens", wantErr: "tokenizer metadata"},
		{name: "missing mask", key: "tokenizer.ggml.mask_token_id", wantErr: "mask token ID"},
		{name: "terminal visit exceeded", key: "dflash.target_layers", value: "[5 49]", wantErr: "target layer"},
		{name: "duplicate visit", key: "dflash.target_layers", value: "[5 23 5]", wantErr: "target layer"},
		{name: "empty visits", key: "dflash.target_layers", value: "[]", wantErr: "target layers"},
		{name: "causal graph", key: "dflash.attention.causal", value: "true", wantErr: "attention.causal"},
		{name: "wrong softcap order", key: "dflash.selector_softcap_after_correction", value: "false", wantErr: "softcap"},
		{name: "missing selector top-k", key: "dflash.selector_top_k", wantErr: "selector_top_k"},
		{name: "top-k exceeds codebook", key: "dflash.selector_top_k", value: uint32(4), wantErr: "codebooks"},
		{name: "lattice exceeds stride", key: "dflash.selector_top_k", value: uint32(48), wantErr: "dimensions"},
		{name: "invalid convolution group", key: "dflash.conv_group_size", value: uint32(17), wantErr: "dimensions"},
		{name: "anchor-only block", key: "dflash.block_size", value: uint32(1), wantErr: "dimensions"},
		{name: "missing selector", tensor: "selector_hidden.weight", wantErr: "selector_hidden"},
		{name: "wrong selector rank", tensor: "selector_hidden.weight", dims: []int64{2304, 128}, wantErr: "selector_hidden"},
		{name: "extra selector axis", tensor: "selector_hidden.weight", dims: []int64{2304, 256, 2, 1}, wantErr: "selector_hidden"},
		{name: "missing embed norm", tensor: "token_embd_norm.weight", wantErr: "token_embd_norm"},
		{name: "codebook mismatch", tensor: "selector_successor.weight", dims: []int64{256, 4}, wantErr: "codebooks"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			metadata := maps.Clone(draftMetadata)
			if tt.key != "" {
				metadata[tt.key] = tt.value
				if tt.value == nil {
					delete(metadata, tt.key)
				}
			}
			dimensions := map[string][]int64{
				"token_embd_norm.weight": {2304, 1, 1, 1}, "selector_hidden.weight": {2304, 256, 1, 1},
				"selector_predecessor.weight": {256, 3, 1, 1}, "selector_successor.weight": {256, 3, 1, 1},
			}
			if tt.tensor != "" {
				dimensions[tt.tensor] = tt.dims
				if tt.dims == nil {
					delete(dimensions, tt.tensor)
				}
			}
			var tensors []gguf.TensorInfo
			for name, dims := range dimensions {
				tensors = append(tensors, gguf.TensorInfo{Name: name, Dims: dims})
			}
			dir := t.TempDir()
			target, draft := filepath.Join(dir, "target.gguf"), filepath.Join(dir, "companion.gguf")
			writeTestGGUF(t, target, targetMetadata)
			writeTestGGUFWithTensors(t, draft, metadata, tensors...)
			cfg := NewConfig(WithModelFiles([]string{target}), WithDrafterFile(draft))
			cfg.PtrDraftModel = &DraftModelConfig{NDraft: tt.requested}
			if tt.wantErr == "" {
				t.Run("reservation", func(t *testing.T) { testDFlash2Reservation(t, cfg, tt.want) })
			}
			plan, err := resolveSpeculationPlan(t.Context(), nil, cfg)
			wantSource := internalspec.SourceDFlash2
			wantRows := 1 + tt.want
			if tt.wantErr != "" {
				wantSource = internalspec.SourceNone
				wantRows = 1
			}
			if err != nil || plan.Source != wantSource || plan.Active() != (tt.wantErr == "") || plan.RowsPerSequence() != wantRows || plan.LoadMTP {
				t.Fatalf("auto plan: got %+v, %v, want %s with %d rows", plan, err, wantSource, wantRows)
			}
			if tt.wantErr == "" {
				if plan.NDraft != tt.want {
					t.Errorf("proposal bound: got %d, want %d", plan.NDraft, tt.want)
				}
				cfg.speculationPlan = plan
				active, err := CompanionMemory(cfg, vram.Config{ContextWindow: 128, Slots: 2, OutputRows: 2})
				if err != nil || active.Input.OutputRows != int64(2*wantRows) {
					t.Errorf("companion output rows: got %d, %v, want %d", active.Input.OutputRows, err, 2*wantRows)
				}
				if _, err := CompanionMemory(cfg, vram.Config{ContextWindow: 128, Slots: math.MaxInt64}); err == nil {
					t.Error("companion memory accepted an overflowing output row count")
				}
				inactive := plan
				inactive.Available = false
				d, err := selectAndLoadDraft(t.Context(), nil, cfg, 0, 0, llama.ContextParams{}, inactive)
				if err != nil || d != nil {
					t.Fatalf("inactive load: got %v, %v, want nil drafter", d, err)
				}
				cfg.speculationPlan = inactive
				memory, err := CompanionMemory(cfg, vram.Config{ContextWindow: 128, Slots: 2})
				if err != nil || memory.UnifiedFootprint() != 0 || RecurrentStateCopies(cfg, false) != 1 || SpeculativeContextCount(cfg) != 1 {
					t.Errorf("inactive resources: got memory %d, error %v, rollback %d, contexts %d", memory.UnifiedFootprint(), err, RecurrentStateCopies(cfg, false), SpeculativeContextCount(cfg))
				}
			}
			cfg.Speculation = SpeculationDFlash2
			explicit, err := resolveSpeculationPlan(t.Context(), nil, cfg)
			switch {
			case tt.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("explicit DFlash2: got %v, want %q", err, tt.wantErr)
				}
			case err != nil || !explicit.Active() || explicit.Source != internalspec.SourceDFlash2 || explicit.NDraft != tt.want:
				t.Errorf("explicit DFlash2: got %+v/%v, want active count %d", explicit, err, tt.want)
			}
			cfg.Speculation = SpeculationDSpark
			if _, err := resolveSpeculationPlan(t.Context(), nil, cfg); err == nil {
				t.Error("explicit DSpark accepted a selector companion")
			}
		})
	}
}

func TestDFlash2LayerInputTargets(t *testing.T) {
	for _, tt := range []struct {
		name, architecture, layers string
		norm                       []int64
		wantErr                    string
	}{
		{name: "Muse Glimmer 1.5", architecture: "muse-glimmer", layers: "[2 14 26 38 50]"},
		{name: "other decoder", architecture: "llama", layers: "[0 51]", norm: []int64{6656}},
		{name: "past last input", architecture: "muse-glimmer", layers: "[2 52]", wantErr: "target layer"},
		{name: "wrong optional norm", architecture: "muse-glimmer", layers: "[2 50]", norm: []int64{2304}, wantErr: "token_embd_norm"},
		{name: "companion as target", architecture: "dflash", layers: "[2 50]", wantErr: "architectures"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			target, draft := filepath.Join(dir, "target.gguf"), filepath.Join(dir, "companion.gguf")
			writeTestGGUF(t, target, map[string]any{
				"general.architecture": tt.architecture, tt.architecture + ".embedding_length": uint32(6656),
				tt.architecture + ".block_count": uint32(52), tt.architecture + ".attention.head_count": uint32(52),
				"tokenizer.ggml.model": "bpe", "tokenizer.ggml.tokens": "[alpha beta gamma]",
			})
			tensors := []gguf.TensorInfo{
				{Name: "selector_hidden.weight", Dims: []int64{6656, 256}},
				{Name: "selector_predecessor.weight", Dims: []int64{256, 202048}},
				{Name: "selector_successor.weight", Dims: []int64{256, 202048}},
			}
			if tt.norm != nil {
				tensors = append(tensors, gguf.TensorInfo{Name: "token_embd_norm.weight", Dims: tt.norm})
			}
			writeTestGGUFWithTensors(t, draft, map[string]any{
				"general.architecture": "dflash", "dflash.embedding_length": uint32(6656),
				"dflash.block_count": uint32(5), "dflash.attention.head_count": uint32(32),
				"dflash.attention.head_count_kv": uint32(8), "dflash.target_layers": tt.layers,
				"dflash.block_size": uint32(16), "dflash.selector_rank": uint32(256), "dflash.selector_top_k": uint32(16),
				"dflash.conv_kernel_size": uint32(2), "dflash.conv_group_size": uint32(16),
				"tokenizer.ggml.model": "bpe", "tokenizer.ggml.tokens": "[alpha beta gamma]", "tokenizer.ggml.mask_token_id": uint32(0),
			}, tensors...)
			cfg := NewConfig(WithModelFiles([]string{target}), WithDrafterFile(draft))
			if tt.wantErr == "" {
				testDFlash2Reservation(t, cfg, 3)
				return
			}
			cfg.Speculation = SpeculationDFlash2
			if _, err := resolveSpeculationPlan(t.Context(), nil, cfg); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("explicit DFlash2: got %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func testDFlash2Reservation(t *testing.T, cfg Config, nDraft int) {
	var targetOnly int64
	for _, mode := range []SpeculationMode{SpeculationDisabled, SpeculationDFlash2, SpeculationAuto} {
		cfg.Speculation = mode
		prepared, err := ResolveCompanionConfig(t.Context(), nil, cfg)
		if err != nil {
			t.Fatal(err)
		}
		copies := RecurrentStateCopies(prepared, false)
		input := vram.Config{ContextWindow: 128, Slots: 2, BytesPerElement: 2, RecurrentStateCopies: copies}
		target, err := vram.FromFiles(prepared.ModelFiles, input)
		if err != nil {
			t.Fatal(err)
		}
		companion, err := CompanionMemory(prepared, input)
		if err != nil {
			t.Fatal(err)
		}
		need := target.UnifiedFootprint() + companion.UnifiedFootprint()
		if mode == SpeculationDisabled {
			targetOnly = target.UnifiedFootprint()
			if need != targetOnly || copies != 1 {
				t.Fatalf("disabled: got %d bytes, %d copies, want %d bytes, 1 copy", need, copies, targetOnly)
			}
			continue
		}
		if copies != int64(1+nDraft) || companion.UnifiedFootprint() <= 0 || need <= targetOnly {
			t.Fatalf("%s: got %d copies, %d companion bytes, %d total, want %d copies and more than %d bytes", mode, copies, companion.UnifiedFootprint(), need, 1+nDraft, targetOnly)
		}

		// Five percentage points of RAM headroom leave exactly the target budget.
		rm, err := resman.New(resman.Config{BudgetPercent: 55, Snapshot: resman.Snapshot{UnifiedMemory: true, RAMBytes: 2 * targetOnly}})
		if err != nil {
			t.Fatal(err)
		}
		if got := rm.Usage().RAMBudget; got != targetOnly {
			t.Fatalf("RAM budget: got %d, want %d", got, targetOnly)
		}
		if _, _, err := rm.Reserve(resman.PlanRequest{Key: "pair", RAMBytes: need}); !errors.Is(err, resman.ErrNoCapacity) {
			t.Errorf("%s target-only budget: got %v, want ErrNoCapacity", mode, err)
		}
		m := Model{cfg: prepared}
		if err := m.prepareModelConfig(t.Context()); err != nil {
			t.Fatalf("%s load preparation: %v", mode, err)
		}
		m.cfg = prepared
		m.cfg.Speculation = SpeculationDisabled
		if err := m.prepareModelConfig(t.Context()); err == nil {
			t.Errorf("%s load accepted a different mode after planning", mode)
		}
	}
}

func TestDFlash2MissingCompanion(t *testing.T) {
	cfg := NewConfig(WithSpeculationMode(SpeculationDFlash2))
	if _, err := resolveSpeculationPlan(t.Context(), nil, cfg); err == nil || !strings.Contains(err.Error(), "requires a compatible DFlash2 companion") {
		t.Fatalf("missing configuration: got %v, want companion error", err)
	}
	cfg.DrafterFile = filepath.Join(t.TempDir(), "missing.gguf")
	cfg.ModelFiles = []string{cfg.DrafterFile}
	if _, err := resolveSpeculationPlan(t.Context(), nil, cfg); err == nil || !strings.Contains(err.Error(), "missing.gguf") {
		t.Fatalf("missing artifact: got %v, want artifact path", err)
	}
	cfg.PtrDraftModel = &DraftModelConfig{ModelFiles: []string{"classic.gguf"}}
	if _, err := resolveSpeculationPlan(t.Context(), nil, cfg); err == nil || !strings.Contains(err.Error(), "cannot use a separate draft model") {
		t.Fatalf("classic conflict: got %v, want configuration error", err)
	}
}

func TestDFlash2TargetMemoryBounds(t *testing.T) {
	for _, tt := range []struct {
		name      string
		mode      SpeculationMode
		available bool
		embedded  bool
		want      int64
	}{
		{"auto inactive", SpeculationAuto, false, false, 1},
		{"explicit inactive", SpeculationDFlash2, false, false, 1},
		{"disabled", SpeculationDisabled, true, false, 1},
		{"active", SpeculationDFlash2, true, false, 6},
		{"auto active", SpeculationAuto, true, false, 6},
		{"no embedded context", SpeculationDFlash2, true, true, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithSpeculationMode(tt.mode))
			cfg.speculationPlan = internalspec.Plan{Source: internalspec.SourceDFlash2, Available: tt.available, NDraft: 5}
			if got := RecurrentStateCopies(cfg, tt.embedded); got != tt.want {
				t.Errorf("target rollback/output bound: got %d, want %d", got, tt.want)
			}
			if got := SpeculativeContextCount(cfg); got != 1 {
				t.Errorf("target-shaped contexts: got %d, want 1", got)
			}
		})
	}
}
