package model

import (
	"path/filepath"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
)

func TestSpeculativeContextCount(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want int64
	}{
		{name: "target only", cfg: Config{}, want: 1},
		{name: "separate draft estimated independently", cfg: Config{PtrDraftModel: &DraftModelConfig{ModelFiles: []string{"draft.gguf"}}}, want: 1},
		{name: "auto classic ignores companion", cfg: Config{PtrDraftModel: &DraftModelConfig{ModelFiles: []string{"draft.gguf"}}, DrafterFile: "mtp.gguf"}, want: 1},
		{name: "companion MTP", cfg: Config{DrafterFile: "mtp.gguf"}, want: 2},
		{name: "disabled", cfg: Config{Speculation: SpeculationDisabled, DrafterFile: "mtp.gguf"}, want: 1},
		{name: "classic ignores companion", cfg: Config{Speculation: SpeculationClassic, DrafterFile: "mtp.gguf"}, want: 1},
		{name: "DSpark execution gated", cfg: Config{Speculation: SpeculationDSpark, DrafterFile: "sidecar.gguf"}, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SpeculativeContextCount(tt.cfg); got != tt.want {
				t.Errorf("SpeculativeContextCount: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestPreparedDraftDependencies(t *testing.T) {
	draft := &DraftModelConfig{ModelFiles: []string{"classic.gguf"}, NDraft: 5, Devices: []string{"GPU1"}}
	for _, mode := range []SpeculationMode{SpeculationAuto, SpeculationClassic, SpeculationDisabled} {
		t.Run(mode.String(), func(t *testing.T) {
			cfg := Config{Speculation: mode, ModelFiles: []string{"target.gguf"}, DrafterFile: "mtp.gguf", PtrDraftModel: draft}
			prepared, err := ResolveCompanionConfig(t.Context(), nil, cfg)
			if err != nil {
				t.Fatal(err)
			}
			wantRows := int64(6)
			if mode == SpeculationDisabled {
				wantRows = 1
				if prepared.PtrDraftModel != nil {
					t.Error("disabled mode retained draft devices")
				}
			} else if prepared.PtrDraftModel == nil || !prepared.PtrDraftModel.IsSeparate() {
				t.Error("lost classic draft")
			}
			if prepared.DrafterFile != "" || SpeculativeContextCount(prepared) != 1 || RecurrentStateCopies(prepared, true) != 1 || RecurrentStateCopies(prepared, false) != wantRows {
				t.Errorf("got companion %q, contexts %d, embedded rows %d, rows %d, want no companion, 1, 1, %d", prepared.DrafterFile, SpeculativeContextCount(prepared), RecurrentStateCopies(prepared, true), RecurrentStateCopies(prepared, false), wantRows)
			}
		})
	}
}

func TestPreparedMTPFallback(t *testing.T) {
	dir := t.TempDir()
	target, draft := filepath.Join(dir, "target.gguf"), filepath.Join(dir, "mtp.gguf")
	writeTestGGUF(t, target, map[string]any{"general.architecture": "llama"})
	cfg := Config{ModelFiles: []string{target}, DrafterFile: draft}
	unknown, err := ResolveCompanionConfig(t.Context(), nil, cfg)
	if err != nil || SpeculativeContextCount(unknown) != 2 {
		t.Fatalf("unreadable companion: got %d contexts, %v, want conservative estimate", SpeculativeContextCount(unknown), err)
	}
	writeTestGGUF(t, draft, map[string]any{"general.architecture": "qwen4exp", "qwen4exp.nextn_predict_layers": uint32(1), "qwen4exp.block_count": uint32(49)})
	prepared, err := ResolveCompanionConfig(t.Context(), nil, cfg)
	if err != nil || SpeculativeContextCount(prepared) != 1 || RecurrentStateCopies(prepared, false) != 1 {
		t.Fatalf("rejected companion: got %d contexts, %d rows, %v, want target only", SpeculativeContextCount(prepared), RecurrentStateCopies(prepared, false), err)
	}
	cfg.Speculation = SpeculationMTP
	if _, err := ResolveCompanionConfig(t.Context(), nil, cfg); err == nil {
		t.Error("forced MTP accepted an incompatible companion")
	}
	writeTestGGUF(t, target, map[string]any{"general.architecture": "qwen4exp", "qwen4exp.nextn_predict_layers": uint32(1), "qwen4exp.block_count": uint32(49)})
	m := Model{cfg: prepared}
	if err := m.prepareModelConfig(t.Context()); err == nil {
		t.Error("load accepted a new embedded head after planning target-only generation")
	}
}

func TestSpeculationMemoryUsesSelectedPlan(t *testing.T) {
	for _, tt := range []struct {
		name                     string
		plan                     speculation.Plan
		contexts, rows, embedded int64
	}{
		{"embedded", speculation.Plan{Source: speculation.SourceMTP, MTPArtifact: mtpArtifactEmbedded, Available: true, NDraft: 4}, 1, 1, 5},
		{"companion", speculation.Plan{Source: speculation.SourceMTP, MTPArtifact: mtpArtifactCompanion, Available: true, NDraft: 4}, 2, 5, 1},
		{"unavailable", speculation.Plan{Source: speculation.SourceMTP, MTPArtifact: mtpArtifactCompanion, NDraft: 4}, 1, 1, 1},
		{"capped DSpark", speculation.Plan{Source: speculation.SourceDSpark, Available: true, NDraft: 2}, 1, 3, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{DrafterFile: filepath.Join(t.TempDir(), "missing.gguf"), speculationPlan: tt.plan, PtrDraftModel: &DraftModelConfig{NDraft: 12}}
			if contexts, rows, embedded := SpeculativeContextCount(cfg), RecurrentStateCopies(cfg, false), RecurrentStateCopies(cfg, true); contexts != tt.contexts || rows != tt.rows || embedded != tt.embedded {
				t.Errorf("contexts/rows/embedded: got %d/%d/%d, want %d/%d/%d", contexts, rows, embedded, tt.contexts, tt.rows, tt.embedded)
			}
			_, err := CompanionMemory(cfg, vram.Config{})
			if (err != nil) != (tt.plan.Source == speculation.SourceDSpark) {
				t.Errorf("missing companion: got %v, want error only for selected independent context", err)
			}
		})
	}
}
