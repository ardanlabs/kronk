package vram

import "testing"

func TestQwen2VLBackboneAndProjector(t *testing.T) {
	backbone := deepseek41Header(t, map[string]string{
		"general.architecture":            "qwen2vl",
		"qwen2vl.block_count":             "36",
		"qwen2vl.embedding_length":        "2048",
		"qwen2vl.attention.head_count":    "16",
		"qwen2vl.attention.head_count_kv": "2",
	}, nil)
	projector := deepseek41Header(t, map[string]string{
		"general.architecture":             "clip",
		"clip.has_llava_projector":         "true",
		"clip.vision.block_count":          "32",
		"clip.vision.embedding_length":     "1280",
		"clip.vision.attention.head_count": "16",
	}, nil)

	const backboneSize, projectorSize = 3 << 30, 1 << 30
	for _, tt := range []struct {
		name           string
		context, slots int64
	}{
		{"baseline", 2048, 1},
		{"longer context", 4096, 1},
		{"more slots", 2048, 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{ContextWindow: tt.context, Slots: tt.slots, BytesPerElement: 2}
			model, err := FromBytes(backbone, backboneSize, cfg)
			if err != nil {
				t.Fatal(err)
			}
			// Each layer stores F16 keys and values for two 128-wide KV heads.
			wantKV := tt.context * tt.slots * 36 * 2 * 128 * 2 * 2
			if model.SlotMemory != wantKV {
				t.Errorf("backbone KV: got %d, want %d", model.SlotMemory, wantKV)
			}

			proj, err := ProjectorFromBytes(projector, projectorSize, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if proj.SlotMemory != 0 {
				t.Errorf("projector KV: got %d, want 0", proj.SlotMemory)
			}
			wantProjector := projectorSize + EstimateComputeBuffer(Input{ModelSizeBytes: projectorSize})
			want := backboneSize + wantKV + EstimateComputeBuffer(model.Input) + wantProjector
			if got := model.UnifiedFootprint() + proj.UnifiedFootprint(); got != want {
				t.Errorf("backbone plus one projector: got %d, want %d", got, want)
			}
		})
	}
}
