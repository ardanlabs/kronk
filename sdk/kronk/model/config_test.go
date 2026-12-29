package model

import (
	"context"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
)

func TestSpeechConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name   string
		speech *SpeechConfig
		want   int
	}{
		{"unset", nil, 512},
		{"zero defaults", &SpeechConfig{}, 512},
		{"minimum", &SpeechConfig{MaxFrames: 1}, 1},
		{"custom", &SpeechConfig{MaxFrames: 137}, 137},
		{"ceiling", &SpeechConfig{MaxFrames: 512}, 512},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithSpeech(tt.speech), WithNSeqMax(2))
			if got := cfg.SpeechMaxFrames(); got != tt.want {
				t.Errorf("SpeechMaxFrames: got %d, want %d", got, tt.want)
			}
			if got := cfg.NSeqMax(); got != 2 {
				t.Errorf("NSeqMax: got %d, want 2", got)
			}
		})
	}

	for _, limit := range []int{-1, 513} {
		cfg := NewConfig(WithModelFiles([]string{"speech.gguf"}), WithSpeech(&SpeechConfig{MaxFrames: limit}))
		err := validateConfig(t.Context(), cfg, nil)
		if err == nil || !strings.Contains(err.Error(), "speech max frames") {
			t.Errorf("MaxFrames %d: got %v, want speech frame limit error", limit, err)
		}
	}
}

func TestLazyReservationDeviceSelection(t *testing.T) {
	devs := devices.Devices{MMapSupported: true, Devices: []devices.DeviceInfo{
		{Name: "MTL0", Type: "gpu_metal", HardwareType: "GPU", MMapSupported: true},
		{Name: "BLAS", Type: "unknown", HardwareType: "ACCEL"},
		{Name: "CPU", Type: "cpu", HardwareType: "CPU", MMapSupported: true},
	}}
	for _, tt := range []struct {
		name         string
		selected     []string
		wantResident int64
	}{
		{"automatic excludes BLAS", nil, 256 << 20},
		{"selected Metal", []string{"MTL0"}, 256 << 20},
		{"unknown selection is conservative", []string{"unknown"}, 5 << 30},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{LoadMode: LoadModeNone, Devices: tt.selected}
			result := vram.Calculate(vram.Input{
				WeightLoading:  cfg.VRAMWeightLoading(devs),
				ModelSizeBytes: 6 << 30, BlockCount: 2, NUBatch: 8,
				Weights:   &gguf.WeightBreakdown{InputBytes: 5 << 30},
				LazyTable: vram.LazyTable{Bytes: 5 << 30, RowBytes: 512, RowsPerToken: 1},
			})
			if result.LazyResidentBytes != tt.wantResident {
				t.Errorf("reserved table: got %d, want %d", result.LazyResidentBytes, tt.wantResident)
			}
		})
	}
}

func TestMoEStagingDeviceSelection(t *testing.T) {
	devs := devices.Devices{MMapSupported: true, Devices: []devices.DeviceInfo{
		{Name: "CUDA0", Type: "gpu_cuda", HardwareType: "GPU"},
		{Name: "CUDA1", Type: "gpu_cuda", HardwareType: "GPU"},
		{Name: "CPU", Type: "cpu", HardwareType: "CPU", MMapSupported: true},
	}}
	for _, tt := range []struct {
		name     string
		cfg      Config
		directIO string
		want     int64
	}{
		{"automatic GPUs", Config{}, "", 128 << 20},
		{"one selected GPU", Config{Devices: []string{"CUDA1"}}, "", 64 << 20},
		{"single GPU split", Config{PtrSplitMode: new(SplitModeNone)}, "", 64 << 20},
		{"CPU selected", Config{Devices: []string{"CPU"}}, "1", 0},
		{"explicit mmap", Config{LoadMode: LoadModeMMap}, "1", 128 << 20},
		{"non mmap", Config{LoadMode: LoadModeNone}, "1", 0},
		{"mlock without mmap", Config{LoadMode: LoadModeMLock}, "1", 0},
		{"model direct IO", Config{LoadMode: LoadModeDirectIO}, "1", 0},
		{"reader disabled", Config{}, "0", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LLAMA_MOE_CACHE_DIRECT_IO", tt.directIO)
			want := tt.want
			if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
				want = 0
			}
			if got := tt.cfg.VRAMWeightLoading(devs).MoEStagingBytes; got != want {
				t.Errorf("host staging allowance: got %d, want %d", got, want)
			}
		})
	}
}

