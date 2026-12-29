package pool

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/pool/engine"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestPrepareClassicBatchLimits(t *testing.T) {
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 1 << 30}})
	if err != nil {
		t.Fatal(err)
	}
	l := newLlama(nil, nil, nil, rm, devices.Devices{}, false)
	const last = math.MaxInt32 - model.DefaultPrefillBatchSize - 1
	for _, tt := range []struct {
		name    string
		mode    model.SpeculationMode
		nDraft  int
		wantErr bool
	}{
		{"last logical batch", model.SpeculationAuto, last, false},
		{"prefill exceeds batch", model.SpeculationClassic, last + 1, true},
		{"row count exceeds int32", model.SpeculationAuto, math.MaxInt32, true},
		{"row count wraps", model.SpeculationClassic, math.MaxInt, true},
		{"disabled ignores count", model.SpeculationDisabled, math.MaxInt, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := model.Config{
				ModelFiles: []string{"target.gguf"}, Speculation: tt.mode,
				PtrDraftModel: &model.DraftModelConfig{ModelFiles: []string{"draft.gguf"}, NDraft: tt.nDraft},
			}
			prepared, err := l.Prepare(t.Context(), loader.LoadRequest{Custom: cfg})
			if (err != nil) != tt.wantErr {
				t.Fatalf("Prepare: got %v, wantErr %t", err, tt.wantErr)
			}
			if err == nil && tt.mode != model.SpeculationDisabled {
				cfg = prepared.(model.Config)
				rows := model.RecurrentStateCopies(cfg, false)
				if batch, _ := cfg.GenerationBatchSizes(int(rows), false); batch != math.MaxInt32 {
					t.Errorf("logical batch: got %d, want %d", batch, math.MaxInt32)
				}
			}
		})
	}
}

func TestPrepareSpeechConfiguration(t *testing.T) {
	mdls, err := models.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(mdls.Path(), "test", "family")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	// Metadata-only fixtures deliberately cannot support generic chat analysis.
	// Speech resolution must still succeed without invoking its fallback sizing.
	for _, kind := range []string{"speech", "chat"} {
		metadata := map[string]string{"general.architecture": "gpt2", "general.tags": kind}
		if kind == "speech" {
			metadata["general.tags"] = "[text-to-speech]"
		}
		var data bytes.Buffer
		write := func(value any) {
			t.Helper()
			if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
				t.Fatal(err)
			}
		}
		write(gguf.Magic)
		write(uint32(3))
		write(uint64(0))
		write(uint64(len(metadata)))
		for key, value := range metadata {
			write(uint64(len(key)))
			write([]byte(key))
			write(gguf.MetadataValueTypeString)
			write(uint64(len(value)))
			write([]byte(value))
		}
		if err := os.WriteFile(filepath.Join(dir, kind+".gguf"), data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	log := func(context.Context, string, ...any) {}
	if err := mdls.BuildIndex(log, false); err != nil {
		t.Fatal(err)
	}
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 1 << 30, UnifiedMemory: true}})
	if err != nil {
		t.Fatal(err)
	}
	l := newLlama(log, mdls, map[string]models.ModelConfig{"test/speech": {PtrNSeqMax: new(3)}}, rm, devices.Devices{}, false)
	path := filepath.Join(dir, "speech.gguf")
	custom := model.Config{ModelFiles: []string{path}, PtrNSeqMax: new(3), PtrSpeech: &model.SpeechConfig{MaxFrames: 137}}
	catalog, err := mdls.KronkResolvedConfigWithBudget("test/speech", l.modelConfig, models.AutoTuneBudget{}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []model.Config{catalog, custom} {
		req := loader.LoadRequest{ModelID: "test/speech", Custom: input}
		prepared, err := l.Prepare(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		cfg := prepared.(model.Config)
		if cfg.ContextWindow() != 2048 || cfg.NSeqMax() != 3 || cfg.EffectiveNBatch() != 512 || cfg.EffectiveNUBatch() != 512 || cfg.CacheTypeK != model.GGMLTypeF16 || cfg.CacheTypeV != model.GGMLTypeF16 {
			t.Fatalf("prepared speech: got context=%d slots=%d batch=%d ubatch=%d K=%s V=%s", cfg.ContextWindow(), cfg.NSeqMax(), cfg.EffectiveNBatch(), cfg.EffectiveNUBatch(), cfg.CacheTypeK, cfg.CacheTypeV)
		}
		if cfg.SpeechMaxFrames() != input.SpeechMaxFrames() {
			t.Fatalf("frame limit: got %d, want %d", cfg.SpeechMaxFrames(), input.SpeechMaxFrames())
		}
		// A speech artifact without dimensions cannot be budgeted safely.
		// It must not silently fall back to reserving its tiny file size.
		cfg.PtrSWAFull = new(true) // Avoid native defaults in this metadata-only test.
		req.Prepared = cfg
		if _, err := l.Plan(t.Context(), req); err == nil {
			t.Fatal("accepted file-size fallback for an unestimable speech model")
		}
	}
	t.Run("custom auto-tune once per load", func(t *testing.T) {
		// Use real preparation and metadata-only handles for planning and loading.
		backend := struct {
			statusLoader
			loader.Preparer
		}{Preparer: l}
		core, err := engine.New(engine.Config{Log: log, Resman: rm, MaxItems: 1}, backend)
		if err != nil {
			t.Fatal(err)
		}
		p := Pool{engine: core, llama: l}
		const key = "test/speech/playground/session"
		cfg := custom
		cfg.AutoTune = true
		var calls atomic.Int32
		cfg.Log = func(_ context.Context, msg string, _ ...any) {
			if msg == "AUTO-TUNE" {
				calls.Add(1)
			}
		}
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if _, err := p.AquireCustom(t.Context(), key, cfg); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if got := calls.Load(); got != 1 {
			t.Errorf("auto-tune calls: got %d, want 1", got)
		}
		cfg.ModelFiles = []string{path + ".missing"}
		if _, err := p.AquireCustom(t.Context(), key, cfg); err != nil {
			t.Errorf("cache hit required model files: %v", err)
		}
	})
	tuned := kronk.AutoTuneConfigWithBudget(t.Context(), custom, models.AutoTuneBudget{})
	if tuned.ContextWindow() != 2048 || tuned.NSeqMax() != 3 || tuned.SpeechMaxFrames() != 137 || tuned.EffectiveNUBatch() != 512 || !tuned.AutoTuned {
		t.Fatalf("SDK speech resolution: got %+v", tuned)
	}
	resolved, err := mdls.ResolvedModelConfigWithBudget("test/speech", l.modelConfig, models.AutoTuneBudget{}, true)
	if err != nil || resolved.ToKronkConfig().ContextWindow() != 2048 || resolved.ToKronkConfig().NSeqMax() != 3 || resolved.CacheTypeV != model.GGMLTypeF16 {
		t.Fatalf("resolved model config: got %+v, %v", resolved, err)
	}
	custom.PtrContextWindow = new(8192)
	if _, err := l.Prepare(t.Context(), loader.LoadRequest{Custom: custom}); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("incompatible custom override: got %v, want ErrInvalidRequest", err)
	}
	l.modelConfig["test/speech"] = models.ModelConfig{CacheTypeK: model.GGMLTypeQ8_0}
	if _, err := mdls.KronkResolvedConfigWithBudget("test/speech", l.modelConfig, models.AutoTuneBudget{}, true); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatalf("incompatible catalog override: got %v, want ErrInvalidRequest", err)
	}
	for _, file := range []string{"chat.gguf", "missing.gguf"} {
		chat := model.Config{ModelFiles: []string{filepath.Join(dir, file)}, PtrContextWindow: new(8192), CacheTypeK: model.GGMLTypeQ8_0}
		prepared, err := l.Prepare(t.Context(), loader.LoadRequest{Custom: chat})
		want, resolveErr := model.ResolveCompanionConfig(t.Context(), log, chat)
		if resolveErr != nil || err != nil || !reflect.DeepEqual(prepared, want) {
			t.Fatalf("non-speech settings changed: got %+v, %v", prepared, err)
		}
	}
}

