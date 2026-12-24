package vram

import "testing"

func TestSupportsKVCacheOffload(t *testing.T) {
	for _, arch := range []string{"deepseek32", "dots3note", "glm-dsa", "hy_v4", "mistral-large4", "nemochonk", "qwen4exp", "kimi-k31"} {
		if !SupportsKVCacheOffload(arch) {
			t.Errorf("%s: got unsupported, want supported", arch)
		}
	}
	for _, arch := range []string{"", "llama", "kimi-k3", "glm5-next", "glm-loop", "hy_v4_flash", "deepseek41"} {
		if SupportsKVCacheOffload(arch) {
			t.Errorf("%s: got supported, want unsupported", arch)
		}
	}
}

func TestKVCacheOffloadPlacement(t *testing.T) {
	// Trunk: one recurrent, one dense and two sparse attention layers.
	// The last layer belongs to the separate MTP context.
	input := Input{
		Architecture: "qwen4exp", ContextWindow: 1024, Slots: 2, BlockCount: 5,
		HeadCountKV: 1, KeyLength: 128, ValueLength: 64, BytesPerElement: 2,
		RecurrentPattern: []bool{false, true, false, false, false}, RecurrentStateBytes: 4096,
		IndexerKeyLength: 32, CompressRatios: []int64{4, 4, 0, 4, 4},
		NextNPredictLayers: 1, ComputeContexts: 2,
	}
	const kv = 2048 * (128 + 64) * 2
	const index = 2048 * 32 * 2
	const total = 4*(kv+index) + 2*4096
	for _, tt := range []struct {
		gpuLayers int64
		cpu       bool
		wantGPU   int64
	}{
		{0, false, total - 2*kv},
		{3, false, kv + 2*index}, // output, draft, one sparse layer
		{-1, false, 0},
		{0, true, 0},
	} {
		input.GPULayers, input.KVCacheOnCPU = tt.gpuLayers, tt.cpu
		input.KVCacheOffload = false
		before := Calculate(input)
		input.KVCacheOffload = true
		r := Calculate(input)
		if before.KVCacheOffloadBytes != 0 || r.KVCacheOffloadBytes != 2*kv || r.KVVRAMBytes != tt.wantGPU || r.KVCPUBytes != total-tt.wantGPU {
			t.Errorf("layers %d CPU %t: got mapped/GPU/CPU %d/%d/%d, want %d/%d/%d", tt.gpuLayers, tt.cpu, r.KVCacheOffloadBytes, r.KVVRAMBytes, r.KVCPUBytes, 2*kv, tt.wantGPU, total-tt.wantGPU)
		}
		if r.UnifiedFootprint() != before.UnifiedFootprint() || r.TotalSystemRAMEst-before.TotalSystemRAMEst != before.TotalVRAM-r.TotalVRAM {
			t.Error("cache movement changed aggregate memory")
		}
		budget := FitConstraints{Threshold: 1, CombinedFreeBytes: r.TotalVRAM, SystemRAMBytes: r.TotalSystemRAMEst}
		if !AssessFit(r, budget).Fits {
			t.Error("exact capacity should fit")
		}
		budget.SystemRAMBytes--
		if AssessFit(r, budget).Fits {
			t.Error("insufficient mapped host capacity should not fit")
		}
	}
	input.MTPContext = true
	if got := Calculate(input).KVCacheOffloadBytes; got != 0 {
		t.Errorf("draft mapping: got %d, want 0", got)
	}
}