func TestMoECacheHostSize(t *testing.T) {
	for _, tt := range []struct {
		name      string
		gpu, host int64
		wantErr   bool
	}{
		{"disabled", 0, 0, false},
		{"independent budgets", 1 << 30, 5 << 30, false},
		{"negative", 1 << 30, -1, true},
		{"missing GPU cache", 0, 1 << 30, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithMoE(&MoEConfig{
				PtrCacheSize: &tt.gpu, PtrCacheHostSize: &tt.host,
			}))
			err := validateConfig(t.Context(), cfg, func(context.Context, string, ...any) {})
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateConfig: got %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestMoECacheCPUShare(t *testing.T) {
	for _, tt := range []struct {
		name    string
		share   *float32
		wantErr bool
	}{
		{"unset", nil, false},
		{"zero", new(float32(0)), false},
		{"fraction", new(float32(0.25)), false},
		{"one", new(float32(1)), false},
		{"negative", new(float32(-0.01)), true},
		{"above one", new(float32(1.01)), true},
		{"NaN", new(float32(math.NaN())), true},
		{"positive infinity", new(float32(math.Inf(1))), true},
		{"negative infinity", new(float32(math.Inf(-1))), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithMoE(&MoEConfig{
				PtrCacheSize: new(int64(1 << 30)), PtrCacheCPUShare: tt.share,
			}))
			if err := validateConfig(t.Context(), cfg, func(context.Context, string, ...any) {}); (err != nil) != tt.wantErr {
				t.Fatalf("validateConfig() error = %v, wantErr %t", err, tt.wantErr)
			}
			if !tt.wantErr {
				var want float32
				if tt.share != nil {
					want = *tt.share
				}
				if got := cfg.MoECacheCPUShare(); got != want {
					t.Errorf("MoECacheCPUShare: got %v, want %v", got, want)
				}
				if got := cfg.MoECacheSize(); got != 1<<30 {
					t.Errorf("MoECacheSize: got %d, want %d", got, 1<<30)
				}
			}
		})
	}
}