func TestPlanSpeechMemory(t *testing.T) {
	mdls, err := models.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(mdls.Path(), "test", "family")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	metadata := map[string]string{
		"general.architecture": "gpt2", "general.tags": "[text-to-speech]",
		"gpt2.block_count": "24", "gpt2.embedding_length": "1024",
		"gpt2.attention.head_count": "16", "gpt2.vocab_size": "56839",
		"gpt2.feed_forward_length":    "4096",
		"tokenizer.ggml.bos_token_id": "56837", "tokenizer.ggml.eos_token_id": "56838",
	}
	tensors := []gguf.TensorInfo{
		{Name: "token_embd.weight", Dims: []int64{1024, 56839}},
		{Name: "position_embd.weight", Dims: []int64{1024, 8196}},
	}
	var data bytes.Buffer
	write := func(value any) {
		t.Helper()
		if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	write(gguf.Magic)
	write(uint32(3))
	write(uint64(len(tensors)))
	write(uint64(len(metadata)))
	for key, value := range metadata {
		write(uint64(len(key)))
		write([]byte(key))
		write(gguf.MetadataValueTypeString)
		write(uint64(len(value)))
		write([]byte(value))
	}
	for _, tensor := range tensors {
		write(uint64(len(tensor.Name)))
		write([]byte(tensor.Name))
		write(uint32(len(tensor.Dims)))
		for _, dim := range tensor.Dims {
			write(uint64(dim))
		}
		write(tensor.GGMLType)
		write(tensor.Offset)
	}
	if err := os.WriteFile(filepath.Join(dir, "speech.gguf"), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	log := func(context.Context, string, ...any) {}
	if err := mdls.BuildIndex(log, false); err != nil {
		t.Fatal(err)
	}
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 8 << 30, UnifiedMemory: true}})
	if err != nil {
		t.Fatal(err)
	}
	l := newLlama(log, mdls, nil, rm, devices.Devices{}, false)
	cfg, err := model.ResolveSpeechConfig(model.Config{ModelFiles: []string{filepath.Join(dir, "speech.gguf")}, PtrNSeqMax: new(3), PtrSWAFull: new(true), PtrSpeech: &model.SpeechConfig{MaxFrames: 137}})
	if err != nil {
		t.Fatal(err)
	}
	req := loader.LoadRequest{ModelID: "test/speech", Prepared: cfg}
	short, err := l.Plan(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if short.RAMBytes < 3*(232812544+192<<20) || short.VRAMBytes != 0 {
		t.Fatalf("unified speech reservation omitted helper tables or KV: %+v", short)
	}
	cfg.PtrSpeech = &model.SpeechConfig{MaxFrames: 512}
	req.Prepared = cfg
	long, err := l.Plan(t.Context(), req)
	if err != nil || long.RAMBytes <= short.RAMBytes {
		t.Fatalf("planner did not inherit speech frame limit: short=%+v long=%+v err=%v", short, long, err)
	}
}

