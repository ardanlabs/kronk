package vram

import "testing"

// b13695's test-llama-archs repeats blocks 2 and 3 of five physical blocks.
// Only blocks 0 and 2 store indexer keys.
func glmLoopMetadata() map[string]string {
	return map[string]string{
		"general.architecture": "glm-loop", "glm-loop.block_count": "5",
		"glm-loop.context_length": "4096", "glm-loop.embedding_length": "128",
		"glm-loop.loop.start": "2", "glm-loop.loop.end": "4", "glm-loop.loop.count": "2",
		"glm-loop.attention.head_count": "1", "glm-loop.attention.head_count_kv": "1",
		"glm-loop.attention.key_length": "576", "glm-loop.attention.value_length": "512",
		"glm-loop.attention.indexer.key_length": "128", "glm-loop.attention.sliding_window": "256",
		"glm-loop.attention.indexer.types": "[true false true false false]",
	}
}

func TestGLMLoopCache(t *testing.T) {
	const full = 2048 * 576 * 2
	const index = 2048 * 128 * 2
	// Each partition rounds 256 window + 128 batch cells up to 512.
	const window = 2 * 512 * 576 * 2
	const sharedWindow = 768 * 576 * 2
	const total = 5*full + 2*index + 2*window
	const sharedTotal = 5*full + 2*index + 2*sharedWindow
	for _, tt := range []struct {
		name                          string
		gpuLayers                     int64
		cpu, unified, swaFull         bool
		wantTotal, wantGPU, wantFirst int64
	}{
		{"all", 0, false, false, false, total, total, 3*full + 2*index + window},
		{"output and coda", 2, false, false, false, total, full, full},
		{"one repeated block", 3, false, false, false, total, 2*full + window, 2*full + window},
		{"both repeated blocks", 4, false, false, false, total, 3*full + 2*window + index, 2*full + 2*window + index},
		{"CPU cache", 0, true, false, false, total, 0, 0},
		{"shared", 0, false, true, false, sharedTotal, sharedTotal, 3*full + 2*index + sharedWindow},
		{"full window", 0, false, false, true, 7*full + 2*index, 7*full + 2*index, 4*full + 2*index},
		{"shared full window", 0, false, true, true, 7*full + 2*index, 7*full + 2*index, 4*full + 2*index},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{ContextWindow: 1024, Slots: 2, NUBatch: 128, BytesPerElement: 2, GPULayers: tt.gpuLayers,
				KVCacheOnCPU: tt.cpu, KVUnified: tt.unified, SWAFull: tt.swaFull}
			r, err := FromBytes(deepseek41Header(t, glmLoopMetadata(), nil), 6000, cfg)
			if err != nil {
				t.Fatal(err)
			}
			wantWeights := int64(6000)
			if tt.gpuLayers > 0 {
				wantWeights = 1000 * tt.gpuLayers
			}
			if r.Input.BlockCount != 5 || r.Input.SlidingWindowLayers != 2 || r.ModelWeightsGPU != wantWeights {
				t.Errorf("physical blocks/SWA slots/GPU weights: got %d/%d/%d, want 5/2/%d", r.Input.BlockCount, r.Input.SlidingWindowLayers, r.ModelWeightsGPU, wantWeights)
			}
			if r.SlotMemory != tt.wantTotal || r.KVPerSlot != tt.wantTotal/2 || r.KVVRAMBytes != tt.wantGPU || r.KVCPUBytes != tt.wantTotal-tt.wantGPU {
				t.Errorf("cache total/per slot/GPU/CPU: got %d/%d/%d/%d, want %d/%d/%d/%d", r.SlotMemory, r.KVPerSlot, r.KVVRAMBytes, r.KVCPUBytes, tt.wantTotal, tt.wantTotal/2, tt.wantGPU, tt.wantTotal-tt.wantGPU)
			}
			devices := r.CalculatePerDevice(2, []float64{1, 1}, nil, 0)
			if devices[0].KVBytes != tt.wantFirst || devices[1].KVBytes != tt.wantGPU-tt.wantFirst {
				t.Errorf("split cache: got %d/%d, want %d/%d", devices[0].KVBytes, devices[1].KVBytes, tt.wantFirst, tt.wantGPU-tt.wantFirst)
			}
		})
	}
}

func TestGLMLoopMetadata(t *testing.T) {
	for _, tt := range []struct {
		key, value string
		wantErr    bool
	}{
		{"attention.indexer.types", "[1, 0, 1, 0, 0]", false},
		{"attention.indexer.types", "[false true true false false]", true},
		{"attention.indexer.types", "[true false]", true},
		{"attention.indexer.types", "[true false invalid true false false]", true},
		{"attention.shared_kv_layers", "1", true},
		{"attention.head_count_kv", "[1 1]", true},
		{"attention.head_count_kv", "[1 1 1 0 1]", true},
		{"loop.start", "0", false},
		{"loop.start", "", true},
		{"loop.end", "2", true},
		{"loop.end", "5", true},
		{"loop.count", "3", true},
		{"attention.sliding_window", "4097", true},
		{"attention.sliding_window", "0", true},
		{"nextn_predict_layers", "1", true},
		{"block_count", "511", true},
	} {
		metadata := glmLoopMetadata()
		metadata["glm-loop."+tt.key] = tt.value
		_, err := FromBytes(deepseek41Header(t, metadata, nil), 6000, Config{ContextWindow: 1024, Slots: 1, BytesPerElement: 2})
		if (err != nil) != tt.wantErr {
			t.Errorf("%s=%q: got %v, want error %v", tt.key, tt.value, err, tt.wantErr)
		}
	}
}
