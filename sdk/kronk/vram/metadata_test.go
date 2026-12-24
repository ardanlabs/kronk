package vram

import "testing"

func TestDecisionExecutionBatches(t *testing.T) {
	for _, tt := range []struct {
		arch, protocol     string
		batch, slots, rows int64
	}{
		{"lfm2", "lfm2-d1-omni", 4096, 1, 4096},
		{"qwen35", "vllm-d3", 4096, 1, 255},
		{"modern-bert", "laya", 768, 4, 0},
		{"mistral3", "nvidia-nemotron-decision", 4096, 4, 255},
	} {
		t.Run(tt.protocol, func(t *testing.T) {
			prefix := tt.arch + "."
			metadata := map[string]string{
				"general.architecture": tt.arch, prefix + "decision.type": tt.protocol,
				prefix + "block_count": "4", prefix + "embedding_length": "256",
				prefix + "attention.head_count": "8", prefix + "attention.head_count_kv": "4",
			}
			cfg := Config{ContextWindow: 4096, Slots: 4, NBatch: 772, NUBatch: 768, BytesPerElement: 2}
			result, err := FromBytes(deepseek41Header(t, metadata, nil), 1<<30, cfg)
			if err != nil {
				t.Fatal(err)
			}
			in := result.Input
			if in.NBatch != tt.batch || in.NUBatch != tt.batch || in.Slots != tt.slots || !in.KVUnified || in.OutputRows != tt.rows {
				t.Errorf("logical/physical/slots/unified/rows: got %d/%d/%d/%t/%d, want %d/%d/%d/true/%d", in.NBatch, in.NUBatch, in.Slots, in.KVUnified, in.OutputRows, tt.batch, tt.batch, tt.slots, tt.rows)
			}
		})
	}
}

func TestLFM2DecisionReadout(t *testing.T) {
	// Omni reads three scores per embedding, not a vocabulary projection
	// for each token. Generation on the same backbone still needs logits.
	for _, protocol := range []string{"lfm2-d1-omni", ""} {
		metadata := map[string]string{
			"general.architecture": "lfm2", "lfm2.decision.type": protocol,
			"lfm2.block_count": "4", "lfm2.embedding_length": "256",
			"lfm2.attention.head_count": "8", "lfm2.attention.head_count_kv": "4",
		}
		cfg := Config{ContextWindow: 4096, Slots: 1, NUBatch: 128, BytesPerElement: 2}
		result, err := buildFromMetadata(metadata, nil, 1<<30, cfg)
		if err != nil {
			t.Fatal(err)
		}
		in := result.Input
		in.VocabularySize = 524288
		larger := Calculate(in).ComputeMemory.WorkspaceGPU
		if got, want := larger > result.ComputeMemory.WorkspaceGPU, protocol == ""; got != want {
			t.Errorf("%q workspace grows with vocabulary: got %t, want %t", protocol, got, want)
		}
	}
}

func TestDecisionExecutionEstimateScope(t *testing.T) {
	for _, tt := range []struct {
		architecture, protocol, causal string
		wholePrompt, noCache           bool
	}{
		{"lfm3", "lfm3-d1", "", true, true},
		{"lfm3", "lfm3-d1", "true", true, true},
		{"lfm3", "lfm3-d1", "false", true, true},
		{"lfm3", "", "false", false, true},
		{"lfm3", "unknown", "", false, false},
		{"lfm3", "laya", "", false, false},
		{"lfm3", "clef", "", false, false},
		{"lfm3", "vllm-decision2", "", false, false},
		{"llama", "vllm-d3", "", false, false},
		{"llama", "vllm-decision2", "", false, false},
		{"llama", "lfm3-d1", "", false, false},
		{"qwen35", "kev", "", false, false},
		{"qwen35", "", "", false, false},
	} {
		t.Run(tt.architecture+"/"+tt.protocol+"/"+tt.causal, func(t *testing.T) {
			prefix := tt.architecture + "."
			metadata := map[string]string{
				"general.architecture":             tt.architecture,
				prefix + "block_count":             "4",
				prefix + "embedding_length":        "256",
				prefix + "vocab_size":              "1024",
				prefix + "attention.head_count":    "8",
				prefix + "attention.head_count_kv": "4",
				prefix + "attention.key_length":    "32",
				prefix + "attention.value_length":  "32",
				prefix + "decision.type":           tt.protocol,
			}
			if tt.architecture == "lfm3" {
				metadata[prefix+"attention.head_count_kv"] = "[0 2 0 4]"
				metadata[prefix+"attention.sliding_window_pattern"] = "[false true false false]"
				metadata[prefix+"attention.sliding_window"] = "512"
				metadata[prefix+"shortconv.l_cache"] = "3"
				if tt.causal != "" {
					metadata[prefix+"attention.causal"] = tt.causal
				}
			}
			cfg := Config{ContextWindow: 4096, Slots: 2, NUBatch: 128, BytesPerElement: 2}
			result, err := buildFromMetadata(metadata, nil, 1<<30, cfg)
			if err != nil {
				t.Fatal(err)
			}
			wantBatch, wantSlots, wantRows := int64(128), int64(2), int64(0)
			if tt.architecture == "llama" || tt.architecture == "qwen35" && tt.protocol == "" {
				wantRows = 2
			}
			if tt.wholePrompt {
				wantBatch, wantSlots, wantRows = 4096, 1, 1
			}
			if result.Input.NUBatch != wantBatch || result.Input.Slots != wantSlots || result.Input.OutputRows != wantRows || result.Input.NoPersistentCache != tt.noCache {
				t.Errorf("execution estimate: got batch/slots/rows/noCache %d/%d/%d/%t, want %d/%d/%d/%t", result.Input.NUBatch, result.Input.Slots, result.Input.OutputRows, result.Input.NoPersistentCache, wantBatch, wantSlots, wantRows, tt.noCache)
			}
			if tt.noCache && result.SlotMemory != 0 {
				t.Errorf("SlotMemory: got %d, want 0", result.SlotMemory)
			}
		})
	}
}