func TestPlanFallbackReservesUnifiedModelWeights(t *testing.T) {
	mdls, err := models.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(mdls.Path(), "test", "family")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	// A readable GGUF without sizing metadata must take the file-size fallback.
	var data bytes.Buffer
	for _, value := range []any{gguf.Magic, uint32(3), uint64(0), uint64(0)} {
		if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "fallback.gguf"), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	log := func(context.Context, string, ...any) {}
	if err := mdls.BuildIndex(log, false); err != nil {
		t.Fatal(err)
	}
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 1024, UnifiedMemory: true}})
	if err != nil {
		t.Fatal(err)
	}
	l := newLlama(log, mdls, nil, rm, devices.Devices{}, false)
	cfg := model.Config{ModelFiles: []string{filepath.Join(dir, "fallback.gguf")}, PtrSWAFull: new(true)}
	plan, err := l.Plan(t.Context(), loader.LoadRequest{Key: "fallback", ModelID: "test/fallback", Prepared: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if plan.RAMBytes != int64(data.Len()) || plan.VRAMBytes != 0 {
		t.Fatalf("fallback reservation: got RAM/VRAM %d/%d, want %d/0", plan.RAMBytes, plan.VRAMBytes, data.Len())
	}

	// The catalog file fits, but the custom target behind the same ID does not.
	custom := filepath.Join(t.TempDir(), "custom.gguf")
	if err := os.WriteFile(custom, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(custom, 2048); err != nil {
		t.Fatal(err)
	}
	cfg.ModelFiles = []string{custom}
	plan, err = l.Plan(t.Context(), loader.LoadRequest{Key: "test/fallback/playground/large", ModelID: "test/fallback", Custom: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := rm.Reserve(plan); !errors.Is(err, resman.ErrNoCapacity) {
		t.Fatalf("custom target reserved %d bytes: got %v, want ErrNoCapacity", plan.RAMBytes, err)
	}
}

func TestPlanImplicitSplitUnderPressure(t *testing.T) {
	// The GGUF lacks sizing metadata, so its 14 KiB file size is the entire
	// reservation. Two 10 KiB devices have 1 and 10 KiB currently free.
	path := filepath.Join(t.TempDir(), "target.gguf")
	var data bytes.Buffer
	for _, v := range []any{gguf.Magic, uint32(3), uint64(0), uint64(0)} {
		if err := binary.Write(&data, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 14<<10); err != nil {
		t.Fatal(err)
	}
	devs := devices.Devices{Devices: []devices.DeviceInfo{
		{Name: "GPU0", Type: "gpu_cuda", TotalBytes: 10 << 10, FreeBytes: 1 << 10},
		{Name: "GPU1", Type: "gpu_cuda", TotalBytes: 10 << 10, FreeBytes: 10 << 10},
	}}
	rm, err := resman.New(resman.Config{Snapshot: resman.FromDevices(devs)})
	if err != nil {
		t.Fatal(err)
	}
	ticket, _, err := rm.Reserve(resman.PlanRequest{Key: "idle", Devices: []string{"GPU0"}, VRAMBytes: 9 << 10})
	if err != nil {
		t.Fatal(err)
	}
	defer rm.Release(ticket)
	l := newLlama(func(context.Context, string, ...any) {}, nil, nil, rm, devs, false)
	for _, tt := range []struct {
		name    string
		split   []float32
		wantErr error
	}{
		{"automatic", nil, nil},
		{"all zero", []float32{0, 0}, nil},
		{"explicit", []float32{1, 10}, resman.ErrNoCapacity},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := model.Config{ModelFiles: []string{path}, PtrSWAFull: new(true), TensorSplit: tt.split}
			req := loader.LoadRequest{Key: "new", ModelID: "test/target", Custom: cfg}
			prepared, err := l.Prepare(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			req.Prepared = prepared
			plan, err := l.Plan(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if err := rm.VRAMFeasible(plan); !errors.Is(err, tt.wantErr) {
				t.Fatalf("plan %v: got %v, want %v", plan.DeviceBytes, err, tt.wantErr)
			}
			load, err := l.configForRequest(t.Context(), &req)
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantErr != nil {
				if !reflect.DeepEqual(load.TensorSplit, tt.split) {
					t.Fatalf("changed explicit split to %v", load.TensorSplit)
				}
				return
			}
			if !reflect.DeepEqual(plan.DeviceBytes, []int64{7 << 10, 7 << 10}) || load.TensorSplit[0] != load.TensorSplit[1] {
				t.Fatalf("plan %v, load split %v, want equal shares", plan.DeviceBytes, load.TensorSplit)
			}
			if key, _, err := rm.ReclaimCandidate(plan, []string{"idle"}); err != nil || key != "idle" {
				t.Fatalf("reclaim: got %q, %v, want idle", key, err)
			}
		})
	}
}

func TestBackendMemoryChecks(t *testing.T) {
	const gib = uint64(1 << 30)
	snapshot := devices.Devices{Devices: []devices.DeviceInfo{
		{Name: "Metal", Type: "gpu_metal", Backend: "Metal", FreeBytes: 8 * gib, TotalBytes: 100 * gib},
		{Name: "CUDA0", Type: "gpu_cuda", Backend: "CUDA", FreeBytes: 20 * gib, TotalBytes: 100 * gib},
		{Name: "Vulkan0", Type: "gpu_vulkan", Backend: "Vulkan", FreeBytes: 1 * gib, TotalBytes: 100 * gib},
		{Name: "CPU", Type: "cpu", Backend: "CPU", FreeBytes: 1, TotalBytes: 1},
	}}

	rm, err := resman.New(resman.Config{BudgetPercent: 90, HeadroomBytes: -1})
	if err != nil {
		t.Fatal(err)
	}
	checks := backendMemoryChecks(model.Config{}, snapshot, rm.GPURequiredFree)
	if len(checks) != 3 {
		t.Fatalf("checks: got %d, want 3", len(checks))
	}
	if checks[0].enforced || !checks[0].exhausted {
		t.Errorf("Metal check: got enforced=%t exhausted=%t, want false true", checks[0].enforced, checks[0].exhausted)
	}
	if !checks[1].enforced || checks[1].exhausted {
		t.Errorf("CUDA check: got enforced=%t exhausted=%t, want true false", checks[1].enforced, checks[1].exhausted)
	}
	if checks[2].enforced || !checks[2].exhausted {
		t.Errorf("Vulkan check: got enforced=%t exhausted=%t, want false true", checks[2].enforced, checks[2].exhausted)
	}
}

func TestBackendMemoryChecksTreatsWrappedAndUnavailableValues(t *testing.T) {
	snapshot := devices.Devices{Devices: []devices.DeviceInfo{
		{Name: "wrapped", Type: "gpu_metal", FreeBytes: 101, TotalBytes: 100},
		{Name: "unavailable", Type: "gpu_cuda"},
	}}

	checks := backendMemoryChecks(model.Config{}, snapshot, func(devices.DeviceInfo) uint64 { return 0 })
	if len(checks) != 1 {
		t.Fatalf("checks: got %d, want 1", len(checks))
	}
	if !checks[0].exhausted {
		t.Error("wrapped free value: got exhausted=false, want true")
	}
	if !checks[0].wrapped {
		t.Error("wrapped free value: got wrapped=false, want true")
	}
	if got := checks[0].displayFree(); got != 0 {
		t.Errorf("display free: got %d, want 0", got)
	}
}

func TestBackendMemoryBytes(t *testing.T) {
	tests := []struct {
		value uint64
		want  string
	}{
		{value: 0, want: "0B"},
		{value: 115448725504, want: "107.5GiB"},
		{value: 11813308006, want: "11.0GiB"},
	}

	for _, tt := range tests {
		if got := backendMemoryBytes(tt.value); got != tt.want {
			t.Errorf("backendMemoryBytes(%d): got %q, want %q", tt.value, got, tt.want)
		}
	}
}

func TestBackendMemoryCheckPolicies(t *testing.T) {
	tests := []struct {
		name         string
		deviceType   string
		wantCheck    bool
		wantEnforced bool
	}{
		{name: "Metal advisory", deviceType: "gpu_metal", wantCheck: true, wantEnforced: false},
		{name: "CUDA enforced", deviceType: "gpu_cuda", wantCheck: true, wantEnforced: true},
		{name: "ROCm enforced", deviceType: "gpu_rocm", wantCheck: true, wantEnforced: true},
		{name: "Vulkan advisory", deviceType: "gpu_vulkan", wantCheck: true, wantEnforced: false},
		{name: "CPU unsupported", deviceType: "cpu", wantCheck: false},
		{name: "future backend unsupported", deviceType: "gpu_future", wantCheck: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check, ok := backendMemoryCheckForDevice(devices.DeviceInfo{
				Name:       tt.name,
				Type:       tt.deviceType,
				FreeBytes:  50,
				TotalBytes: 100,
			}, 10)
			if ok != tt.wantCheck {
				t.Fatalf("check available: got %t, want %t", ok, tt.wantCheck)
			}
			if ok && check.enforced != tt.wantEnforced {
				t.Errorf("enforced: got %t, want %t", check.enforced, tt.wantEnforced)
			}
		})
	}
}

func TestSelectedBackendDevicesHonorsExplicitAndSingleGPUPlacement(t *testing.T) {
	available := []devices.DeviceInfo{
		{Name: "CUDA0", Type: "gpu_cuda"},
		{Name: "CUDA1", Type: "gpu_cuda"},
	}

	explicit := selectedBackendDevices(model.Config{Devices: []string{"CUDA1"}}, available)
	if len(explicit) != 1 || explicit[0].Name != "CUDA1" {
		t.Fatalf("explicit devices: got %v, want CUDA1", explicit)
	}

	single := selectedBackendDevices(model.Config{
		PtrSplitMode: new(model.SplitModeNone),
		PtrMainGPU:   new(1),
	}, available)
	if len(single) != 1 || single[0].Name != "CUDA1" {
		t.Fatalf("single device: got %v, want CUDA1", single)
	}

	unpinnedTarget := selectedBackendDevices(model.Config{
		ProjDevice: "CUDA1",
	}, available)
	if len(unpinnedTarget) != 2 {
		t.Fatalf("unpinned target with pinned projector: got %v, want both GPUs", unpinnedTarget)
	}

	unpinnedDraft := selectedBackendDevices(model.Config{
		Devices: []string{"CUDA1"},
		PtrDraftModel: &model.DraftModelConfig{
			ModelFiles: []string{"draft.gguf"},
		},
	}, available)
	if len(unpinnedDraft) != 2 {
		t.Fatalf("pinned target with unpinned draft: got %v, want both GPUs", unpinnedDraft)
	}
}

func TestBackendMemoryChecksSkipsCPUOnlyConfiguration(t *testing.T) {
	checks := backendMemoryChecks(model.Config{PtrNGpuLayers: new(-1)}, devices.Devices{
		Devices: []devices.DeviceInfo{{Name: "CUDA0", Type: "gpu_cuda", FreeBytes: 1, TotalBytes: 2}},
	}, func(devices.DeviceInfo) uint64 { return 0 })
	if len(checks) != 0 {
		t.Errorf("checks: got %d, want 0", len(checks))
	}
}

func TestAdditionalMemoryAccountsForProjectionAndCompanionMTPFiles(t *testing.T) {
	dir := t.TempDir()
	projection := filepath.Join(dir, "projection.gguf")
	mtp := filepath.Join(dir, "mtp.gguf")
	if err := os.WriteFile(projection, make([]byte, 100), 0o600); err != nil {
		t.Fatalf("write projection: %v", err)
	}
	if err := os.WriteFile(mtp, make([]byte, 200), 0o600); err != nil {
		t.Fatalf("write MTP: %v", err)
	}

	additional := func(l *Llama, cfg model.Config) (int64, int64, error) {
		cfg, err := l.preparePlacement(cfg)
		if err != nil {
			return 0, 0, err
		}
		var plan resman.PlanRequest
		err = l.additionalMemory(&plan, cfg, vram.Config{}, vram.Result{})
		return plan.VRAMBytes, plan.RAMBytes, err
	}

	discreteRM, err := resman.New(resman.Config{
		Snapshot: resman.Snapshot{
			Devices:  []resman.Device{{Name: "CUDA0", Type: "gpu_cuda", TotalBytes: 1 << 30}},
			RAMBytes: 1 << 30,
		},
	})
	if err != nil {
		t.Fatalf("new discrete resource manager: %v", err)
	}
	discrete := newLlama(func(context.Context, string, ...any) {}, nil, nil, discreteRM, devices.Devices{}, false)
	vramBytes, ramBytes, err := additional(discrete, model.Config{
		ProjFile:    projection,
		DrafterFile: mtp,
	})
	if err != nil {
		t.Fatalf("additionalMemory discrete: %v", err)
	}
	if vramBytes != 300 || ramBytes != 0 {
		t.Errorf("discrete bytes: got VRAM=%d RAM=%d, want VRAM=300 RAM=0", vramBytes, ramBytes)
	}

	vramBytes, ramBytes, err = additional(discrete, model.Config{
		ProjFile:    projection,
		DrafterFile: mtp,
		Speculation: model.SpeculationDisabled,
	})
	if err != nil {
		t.Fatalf("additionalMemory disabled speculation: %v", err)
	}
	if vramBytes != 100 || ramBytes != 0 {
		t.Errorf("disabled speculation bytes: got VRAM=%d RAM=%d, want VRAM=100 RAM=0", vramBytes, ramBytes)
	}

	unifiedRM, err := resman.New(resman.Config{
		Snapshot: resman.Snapshot{RAMBytes: 1 << 30, UnifiedMemory: true},
	})
	if err != nil {
		t.Fatalf("new unified resource manager: %v", err)
	}
	unified := newLlama(func(context.Context, string, ...any) {}, nil, nil, unifiedRM, devices.Devices{}, false)
	vramBytes, ramBytes, err = additional(unified, model.Config{
		ProjFile:    projection,
		DrafterFile: mtp,
	})
	if err != nil {
		t.Fatalf("additionalMemory unified: %v", err)
	}
	if vramBytes != 0 || ramBytes != 300 {
		t.Errorf("unified bytes: got VRAM=%d RAM=%d, want VRAM=0 RAM=300", vramBytes, ramBytes)
	}

	cpuRM, err := resman.New(resman.Config{
		Snapshot: resman.Snapshot{RAMBytes: 1 << 30},
	})
	if err != nil {
		t.Fatalf("new CPU resource manager: %v", err)
	}
	cpu := newLlama(func(context.Context, string, ...any) {}, nil, nil, cpuRM, devices.Devices{}, false)
	vramBytes, ramBytes, err = additional(cpu, model.Config{
		ProjFile:    projection,
		DrafterFile: mtp,
	})
	if err != nil {
		t.Fatalf("additionalMemory CPU: %v", err)
	}
	if vramBytes != 0 || ramBytes != 300 {
		t.Errorf("CPU bytes: got VRAM=%d RAM=%d, want VRAM=0 RAM=300", vramBytes, ramBytes)
	}
}

func TestPlanLlamaProjectorWorkspace(t *testing.T) {
	mdls, err := models.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(mdls.Path(), "test", "family")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	var projectorSize, batchSize int64
	for name, metadata := range map[string]map[string]string{
		"target":    {"general.architecture": "llama", "llama.block_count": "2", "llama.embedding_length": "64", "llama.attention.head_count": "1", "llama.attention.head_count_kv": "1"},
		"generic":   {"general.architecture": "qwen3", "qwen3.block_count": "2", "qwen3.embedding_length": "2560", "qwen3.attention.head_count": "20", "qwen3.attention.head_count_kv": "4"},
		"projector": {"general.architecture": "clip", "clip.projector_type": "ultravox"},
		"batch":     {"general.architecture": "clip", "clip.vision.projector_type": "gemma4v"},
	} {
		var header bytes.Buffer
		write := func(value any) {
			t.Helper()
			if err := binary.Write(&header, binary.LittleEndian, value); err != nil {
				t.Fatal(err)
			}
		}
		writeString := func(value string) {
			write(uint64(len(value)))
			if _, err := header.WriteString(value); err != nil {
				t.Fatal(err)
			}
		}
		write(gguf.Magic)
		write(uint32(3))
		var tensorCount uint64
		if name == "batch" {
			tensorCount = 1
		}
		write(tensorCount)
		write(uint64(len(metadata)))
		for key, value := range metadata {
			writeString(key)
			write(gguf.MetadataValueTypeString)
			writeString(value)
		}
		if name == "batch" {
			writeString("mm.input_projection.weight")
			write(uint32(2))
			write(uint64(768))
			write(uint64(2560))
			write(uint32(0)) // F32
			write(uint64(0))
			batchSize = int64(header.Len())
		}
		if err := os.WriteFile(filepath.Join(dir, name+".gguf"), header.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if name == "projector" {
			projectorSize = int64(header.Len())
		}
	}
	log := func(context.Context, string, ...any) {}
	if err := mdls.BuildIndex(log, false); err != nil {
		t.Fatal(err)
	}
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 64 << 30, UnifiedMemory: true}})
	if err != nil {
		t.Fatal(err)
	}
	l := newLlama(log, mdls, nil, rm, devices.Devices{}, false)
	cfg := model.Config{ModelFiles: []string{filepath.Join(dir, "target.gguf")}, PtrContextWindow: new(256), PtrNSeqMax: new(1), PtrSWAFull: new(true)}
	base, err := l.Plan(context.Background(), loader.LoadRequest{Key: "model", ModelID: "test/target", Prepared: cfg})
	if err != nil {
		t.Fatal(err)
	}
	cfg.ProjFile = filepath.Join(dir, "projector.gguf")
	withProjector, err := l.Plan(context.Background(), loader.LoadRequest{Key: "model", ModelID: "test/target", Prepared: cfg})
	if err != nil {
		t.Fatal(err)
	}
	// Projector residency plus the existing 256 MiB runtime floor and
	// its 10% margin, independent of the decoder's workspace policy.
	const runtime int64 = 256 << 20
	want := projectorSize + runtime + runtime/10
	if got := withProjector.RAMBytes - base.RAMBytes; got != want {
		t.Fatalf("projector unified reservation: got %d, want %d", got, want)
	}

	// A CPU backbone can still run its projector on the GPU. Three media
	// slots and the metadata context each reserve 1024 F32 rows of width 2560.
	cfg = model.Config{ModelFiles: []string{filepath.Join(dir, "generic.gguf")}, PtrContextWindow: new(256), PtrNSeqMax: new(3), PtrNGpuLayers: new(-1)}
	base, err = l.Plan(t.Context(), loader.LoadRequest{Key: "model", ModelID: "test/generic", Prepared: cfg})
	if err != nil {
		t.Fatal(err)
	}
	custom, err := l.Plan(t.Context(), loader.LoadRequest{Key: "test/target/playground/custom", ModelID: "test/target", Custom: cfg})
	if err != nil || custom.RAMBytes != base.RAMBytes {
		t.Fatalf("custom target: got %d bytes, %v, want %d bytes", custom.RAMBytes, err, base.RAMBytes)
	}
	cfg.ProjFile = filepath.Join(dir, "batch.gguf")
	for _, tt := range []struct {
		onCPU  bool
		output int64
	}{{false, 40 << 20}, {true, 0}} {
		cfg.PtrProjOnCPU = new(tt.onCPU)
		plan, err := l.Plan(t.Context(), loader.LoadRequest{Key: "model", ModelID: "test/generic", Prepared: cfg})
		if err != nil {
			t.Fatal(err)
		}
		want := batchSize + runtime + runtime/10 + tt.output
		if got := plan.RAMBytes - base.RAMBytes; got != want {
			t.Errorf("projector on CPU %t: got %d, want %d", tt.onCPU, got, want)
		}
	}
}

func TestPlanQwen35CompanionReservations(t *testing.T) {
	mdls, err := models.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(mdls.Path(), "test", "family")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, name := range []string{"target", "mtp", "projector"} {
		metadata := map[string]string{"general.architecture": "clip"}
		if name != "projector" {
			metadata = map[string]string{
				"general.architecture": "qwen35moe", "qwen35moe.block_count": "41",
				"qwen35moe.embedding_length": "2048", "qwen35moe.attention.head_count": "16",
				"qwen35moe.attention.head_count_kv": "2", "qwen35moe.attention.key_length": "256",
				"qwen35moe.attention.value_length": "256", "qwen35moe.nextn_predict_layers": "1",
				"qwen35moe.expert_count": "128", "qwen35moe.expert_used_count": "8",
			}
		}
		var header bytes.Buffer
		write := func(value any) {
			t.Helper()
			if err := binary.Write(&header, binary.LittleEndian, value); err != nil {
				t.Fatal(err)
			}
		}
		writeString := func(value string) {
			write(uint64(len(value)))
			if _, err := header.WriteString(value); err != nil {
				t.Fatal(err)
			}
		}
		write(gguf.Magic)
		write(uint32(3))
		tensors := uint64(0)
		if name == "mtp" {
			tensors = 1
		}
		write(tensors)
		write(uint64(len(metadata)))
		for key, value := range metadata {
			writeString(key)
			write(gguf.MetadataValueTypeString)
			writeString(value)
		}
		if name == "mtp" {
			writeString("blk.40.nextn.eh_proj.weight")
			write(uint32(2))
			write(uint64(2048))
			write(uint64(4096))
			write(uint32(0)) // F32
			write(uint64(0))
		}
		path := filepath.Join(dir, name+".gguf")
		if err := os.WriteFile(path, header.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}
	log := func(context.Context, string, ...any) {}
	if err := mdls.BuildIndex(log, false); err != nil {
		t.Fatal(err)
	}
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 64 << 30, UnifiedMemory: true}})
	if err != nil {
		t.Fatal(err)
	}
	l := newLlama(log, mdls, nil, rm, devices.Devices{}, false)
	cfg := model.Config{ModelFiles: files[:1], DrafterFile: files[1], ProjFile: files[2], PtrContextWindow: new(262144), PtrNSeqMax: new(1), PtrSWAFull: new(true)}
	plan, err := l.Plan(context.Background(), loader.LoadRequest{Key: "model", ModelID: "test/target", Prepared: cfg})
	if err != nil {
		t.Fatal(err)
	}
	// The default 2048-token prefill shares a batch with an anchor and three
	// MTP proposals. The companion fixture includes the required MTP tensor.
	calcCfg := vram.Config{ComputeBackend: devices.Backend(), ContextWindow: 262144, Slots: 1, BytesPerElement: 2, NBatch: 2052, NUBatch: 2052, SWAFull: true, RecurrentStateCopies: model.RecurrentStateCopies(cfg, false)}
	var want int64
	for i, path := range files {
		calcCfg.MTPContext = i == 1
		result, err := vram.FromFiles([]string{path}, calcCfg)
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 && result.SlotMemory != 512<<20 {
			t.Fatalf("companion cache: got %d, want %d", result.SlotMemory, 512<<20)
		}
		want += result.UnifiedFootprint()
	}
	if plan.RAMBytes != want || plan.VRAMBytes != 0 {
		t.Fatalf("unified reservation: got RAM/VRAM %d/%d, want %d/0", plan.RAMBytes, plan.VRAMBytes, want)
	}

	cfg.PtrMoE = &model.MoEConfig{Mode: model.MoEModeExpertsCPU, PtrCacheSize: new(int64(1 << 30))}
	deviceOnly, err := l.Plan(t.Context(), loader.LoadRequest{Key: "model", ModelID: "test/target", Prepared: cfg})
	if err != nil {
		t.Fatal(err)
	}
	cfg.PtrMoE.PtrCacheHostSize = new(int64(2 << 30))
	withHost, err := l.Plan(t.Context(), loader.LoadRequest{Key: "model", ModelID: "test/target", Prepared: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if got := withHost.RAMBytes - deviceOnly.RAMBytes; got != 2<<30 {
		t.Errorf("host expert cache reservation with companion: got %d, want %d", got, 2<<30)
	}
}

func TestPlanReservesCalculatorDeviceResults(t *testing.T) {
	mdls, err := models.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(mdls.Path(), "test", "family")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	var header bytes.Buffer
	write := func(value any) {
		t.Helper()
		if err := binary.Write(&header, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	writeString := func(value string) {
		write(uint64(len(value)))
		if _, err := header.WriteString(value); err != nil {
			t.Fatal(err)
		}
	}
	write(gguf.Magic)
	write(uint32(3))
	write(uint64(0))
	write(uint64(5))
	writeString("general.architecture")
	write(gguf.MetadataValueTypeString)
	writeString("qwen3")
	for key, value := range map[string]uint32{"block_count": 4, "attention.head_count": 1, "attention.key_length": 8, "attention.value_length": 4} {
		writeString("qwen3." + key)
		write(gguf.MetadataValueTypeUInt32)
		write(value)
	}
	path := filepath.Join(dir, "placement.gguf")
	targetSize := int64(header.Len())
	if err := os.WriteFile(path, header.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	log := func(context.Context, string, ...any) {}
	if err := mdls.BuildIndex(log, false); err != nil {
		t.Fatal(err)
	}
	base := model.Config{ModelFiles: []string{path}, PtrContextWindow: new(4097), PtrNSeqMax: new(1), PtrSWAFull: new(true)}
	calcCfg := vram.Config{ContextWindow: 4097, BytesPerElement: 2, Slots: 1, SWAFull: true}
	result, err := vram.FromFiles([]string{path}, calcCfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("draft ignores target cache overrides", func(t *testing.T) {
		rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{Devices: []resman.Device{{Name: "CUDA0", Type: "gpu_cuda", TotalBytes: 1 << 30}}, RAMBytes: 8 << 30}})
		if err != nil {
			t.Fatal(err)
		}
		l := newLlama(log, mdls, nil, rm, devices.Devices{}, false)
		cfg := base
		cfg.Devices = []string{"CUDA0"}
		cfg.PtrDraftModel = &model.DraftModelConfig{ModelFiles: []string{path}, Devices: []string{"CUDA0"}}
		var want resman.PlanRequest
		if err := l.additionalMemory(&want, cfg, calcCfg, result); err != nil {
			t.Fatal(err)
		}
		host := calcCfg
		host.TypeK, host.TypeV = model.GGMLTypeQ8_0.ToVRAMType(), model.GGMLTypeQ8_0.ToVRAMType()
		host.BytesPerElement, host.KVCacheOnCPU = 1, true
		var got resman.PlanRequest
		if err := l.additionalMemory(&got, cfg, host, result); err != nil {
			t.Fatal(err)
		}
		if len(want.DeviceBytes) == 0 || !reflect.DeepEqual(got, want) {
			t.Fatalf("draft reservation: got %+v, want %+v", got, want)
		}
	})
	t.Run("draft experts follow draft layers", func(t *testing.T) {
		// Extend the target header with a single routed expert tensor. The
		// target's CPU expert policy must not move draft weights to RAM.
		binary.LittleEndian.PutUint64(header.Bytes()[8:], 1)
		binary.LittleEndian.PutUint64(header.Bytes()[16:], 7)
		for key, n := range map[string]uint32{"expert_count": 8, "expert_used_count": 2} {
			writeString("qwen3." + key)
			write(gguf.MetadataValueTypeUInt32)
			write(n)
		}
		writeString("blk.3.ffn_up_exps.weight")
		write(uint32(3))
		write([3]uint64{1024, 1024, 8})
		write(uint32(0)) // F32
		write(uint64(0))
		draft := filepath.Join(dir, "experts.gguf")
		if err := os.WriteFile(draft, header.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		const expertBytes = 32 << 20
		if err := os.Truncate(draft, expertBytes+4096); err != nil {
			t.Fatal(err)
		}
		rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{Devices: []resman.Device{{Name: "CUDA0", Type: "gpu_cuda", TotalBytes: 1 << 30}}, RAMBytes: 8 << 30}})
		if err != nil {
			t.Fatal(err)
		}
		l := newLlama(log, mdls, nil, rm, devices.Devices{}, false)
		cfg := base
		cfg.Devices = []string{"CUDA0"}
		cfg.PtrMoE = &model.MoEConfig{Mode: model.MoEModeExpertsCPU}
		cfg.PtrDraftModel = &model.DraftModelConfig{ModelFiles: []string{draft}, Devices: []string{"CUDA0"}}
		var plan resman.PlanRequest
		if err := l.additionalMemory(&plan, cfg, calcCfg, result); err != nil {
			t.Fatal(err)
		}
		if plan.RAMBytes >= expertBytes || plan.VRAMBytes < expertBytes {
			t.Fatalf("got %+v, want expert weights on CUDA0", plan)
		}
	})
	for _, tt := range []struct {
		name     string
		cfg      model.Config
		unified  bool
		capacity int64
		want     map[string]int64
		wantRAM  int64
		wantErr  error
	}{
		{"explicit reordered/main GPU", model.Config{Devices: []string{"CUDA1", "CUDA0"}, TensorSplit: []float32{1, 3}, PtrMainGPU: new(1)}, false, 1 << 30,
			map[string]int64{"CUDA1": result.ModelWeightsGPU/4 + result.KVVRAMBytes/4, "CUDA0": result.TotalVRAM - result.ModelWeightsGPU/4 - result.KVVRAMBytes/4}, result.TotalSystemRAMEst, nil},
		{"implicit free-memory split", model.Config{}, false, 1 << 30,
			map[string]int64{"CUDA0": result.ModelWeightsGPU*3/4 + result.KVVRAMBytes*3/4 + result.ComputeBufferEst, "CUDA1": result.TotalVRAM - result.ModelWeightsGPU*3/4 - result.KVVRAMBytes*3/4 - result.ComputeBufferEst}, result.TotalSystemRAMEst, nil},
		{"single GPU honors main within reordered list", model.Config{Devices: []string{"CUDA1", "CUDA0"}, PtrMainGPU: new(1), PtrSplitMode: new(model.SplitModeNone)}, false, 1 << 30,
			map[string]int64{"CUDA0": result.TotalVRAM}, result.TotalSystemRAMEst, nil},
		{"independent draft and projector devices", model.Config{Devices: []string{"CUDA0"}, ProjFile: path, ProjDevice: "CUDA1", PtrDraftModel: &model.DraftModelConfig{ModelFiles: []string{path}, Devices: []string{"CUDA1"}}}, false, 1 << 30,
			map[string]int64{"CUDA0": result.TotalVRAM, "CUDA1": result.TotalVRAM + targetSize}, 2 * result.TotalSystemRAMEst, nil},
		{"default projector independent of target", model.Config{Devices: []string{"CUDA1"}, ProjFile: path}, false, 1 << 30,
			map[string]int64{"CUDA1": result.TotalVRAM, "CUDA0": targetSize}, result.TotalSystemRAMEst, nil},
		{"CPU model on discrete system", model.Config{PtrNGpuLayers: new(-1)}, false, 1 << 30,
			map[string]int64{}, result.TotalVRAM + result.TotalSystemRAMEst, nil},
		{"compute alone exceeds main GPU", model.Config{Devices: []string{"CUDA1", "CUDA0"}, TensorSplit: []float32{1, 3}, PtrMainGPU: new(1)}, false, result.ComputeBufferEst - 1,
			map[string]int64{"CUDA1": result.ModelWeightsGPU/4 + result.KVVRAMBytes/4, "CUDA0": result.TotalVRAM - result.ModelWeightsGPU/4 - result.KVVRAMBytes/4}, result.TotalSystemRAMEst, resman.ErrNoCapacity},
		{"unified footprint", model.Config{}, true, 1 << 30, map[string]int64{}, result.UnifiedFootprint(), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{Devices: []resman.Device{{Name: "IGPU", Type: "gpu_vulkan", TotalBytes: 1 << 30}, {Name: "CUDA0", Type: "gpu_cuda", TotalBytes: tt.capacity}, {Name: "CUDA1", Type: "gpu_cuda", TotalBytes: 2 << 30}}, RAMBytes: 8 << 30, UnifiedMemory: tt.unified}, BudgetPercent: 100, HeadroomBytes: -1})
			if err != nil {
				t.Fatal(err)
			}
			l := newLlama(log, mdls, nil, rm, devices.Devices{Devices: []devices.DeviceInfo{{Name: "IGPU", Type: "gpu_vulkan", HardwareType: "IGPU", FreeBytes: 1 << 30, TotalBytes: 1 << 30}, {Name: "CUDA0", Type: "gpu_cuda", FreeBytes: 9 << 28, TotalBytes: uint64(tt.capacity)}, {Name: "CUDA1", Type: "gpu_cuda", FreeBytes: 3 << 28, TotalBytes: 2 << 30}}}, false)
			cfg := tt.cfg
			cfg.ModelFiles, cfg.PtrContextWindow, cfg.PtrNSeqMax, cfg.PtrSWAFull = base.ModelFiles, base.PtrContextWindow, base.PtrNSeqMax, base.PtrSWAFull
			prepared, err := l.Prepare(context.Background(), loader.LoadRequest{Custom: cfg})
			if err != nil {
				t.Fatal(err)
			}
			planReq, err := l.Plan(context.Background(), loader.LoadRequest{Key: "model", ModelID: "test/placement", Prepared: prepared})
			if err != nil {
				t.Fatal(err)
			}
			got := make(map[string]int64)
			for i, name := range planReq.Devices {
				got[name] = planReq.DeviceBytes[i]
			}
			if !reflect.DeepEqual(got, tt.want) || planReq.RAMBytes != tt.wantRAM {
				t.Fatalf("reservation: got %v RAM=%d, want %v RAM=%d", got, planReq.RAMBytes, tt.want, tt.wantRAM)
			}
			if err := rm.VRAMFeasible(planReq); !errors.Is(err, tt.wantErr) {
				t.Fatalf("feasible: got %v, want %v", err, tt.wantErr)
			}
			ticket, plan, err := rm.Reserve(planReq)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("reserve: got %v, want %v", err, tt.wantErr)
			}
			if err == nil {
				for _, allocation := range plan.Per {
					if allocation.Bytes != tt.want[allocation.Name] {
						t.Errorf("reserved[%s]: got %d, want %d", allocation.Name, allocation.Bytes, tt.want[allocation.Name])
					}
				}
				rm.Release(ticket)
			}
		})
	}
}