func TestConfigStringIncludesCompleteDiagnostics(t *testing.T) {
	cfg := Config{
		AutoTune:         true,
		DecisionProtocol: DecisionProtocolOpenJEV,
		ChatTemplateKwargs: D{
			"preserve_thinking": true,
			"secret":            "do not log",
		},
		DefaultParams:         Params{Grammar: "secret grammar"},
		PtrAdmissionTimeout:   new(5 * time.Minute),
		PtrIMCSessionCapacity: new(9),
		PtrQueueDepth:         new(7),
	}

	got := cfg.String()
	for _, want := range []string{
		"AutoTune[true]",
		"AdmissionTimeout[5m0s]",
		"ChatTemplateKwargs[preserve_thinking=true secret=configured]",
		"DefaultParams[",
		"DecisionProtocol[openjev]",
		"grammar[true]",
		"IMCSessionCapacity[9]",
		"QueueDepth[7]",
		"ProjDevice[]",
		"Speculation[auto]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Config.String() missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, cfg.DefaultParams.Grammar) {
		t.Errorf("Config.String() exposed grammar contents in %q", got)
	}
	if strings.Contains(got, cfg.ChatTemplateKwargs["secret"].(string)) {
		t.Errorf("Config.String() exposed chat template kwarg contents in %q", got)
	}

	for _, tt := range []struct {
		name string
		cfg  Config
		want string
	}{
		{"unresolved", Config{}, "PhysicalBatchSize[2048]"},
		{"default", adjustGenerationBatch(Config{}, 1, false), "PhysicalBatchSize[2048]"},
		{"custom prefill", adjustGenerationBatch(Config{PtrPrefillBatchSize: new(1024)}, 1, false), "PhysicalBatchSize[1024]"},
		{"MTP reserve", adjustGenerationBatch(Config{PtrNSeqMax: new(1)}, 0, true), "PhysicalBatchSize[2048]"},
		{"explicit", adjustGenerationBatch(Config{PtrPhysicalBatchSize: new(512), PtrImageBatchTokenCapacity: new(1024)}, 1, false), "PhysicalBatchSize[512]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.String(); !strings.Contains(got, tt.want) {
				t.Errorf("Config.String(): got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDecisionProtocolConfigurationOverride(t *testing.T) {
	configured := NewConfig(WithDecisionProtocol(DecisionProtocolOpenJEV))
	if configured.DecisionProtocol != DecisionProtocolOpenJEV {
		t.Fatalf("configured protocol: got %q, want %q", configured.DecisionProtocol, DecisionProtocolOpenJEV)
	}
}

func TestChatTemplateKwargsOwnership(t *testing.T) {
	source := D{
		"preserve_thinking": true,
		"nested": D{
			"mode": "source",
		},
	}
	cfg := NewConfig(WithChatTemplateKwargs(source))

	source["preserve_thinking"] = false
	source["nested"].(D)["mode"] = "mutated"
	if got := cfg.ChatTemplateKwargs["preserve_thinking"]; got != true {
		t.Errorf("configured preserve_thinking: got %v, want true", got)
	}
	if got := cfg.ChatTemplateKwargs["nested"].(D)["mode"]; got != "source" {
		t.Errorf("configured nested mode: got %v, want source", got)
	}

	m := Model{cfg: cfg}
	exposed := m.Config()
	exposed.ChatTemplateKwargs["preserve_thinking"] = false
	exposed.ChatTemplateKwargs["nested"].(D)["mode"] = "mutated"
	if got := m.cfg.ChatTemplateKwargs["preserve_thinking"]; got != true {
		t.Errorf("model preserve_thinking: got %v, want true", got)
	}
	if got := m.cfg.ChatTemplateKwargs["nested"].(D)["mode"]; got != "source" {
		t.Errorf("model nested mode: got %v, want source", got)
	}
}

func TestAdjustAdmissionTimeout(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want time.Duration
	}{
		{"unset defaults", Config{}, defaultAdmissionTimeout},
		{"zero defaults", NewConfig(WithAdmissionTimeout(0)), defaultAdmissionTimeout},
		{"override preserved", NewConfig(WithAdmissionTimeout(45 * time.Second)), 45 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := adjustAdmissionTimeout(tt.cfg)
			if got := cfg.AdmissionTimeout(); got != tt.want {
				t.Errorf("AdmissionTimeout: got %s, want %s", got, tt.want)
			}
		})
	}

	if got := (Config{}).String(); !strings.Contains(got, "AdmissionTimeout[nil]") {
		t.Errorf("unadjusted Config.String() = %q, want nil admission timeout diagnostic", got)
	}
}

func TestAdjustQueueDepthDefault(t *testing.T) {
	cfg := adjustQueueDepth(Config{})
	if got := cfg.QueueDepth(); got != DefaultQueueDepth {
		t.Errorf("QueueDepth: got %d, want %d", got, DefaultQueueDepth)
	}
	if !strings.Contains(cfg.String(), "QueueDepth[2]") {
		t.Errorf("adjusted Config.String() missing effective queue-depth default in %q", cfg.String())
	}
}

func TestAdjustIMCSessionCapacity(t *testing.T) {
	tests := []struct {
		name   string
		cfg    Config
		pooled bool
		want   int
	}{
		{"derived default", NewConfig(WithNSeqMax(2), WithQueueDepth(2)), false, 4},
		{"queue expansion", NewConfig(WithNSeqMax(2), WithQueueDepth(4)), false, 8},
		{"explicit capacity preserved", NewConfig(WithNSeqMax(2), WithQueueDepth(2), WithIMCSessionCapacity(8)), false, 8},
		{"embedding has no session pool", NewConfig(WithModelFiles([]string{"all-MiniLM-L6-v2.gguf"}), WithNSeqMax(2), WithQueueDepth(2)), true, 0},
		{"rerank has no session pool", NewConfig(WithModelFiles([]string{"bge-reranker-v2-m3-Q8_0.gguf"}), WithNSeqMax(2), WithQueueDepth(2)), true, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := adjustIMCSessionCapacity(tt.cfg, tt.pooled)
			if got := cfg.IMCSessionCapacity(); got != tt.want {
				t.Errorf("IMCSessionCapacity: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestSWAFull(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want bool
	}{
		{"unset is not explicitly enabled", Config{}, false},
		{"enabled", NewConfig(WithSWAFull(true)), true},
		{"disabled", NewConfig(WithSWAFull(false)), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.SWAFull(); got != tt.want {
				t.Errorf("SWAFull: got %t, want %t", got, tt.want)
			}
		})
	}
}

func TestDraftModelIsSeparate(t *testing.T) {
	if (DraftModelConfig{NDraft: 4}).IsSeparate() {
		t.Errorf("IsSeparate() = true for config with no model files, want false")
	}
	if !(DraftModelConfig{ModelFiles: []string{"draft.gguf"}}).IsSeparate() {
		t.Errorf("IsSeparate() = false for config with model files, want true")
	}
}

func TestMTPNDraft(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want int
	}{
		{"no draft model uses default", NewConfig(), 3},
		{"separate-GGUF draft ignored for MTP, uses default", NewConfig(
			WithDraftModel(&DraftModelConfig{ModelFiles: []string{"d.gguf"}, NDraft: 9}),
		), 3},
		{"MTP override uses configured value", NewConfig(
			WithDraftModel(&DraftModelConfig{NDraft: 7}),
		), 7},
		{"MTP override with zero falls back to default", NewConfig(
			WithDraftModel(&DraftModelConfig{}),
		), 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mtpNDraft(tt.cfg); got != tt.want {
				t.Errorf("mtpNDraft() = %d, want %d", got, tt.want)
			}
		})
	}
}
