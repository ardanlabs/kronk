package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.yaml.in/yaml/v2"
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

func TestMoEMode(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    MoEMode
		wantErr bool
	}{
		{"auto", "auto", MoEModeAuto, false},
		{"experts CPU", "experts_cpu", MoEModeExpertsCPU, false},
		{"experts GPU", "experts_gpu", MoEModeExpertsGPU, false},
		{"keep top N", "keep_top_n", MoEModeKeepTopN, false},
		{"custom", "custom", MoEModeCustom, false},
		{"unknown", "unknown", MoEMode{}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseMoEMode(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseMoEMode() error = %v, wantErr %t", err, tt.wantErr)
			}
			if !got.Equal(tt.want) {
				t.Errorf("ParseMoEMode() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDecisionProtocol(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    DecisionProtocol
		wantErr bool
	}{
		{"unset", "", DecisionProtocol{}, false},
		{"OpenJEV", "openjev", DecisionProtocolOpenJEV, false},
		{"Jev-Style", "jev-style", DecisionProtocolJevStyle, false},
		{"Laya", "laya", DecisionProtocolLaya, false},
		{"Lev", "lev", DecisionProtocolLev, false},
		{"Kev", "kev", DecisionProtocolKev, false},
		{"Nimble", "nimble", DecisionProtocolNimble, false},
		{"Clef", "clef", DecisionProtocolClef, false},
		{"PplxDecider", "pplx-decider", DecisionProtocolPplxDecider, false},
		{"GraniteSwitch", "granite-switch", DecisionProtocolGraniteSwitch, false},
		{"H2OLightning", "h2o-lightning", DecisionProtocolH2OLightning, false},
		{"Lfm2D1", "lfm2-d1", DecisionProtocolLfm2D1, false},
		{"Lfm2D1Omni", "lfm2-d1-omni", DecisionProtocolLfm2D1Omni, false},
		{"Lfm3D1", "lfm3-d1", DecisionProtocolLfm3D1, false},
		{"Lfm3D1Omni", "lfm3-d1-omni", DecisionProtocolLfm3D1Omni, false},
		{"VllmDecision2", "vllm-decision2", DecisionProtocolVllmDecision2, false},
		{"VllmD3", "vllm-d3", DecisionProtocolVllmD3, false},
		{"unknown", "unknown", DecisionProtocol{}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseDecisionProtocol(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseDecisionProtocol() error = %v, wantErr %t", err, tt.wantErr)
			}
			if !got.Equal(tt.want) {
				t.Errorf("ParseDecisionProtocol() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGraniteSwitchProtocolDetection(t *testing.T) {
	profile := arch.Resolve(map[string]string{
		"general.architecture":        "graniteswitch",
		"graniteswitch.decision.type": "granite-switch",
	})
	if got := detectDecisionProtocol(DecisionProtocol{}, profile); !got.Equal(DecisionProtocolGraniteSwitch) {
		t.Errorf("detected protocol: got %v, want granite-switch", got)
	}
}

func TestH2OLightningProtocolDetection(t *testing.T) {
	profile := arch.Resolve(map[string]string{
		"general.architecture": "qwen35",
		"qwen35.decision.type": "h2o-lightning",
	})
	if got := detectDecisionProtocol(DecisionProtocol{}, profile); !got.Equal(DecisionProtocolH2OLightning) {
		t.Errorf("detected protocol: got %v, want h2o-lightning", got)
	}
}

func TestLFM2D1OmniProtocolDetection(t *testing.T) {
	profile := arch.Resolve(map[string]string{
		"general.architecture": "lfm2",
		"lfm2.decision.type":   "lfm2-d1-omni",
	})
	if got := detectDecisionProtocol(DecisionProtocol{}, profile); !got.Equal(DecisionProtocolLfm2D1Omni) {
		t.Errorf("detected protocol: got %v, want lfm2-d1-omni", got)
	}
}

func TestDefaultSplitMode(t *testing.T) {
	tests := []struct {
		name     string
		gpuCount int
	}{
		{"no GPU", 0},
		{"single GPU", 1},
		{"multiple GPUs", 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DefaultSplitMode(tt.gpuCount); got != SplitModeLayer {
				t.Errorf("DefaultSplitMode() = %s, want %s", got, SplitModeLayer)
			}
		})
	}
}

func TestParseSplitMode(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  SplitMode
	}{
		{"legacy row", "row", SplitModeRow},
		{"legacy row number", "2", SplitModeRow},
		{"tensor", "tensor", SplitModeTensor},
		{"tensor parallel alias", "tensor-parallel", SplitModeTensor},
		{"tensor number", "3", SplitModeTensor},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseSplitMode(tt.value)
			if err != nil {
				t.Fatalf("ParseSplitMode() error = %v, want nil", err)
			}
			if got != tt.want {
				t.Errorf("ParseSplitMode() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestSplitModeTensorToYZMAType(t *testing.T) {
	if got := SplitModeTensor.ToYZMAType(); got != llama.SplitMode(3) {
		t.Errorf("ToYZMAType() = %d, want 3", got)
	}
}

func TestMoEModeYAML(t *testing.T) {
	var cfg MoEConfig
	if err := yaml.Unmarshal([]byte("mode: experts_cpu\n"), &cfg); err != nil {
		t.Fatalf("yaml.Unmarshal() error = %v, want nil", err)
	}
	if !cfg.Mode.Equal(MoEModeExpertsCPU) {
		t.Errorf("yaml.Unmarshal() mode = %q, want %q", cfg.Mode, MoEModeExpertsCPU)
	}

	if err := yaml.Unmarshal([]byte("mode: unknown\n"), &cfg); err == nil {
		t.Fatal("yaml.Unmarshal() error = nil, want error")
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

func TestModelInfoStringIncludesNSWA(t *testing.T) {
	const nSWA = 4096

	got := (ModelInfo{NSWA: nSWA, FileType: 15, Quantization: "Q4_K - Medium"}).String()
	if !strings.Contains(got, "NSWA[4096]") {
		t.Errorf("ModelInfo.String: got %q, want NSWA[%d]", got, nSWA)
	}
	if !strings.Contains(got, "FileType[15]") || !strings.Contains(got, "Quantization[Q4_K - Medium]") {
		t.Errorf("ModelInfo.String: got %q, want friendly quantization", got)
	}
}

func TestFlashAttentionPresence(t *testing.T) {
	tests := []struct {
		name      string
		cfg       Config
		wantSet   bool
		wantValue FlashAttentionType
	}{
		{"unset", NewConfig(), false, FlashAttentionAuto},
		{"explicit enabled", NewConfig(WithFlashAttention(FlashAttentionEnabled)), true, FlashAttentionEnabled},
		{"explicit disabled", NewConfig(WithFlashAttention(FlashAttentionDisabled)), true, FlashAttentionDisabled},
		{"explicit auto", NewConfig(WithFlashAttention(FlashAttentionAuto)), true, FlashAttentionAuto},
		{"with config preserves explicit", NewConfig(WithConfig(NewConfig(WithFlashAttention(FlashAttentionEnabled)))), true, FlashAttentionEnabled},
		{"with config preserves unset", NewConfig(WithConfig(Config{})), false, FlashAttentionAuto},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.PtrFlashAttention != nil; got != tt.wantSet {
				t.Errorf("PtrFlashAttention presence: got %t, want %t", got, tt.wantSet)
			}
			if got := tt.cfg.FlashAttention(); got != tt.wantValue {
				t.Errorf("FlashAttention: got %s, want %s", got, tt.wantValue)
			}
		})
	}
}

func TestFlashAttentionToYZMAType(t *testing.T) {
	tests := []struct {
		name  string
		value FlashAttentionType
		want  llama.FlashAttentionType
	}{
		{"enabled", FlashAttentionEnabled, llama.FlashAttentionTypeEnabled},
		{"disabled", FlashAttentionDisabled, llama.FlashAttentionTypeDisabled},
		{"auto", FlashAttentionAuto, llama.FlashAttentionTypeAuto},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.value.toYZMAType(); got != tt.want {
				t.Errorf("toYZMAType: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestAdjustConfigUsesOneBatchDefault(t *testing.T) {
	tests := []struct {
		name        string
		cfg         Config
		pooled      bool
		wantNBatch  int
		wantNUBatch int
	}{
		{"text", NewConfig(WithContextWindow(8192), WithNSeqMax(4)), false, DefaultPrefillBatchSize + 4, DefaultPrefillBatchSize},
		{"projection", NewConfig(WithContextWindow(8192), WithNSeqMax(4), WithProjFile("mmproj.gguf")), false, DefaultPrefillBatchSize + 4, DefaultPrefillBatchSize},
		{"MoE CPU experts", NewConfig(WithContextWindow(8192), WithNSeqMax(4), WithMoE(&MoEConfig{Mode: MoEModeExpertsCPU})), false, DefaultPrefillBatchSize + 4, DefaultPrefillBatchSize},
		{"embedding", NewConfig(WithModelFiles([]string{"all-MiniLM-L6-v2.gguf"}), WithContextWindow(8192), WithNSeqMax(4)), true, DefaultPrefillBatchSize, DefaultPrefillBatchSize},
		{"rerank", NewConfig(WithModelFiles([]string{"bge-reranker-v2-m3-Q8_0.gguf"}), WithContextWindow(8192), WithNSeqMax(4)), true, DefaultPrefillBatchSize, DefaultPrefillBatchSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := adjustConfig(tt.cfg, 0, tt.pooled)
			if got := cfg.EffectiveNUBatch(); got != tt.wantNUBatch {
				t.Errorf("NUBatch: got %d, want %d", got, tt.wantNUBatch)
			}
			if got := cfg.EffectiveNBatch(); got != tt.wantNBatch {
				t.Errorf("NBatch: got %d, want %d", got, tt.wantNBatch)
			}
			if got := cfg.PrefillBatchSize(); got != DefaultPrefillBatchSize {
				t.Errorf("PrefillBatchSize: got %d, want %d", got, DefaultPrefillBatchSize)
			}
		})
	}
}

func TestAdjustConfigUsesConfiguredPrefillBatchSize(t *testing.T) {
	cfg := NewConfig(
		WithContextWindow(8192),
		WithNSeqMax(4),
		WithPrefillBatchSize(4096),
	)

	got := adjustConfig(cfg, 0, false)

	if got.PrefillBatchSize() != 4096 {
		t.Errorf("PrefillBatchSize: got %d, want %d", got.PrefillBatchSize(), 4096)
	}
	if got.EffectiveNBatch() != 4100 || got.EffectiveNUBatch() != 4096 {
		t.Errorf("effective batch: got %d/%d, want 4100/4096", got.EffectiveNBatch(), got.EffectiveNUBatch())
	}
}

func TestPrefillBatchSizeWhileGenerating(t *testing.T) {
	for _, size := range []int{512, 4096} {
		base := NewConfig(WithPrefillBatchSize(size), WithNSeqMax(3))
		if got := base.PrefillBatchSizeWhileGenerating(); got != size {
			t.Errorf("default contention limit: got %d, want %d", got, size)
		}
		cfg := NewConfig(WithPrefillBatchSize(size), WithNSeqMax(3), WithPrefillBatchSizeWhileGenerating(257))
		if got := cfg.PrefillBatchSizeWhileGenerating(); got != 257 {
			t.Errorf("explicit contention limit: got %d, want 257", got)
		}
		batch, ubatch := base.GenerationBatchSizes(1, false)
		gotBatch, gotUBatch := cfg.GenerationBatchSizes(1, false)
		if gotBatch != batch || gotUBatch != ubatch {
			t.Errorf("native capacities changed: got %d/%d, want %d/%d", gotBatch, gotUBatch, batch, ubatch)
		}
	}
	for _, size := range []int{-1, 0, 512, 4096} {
		cfg := NewConfig(WithModelFiles([]string{"test.gguf"}), WithPrefillBatchSizeWhileGenerating(size))
		err := validateConfig(t.Context(), cfg, func(context.Context, string, ...any) {})
		if (err != nil) != (size <= 0) {
			t.Errorf("limit %d: got %v, want error=%t", size, err, size <= 0)
		}
	}
}

func TestPhysicalBatchSize(t *testing.T) {
	for _, tt := range []struct {
		name       string
		physical   *int
		floor      int
		rows       int
		mtp        bool
		wantBatch  int
		wantUBatch int
	}{
		{"legacy", nil, 0, 1, false, 2051, 2048},
		{"split prefill", new(512), 0, 1, false, 2051, 512},
		{"classic reserve", new(512), 0, 9, false, 2075, 512},
		{"image floor", new(512), 1120, 1, false, 2051, 1120},
		{"logical cap", new(8192), 0, 1, false, 2051, 2051},
		{"MTP default capacity", nil, 0, 0, true, 2060, 2060},
		{"MTP explicit capacity", new(512), 0, 0, true, 2060, 512},
		{"MTP explicit reserve", new(257), 0, 7, true, 2069, 257},
		{"MTP image floor", new(512), 1120, 0, true, 2060, 1120},
		{"MTP logical cap", new(8192), 0, 0, true, 2060, 2060},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithPrefillBatchSize(2048), WithNSeqMax(3), WithImageBatchTokenCapacity(tt.floor))
			cfg.PtrPhysicalBatchSize = tt.physical
			batch, ubatch := cfg.GenerationBatchSizes(tt.rows, tt.mtp)
			if batch != tt.wantBatch || ubatch != tt.wantUBatch {
				t.Errorf("capacities: got %d/%d, want %d/%d", batch, ubatch, tt.wantBatch, tt.wantUBatch)
			}
			if cfg.PrefillBatchSize() != 2048 || cfg.PtrPhysicalBatchSize != tt.physical {
				t.Fatal("sizing changed the requested prompt or physical capacity")
			}
		})
	}
	resolved := adjustConfig(NewConfig(WithPrefillBatchSize(2048), WithPhysicalBatchSize(512), WithNSeqMax(1)), 0, false)
	if resolved.EffectiveNBatch() != 2049 || resolved.EffectiveNUBatch() != 512 || resolved.PrefillBatchSize() != 2048 {
		t.Fatalf("Florin configuration: got prompt=%d batch=%d/%d, want 2048 and 2049/512", resolved.PrefillBatchSize(), resolved.EffectiveNBatch(), resolved.EffectiveNUBatch())
	}
	for _, size := range []int{-1, 0, 512, math.MaxInt32 + 1} {
		cfg := NewConfig(WithModelFiles([]string{"test.gguf"}), WithPhysicalBatchSize(size))
		err := validateConfig(context.Background(), cfg, func(context.Context, string, ...any) {})
		if wantErr := size <= 0 || size > math.MaxInt32; (err != nil) != wantErr {
			t.Errorf("physical %d: got %v, want error=%t", size, err, wantErr)
		}
	}
}

func TestAdjustConfigDoesNotMutateDraftModelConfig(t *testing.T) {
	draft := &DraftModelConfig{ModelFiles: []string{"draft.gguf"}}
	cfg := adjustConfig(Config{PtrDraftModel: draft}, 0, false)

	if draft.NDraft != 0 {
		t.Errorf("caller draft NDraft: got %d, want 0", draft.NDraft)
	}
	if cfg.PtrDraftModel == draft {
		t.Fatal("adjusted config retained caller-owned draft pointer")
	}
	if cfg.PtrDraftModel.NDraft != defNDraft {
		t.Errorf("adjusted draft NDraft: got %d, want %d", cfg.PtrDraftModel.NDraft, defNDraft)
	}
}

func TestAdjustConfigUsesKronkThreadDefault(t *testing.T) {
	previous := runtime.GOMAXPROCS(0)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })

	for _, limit := range []struct {
		maxProcs int
		want     int
	}{
		{1, 4},
		{2, 4},
		{4, 4},
		{7, 7},
	} {
		runtime.GOMAXPROCS(limit.maxProcs)

		for _, tt := range []struct {
			name             string
			cfg              Config
			wantThreads      int
			wantThreadsBatch int
		}{
			{"unset", NewConfig(WithContextWindow(8192)), limit.want, limit.want},
			{"zero", NewConfig(WithContextWindow(8192), WithNThreads(0), WithNThreadsBatch(0)), limit.want, limit.want},
			{"negative", NewConfig(WithContextWindow(8192), WithNThreads(-1), WithNThreadsBatch(-1)), limit.want, limit.want},
			{"configured", NewConfig(WithContextWindow(8192), WithNThreads(2), WithNThreadsBatch(6)), 2, 6},
			{"generation only", NewConfig(WithContextWindow(8192), WithNThreads(3)), 3, limit.want},
			{"batch only", NewConfig(WithContextWindow(8192), WithNThreadsBatch(9)), limit.want, 9},
		} {
			t.Run(fmt.Sprintf("GOMAXPROCS=%d/%s", limit.maxProcs, tt.name), func(t *testing.T) {
				cfg := adjustConfig(tt.cfg, 0, false)
				if got := cfg.NThreads(); got != tt.wantThreads {
					t.Errorf("NThreads: got %d, want %d", got, tt.wantThreads)
				}
				if got := cfg.NThreadsBatch(); got != tt.wantThreadsBatch {
					t.Errorf("NThreadsBatch: got %d, want %d", got, tt.wantThreadsBatch)
				}
			})
		}
	}
}

func TestImageBatchTokenCapacity(t *testing.T) {
	for _, tt := range []struct {
		name       string
		capacity   int
		budget     int
		prefill    int
		mtp        bool
		wantBatch  int
		wantUBatch int
	}{
		{"no image defaults", 0, 0, 1024, false, 1026, 1024},
		{"default text prefill", 0, 0, 0, false, 2050, 2048},
		{"capacity only", 1120, 0, 512, false, 1122, 1120},
		{"budget only", 0, 768, 512, false, 770, 768},
		{"capacity exceeds budget", 1120, 768, 512, false, 1122, 1120},
		{"budget exceeds capacity", 768, 1120, 512, false, 1122, 1120},
		{"larger text prefill", 1120, 768, 4096, false, 4098, 4096},
		{"MTP generation reserve", 0, 1120, 512, true, 1128, 1128},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithNSeqMax(2), WithPrefillBatchSize(tt.prefill), WithImageBatchTokenCapacity(tt.capacity))
			if tt.budget > 0 {
				WithImageTokenBudget(tt.budget)(&cfg)
			}
			rows := 1
			if tt.mtp {
				rows = 4
			}
			got := adjustGenerationBatch(cfg, rows, tt.mtp)
			if got.PrefillBatchSize() != tt.prefill {
				t.Errorf("text contribution: got %d, want %d", got.PrefillBatchSize(), tt.prefill)
			}
			if got.EffectiveNBatch() != tt.wantBatch || got.EffectiveNUBatch() != tt.wantUBatch {
				t.Errorf("batch capacities: got %d/%d, want %d/%d", got.EffectiveNBatch(), got.EffectiveNUBatch(), tt.wantBatch, tt.wantUBatch)
			}
		})
	}
}

func TestAdjustGenerationBatchUsesPrefillBatchSize(t *testing.T) {
	tests := []struct {
		name                string
		generationRows      int
		singlePhysicalBatch bool
		wantNBatch          int
		wantNUBatch         int
	}{
		{"non-MTP", 1, false, 1028, 1024},
		{"MTP", 1 + defMTPNDraft, true, 1040, 1040},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithNSeqMax(4), WithPrefillBatchSize(1024))
			got := adjustGenerationBatch(cfg, tt.generationRows, tt.singlePhysicalBatch)

			if got.EffectiveNBatch() != tt.wantNBatch || got.EffectiveNUBatch() != tt.wantNUBatch {
				t.Errorf("batch = %d/%d, want %d/%d", got.EffectiveNBatch(), got.EffectiveNUBatch(), tt.wantNBatch, tt.wantNUBatch)
			}
		})
	}
}

