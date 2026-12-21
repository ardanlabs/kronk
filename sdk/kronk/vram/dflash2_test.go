package vram

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
)

func TestDFlash2FromBytes(t *testing.T) {
	metadata := map[string]string{
		"general.architecture": "dflash",
		"dflash.block_count":   "3", "dflash.embedding_length": "24",
		"dflash.attention.head_count": "6", "dflash.attention.head_count_kv": "2",
		"dflash.attention.key_length": "4", "dflash.attention.value_length": "4",
		"dflash.block_size": "7", "dflash.target_layers": "[2 7 11]",
		"dflash.selector_rank": "5", "dflash.selector_top_k": "3",
		"dflash.conv_kernel_size": "2", "dflash.conv_group_size": "6",
	}
	tensors := []gguf.TensorInfo{
		{Name: "selector_hidden.weight", Dims: []int64{24, 5}},
		{Name: "selector_predecessor.weight", Dims: []int64{5, 23}},
		{Name: "selector_successor.weight", Dims: []int64{5, 23}},
	}
	data := deepseek41Header(t, metadata, tensors)
	cfg := Config{ContextWindow: 128, Slots: 2, NBatch: 19, NUBatch: 3, BytesPerElement: 2,
		RecurrentStateCopies: 9, ComputeContexts: 2, MTPContext: true, OutputRows: 1}
	metadata["dflash.target_feature_tap"] = "unknown"
	unsupported := deepseek41Header(t, metadata, tensors)
	delete(metadata, "dflash.target_feature_tap")
	if _, err := FromBytes(unsupported, int64(len(unsupported)), cfg); err == nil {
		t.Error("accepted unknown DFlash feature tap")
	}
	gpu, err := FromBytes(data, int64(len(data)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	in := gpu.Input
	if in.OutputRows != 14 || in.VocabularySize != 23 || in.ComputeContexts != 1 || in.RecurrentStateCopies != 1 || in.MTPContext {
		t.Fatalf("companion normalization: got %+v", in)
	}
	// Three layers, independent F16 K/V, eight elements per K/V row,
	// 256 aligned cells per sequence, and two sequences. No Markov state.
	if gpu.SlotMemory != 49152 {
		t.Errorf("independent KV: got %d, want 49152", gpu.SlotMemory)
	}
	if got := gpu.ModelWeightsCPU + gpu.ModelWeightsGPU; got != int64(len(data)) || in.TiedOutputFallback {
		t.Errorf("own weights: got %d, want %d without borrowed target weights", got, len(data))
	}
	// Compare against the ordinary graph at the minimum unsplit block capacity.
	// Two host feature slabs, NextN, twelve sparse proposals, sequence state,
	// shared selector and verifier scratch, and fourteen host logits rows.
	graph := in
	graph.NUBatch = 7
	base := llamaComputeMemory(graph)
	if got := gpu.ComputeMemory.WorkspaceCPU - base.WorkspaceCPU; got != 15364 {
		t.Errorf("host allocations: got %d, want 15364", got)
	}
	// A logical row adds two host feature rows, one device row and NextN.
	cfg.NBatch = 20
	more, err := FromBytes(data, int64(len(data)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := more.ComputeMemory.WorkspaceCPU - gpu.ComputeMemory.WorkspaceCPU; got != 672 {
		t.Errorf("host row allocation: got %d, want 672", got)
	}
	if got := more.ComputeMemory.WorkspaceGPU - gpu.ComputeMemory.WorkspaceGPU; got != 288 {
		t.Errorf("device row allocation: got %d, want 288", got)
	}
	// With logits larger than attention, shrinking the proposal limit must
	// still leave the entire physical graph reservation intact.
	graph.NUBatch, graph.VocabularySize = 19, 1024
	full := dflash2ComputeMemory(graph)
	graph.OutputRows, graph.dflash2.BlockSize = 8, 4
	limited := dflash2ComputeMemory(graph)
	if got := full.WorkspaceCPU - limited.WorkspaceCPU; got != 6*(4096+52) || full.WorkspaceGPU != limited.WorkspaceGPU {
		t.Errorf("six fewer proposals: got host/device savings %d/%d, want 24888/0", got, full.WorkspaceGPU-limited.WorkspaceGPU)
	}
	cfg.NBatch, cfg.GPULayers = 19, -1
	cpu, err := FromBytes(data, int64(len(data)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if cpu.TotalVRAM != 0 || cpu.KVCPUBytes != 49152 || cpu.ModelWeightsCPU != int64(len(data)) {
		t.Errorf("CPU placement: got VRAM/KV/weights %d/%d/%d", cpu.TotalVRAM, cpu.KVCPUBytes, cpu.ModelWeightsCPU)
	}
	if delta := cpu.UnifiedFootprint() - gpu.UnifiedFootprint(); delta < 0 || delta > 1 {
		t.Errorf("placement footprint: got CPU %d, GPU %d", cpu.UnifiedFootprint(), gpu.UnifiedFootprint())
	}
	// Public metadata loading must reject a malformed selector, not charge it
	// as ordinary DFlash or DSpark.
	tensors[2].Dims = []int64{5, 22}
	data = deepseek41Header(t, metadata, tensors)
	if _, err := FromBytes(data, int64(len(data)), cfg); err == nil {
		t.Error("mismatched selector codebooks: got nil error")
	}
}
