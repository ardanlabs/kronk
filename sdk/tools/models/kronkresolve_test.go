package models

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"go.yaml.in/yaml/v2"
)

func TestActivationType(t *testing.T) {
	var cfg ModelConfig
	if got := cfg.ToKronkConfig().ActivationType(); got != model.ActivationTypeF32 {
		t.Fatalf("default activation type: got %s, want f32", got)
	}
	for _, tt := range []struct {
		input string
		want  model.ActivationType
	}{
		{"activation-type: bf16", model.ActivationTypeBF16},
		{"cache-type-k: f32", model.ActivationTypeBF16},
		{"activation-type: f32", model.ActivationTypeF32},
	} {
		var override ModelConfig
		if err := yaml.UnmarshalStrict([]byte(tt.input), &override); err != nil {
			t.Fatal(err)
		}
		MergeModelConfig(&cfg, override)
		if got := cfg.ToKronkConfig().ActivationType(); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.input, got, tt.want)
		}
	}
	if err := yaml.Unmarshal([]byte("activation-type: f16"), &cfg); err == nil {
		t.Error("accepted f16 for activations")
	}
}

func TestMoECacheYAML(t *testing.T) {
	var cfg ModelConfig
	if err := yaml.UnmarshalStrict([]byte("moe:\n  mode: experts_cpu\n  cache-size: 1073741824\n  cache-host-size: 5368709120\n  cache-cpu-share: 0.25\n"), &cfg); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	wantHost := int64(5 << 30)
	for _, share := range []float32{0.25, 0} {
		if share == 0 {
			wantHost = 0
			MergeModelConfig(&cfg, ModelConfig{MoE: &model.MoEConfig{
				Mode: model.MoEModeExpertsCPU, PtrCacheSize: new(int64(1 << 30)), PtrCacheCPUShare: new(share),
				PtrCacheHostSize: new(int64(0)),
			}})
		}
		data, err := yaml.Marshal(cfg)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var restored ModelConfig
		if err := yaml.Unmarshal(data, &restored); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		resolved := restored.ToKronkConfig()
		if restored.MoE.PtrCacheCPUShare == nil || resolved.MoECacheCPUShare() != share {
			t.Errorf("CPU share: got %v, want explicit %v", restored.MoE.PtrCacheCPUShare, share)
		}
		if got := resolved.MoECacheSize(); got != 1<<30 {
			t.Errorf("cache budget: got %d, want %d", got, 1<<30)
		}
		if got := resolved.MoECacheHostSize(); restored.MoE.PtrCacheHostSize == nil || got != wantHost {
			t.Errorf("host cache budget: got %d, want explicit %d", got, wantHost)
		}
	}
}

