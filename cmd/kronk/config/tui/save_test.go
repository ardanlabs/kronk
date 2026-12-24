package tui

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/cmd/kronk/config/configfile"
	"github.com/ardanlabs/kronk/cmd/kronk/config/source"
	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/modelconfig"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestSaveToAnotherFileWritesTheWholeEntry(t *testing.T) {
	a := newApp(context.Background(), nil, true)
	a.path = filepath.Join(t.TempDir(), "source.yaml")
	a.section = configfile.SectionModels
	a.entryID = "a/b"
	a.existing = map[string]any{
		"context-window":                 32768,
		"sampling-parameters.max_tokens": 8192,
	}
	a.changes = nil

	dest := filepath.Join(t.TempDir(), "other.yaml")
	msg, ok := a.save(dest)().(savedMsg)
	if !ok || msg.err != nil {
		t.Fatalf("save = %#v", msg)
	}
	if msg.path != dest {
		t.Fatalf("saved to %q, want %q", msg.path, dest)
	}

	doc, err := modelconfig.Load(dest)
	if err != nil {
		t.Fatal(err)
	}

	mc, ok := doc.Models["a/b"]
	if !ok {
		t.Fatal("the entry was not written")
	}
	if mc.PtrContextWindow == nil || *mc.PtrContextWindow != 32768 {
		t.Fatalf("context-window = %v", mc.PtrContextWindow)
	}
	if mc.Sampling.MaxTokens != 8192 {
		t.Fatalf("max_tokens = %d", mc.Sampling.MaxTokens)
	}
}