func TestKVCacheOffloadMetadata(t *testing.T) {
	for _, tt := range []struct {
		arch        string
		fields      map[string]string
		mapped, gpu int64
	}{
		{"qwen4exp", map[string]string{"compress_ratios": "[0 4 0]", "recurrent_layers": "false"}, 2 * 65536, 4*65536 + 3*32768},
		{"mistral-large4", map[string]string{"kv_source_map": "[0 0 2]", "indexer.types": "[1 1 0]"}, 2 * 65536, 2 * 16384},
		{"dots3note", map[string]string{"sliding_window_pattern": "[false true false]", "sliding_window": "256"}, 2 * 65536, 32768 + 2*16384},
		{"hy_v4", nil, 0, 3 * 65536},
	} {
		metadata := map[string]string{
			"general.architecture": tt.arch, tt.arch + ".block_count": "3", tt.arch + ".embedding_length": "512",
			tt.arch + ".attention.head_count": "8", tt.arch + ".attention.head_count_kv": "1",
			tt.arch + ".attention.key_length": "64", tt.arch + ".attention.value_length": "64",
			tt.arch + ".attention.indexer.key_length": "16",
		}
		for key, value := range tt.fields {
			metadata[tt.arch+".attention."+key] = value
		}
		r, err := FromBytes(deepseek41Header(t, metadata, nil), 1<<30, Config{ContextWindow: 512, Slots: 1, BytesPerElement: 2, KVCacheOffload: true})
		if err != nil {
			t.Fatalf("%s: %v", tt.arch, err)
		}
		if r.KVCacheOffloadBytes != tt.mapped || r.KVVRAMBytes != tt.gpu {
			t.Errorf("%s mapped/GPU: got %d/%d, want %d/%d", tt.arch, r.KVCacheOffloadBytes, r.KVVRAMBytes, tt.mapped, tt.gpu)
		}
	}
}

func TestKVCacheOffloadQwen4MTP(t *testing.T) {
	// Qwen4-35B-A3B UD-Q2_K_XL: the final positive ratio is the MTP
	// layer, not an eleventh mapped target layer. Metal reports a 320 MiB file.
	metadata := map[string]string{
		"general.architecture": "qwen4exp", "qwen4exp.block_count": "41", "qwen4exp.nextn_predict_layers": "1",
		"qwen4exp.embedding_length": "2560", "qwen4exp.attention.head_count": "24", "qwen4exp.attention.head_count_kv": "2",
		"qwen4exp.attention.key_length": "256", "qwen4exp.attention.value_length": "256", "qwen4exp.attention.indexer.key_length": "128",
		"qwen4exp.attention.compress_ratios": "[0 0 0 4 0 0 0 4 0 0 0 4 0 0 0 4 0 0 0 4 0 0 0 4 0 0 0 4 0 0 0 4 0 0 0 4 0 0 0 4 4]",
	}
	data := deepseek41Header(t, metadata, nil)
	cfg := Config{ComputeBackend: "metal", ContextWindow: 8192, Slots: 2, TypeK: 1, TypeV: 1, BytesPerElement: 2, ComputeContexts: 2}
	before, err := FromBytes(data, 1<<30, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Input.CompressRatios) != 0 || before.KVCacheOffloadBytes != 0 {
		t.Error("offload disabled but sparse placement metadata or mapped bytes present")
	}
	cfg.KVCacheOffload = true
	after, err := FromBytes(data, 1<<30, cfg)
	if err != nil {
		t.Fatal(err)
	}
	const want = 335544320
	if after.KVCacheOffloadBytes != want || before.KVVRAMBytes-after.KVVRAMBytes != want {
		t.Errorf("mapped/GPU reduction: got %d/%d, want %d/%d", after.KVCacheOffloadBytes, before.KVVRAMBytes-after.KVVRAMBytes, want, want)
	}
}

func TestKVCacheOffloadPagePadding(t *testing.T) {
	// Each Q8_0 tensor has 256 rows of 34 bytes and occupies three pages.
	r := Calculate(Input{Architecture: "nemochonk", ContextWindow: 256, Slots: 1, BlockCount: 1,
		HeadCountKV: 1, KeyLength: 32, ValueLength: 32, IndexerKeyLength: 32, TypeK: 8, TypeV: 8, KVCacheOffload: true})
	if r.KVCacheOffloadBytes != 6*4096 || r.KVVRAMBytes != 256*34 || r.SlotMemory != 6*4096+256*34 {
		t.Errorf("mapped/index/total: got %d/%d/%d, want %d/%d/%d", r.KVCacheOffloadBytes, r.KVVRAMBytes, r.SlotMemory, 6*4096, 256*34, 6*4096+256*34)
	}
}
