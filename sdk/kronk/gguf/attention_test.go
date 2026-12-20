package gguf

import (
	"slices"
	"testing"
)

func TestEXAONE4Attention(t *testing.T) {
	// Each F16 K/V pair costs four bytes: 1024 bytes per sliding layer
	// after padding and 4096 per full layer.
	for _, tt := range []struct {
		name, window, pattern string
		want                  []bool
		full, bytes           int64
	}{
		{"missing window", "", "[true true true true]", nil, 4, 16384},
		{"zero window", "0", "2", nil, 4, 16384},
		{"default", "128", "", []bool{true, true, true, false}, 1, 7168},
		{"period", "128", "2", []bool{true, false, true, false}, 2, 10240},
		{"all sliding", "128", "0", []bool{true, true, true, true}, 0, 4096},
		{"explicit", "128", "[false true false false]", []bool{false, true, false, false}, 3, 13312},
	} {
		t.Run(tt.name, func(t *testing.T) {
			metadata := map[string]string{"exaone4.attention.head_count_kv": "[2 2 2 8]"}
			if tt.window != "" {
				metadata["exaone4.attention.sliding_window"] = tt.window
			}
			if tt.pattern != "" {
				metadata["exaone4.attention.sliding_window_pattern"] = tt.pattern
			}
			a := ParseAttentionFacts(metadata, "exaone4", 4)
			if !slices.Equal(a.SWAPattern, tt.want) || a.FullAttentionLayers != tt.full || a.SlidingWindowLayers != 4-tt.full {
				t.Fatalf("attention: got %+v, want pattern %v and %d full layers", a, tt.want, tt.full)
			}
			if tt.pattern == "" && (a.FullHeadCountKV != 8 || a.SWAHeadCountKV != 2) {
				t.Errorf("full/sliding heads: got %d/%d, want 8/2", a.FullHeadCountKV, a.SWAHeadCountKV)
			}
			kv := CalculateKVCache(KVCacheInput{ContextWindow: 1024, Slots: 1, BlockCount: 4, HeadCountKV: 1, KeyLength: 1, ValueLength: 1, BytesPerElement: 2,
				SlidingWindow: a.SlidingWindow, SlidingWindowLayers: a.SlidingWindowLayers, SWAPattern: a.SWAPattern})
			if kv.SlotMemory != tt.bytes {
				t.Errorf("KV bytes: got %d, want %d", kv.SlotMemory, tt.bytes)
			}
		})
	}
}

func TestCountSWALayers(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		want    int64
	}{
		{
			name:    "gemma4-60-layers",
			pattern: "[true true true true true false true true true true true false true true true true true false true true true true true false true true true true true false true true true true true false true true true true true false true true true true true false true true true true true false true true true true true false]",
			want:    50,
		},
		{
			name:    "all-true",
			pattern: "[true true true]",
			want:    3,
		},
		{
			name:    "all-false",
			pattern: "[false false false]",
			want:    0,
		},
		{
			name:    "empty",
			pattern: "[]",
			want:    0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CountSWALayers(tt.pattern)
			if got != tt.want {
				t.Errorf("CountSWALayers() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestParseAttentionFactsGemma4(t *testing.T) {
	metadata := map[string]string{
		"gemma4.embedding_length":                 "5120",
		"gemma4.attention.head_count":             "10",
		"gemma4.attention.head_count_kv":          "[8 8 8 8 8 2]",
		"gemma4.attention.key_length":             "512",
		"gemma4.attention.value_length":           "512",
		"gemma4.attention.key_length_swa":         "256",
		"gemma4.attention.value_length_swa":       "256",
		"gemma4.attention.sliding_window":         "1024",
		"gemma4.attention.sliding_window_pattern": "[true, true, true, true, true, false]",
	}

	got := ParseAttentionFacts(metadata, "gemma4", 6)
	if got.SlidingWindowLayers != 5 || got.FullAttentionLayers != 1 {
		t.Fatalf("layers: got SWA=%d full=%d, want 5/1", got.SlidingWindowLayers, got.FullAttentionLayers)
	}
	if got.SWAHeadCountKV != 8 || got.FullHeadCountKV != 2 {
		t.Fatalf("KV heads: got SWA=%d full=%d, want 8/2", got.SWAHeadCountKV, got.FullHeadCountKV)
	}
	if got.SWAKeyLength != 256 || got.SWAValueLength != 256 {
		t.Fatalf("SWA dimensions: got %d/%d, want 256/256", got.SWAKeyLength, got.SWAValueLength)
	}
	if got.FullKeyLength != 512 || got.FullValueLength != 512 {
		t.Fatalf("full dimensions: got %d/%d, want 512/512", got.FullKeyLength, got.FullValueLength)
	}
}
