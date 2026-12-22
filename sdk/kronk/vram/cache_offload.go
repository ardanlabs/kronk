package vram

import (
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

// SupportsKVCacheOffload reports whether llama.cpp b13623 passes a mapping
// directory to this GGUF architecture's target cache. A checkpoint still
// needs eligible layers and the host must run Linux or macOS.
func SupportsKVCacheOffload(arch string) bool {
	switch arch {
	case "qwen4exp", "nemochonk", "kimi-k31":
		return true
	}
	return isDSA(arch)
}

func isDSA(arch string) bool {
	switch arch {
	case "deepseek32", "glm-dsa", "dots3note", "hy_v4", "mistral-large4":
		return true
	}
	return false
}

// PrepareKVCacheOffload adds the layer placement facts needed when estimating
// a file-backed target cache. Call it before copying profile.Attention into
// an Input when offload is enabled. FromBytes and FromFiles do this directly.
func PrepareKVCacheOffload(profile *modelprofile.Profile, metadata map[string]string) {
	a := &profile.Attention
	prefix := profile.Architecture + ".attention."
	if profile.Architecture == "qwen4exp" {
		// The profile retains only the minimum ratio for workspace sizing.
		a.CompressRatios, _ = gguf.ParseInt64OrArray(metadata, prefix+"compress_ratios")
		return
	}
	if !isDSA(profile.Architecture) {
		return
	}
	a.IndexerTopK, _ = gguf.ParseInt64(metadata, prefix+"indexer.top_k")
	if profile.Architecture == "hy_v4" && a.IndexerTopK == 0 {
		return
	}
	a.IndexerKeyLength, _ = gguf.ParseInt64(metadata, prefix+"indexer.key_length")
	if profile.Architecture == "mistral-large4" {
		a.KVSources, _ = gguf.ParseInt64OrArray(metadata, prefix+"kv_source_map")
	}
	// Without ownership metadata, reserve an indexer on every DSA layer.
	types, _ := gguf.ParseInt64OrArray(metadata, prefix+"indexer.types")
	a.IndexerSources = make([]int64, len(types))
	for layer, owns := range types {
		a.IndexerSources[layer] = int64(layer)
		if owns == 0 {
			a.IndexerSources[layer] = -1
		}
	}
}

func targetAttentionLayer(input Input, layer int) bool {
	switch {
	case int64(layer) >= input.BlockCount-input.NextNPredictLayers:
		return false
	case layer < len(input.RecurrentPattern) && input.RecurrentPattern[layer]:
		return false
	case layer < len(input.SWAPattern):
		return !input.SWAPattern[layer]
	default:
		return int64(layer) >= input.SlidingWindowLayers
	}
}

// offloadDSACache separates the K-only latent cache from the indexers.
// A layer may share its K with another layer and own an independent indexer.
func offloadDSACache(input Input) gguf.KVCache {
	main := input
	main.ValueLength, main.SWAValueLength, main.IndexerKeyLength = 0, 0, 0
	kv := genericCache(main)
	index := genericCache(Input{
		BlockCount: 1, HeadCountKV: 1, KeyLength: input.IndexerKeyLength,
		ContextWindow: input.ContextWindow, Slots: input.Slots, KVUnified: input.KVUnified,
		TypeK: input.TypeK, BytesPerElement: input.BytesPerElement,
	})
	for layer := range kv.LayerMemory {
		if layer < len(input.KVSources) && input.KVSources[layer] != int64(layer) {
			kv.SlotMemory -= kv.LayerMemory[layer]
			kv.LayerMemory[layer] = 0
		}
		if !targetAttentionLayer(input, layer) || layer < len(input.IndexerSources) && input.IndexerSources[layer] != int64(layer) {
			continue
		}
		kv.LayerMemory[layer] += index.SlotMemory
		kv.SlotMemory += index.SlotMemory
	}
	kv.KVPerSlot = kv.SlotMemory / max(input.Slots, 1)
	return kv
}

// mappedCacheTensors sizes only the main target tensors. Use the shared
// allocator for row quantization, V layout, context padding and stream count.
func mappedCacheTensors(input Input) (keys, values []int64) {
	if input.Architecture == "hy_v4" && input.IndexerTopK == 0 {
		return nil, nil
	}
	input.ComputeContexts = 1
	input.IndexerKeyLength = 0
	key := input
	key.ValueLength, key.SWAValueLength = 0, 0
	keys = genericCache(key).LayerMemory
	if input.Architecture == "qwen4exp" || input.Architecture == "nemochonk" {
		// MLA uses a view of K for V; only QSA has a separate V tensor.
		input.KeyLength, input.SWAKeyLength = 0, 0
		values = genericCache(input).LayerMemory
	} else {
		values = make([]int64, len(keys))
	}
	for layer := range keys {
		ownsKV := layer >= len(input.KVSources) || input.KVSources[layer] == int64(layer)
		sparse := true
		if input.Architecture == "qwen4exp" {
			// A scalar ratio applies to every layer, an absent one to none.
			ratios := input.CompressRatios
			sparse = len(ratios) == 1 && ratios[0] > 0 || layer < len(ratios) && ratios[layer] > 0
		}
		if !ownsKV || !sparse || !targetAttentionLayer(input, layer) {
			keys[layer], values[layer] = 0, 0
		}
	}
	return keys, values
}
