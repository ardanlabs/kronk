package vram

import (
	"maps"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

func TestFromBytesClefOmniMemory(t *testing.T) {
	metadata := map[string]string{
		"general.architecture":  "clef-omni",
		"clef-omni.block_count": "2", "clef-omni.embedding_length": "256",
		"clef-omni.attention.head_count": "8", "clef-omni.attention.head_count_kv": "4",
		"clef-omni.expert_count": "128", "clef-omni.expert_used_count": "8",
		"clef-omni.feed_forward_length": "8192", "clef-omni.expert_feed_forward_length": "1024",
		"clef-omni.decision.type": "cloudflare-clef-omni", "clef-omni.vocab_size": "151936",
	}
	tensors := []gguf.TensorInfo{
		{Name: "token_embd.weight", Dims: []int64{256, 1024}},
		{Name: "blk.0.ffn_up_exps.weight", Dims: []int64{256, 1024, 128}},
		{Name: "blk.1.ffn_up_exps.weight", Dims: []int64{256, 1024, 128}},
	}
	cfg := Config{ContextWindow: 4096, Slots: 2, NUBatch: 128, BytesPerElement: 2, ComputeBackend: "metal", KVUnified: true}
	baseline, err := FromBytes(deepseek41Header(t, metadata, tensors), 1<<30, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if baseline.Input.ComputeKind != modelprofile.ComputeClefOmni || !baseline.Input.NoPersistentCache || baseline.SlotMemory != 0 || baseline.KVPerSlot != 0 {
		t.Fatalf("batch-local memory: got %+v, want Clef-omni without persistent state", baseline)
	}
	if baseline.MoE == nil || !baseline.MoE.IsMoE || baseline.ExpertCPUBytes == 0 {
		t.Fatalf("expert residency: got %+v, want routed experts on CPU", baseline)
	}
	if baseline.Input.NUBatch != 128 || baseline.Input.Slots != 2 || baseline.Input.TiedOutputFallback {
		t.Fatalf("physical batch/slots/tied: got %d/%d/%t, want 128/2/false", baseline.Input.NUBatch, baseline.Input.Slots, baseline.Input.TiedOutputFallback)
	}
	for _, tt := range []struct {
		name, key, value string
		grow             bool
	}{
		{"more experts", "clef-omni.expert_count", "256", true},
		{"more selected experts", "clef-omni.expert_used_count", "16", true},
		{"wider experts", "clef-omni.expert_feed_forward_length", "2048", true},
		{"per-layer expert widths", "clef-omni.expert_feed_forward_length", "[1024, 2048]", true},
		{"loader width fallback", "clef-omni.expert_feed_forward_length", "", false},
		{"no vocabulary logits", "clef-omni.vocab_size", "999999", false},
		{"layer arena reuse", "clef-omni.block_count", "4", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			values := maps.Clone(metadata)
			values[tt.key] = tt.value
			if tt.value == "" {
				delete(values, tt.key)
			}
			result, err := FromBytes(deepseek41Header(t, values, tensors), 1<<30, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := result.ComputeBufferEst, baseline.ComputeBufferEst; (tt.grow && got <= want) || (!tt.grow && got != want) {
				t.Errorf("compute: got %d, baseline %d, want growth=%t", got, want, tt.grow)
			}
		})
	}
	for _, tt := range []struct {
		name string
		cfg  Config
		grow bool
	}{
		{"long context", Config{ContextWindow: 32768, Slots: 2, NUBatch: 128, KVUnified: true}, false},
		{"larger batch", Config{ContextWindow: 4096, Slots: 2, NUBatch: 256, KVUnified: true}, true},
		{"non-flash", Config{ContextWindow: 4096, Slots: 2, NUBatch: 128, VTransposed: true}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.cfg.ComputeBackend = "metal"
			tt.cfg.BytesPerElement = 2
			result, err := FromBytes(deepseek41Header(t, metadata, tensors), 1<<30, tt.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if result.SlotMemory != 0 || (tt.grow && result.ComputeBufferEst <= baseline.ComputeBufferEst) || (!tt.grow && result.ComputeBufferEst != baseline.ComputeBufferEst) {
				t.Errorf("batch-local estimate: got state/compute %d/%d, baseline compute %d, want growth=%t", result.SlotMemory, result.ComputeBufferEst, baseline.ComputeBufferEst, tt.grow)
			}
		})
	}
	input := baseline.Input
	input.NoPersistentCache = false // The allocation family alone also excludes cache/gathers.
	if result := Calculate(input); result.SlotMemory != 0 || result.ComputeBufferEst != baseline.ComputeBufferEst {
		t.Errorf("allocation-family policy: got state/compute %d/%d, want 0/%d", result.SlotMemory, result.ComputeBufferEst, baseline.ComputeBufferEst)
	}
	input = baseline.Input
	input.ComputeKind = modelprofile.ComputeClef
	if got := EstimateComputeBuffer(input); got >= baseline.ComputeBufferEst {
		t.Errorf("dense Clef compute: got %d, want less than MoE %d", got, baseline.ComputeBufferEst)
	}
}
