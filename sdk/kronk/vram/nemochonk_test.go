package vram

import (
	"maps"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
)

func TestFromBytesNemoChonk(t *testing.T) {
	// Nano MXFP4 has irregularly spaced attention layers. Averaging all 40
	// KV head counts would truncate to zero and fail VRAM validation.
	metadata := map[string]string{
		"general.architecture": "nemochonk", "general.file_type": "38",
		"nemochonk.block_count": "40", "nemochonk.embedding_length": "3072", "nemochonk.vocab_size": "262144",
		"nemochonk.attention.head_count": "16", "nemochonk.attention.key_length": "256", "nemochonk.attention.value_length": "256",
		"nemochonk.attention.head_count_kv":      "[0 0 0 1 0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 1 0 0 0]",
		"nemochonk.attention.indexer.key_length": "128", "nemochonk.attention.indexer.head_count": "4", "nemochonk.attention.indexer.top_k": "2048",
		"nemochonk.ssm.conv_kernel": "4", "nemochonk.ssm.group_count": "24", "nemochonk.ssm.state_size": "128",
		"nemochonk.ssm.inner_size": "1536", "nemochonk.ssm.time_step_rank": "24", "nemochonk.hyper_connection.count": "3",
		"nemochonk.expert_count": "512", "nemochonk.expert_used_count": "10", "nemochonk.expert_shared_count": "1", "nemochonk.moe_latent_size": "768",
		"nemochonk.feed_forward_length":        "[12288 12288 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 12288 12288]",
		"nemochonk.expert_feed_forward_length": "[0 0 0 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 0 4096 4096 0 0]",
	}
	p := arch.Resolve(metadata)
	if p.SequenceProcessing != "Hybrid" || p.MemorySemantics != modelprofile.MemoryRecurrent || !p.RequiresFileMetadata || p.SupportsTensorParallel {
		t.Fatalf("unexpected NemoChonk topology: %+v", p)
	}
	a := p.Attention
	if a.RecurrentLayers != 32 || a.FullAttentionLayers != 8 || p.Dimensions.HeadCountKV != 1 || !p.MoE.HasSharedExperts || p.Dimensions.FeedForwardLength != 12288 {
		t.Fatalf("unexpected NemoChonk dimensions: %+v", p)
	}
	if a.RecurrentReplayBytesByLayer[36] != 0 || a.RecurrentReplayBytesByLayer[37] != 141888 {
		t.Fatalf("unexpected replay layout: %v", a.RecurrentReplayBytesByLayer)
	}

	// b13557 Metal, flash attention, 512 physical tokens. Native state is
	// 54.1875 MiB per sequence plus 10 KiB/cell across all F16 attention
	// and indexer layers. Depth 3 keeps four pending columns per GDP layer.
	data := deepseek41Header(t, metadata, nil)
	for _, tt := range []struct {
		name                   string
		context, slots, copies int64
		unified                bool
		typeK                  int32
		state, gpuMiB, cpuMiB  int64
	}{
		{"F16", 32768, 1, 1, false, 1, 392364032, 206, 62},
		{"long indexed attention", 131072, 1, 1, false, 1, 1398996992, 422, 158},
		{"partitioned replay", 8192, 2, 4, false, 1, 317734912, 181, 38},
		{"unified Q8 keys and F16 values", 8192, 2, 4, true, 8, 270548992, 182, 62},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, err := FromBytes(data, 53382640032, Config{
				ComputeBackend: "metal", ContextWindow: tt.context, Slots: tt.slots, NUBatch: 512,
				TypeK: tt.typeK, TypeV: 1, BytesPerElement: 2, KVUnified: tt.unified, RecurrentStateCopies: tt.copies,
			})
			if err != nil {
				t.Fatal(err)
			}
			if r.SlotMemory != tt.state || r.KVPerSlot != tt.state/tt.slots || r.KVVRAMBytes != tt.state {
				t.Errorf("state total/per slot/GPU: got %d/%d/%d, want %d/%d/%d", r.SlotMemory, r.KVPerSlot, r.KVVRAMBytes, tt.state, tt.state/tt.slots, tt.state)
			}
			// Check workspace before runtime allowance or margin can hide an omission.
			for name, pair := range map[string][2]int64{
				"GPU": {r.ComputeMemory.WorkspaceGPU, tt.gpuMiB << 20},
				"CPU": {r.ComputeMemory.WorkspaceCPU, tt.cpuMiB << 20},
			} {
				got, measured := pair[0], pair[1]
				if got < measured*9/10 || got > measured*11/10 {
					t.Errorf("%s workspace: got %d, want within 10%% of %d", name, got, measured)
				}
			}
		})
	}

	t.Run("MTP companion", func(t *testing.T) {
		draft := maps.Clone(metadata)
		draft["nemochonk.block_count"] = "41"
		draft["nemochonk.nextn_predict_layers"] = "1"
		for key, value := range map[string]string{"attention.head_count_kv": "1", "feed_forward_length": "0", "expert_feed_forward_length": "4096"} {
			key = "nemochonk." + key
			draft[key] = strings.TrimSuffix(draft[key], "]") + " " + value + "]"
		}
		r, err := FromBytes(deepseek41Header(t, draft, nil), 3<<30, Config{
			ComputeBackend: "metal", ContextWindow: 8192, Slots: 2, NUBatch: 512,
			TypeK: 1, TypeV: 1, BytesPerElement: 2, MTPContext: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		// Only the prediction layer's K, V and indexer key, without GDP.
		if got, want := r.SlotMemory, int64(2*8192*(256+256+128)*2); got != want {
			t.Errorf("companion cache: got %d, want %d", got, want)
		}
	})

	for key, value := range map[string]string{
		"attention.head_count_kv": "[0 1]", "ssm.time_step_rank": "12", "attention.indexer.top_k": "0", "moe_latent_size": "0",
	} {
		t.Run(key, func(t *testing.T) {
			bad := maps.Clone(metadata)
			bad["nemochonk."+key] = value
			if _, err := FromBytes(deepseek41Header(t, bad, nil), 53382640032, Config{}); err == nil {
				t.Fatalf("accepted invalid %s=%s", key, value)
			}
		})
	}
}