func TestAdjustDefaultGenerationBatchBySlotCount(t *testing.T) {
	tests := []struct {
		nSeqMax   int
		wantPlain int
		wantMTP   int
	}{
		{nSeqMax: 1, wantPlain: 2049, wantMTP: 2052},
		{nSeqMax: 2, wantPlain: 2050, wantMTP: 2056},
		{nSeqMax: 4, wantPlain: 2052, wantMTP: 2064},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("slots-%d", tt.nSeqMax), func(t *testing.T) {
			plain := adjustConfig(NewConfig(
				WithContextWindow(8192),
				WithNSeqMax(tt.nSeqMax),
			), 0, false)
			if plain.EffectiveNBatch() != tt.wantPlain || plain.EffectiveNUBatch() != DefaultPrefillBatchSize {
				t.Errorf("plain batch = %d/%d, want %d/%d", plain.EffectiveNBatch(), plain.EffectiveNUBatch(), tt.wantPlain, DefaultPrefillBatchSize)
			}

			mtp := adjustGenerationBatch(plain, 1+defMTPNDraft, true)
			if mtp.EffectiveNBatch() != tt.wantMTP || mtp.EffectiveNUBatch() != tt.wantMTP {
				t.Errorf("MTP batch = %d/%d, want %d/%d", mtp.EffectiveNBatch(), mtp.EffectiveNUBatch(), tt.wantMTP, tt.wantMTP)
			}
		})
	}
}

