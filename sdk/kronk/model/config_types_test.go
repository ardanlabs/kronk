package model

import (
	"encoding/json"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
	"go.yaml.in/yaml/v2"
)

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
		{"NvidiaNemotronDecision", "nvidia-nemotron-decision", DecisionProtocolNvidiaNemotronDecision, false},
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