func TestExistingModelSettingsSurviveEditing(t *testing.T) {
	a := newApp(t.Context(), nil, true)
	a.path = filepath.Join(t.TempDir(), "model_config.yaml")
	const original = `version: 2
models:
  owner/model/CODE:
    # Keep manually tuned values and comments.
    context-window: 65536
    rope-scaling-type: yarn
    rope-freq-scale: 0.6
    yarn-orig-ctx: 24000
    nthreads: 3
    nthreads-batch: 7
    cache-type-k: q8_0
    cache-type-v: f8_e4m3
    ngpu-layers: 4
    image-batch-token-capacity: 1536
    sampling-parameters:
      temperature: 0.37
      seed: 29
    adapters:
      - path: /srv/lora/style.gguf
        scale: 0.6
`
	if err := os.WriteFile(a.path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := modelconfig.Load(a.path)
	if err != nil {
		t.Fatal(err)
	}
	a.doc, a.entryID, a.section = doc, "owner/model/CODE", configfile.SectionModels
	a.choice = source.Choice{ID: "owner/model", Installed: true}
	a.startQuestions(source.Facts{
		ID: a.choice.ID, Endpoint: source.EndpointChat,
		HardwareErr: errors.New("hardware detection unavailable"),
		Info:        models.ModelInfo{HasProjection: true},
		Analysis:    models.Analysis{Model: models.ModelFacts{TrainingContext: 32768}},
	})
	for key, want := range map[string]string{
		"nthreads": "3", "nthreads-batch": "7", "cache-type-v": "f8_e4m3",
		"sampling-parameters.temperature": "0.37", "image-batch-token-capacity": "1536",
		"adapters": "/srv/lora/style.gguf=0.6",
	} {
		if got := a.ans.Value(key); got != want {
			t.Errorf("existing %s = %q, want %q", key, got, want)
		}
	}
	a.openAt(stepQuestions, "nthreads-batch")
	if view := a.View().Content; !strings.Contains(view, "batch processing") || !strings.Contains(view, "7") {
		t.Fatalf("existing batch threads not displayed:\n%s", view)
	}
	a.questionsDone()
	if len(a.changes) != 0 || len(a.problems) != 0 {
		t.Fatalf("unchanged edit: changes=%+v problems=%v", a.changes, a.problems)
	}
	msg := a.save(a.path)().(savedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	data, err := os.ReadFile(a.path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Fatalf("unchanged save rewrote existing settings:\n%s", data)
	}
}

func TestSaveClassicSpeculationEdit(t *testing.T) {
	// Metadata-only files exercise the SDK's installed-model resolver without
	// loading a model or depending on the machine's devices.
	m, err := models.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(m.Path(), "owner", "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var header bytes.Buffer
	for _, v := range []any{
		gguf.Header{Magic: gguf.Magic, Version: gguf.Version, MetadataKvCount: 2},
		uint64(len("general.architecture")), []byte("general.architecture"), gguf.MetadataValueTypeString,
		uint64(len("qwen4exp")), []byte("qwen4exp"),
		uint64(len("qwen4exp.block_count")), []byte("qwen4exp.block_count"), gguf.MetadataValueTypeUInt32, uint32(41),
	} {
		if err := binary.Write(&header, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"target.gguf", "draft.gguf", "mtp-target.gguf", "dspark-target.gguf", "dflash2-target.gguf"} {
		if err := os.WriteFile(filepath.Join(dir, file), header.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.BuildIndex(applog.DiscardLogger, false); err != nil {
		t.Fatal(err)
	}

	const original = `version: 2
models:
  owner/target:
    ngpu-layers: -1
    nseq-max: 1
    speculation: classic
    draft-model:
      model-id: owner/draft
      ndraft: 6
`
	for _, tt := range []struct {
		answer    string
		mode      model.SpeculationMode
		wantID    string
		wantSlots int
	}{
		{"mtp", model.SpeculationMTP, "", 2},
		{"dspark", model.SpeculationDSpark, "", 2},
		{"dflash2", model.SpeculationDFlash2, "", 2},
		{"auto", model.SpeculationAuto, "owner/draft", 1},
		{"", model.SpeculationAuto, "owner/draft", 1}, // Default selection in the form.
	} {
		t.Run("classic-to-"+cmp.Or(tt.answer, "default"), func(t *testing.T) {
			a := newApp(t.Context(), nil, true)
			a.path = filepath.Join(t.TempDir(), "model_config.yaml")
			if err := os.WriteFile(a.path, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			doc, err := modelconfig.Load(a.path)
			if err != nil {
				t.Fatal(err)
			}
			a.doc, a.entryID, a.section = doc, "owner/target", configfile.SectionModels
			a.choice = source.Choice{ID: a.entryID, Installed: true}
			a.startQuestions(source.Facts{
				ID: a.entryID, Endpoint: source.EndpointChat, Drafts: []string{"owner/draft"},
				Info: models.ModelInfo{HasMTP: tt.mode == model.SpeculationMTP},
			})
			*a.ans.Sel["speculation"] = tt.answer
			*a.ans.Sel["nseq-max"] = "2"
			if !a.ans.Applies(a.facts, a.ans.ByKey["draft-model.ndraft"]) {
				t.Error("draft count must remain editable")
			}
			a.questionsDone()
			if len(a.problems) != 0 {
				t.Fatalf("review: %v", a.problems)
			}
			if msg := a.save(a.path)().(savedMsg); msg.err != nil {
				t.Fatal(msg.err)
			}
			saved, err := modelconfig.Load(a.path)
			if err != nil {
				t.Fatal(err)
			}
			mc := saved.Models[a.entryID]
			if d := mc.DraftModel; d == nil || d.ModelID != tt.wantID || d.NDraft != 6 {
				t.Errorf("saved draft: got %+v, want ID %q and count 6", d, tt.wantID)
			}
			if mc.PtrNSeqMax == nil || *mc.PtrNSeqMax != tt.wantSlots {
				t.Errorf("saved slots: got %d, want %d", mc.ToKronkConfig().NSeqMax(), tt.wantSlots)
			}

			cfg, err := m.KronkResolvedConfigWithBudget(a.entryID, saved.Models, models.AutoTuneBudget{SystemRAMBytes: 8 << 30})
			if err != nil {
				t.Fatal(err)
			}
			if cfg.SpeculationMode() != tt.mode || cfg.NSeqMax() != tt.wantSlots {
				t.Errorf("resolved mode/slots: got %s/%d, want %s/%d", cfg.SpeculationMode(), cfg.NSeqMax(), tt.mode, tt.wantSlots)
			}
			if d := cfg.PtrDraftModel; d == nil || d.IsSeparate() != (tt.wantID != "") || d.NDraft != 6 {
				t.Errorf("resolved draft: got %+v, want separate=%t and count 6", d, tt.wantID != "")
			}
			if tt.wantID == "" && cfg.DrafterFile != filepath.Join(dir, tt.answer+"-target.gguf") {
				t.Errorf("resolved companion: got %q, want %s-target.gguf", cfg.DrafterFile, tt.answer)
			}
		})
	}
}