func TestKronkResolvedConfigBasePath(t *testing.T) {
	basePath := t.TempDir()
	t.Setenv("KRONK_BASE_PATH", t.TempDir())
	m, err := NewWithPaths(basePath)
	if err != nil {
		t.Fatalf("NewWithPaths: %v", err)
	}

	modelFile := filepath.Join(m.Path(), "model-Q8_0.gguf")
	if err := os.WriteFile(modelFile, mtpTestHeader(t, 0), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := yaml.Marshal(map[string]Path{
		"example/model-Q8_0": {ModelFiles: []string{modelFile}},
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(m.Path(), indexFile), data, 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	const id = "example/model-Q8_0"
	if _, err := m.KronkResolvedConfigWithBudget(id, nil, AutoTuneBudget{}); err == nil {
		t.Fatal("resolved automatic placement with no GPU")
	}
	cfg, err := m.KronkResolvedConfig(id, map[string]ModelConfig{id: {PtrNGpuLayers: new(-1)}})
	if err != nil {
		t.Fatalf("KronkResolvedConfig: %v", err)
	}
	if cfg.BasePath != basePath {
		t.Errorf("BasePath: got %q, want %q", cfg.BasePath, basePath)
	}
	for _, full := range []*bool{nil, new(false), new(true)} {
		cfg, err := m.KronkResolvedConfig("example/model-Q8_0", map[string]ModelConfig{
			id: {PtrSWAFull: full, PtrNGpuLayers: new(-1), PtrContextWindow: new(4096), PtrNSeqMax: new(2), CacheTypeK: model.GGMLTypeQ8_0},
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		if want := full != nil && *full; cfg.SWAFull() != want {
			t.Errorf("SWAFull: got %t, want %t", cfg.SWAFull(), want)
		}
		if cfg.NGpuLayers() != -1 || cfg.ContextWindow() != 4096 || cfg.NSeqMax() != 2 || cfg.CacheTypeK != model.GGMLTypeQ8_0 || cfg.CacheTypeV != model.GGMLTypeF16 {
			t.Errorf("explicit constraints changed: %s", cfg)
		}
	}
}

func TestKronkResolvedConfigDraftDependencies(t *testing.T) {
	m := newTestModels(t)
	const id, draftID = "owner/target", "owner/draft"
	target := filepath.Join(m.Path(), "target.gguf")
	if err := os.WriteFile(target, mtpTestHeader(t, 0), 0600); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(m.Path(), "mtp.gguf")
	if err := os.WriteFile(broken, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	index, err := yaml.Marshal(map[string]Path{
		id:      {ModelFiles: []string{target}, MTPFile: broken},
		draftID: {ModelFiles: []string{target}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Path(), indexFile), index, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name    string
		mode    model.SpeculationMode
		draft   string
		missing bool
	}{
		{"disabled", model.SpeculationDisabled, "owner/missing", false},
		{"auto classic", model.SpeculationAuto, draftID, false},
		{"forced classic", model.SpeculationClassic, draftID, false},
		{"re-enabled missing draft", model.SpeculationAuto, "owner/missing", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			settings := map[string]ModelConfig{id: {Speculation: tt.mode, PtrNGpuLayers: new(-1), DraftModel: &DraftModelConfig{ModelID: tt.draft}}}
			budget := AutoTuneBudget{SystemRAMBytes: 8 << 30}
			cfg, err := m.KronkResolvedConfigWithBudget(id, settings, budget)
			if tt.missing {
				if !errors.Is(err, ErrModelNotFound) {
					t.Errorf("draft lookup: got %v, want ErrModelNotFound", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.DrafterFile != "" {
				t.Errorf("got unused companion %q", cfg.DrafterFile)
			}
			view, err := m.ResolvedModelConfigWithBudget(id, settings, budget)
			if err != nil || view.DraftModel == nil || view.DraftModel.ModelID != tt.draft {
				t.Errorf("draft settings: got %+v, %v, want %s", view.DraftModel, err, tt.draft)
			}
			if separate := cfg.PtrDraftModel != nil && cfg.PtrDraftModel.IsSeparate(); separate != (tt.mode != model.SpeculationDisabled) {
				t.Errorf("separate draft: got %t in %s", separate, tt.mode)
			}
		})
	}
}

func TestResolveAdapters(t *testing.T) {
	basePath := t.TempDir()
	m := Models{basePath: basePath}

	idPath := filepath.Join(basePath, "lora", "acme", "support.gguf")
	if err := os.MkdirAll(filepath.Dir(idPath), 0755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(idPath, []byte("adapter"), 0600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	plainIDPath := filepath.Join(basePath, "lora", "support.gguf")
	if err := os.WriteFile(plainIDPath, []byte("adapter"), 0600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	externalPath := filepath.Join(t.TempDir(), "external.gguf")
	if err := os.WriteFile(externalPath, []byte("adapter"), 0600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	directoryPath := filepath.Join(basePath, "directory.gguf")
	if err := os.Mkdir(directoryPath, 0755); err != nil {
		t.Fatalf("Mkdir() error = %v", err)
	}

	zero := float32(0)
	tests := []struct {
		name      string
		adapters  []AdapterConfig
		wantPath  string
		wantScale float32
		wantErr   string
	}{
		{
			name:      "id resolves under lora folder with default scale",
			adapters:  []AdapterConfig{{ID: "acme/support"}},
			wantPath:  idPath,
			wantScale: 1,
		},
		{
			name:      "id without organization resolves under lora folder",
			adapters:  []AdapterConfig{{ID: "support"}},
			wantPath:  plainIDPath,
			wantScale: 1,
		},
		{
			name:      "absolute path preserves explicit zero scale",
			adapters:  []AdapterConfig{{Path: externalPath, PtrScale: &zero}},
			wantPath:  externalPath,
			wantScale: 0,
		},
		{name: "id and path are mutually exclusive", adapters: []AdapterConfig{{ID: "acme/support", Path: externalPath}}, wantErr: "exactly one"},
		{name: "id is required when path is absent", adapters: []AdapterConfig{{}}, wantErr: "exactly one"},
		{name: "id rejects traversal", adapters: []AdapterConfig{{ID: "../support"}}, wantErr: "invalid path component"},
		{name: "id rejects extension", adapters: []AdapterConfig{{ID: "acme/support.gguf"}}, wantErr: "omit the .gguf extension"},
		{name: "path must be absolute", adapters: []AdapterConfig{{Path: "support.gguf"}}, wantErr: "must be absolute"},
		{name: "adapter must exist", adapters: []AdapterConfig{{Path: filepath.Join(basePath, "missing.gguf")}}, wantErr: "no such file"},
		{name: "adapter must be a regular file", adapters: []AdapterConfig{{Path: directoryPath}}, wantErr: "not a regular file"},
		{name: "scale must be finite", adapters: []AdapterConfig{{Path: externalPath, PtrScale: new(float32(math.NaN()))}}, wantErr: "must be finite"},
		{name: "duplicate paths are rejected", adapters: []AdapterConfig{{Path: externalPath}, {Path: externalPath}}, wantErr: "duplicate adapter path"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.resolveAdapters(tt.adapters)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("resolveAdapters() error = %v, want error containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveAdapters() error = %v", err)
			}
			if len(got) != 1 {
				t.Fatalf("resolveAdapters() returned %d adapters, want 1", len(got))
			}
			if got[0].Path != tt.wantPath {
				t.Errorf("Path = %q, want %q", got[0].Path, tt.wantPath)
			}
			if got[0].Scale != tt.wantScale {
				t.Errorf("Scale = %g, want %g", got[0].Scale, tt.wantScale)
			}
		})
	}
}

func TestAdapterConfigYAML(t *testing.T) {
	data := []byte(`test-model:
  adapters:
    - id: acme/support
    - path: /opt/adapters/legal.gguf
      scale: 0
`)

	var configs map[string]ModelConfig
	if err := yaml.Unmarshal(data, &configs); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	adapters := configs["test-model"].Adapters
	if len(adapters) != 2 {
		t.Fatalf("Adapters length = %d, want 2", len(adapters))
	}
	if adapters[0].ID != "acme/support" {
		t.Errorf("Adapters[0].ID = %q, want %q", adapters[0].ID, "acme/support")
	}
	if adapters[0].PtrScale != nil {
		t.Errorf("Adapters[0].PtrScale = %v, want nil", adapters[0].PtrScale)
	}
	if adapters[1].Path != "/opt/adapters/legal.gguf" {
		t.Errorf("Adapters[1].Path = %q, want %q", adapters[1].Path, "/opt/adapters/legal.gguf")
	}
	if adapters[1].PtrScale == nil || *adapters[1].PtrScale != 0 {
		t.Errorf("Adapters[1].PtrScale = %v, want pointer to 0", adapters[1].PtrScale)
	}
}

func TestMergeModelConfigAdapters(t *testing.T) {
	dst := ModelConfig{Adapters: []AdapterConfig{{ID: "old"}}}
	src := ModelConfig{Adapters: []AdapterConfig{{ID: "new"}}}

	MergeModelConfig(&dst, src)

	if len(dst.Adapters) != 1 || dst.Adapters[0].ID != "new" {
		t.Errorf("Adapters = %+v, want replacement adapter", dst.Adapters)
	}
}

func TestModelConfigProjectorDevice(t *testing.T) {
	data := []byte(`test-model:
  proj-device: CUDA1
  proj-on-cpu: false
`)

	var configs map[string]ModelConfig
	if err := yaml.Unmarshal(data, &configs); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	cfg := configs["test-model"]
	resolved := cfg.ToKronkConfig()
	if resolved.ProjDevice != "CUDA1" {
		t.Errorf("ProjDevice = %q, want %q", resolved.ProjDevice, "CUDA1")
	}
	if resolved.PtrProjOnCPU == nil || *resolved.PtrProjOnCPU {
		t.Errorf("PtrProjOnCPU = %v, want pointer to false", resolved.PtrProjOnCPU)
	}

	MergeModelConfig(&cfg, ModelConfig{ProjDevice: "CUDA2", PtrProjOnCPU: new(true)})
	if cfg.ProjDevice != "CUDA2" {
		t.Errorf("merged ProjDevice = %q, want %q", cfg.ProjDevice, "CUDA2")
	}
	if cfg.PtrProjOnCPU == nil || !*cfg.PtrProjOnCPU {
		t.Errorf("merged PtrProjOnCPU = %v, want pointer to true", cfg.PtrProjOnCPU)
	}
}

func TestModelConfigChatTemplateKwargs(t *testing.T) {
	data := []byte(`test-model:
  chat-template-kwargs:
    preserve_thinking: true
    custom_mode: configured
    nested:
      modes:
        - name: precise
`)

	var configs map[string]ModelConfig
	if err := yaml.Unmarshal(data, &configs); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	cfg := configs["test-model"]
	if got := cfg.ChatTemplateKwargs["preserve_thinking"]; got != true {
		t.Errorf("preserve_thinking = %v, want true", got)
	}

	resolved := cfg.ToKronkConfig()
	if got := resolved.ChatTemplateKwargs["custom_mode"]; got != "configured" {
		t.Errorf("ChatTemplateKwargs custom_mode = %v, want configured", got)
	}
	nested, ok := resolved.ChatTemplateKwargs["nested"].(model.D)
	if !ok {
		t.Fatalf("resolved nested = %T, want model.D", resolved.ChatTemplateKwargs["nested"])
	}
	modes, ok := nested["modes"].([]any)
	if !ok || len(modes) != 1 {
		t.Fatalf("resolved nested modes = %T(%v), want one-element []any", nested["modes"], nested["modes"])
	}
	mode, ok := modes[0].(model.D)
	if !ok || mode["name"] != "precise" {
		t.Errorf("resolved nested mode = %T(%v), want name precise", modes[0], modes[0])
	}

	resolved.ChatTemplateKwargs["custom_mode"] = "mutated"
	mode["name"] = "mutated"
	if got := cfg.ChatTemplateKwargs["custom_mode"]; got != "configured" {
		t.Errorf("source custom_mode mutated: got %v, want configured", got)
	}
	sourceNested := cfg.ChatTemplateKwargs["nested"].(map[string]any)
	sourceMode := sourceNested["modes"].([]any)[0].(map[string]any)
	if got := sourceMode["name"]; got != "precise" {
		t.Errorf("source nested mode mutated: got %v, want precise", got)
	}
}

func TestMergeModelConfigChatTemplateKwargs(t *testing.T) {
	dst := ModelConfig{ChatTemplateKwargs: ChatTemplateKwargs{
		"preserve_thinking": false,
		"base_only":         true,
	}}
	src := ModelConfig{ChatTemplateKwargs: ChatTemplateKwargs{
		"preserve_thinking": true,
		"nested": map[string]any{
			"mode": "source",
		},
	}}

	MergeModelConfig(&dst, src)

	if got := dst.ChatTemplateKwargs["preserve_thinking"]; got != true {
		t.Errorf("preserve_thinking = %v, want true", got)
	}
	if got := dst.ChatTemplateKwargs["base_only"]; got != true {
		t.Errorf("base_only = %v, want true", got)
	}
	dst.ChatTemplateKwargs["preserve_thinking"] = false
	dst.ChatTemplateKwargs["nested"].(model.D)["mode"] = "mutated"
	if got := src.ChatTemplateKwargs["preserve_thinking"]; got != true {
		t.Errorf("source preserve_thinking mutated: got %v, want true", got)
	}
	if got := src.ChatTemplateKwargs["nested"].(map[string]any)["mode"]; got != "source" {
		t.Errorf("source nested mode mutated: got %v, want source", got)
	}
}

func TestChatTemplateKwargsRejectsNonStringNestedKey(t *testing.T) {
	data := []byte(`test-model:
  chat-template-kwargs:
    nested:
      1: invalid
`)

	var configs map[string]ModelConfig
	if err := yaml.Unmarshal(data, &configs); err == nil {
		t.Fatal("Unmarshal() error = nil, want non-string key error")
	}
}

func TestModelConfigLoadMode(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want model.LoadMode
	}{
		{"auto", "auto", model.LoadModeAuto},
		{"mlock", "mlock", model.LoadModeMLock},
		{"mmap mlock", "mmap+mlock", model.LoadModeMMapMLock},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := []byte("test-model:\n  load-mode: " + tt.yaml + "\n")

			var configs map[string]ModelConfig
			if err := yaml.Unmarshal(data, &configs); err != nil {
				t.Fatalf("Unmarshal() error = %v", err)
			}

			cfg := configs["test-model"]
			if cfg.PtrLoadMode == nil || *cfg.PtrLoadMode != tt.want {
				t.Fatalf("PtrLoadMode = %v, want pointer to %v", cfg.PtrLoadMode, tt.want)
			}
			if got := cfg.ToKronkConfig().LoadMode; got != tt.want {
				t.Errorf("ToKronkConfig().LoadMode = %v, want %v", got, tt.want)
			}
		})
	}

	if got := (ModelConfig{}).ToKronkConfig().LoadMode; got != model.LoadModeAuto {
		t.Errorf("default ToKronkConfig().LoadMode = %v, want %v", got, model.LoadModeAuto)
	}

	mmap := model.LoadModeMMap
	dst := ModelConfig{PtrLoadMode: new(model.LoadModeDirectIO)}
	MergeModelConfig(&dst, ModelConfig{PtrLoadMode: &mmap})
	if dst.PtrLoadMode == nil || *dst.PtrLoadMode != model.LoadModeMMap {
		t.Errorf("merged PtrLoadMode = %v, want pointer to mmap", dst.PtrLoadMode)
	}
}

func TestModelConfigKVCacheOffload(t *testing.T) {
	base := model.KVCacheOffload{Enabled: true, Directory: "/srv/kv"}
	for _, tt := range []struct {
		input string
		want  model.KVCacheOffload
	}{
		{"{}", base},
		{"kv-cache-offload:\n  enabled: false", model.KVCacheOffload{}},
		{"kv-cache-offload:\n  enabled: true", model.KVCacheOffload{Enabled: true}},
		{"kv-cache-offload:\n  enabled: true\n  directory: /tmp/kv", model.KVCacheOffload{Enabled: true, Directory: "/tmp/kv"}},
	} {
		var override ModelConfig
		if err := yaml.UnmarshalStrict([]byte(tt.input), &override); err != nil {
			t.Fatal(err)
		}
		cfg := ModelConfig{PtrKVCacheOffload: new(base)}
		MergeModelConfig(&cfg, override)
		data, err := yaml.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var restored ModelConfig
		if err := yaml.UnmarshalStrict(data, &restored); err != nil {
			t.Fatal(err)
		}
		if got := restored.ToKronkConfig(); got.PtrKVCacheOffload == nil || got.KVCacheOffload() != tt.want {
			t.Errorf("%s: got %+v, want %+v", tt.input, got.PtrKVCacheOffload, tt.want)
		}
	}
}

func TestModelConfigKVCacheMode(t *testing.T) {
	base := ModelConfig{PtrKVCacheMode: new(model.KVCacheShared)}
	for _, tt := range []struct {
		input string
		want  model.KVCacheMode
	}{
		{"{}", model.KVCacheShared},
		{"kv-cache-mode: partitioned", model.KVCachePartitioned},
		{"kv-cache-mode: shared", model.KVCacheShared},
	} {
		var override ModelConfig
		if err := yaml.Unmarshal([]byte(tt.input), &override); err != nil {
			t.Fatal(err)
		}
		cfg := base
		MergeModelConfig(&cfg, override)
		if got := cfg.ToKronkConfig().KVCacheMode(); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.input, got, tt.want)
		}
		data, err := yaml.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var restored ModelConfig
		if err := yaml.Unmarshal(data, &restored); err != nil || restored.ToKronkConfig().KVCacheMode() != tt.want {
			t.Fatalf("YAML round trip: got %q, error %v, want %q", restored.ToKronkConfig().KVCacheMode(), err, tt.want)
		}
	}
	var cfg ModelConfig
	if err := yaml.Unmarshal([]byte("kv-cache-mode: invalid"), &cfg); err == nil {
		t.Fatal("invalid mode accepted")
	}
	if got := (ModelConfig{}).ToKronkConfig().KVCacheMode(); got != model.KVCachePartitioned {
		t.Errorf("default mode: got %q, want partitioned", got)
	}
}

func TestModelConfigLazyMode(t *testing.T) {
	for _, tt := range []struct {
		input string
		want  model.LazyMode
	}{
		{"auto", model.LazyModeAuto},
		{"off", model.LazyModeOff},
		{"on", model.LazyModeOn},
	} {
		t.Run(tt.input, func(t *testing.T) {
			var configs map[string]ModelConfig
			if err := yaml.Unmarshal([]byte("test-model:\n  lazy-mode: "+tt.input+"\n"), &configs); err != nil {
				t.Fatal(err)
			}
			cfg := configs["test-model"]
			if cfg.PtrLazyMode == nil || cfg.ToKronkConfig().LazyMode != tt.want {
				t.Fatalf("YAML lazy mode: got %v, want %v", cfg.PtrLazyMode, tt.want)
			}
			// Explicit auto (the Go zero value) must override a non-default.
			dst := ModelConfig{PtrLazyMode: new(model.LazyModeOn)}
			MergeModelConfig(&dst, cfg)
			MergeModelConfig(&dst, ModelConfig{})
			if dst.ToKronkConfig().LazyMode != tt.want {
				t.Fatalf("merged lazy mode: got %v, want %v", dst.ToKronkConfig().LazyMode, tt.want)
			}
			encoded, err := yaml.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			var decoded ModelConfig
			if err := yaml.Unmarshal(encoded, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded.PtrLazyMode == nil || decoded.ToKronkConfig().LazyMode != tt.want {
				t.Fatalf("round-trip lazy mode: got %v, want %v", decoded.PtrLazyMode, tt.want)
			}
		})
	}
	if got := (ModelConfig{}).ToKronkConfig().LazyMode; got != model.LazyModeAuto {
		t.Fatalf("default lazy mode: got %v, want auto", got)
	}
	var cfg ModelConfig
	if err := yaml.Unmarshal([]byte("lazy-mode: mmap\n"), &cfg); err == nil {
		t.Fatal("invalid YAML lazy mode accepted")
	}
}

func TestModelConfigAdmissionAndQueue(t *testing.T) {
	data := []byte(`test-model:
  admission-timeout: 3m
  imc-session-capacity: 8
  prefill-batch-size: 4096
  prefill-batch-size-while-generating: 512
  physical-batch-size: 512
  image-batch-token-capacity: 1120
  image-token-budget: 768
  queue-depth: 2
`)

	var configs map[string]ModelConfig
	if err := yaml.Unmarshal(data, &configs); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	cfg := configs["test-model"]
	kronkCfg := cfg.ToKronkConfig()
	if got := kronkCfg.AdmissionTimeout(); got != 3*time.Minute {
		t.Errorf("AdmissionTimeout() = %s, want %s", got, 3*time.Minute)
	}
	if got := kronkCfg.QueueDepth(); got != 2 {
		t.Errorf("QueueDepth() = %d, want 2", got)
	}
	if !kronkCfg.IMCRAMCopy() {
		t.Error("IMCRAMCopy() should default to true")
	}
	if got := kronkCfg.IMCSessionCapacity(); got != 8 {
		t.Errorf("IMCSessionCapacity() = %d, want 8", got)
	}
	if got := kronkCfg.PrefillBatchSize(); got != 4096 {
		t.Errorf("PrefillBatchSize() = %d, want 4096", got)
	}
	if got := kronkCfg.PrefillBatchSizeWhileGenerating(); got != 512 {
		t.Errorf("PrefillBatchSizeWhileGenerating() = %d, want 512", got)
	}
	if got := kronkCfg.PhysicalBatchSize(); got != 512 {
		t.Errorf("PhysicalBatchSize: got %d, want 512", got)
	}
	if got := kronkCfg.ImageBatchTokenCapacity(); got != 1120 {
		t.Errorf("ImageBatchTokenCapacity() = %d, want 1120", got)
	}
	if got := kronkCfg.ImageTokenBudget(); got != 768 {
		t.Errorf("ImageTokenBudget() = %d, want 768", got)
	}

	overrideTimeout := Duration(45 * time.Second)
	overrideDepth := 4
	overridePrefillBatchSize := 1024
	overrideSessions := 10
	MergeModelConfig(&cfg, ModelConfig{
		PtrAdmissionTimeout:                &overrideTimeout,
		PtrIMCRAMCopy:                      new(false),
		PtrIMCSessionCapacity:              &overrideSessions,
		PtrPrefillBatchSize:                &overridePrefillBatchSize,
		PtrPrefillBatchSizeWhileGenerating: new(256),
		PtrPhysicalBatchSize:               new(256),
		PtrImageBatchTokenCapacity:         new(0),
		PtrImageTokenBudget:                new(1536),
		PtrQueueDepth:                      &overrideDepth,
	})
	kronkCfg = cfg.ToKronkConfig()
	if got := kronkCfg.AdmissionTimeout(); got != 45*time.Second {
		t.Errorf("merged AdmissionTimeout() = %s, want %s", got, 45*time.Second)
	}
	if got := kronkCfg.QueueDepth(); got != 4 {
		t.Errorf("merged QueueDepth() = %d, want 4", got)
	}
	if got := kronkCfg.IMCSessionCapacity(); got != 10 {
		t.Errorf("merged IMCSessionCapacity() = %d, want 10", got)
	}
	if got := kronkCfg.PrefillBatchSize(); got != 1024 {
		t.Errorf("merged PrefillBatchSize() = %d, want 1024", got)
	}
	MergeModelConfig(&cfg, ModelConfig{})
	encoded, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var decoded ModelConfig
	if err := yaml.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ToKronkConfig().IMCRAMCopy() {
		t.Error("merged round-trip lost explicit imc-ram-copy: false")
	}
	if got := decoded.ToKronkConfig().PrefillBatchSizeWhileGenerating(); got != 256 {
		t.Errorf("merged round-trip contention limit: got %d, want 256", got)
	}
	if got := kronkCfg.PhysicalBatchSize(); got != 256 {
		t.Errorf("merged PhysicalBatchSize: got %d, want 256", got)
	}
	if got := kronkCfg.ImageBatchTokenCapacity(); got != 0 || kronkCfg.PtrImageBatchTokenCapacity == nil {
		t.Errorf("merged ImageBatchTokenCapacity() = %d, want explicit zero", got)
	}
	if got := kronkCfg.ImageTokenBudget(); got != 1536 {
		t.Errorf("merged ImageTokenBudget() = %d, want 1536", got)
	}
}

func TestModelConfigSpeculation(t *testing.T) {
	data := []byte(`test-model:
  speculation: disabled
`)

	var configs map[string]ModelConfig
	if err := yaml.Unmarshal(data, &configs); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	cfg := configs["test-model"]
	if got := cfg.ToKronkConfig().SpeculationMode(); got != model.SpeculationDisabled {
		t.Errorf("SpeculationMode() = %q, want %q", got, model.SpeculationDisabled)
	}

	MergeModelConfig(&cfg, ModelConfig{Speculation: model.SpeculationMTP})
	if got := cfg.ToKronkConfig().SpeculationMode(); got != model.SpeculationMTP {
		t.Errorf("merged SpeculationMode() = %q, want %q", got, model.SpeculationMTP)
	}
}

func TestModelConfigFlashAttentionPresence(t *testing.T) {
	unset := ModelConfig{}.ToKronkConfig()
	if unset.PtrFlashAttention != nil {
		t.Errorf("unset PtrFlashAttention: got %v, want nil", unset.PtrFlashAttention)
	}

	enabled := model.FlashAttentionEnabled
	explicit := ModelConfig{FlashAttention: &enabled}.ToKronkConfig()
	if explicit.PtrFlashAttention == nil {
		t.Fatal("explicit PtrFlashAttention: got nil, want enabled")
	}
	if explicit.FlashAttention() != model.FlashAttentionEnabled {
		t.Errorf("FlashAttention: got %s, want enabled", explicit.FlashAttention())
	}
}

func TestModelConfigLeavesSamplingDefaultsUnset(t *testing.T) {
	unset := ModelConfig{}.ToKronkConfig()
	if got := unset.DefaultParams.TopK; got != 0 {
		t.Errorf("unset TopK: got %d, want 0 for GGUF resolution", got)
	}
	if got := unset.DefaultParams.Temperature; got != 0 {
		t.Errorf("unset Temperature: got %v, want 0 for GGUF resolution", got)
	}

	explicit := ModelConfig{
		Sampling: SamplingConfig{
			TopK:        20,
			Temperature: 0.6,
		},
	}.ToKronkConfig()
	if got, want := explicit.DefaultParams.TopK, int32(20); got != want {
		t.Errorf("explicit TopK: got %d, want %d", got, want)
	}
	if got, want := explicit.DefaultParams.Temperature, float32(0.6); got != want {
		t.Errorf("explicit Temperature: got %v, want %v", got, want)
	}
}

func TestModelConfigMaxReasoningTokens(t *testing.T) {
	var cfg ModelConfig
	if err := yaml.Unmarshal([]byte("sampling-parameters:\n  max_reasoning_tokens: 2048\n"), &cfg); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	cfg.Sampling = mergeSampling(SamplingConfig{MaxReasoningTokens: 512}, cfg.Sampling)
	if got := cfg.ToKronkConfig().DefaultParams.MaxReasoningTokens; got != 2048 {
		t.Errorf("MaxReasoningTokens: got %d, want 2048", got)
	}
}

func TestModelConfigSamplingSeed(t *testing.T) {
	data := []byte(`test-model:
  sampling-parameters:
    seed: 0
`)

	var configs map[string]ModelConfig
	if err := yaml.Unmarshal(data, &configs); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	seed := configs["test-model"].ToKronkConfig().DefaultParams.Seed
	if seed == nil || *seed != 0 {
		t.Errorf("Seed = %v, want pointer to 0", seed)
	}

	baseSeed := uint32(99)
	merged := mergeSampling(
		SamplingConfig{Seed: &baseSeed},
		configs["test-model"].Sampling,
	)
	if merged.Seed == nil || *merged.Seed != 0 {
		t.Errorf("merged Seed = %v, want pointer to 0", merged.Seed)
	}
}

func TestSamplingConfigWithMetadataDefaults(t *testing.T) {
	metadata := map[string]string{
		"general.sampling.temp":  "1.0",
		"general.sampling.top_k": "20",
		"general.sampling.top_p": "0.95",
	}

	got := (SamplingConfig{Temperature: 0.6}).WithMetadataDefaults(metadata)

	if want := float32(0.6); got.Temperature != want {
		t.Errorf("Temperature: got %v, want configured value %v", got.Temperature, want)
	}
	if want := int32(20); got.TopK != want {
		t.Errorf("TopK: got %d, want GGUF value %d", got.TopK, want)
	}
	if want := float32(0.95); got.TopP != want {
		t.Errorf("TopP: got %v, want GGUF value %v", got.TopP, want)
	}
	if want := int32(-1); got.DryPenaltyLast != want {
		t.Errorf("DryPenaltyLast: got %d, want Kronk fallback %d", got.DryPenaltyLast, want)
	}
	if got.EnableThinking != "" {
		t.Errorf("EnableThinking: got %q, want template default", got.EnableThinking)
	}
	if got.ReasoningEffort != "" {
		t.Errorf("ReasoningEffort: got %q, want template default", got.ReasoningEffort)
	}
	explicit := (SamplingConfig{ReasoningEffort: model.ReasoningEffortHigh}).WithMetadataDefaults(metadata)
	if explicit.ReasoningEffort != model.ReasoningEffortHigh {
		t.Errorf("explicit ReasoningEffort: got %q, want %q", explicit.ReasoningEffort, model.ReasoningEffortHigh)
	}

	malformed := (SamplingConfig{}).WithMetadataDefaults(map[string]string{
		"general.sampling.temp":  "1e100",
		"general.sampling.top_p": "NaN",
	})
	if want := float32(model.DefTemp); malformed.Temperature != want {
		t.Errorf("malformed Temperature: got %v, want Kronk fallback %v", malformed.Temperature, want)
	}
	if want := float32(model.DefTopP); malformed.TopP != want {
		t.Errorf("malformed TopP: got %v, want Kronk fallback %v", malformed.TopP, want)
	}
}

func TestSamplingConfigWithDefaultsLeavesThinkingAndEffortUnset(t *testing.T) {
	got := (SamplingConfig{}).WithDefaults()
	if got.EnableThinking != "" {
		t.Errorf("EnableThinking: got %q, want template default", got.EnableThinking)
	}
	if got.ReasoningEffort != "" {
		t.Errorf("ReasoningEffort: got %q, want template default", got.ReasoningEffort)
	}

	got = (SamplingConfig{ReasoningEffort: model.ReasoningEffortLow}).WithDefaults()
	if got.ReasoningEffort != model.ReasoningEffortLow {
		t.Errorf("explicit ReasoningEffort: got %q, want %q", got.ReasoningEffort, model.ReasoningEffortLow)
	}
}