func TestValidateGenerationBatchCapacity(t *testing.T) {
	tests := []struct {
		name              string
		nBatch            int
		generationReserve int
		wantErr           bool
	}{
		{"capacity available", 2056, 8, false},
		{"exact capacity", 8, 8, false},
		{"insufficient capacity", 7, 8, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateGenerationBatchCapacity(tt.nBatch, tt.generationReserve)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateGenerationBatchCapacity() error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestContextTopologyParamsProvidesFullContextPerSequence(t *testing.T) {
	for _, tt := range []struct {
		mode    KVCacheMode
		unified uint8
	}{
		{KVCachePartitioned, 0},
		{KVCacheShared, 1},
	} {
		got := contextTopologyParams(llama.ContextParams{}, 32_768, 4, tt.mode)
		if got.NCtx != 131_072 {
			t.Errorf("%s NCtx: got %d, want %d", tt.mode, got.NCtx, 131_072)
		}
		if got.NSeqMax != 4 {
			t.Errorf("%s NSeqMax: got %d, want %d", tt.mode, got.NSeqMax, 4)
		}
		if got.KVUnified != tt.unified {
			t.Errorf("%s KVUnified: got %d, want %d", tt.mode, got.KVUnified, tt.unified)
		}
	}
}

func TestContextParamsTraceDistinguishesTotalAndPerSequenceContext(t *testing.T) {
	params := contextTopologyParams(llama.ContextParams{}, 131_072, 2, KVCachePartitioned)

	var got string
	log := func(_ context.Context, _ string, args ...any) {
		got = fmt.Sprint(args[1])
	}
	logContextParamsTrace(t.Context(), params, 131_072, log)

	for _, want := range []string{"NCtxTotal[262144]", "NCtxPerSeq[131072]"} {
		if !strings.Contains(got, want) {
			t.Errorf("context params trace: got %q, want it to contain %q", got, want)
		}
	}
}

func TestKVCacheMode(t *testing.T) {
	if got := NewConfig().KVCacheMode(); got != KVCachePartitioned {
		t.Fatalf("default mode: got %q, want partitioned", got)
	}
	for _, mode := range []KVCacheMode{KVCachePartitioned, KVCacheShared} {
		cfg := NewConfig(WithKVCacheMode(mode))
		if got := cfg.KVCacheMode(); got != mode {
			t.Errorf("configured mode: got %q, want %q", got, mode)
		}
		data, err := json.Marshal(mode)
		if err != nil {
			t.Fatal(err)
		}
		var decoded KVCacheMode
		if err := json.Unmarshal(data, &decoded); err != nil || decoded != mode {
			t.Fatalf("JSON round trip: got %q, error %v, want %q", decoded, err, mode)
		}
	}
	var mode KVCacheMode
	if err := json.Unmarshal([]byte(`"unified"`), &mode); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestBatchSeqTokenLimit(t *testing.T) {
	tests := []struct {
		name    string
		nBatch  int
		nUBatch int
		want    int
	}{
		{"physical limit smaller", 8192, 2048, 2048},
		{"logical limit smaller", 1024, 2048, 1024},
		{"equal limits", 2048, 2048, 2048},
		{"logical limit unavailable", 0, 2048, 2048},
		{"physical limit unavailable", 2048, 0, 2048},
		{"both unavailable", 0, 0, 0},
		{"negative limits", -1, -1, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := batchSeqTokenLimit(tt.nBatch, tt.nUBatch); got != tt.want {
				t.Errorf("batchSeqTokenLimit: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestParamsStringIncludesZeroAndFalseValues(t *testing.T) {
	got := (Params{Grammar: "secret grammar"}).String()
	for _, want := range []string{
		"adaptive_p_decay[0]",
		"frequency_penalty[0]",
		"grammar[true]",
		"include_usage[false]",
		"logprobs[false]",
		"min_p[0]",
		"stream[false]",
		"top_logprobs[0]",
		"xtc_probability[0]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Params.String() missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "secret grammar") {
		t.Errorf("Params.String() exposed grammar contents in %q", got)
	}
}

func TestGGMLTypeString(t *testing.T) {
	tests := []struct {
		typ  GGMLType
		want string
	}{
		{GGMLTypeF32, "f32"},
		{GGMLTypeF16, "f16"},
		{GGMLTypeF8E4M3, "f8_e4m3"},
		{GGMLTypeQ4_0, "q4_0"},
		{GGMLTypeQ4_1, "q4_1"},
		{GGMLTypeQ5_0, "q5_0"},
		{GGMLTypeQ5_1, "q5_1"},
		{GGMLTypeQ8_0, "q8_0"},
		{GGMLTypeBF16, "bf16"},
		{GGMLTypeAuto, "auto"},
		{GGMLType{}, "auto"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			if got := tt.typ.String(); got != tt.want {
				t.Errorf("GGMLType.String() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseGGMLType(t *testing.T) {
	tests := []struct {
		input   string
		want    GGMLType
		wantErr bool
	}{
		{"f32", GGMLTypeF32, false},
		{"fp32", GGMLTypeF32, false},
		{"F32", GGMLTypeF32, false},
		{"f16", GGMLTypeF16, false},
		{"fp16", GGMLTypeF16, false},
		{"F16", GGMLTypeF16, false},
		{"f8_e4m3", GGMLTypeF8E4M3, false},
		{"fp8", GGMLTypeF8E4M3, false},
		{" FP8 ", GGMLTypeF8E4M3, false},
		{"F8_E4M3", GGMLTypeF8E4M3, false},
		{"q4_0", GGMLTypeQ4_0, false},
		{"q4", GGMLTypeQ4_0, false},
		{"Q4_0", GGMLTypeQ4_0, false},
		{"q4_1", GGMLTypeQ4_1, false},
		{"q5_0", GGMLTypeQ5_0, false},
		{"q5", GGMLTypeQ5_0, false},
		{"q5_1", GGMLTypeQ5_1, false},
		{"q8_0", GGMLTypeQ8_0, false},
		{"q8", GGMLTypeQ8_0, false},
		{"f8", GGMLTypeQ8_0, false},
		{"Q8_0", GGMLTypeQ8_0, false},
		{"bf16", GGMLTypeBF16, false},
		{"bfloat16", GGMLTypeBF16, false},
		{"BF16", GGMLTypeBF16, false},
		{"auto", GGMLTypeAuto, false},
		{"", GGMLTypeAuto, false},
		{"  auto  ", GGMLTypeAuto, false},
		{"invalid", GGMLTypeAuto, true},
		{"q3", GGMLTypeAuto, true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ParseGGMLType(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseGGMLType() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("ParseGGMLType() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFP8CacheConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name string
		k, v GGMLType
	}{
		{"both", GGMLTypeF8E4M3, GGMLTypeF8E4M3},
		{"keys only", GGMLTypeF8E4M3, GGMLTypeF16},
		{"values only", GGMLTypeF16, GGMLTypeF8E4M3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithCacheTypeK(tt.k), WithCacheTypeV(tt.v),
				WithFlashAttention(FlashAttentionDisabled))
			// Unlike block-quantized Q8_0, FP8 does not require Flash Attention.
			if err := validateConfig(t.Context(), cfg, func(context.Context, string, ...any) {}); err != nil {
				t.Fatal(err)
			}
		})
	}
	if got := GGMLTypeF8E4M3.ToYZMAType(); got != llama.GGMLTypeF8_E4M3 {
		t.Errorf("native FP8 type: got %d, want %d", got, llama.GGMLTypeF8_E4M3)
	}
	if got := GGMLTypeFromYZMA(llama.GGMLTypeF8_E4M3); got != GGMLTypeF8E4M3 {
		t.Errorf("FP8 from native: got %s, want f8_e4m3", got)
	}
	if got := GGMLTypeF8E4M3.ToVRAMType(); got != 43 {
		t.Errorf("VRAM FP8 type: got %d, want 43", got)
	}
}

func TestLazyMode(t *testing.T) {
	if got := NewConfig().LazyMode; !got.Equal(LazyModeAuto) {
		t.Fatalf("default lazy mode: got %v, want auto", got)
	}
	if got := DerefLazyMode(nil); got != LazyModeAuto {
		t.Fatalf("nil lazy mode: got %v, want auto", got)
	}
	for _, tt := range []struct {
		input  string
		want   LazyMode
		native llama.LazyMode
		json   string
	}{
		{"", LazyModeAuto, llama.LazyModeAuto, `"auto"`},
		{"auto", LazyModeAuto, llama.LazyModeAuto, `"auto"`},
		{"off", LazyModeOff, llama.LazyModeOff, `"off"`},
		{"on", LazyModeOn, llama.LazyModeOn, `"on"`},
		{" ON ", LazyModeOn, llama.LazyModeOn, `"on"`},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ParseLazyMode(tt.input)
			if err != nil {
				t.Fatal(err)
			}
			cfg := NewConfig(WithLazyMode(got))
			if cfg.LazyMode != tt.want || cfg.LazyMode.ToYZMAType() != tt.native {
				t.Fatalf("lazy mode/native: got %v/%v, want %v/%v", cfg.LazyMode, cfg.LazyMode.ToYZMAType(), tt.want, tt.native)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != tt.json {
				t.Fatalf("JSON lazy mode: got %s, want %s", encoded, tt.json)
			}
			var decoded LazyMode
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded != tt.want {
				t.Fatalf("JSON lazy mode: got %v, want %v", decoded, tt.want)
			}
		})
	}
	if _, err := ParseLazyMode("mmap"); err == nil {
		t.Fatal("invalid lazy mode accepted")
	}
	var decoded LazyMode
	if err := json.Unmarshal([]byte(`"mmap"`), &decoded); err == nil {
		t.Fatal("invalid JSON lazy mode accepted")
	}
}

func TestLoadRejectsUnsupportedLayerCount(t *testing.T) {
	file := filepath.Join(t.TempDir(), "model.gguf")
	writeTestGGUF(t, file, map[string]any{"llama.block_count": uint32(513)})

	// Exercise the native boundary without relying on any earlier model probes.
	for _, files := range [][]string{{file}, {file, "second.gguf"}} {
		_, err := loadModelFromFiles(t.Context(), nil, files, llama.ModelParams{})
		if count, ok := errors.AsType[gguf.LayerCountError](err); !ok || count != 513 {
			t.Errorf("%d files: got %v, want layer count error for 513", len(files), err)
		}
	}
}

func TestLoadMode(t *testing.T) {
	if got := (LoadMode{}); !got.Equal(LoadModeAuto) {
		t.Errorf("LoadMode zero value = %v, want %v", got, LoadModeAuto)
	}
	if got := DerefLoadMode(nil); got != LoadModeAuto {
		t.Errorf("DerefLoadMode(nil) = %v, want %v", got, LoadModeAuto)
	}

	tests := []struct {
		name    string
		input   string
		want    LoadMode
		wantStr string
		wantErr bool
	}{
		{"default", "", LoadModeAuto, "auto", false},
		{"auto", "auto", LoadModeAuto, "auto", false},
		{"mmap", "mmap", LoadModeMMap, "mmap", false},
		{"none", "none", LoadModeNone, "none", false},
		{"mlock", "mlock", LoadModeMLock, "mlock", false},
		{"mmap mlock", "mmap+mlock", LoadModeMMapMLock, "mmap+mlock", false},
		{"direct io", "direct-io", LoadModeDirectIO, "direct-io", false},
		{"dio alias", "dio", LoadModeDirectIO, "direct-io", false},
		{"invalid", "buffered", LoadModeAuto, "auto", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseLoadMode(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseLoadMode() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ParseLoadMode() = %v, want %v", got, tt.want)
			}
			if got.String() != tt.wantStr {
				t.Errorf("LoadMode.String() = %q, want %q", got.String(), tt.wantStr)
			}
		})
	}
}

func TestLoadModeToYZMAType(t *testing.T) {
	tests := []struct {
		mode LoadMode
		want llama.LoadMode
	}{
		{LoadModeAuto, llama.LoadModeAuto},
		{LoadModeMMap, llama.LoadModeMmap},
		{LoadModeNone, llama.LoadModeNone},
		{LoadModeMLock, llama.LoadModeMlock},
		{LoadModeMMapMLock, llama.LoadModeMmapMlock},
		{LoadModeDirectIO, llama.LoadModeDirectIO},
	}

	for _, tt := range tests {
		if got := tt.mode.ToYZMAType(); got != tt.want {
			t.Errorf("LoadMode(%s).ToYZMAType() = %v, want %v", tt.mode, got, tt.want)
		}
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

func TestSpeculationMode(t *testing.T) {
	if got := NewConfig().SpeculationMode(); got != SpeculationAuto {
		t.Errorf("default SpeculationMode() = %q, want %q", got, SpeculationAuto)
	}
	if got := NewConfig(WithSpeculationMode(SpeculationDisabled)).SpeculationMode(); got != SpeculationDisabled {
		t.Errorf("SpeculationMode() = %q, want %q", got, SpeculationDisabled)
	}
	for _, mode := range []SpeculationMode{SpeculationDSpark, SpeculationDFlash2} {
		cfg := NewConfig(WithSpeculationMode(mode), WithDrafterFile("sidecar.gguf"))
		if cfg.SpeculationMode() != mode || cfg.DrafterFile != "sidecar.gguf" {
			t.Errorf("%s options: got %+v", mode, cfg)
		}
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

func TestValidateConfig(t *testing.T) {
	discardLogger := func(ctx context.Context, msg string, args ...any) {}
	tempDir := t.TempDir()
	adapterFile := filepath.Join(tempDir, "adapter.gguf")
	if err := os.WriteFile(adapterFile, []byte("adapter"), 0600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	tests := []struct {
		want    string
		cfg     Config
		wantErr bool
	}{
		{"multi GPU setup is valid", NewConfig(
			WithDevices([]string{"CUDA0", "CUDA1"}),
			WithModelFiles([]string{"dummy.gguf"}),
		), false},
		{"decision protocol is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocolOpenJEV),
		), false},
		{"Granite Switch protocol is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocolGraniteSwitch),
		), false},
		{"H2O Lightning protocol is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocolH2OLightning),
		), false},
		{"LFM2 D1 Omni protocol is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocolLfm2D1Omni),
		), false},
		{"unknown decision protocol is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocol{value: "unknown"}),
		), true},
		{"mmap mlock load mode is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithLoadMode(LoadModeMMapMLock),
		), false},
		{"lazy mode on is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithLazyMode(LazyModeOn),
		), false},
		{"unknown lazy mode is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithLazyMode(LazyMode{value: "unknown"}),
		), true},
		{"MTP nDraft override (no draft files) is valid even with NSeqMax>1", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithNSeqMax(4),
			WithDraftModel(&DraftModelConfig{NDraft: 6}),
		), false},
		{"MTP nDraft override with zero is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDraftModel(&DraftModelConfig{}),
		), false},
		{"MTP nDraft override rejects negative ndraft", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDraftModel(&DraftModelConfig{NDraft: -1}),
		), true},
		{"adapter is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: 1}}),
		), false},
		{"zero adapter scale is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: 0}}),
		), false},
		{"relative adapter path is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: "adapter.gguf", Scale: 1}}),
		), true},
		{"negative adapter scale is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: -1}}),
		), true},
		{"non-finite adapter scale is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: float32(math.Inf(1))}}),
		), true},
		{"duplicate adapter path is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: 1}, {Path: adapterFile, Scale: 0.5}}),
		), true},
		{"negative queue depth is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithQueueDepth(-1),
		), true},
		{"negative IMC session capacity is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithIMCSessionCapacity(-1),
		), true},
		{"IMC session capacity below admission is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithNSeqMax(2),
			WithQueueDepth(2),
			WithIMCSessionCapacity(3),
		), true},
		{"IMC session capacity equal to admission is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithNSeqMax(2),
			WithQueueDepth(2),
			WithIMCSessionCapacity(4),
		), false},
		{"embedding ignores generation admission floor", NewConfig(
			WithModelFiles([]string{"Qwen3-Embedding-0.6B-Q8_0.gguf"}),
			WithNSeqMax(4),
			WithQueueDepth(2),
			WithIMCSessionCapacity(4),
		), false},
		{"negative admission timeout is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdmissionTimeout(-time.Second),
		), true},
		{"zero prefill batch size is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithPrefillBatchSize(0),
		), true},
		{"negative prefill batch size is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithPrefillBatchSize(-1),
		), true},
		{"negative image batch token capacity is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithImageBatchTokenCapacity(-1),
		), true},
		{"zero image batch token capacity is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithImageBatchTokenCapacity(0),
		), false},
		{"zero image token budget is invalid", NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithImageTokenBudget(0)), true},
		{"negative image token budget is invalid", NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithImageTokenBudget(-1)), true},
		{"oversized image token budget is invalid", NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithImageTokenBudget(math.MaxInt32+1)), true},
		{"positive image token budget is valid", NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithImageTokenBudget(768)), false},
		{"quantized V cache with Flash Attention disabled is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithCacheTypeV(GGMLTypeQ8_0),
			WithFlashAttention(FlashAttentionDisabled),
		), true},
		{"quantized V cache with Flash Attention auto is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithCacheTypeV(GGMLTypeQ8_0),
			WithFlashAttention(FlashAttentionAuto),
		), false},
		{"quantized V cache with Flash Attention enabled is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithCacheTypeV(GGMLTypeQ8_0),
			WithFlashAttention(FlashAttentionEnabled),
		), false},
		{"F16 V cache with Flash Attention disabled is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithCacheTypeV(GGMLTypeF16),
			WithFlashAttention(FlashAttentionDisabled),
		), false},
		{"projector device is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithProjDevice("CUDA1"),
		), false},
		{"projector device with explicit GPU offload is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithProjDevice("CUDA1"),
			WithProjOnCPU(false),
		), false},
		{"projector device conflicts with CPU placement", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithProjDevice("CUDA1"),
			WithProjOnCPU(true),
		), true},
	}
	{
		for _, tt := range tests {
			t.Run(tt.want, func(t *testing.T) {
				err := validateConfig(context.Background(), tt.cfg, discardLogger)
				if err == nil {
					err = validateIMCSessionCapacity(tt.cfg, isEmbedOrRerankConfig(tt.cfg))
				}
				if (err != nil) != tt.wantErr {
					t.Errorf("validateConfig() error = %v, wantErr %v", err, tt.wantErr)
					return
				}
			})
		}
	}
}
