package vram

import (
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

// calculateSlotState sizes persistent attention, indexer, and recurrent state
// using the shared GGUF allocator formulas and normalized architecture facts.
// This reports both per-slot and total state; it excludes model residency and
// shared execution workspace. Weight layout (dense or MoE) does not affect it.
func calculateSlotState(input Input) gguf.KVCache {
	return selectMemoryPolicy(input).cache(input)
}

// noPersistentCache is used when attention and recurrent state exist only as
// temporary compute graph intermediates, with no persistent memory module.
func noPersistentCache(Input) gguf.KVCache {
	return gguf.KVCache{}
}

func genericCache(input Input) gguf.KVCache {
	kvInput := gguf.KVCacheInput{
		ContextWindow:               input.ContextWindow,
		BlockCount:                  input.BlockCount,
		HeadCountKV:                 input.HeadCountKV,
		KeyLength:                   input.KeyLength,
		ValueLength:                 input.ValueLength,
		SWAHeadCountKV:              input.SWAHeadCountKV,
		SWAKeyLength:                input.SWAKeyLength,
		SWAValueLength:              input.SWAValueLength,
		HeadCountKVByLayer:          input.HeadCountKVByLayer,
		BytesPerElement:             input.BytesPerElement,
		TypeK:                       input.TypeK,
		TypeV:                       input.TypeV,
		Slots:                       input.Slots,
		SlidingWindow:               input.SlidingWindow,
		SlidingWindowLayers:         input.SlidingWindowLayers,
		SharedKVLayers:              input.SharedKVLayers,
		SWAPattern:                  input.SWAPattern,
		RecurrentPattern:            input.RecurrentPattern,
		NextNPredictLayers:          input.NextNPredictLayers,
		MTPContext:                  input.MTPContext,
		IndexerKeyLength:            input.IndexerKeyLength,
		RecurrentStateBytes:         input.RecurrentStateBytes,
		RecurrentStateCopies:        input.RecurrentStateCopies,
		RecurrentStateBytesByLayer:  input.RecurrentStateBytesByLayer,
		RecurrentReplayBytesByLayer: input.RecurrentReplayBytesByLayer,
		NUBatch:                     input.NUBatch,
		KVUnified:                   input.KVUnified,
		SWAFull:                     input.SWAFull,
		VTransposed:                 input.VTransposed,
	}

	kv := gguf.CalculateKVCache(kvInput)

	if !input.MTPContext && input.ComputeContexts > 1 && input.NextNPredictLayers > 0 {
		// Embedded own-KV MTP allocates attention state for the appended
		// layers in its draft context, separately from the target trunk.
		draftInput := kvInput
		draftInput.MTPContext = true
		draft := gguf.CalculateKVCache(draftInput)
		for layer := max(input.BlockCount-input.NextNPredictLayers, 0); layer < int64(len(kv.LayerMemory)); layer++ {
			kv.LayerMemory[layer] = draft.LayerMemory[layer]
			kv.SlotMemory += draft.LayerMemory[layer]
		}
		kv.KVPerSlot = kv.SlotMemory / max(input.Slots, 1)
	}

	return kv
}

// glmLoopCache sizes both passes in native slot order, then charges each
// independent window to the block whose weights determine its device.
func glmLoopCache(input Input) gguf.KVCache {
	blocks := input.BlockCount
	input.BlockCount += int64(len(input.LayerReuse))
	kv := dsaCache(input)
	for slot, block := range input.LayerReuse {
		kv.LayerMemory[block] += kv.LayerMemory[int(blocks)+slot]
	}
	kv.LayerMemory = kv.LayerMemory[:blocks]
	return kv
}

// placeCache assigns state to its transformer block's device, except for
// file-backed tensors and cache explicitly kept on the CPU.
func placeCache(input Input, kv gguf.KVCache, gpuLayers int64) (gpu, cpu, mapped int64) {
	var keys, values []int64
	if input.KVCacheOffload && !input.MTPContext && SupportsKVCacheOffload(input.Architecture) {
		keys, values = mappedCacheTensors(input)
	}
	gpuLayerStart := cacheBlockCount(input) - gpuLayers
	for layer, bytes := range kv.LayerMemory {
		if layer < len(keys) {
			bytes -= keys[layer] + values[layer]
			// b13623 rounds each non-view tensor up to a separate 4 KiB page.
			mapped += (keys[layer]+4095)/4096*4096 + (values[layer]+4095)/4096*4096
		}
		if !input.KVCacheOnCPU && int64(layer) >= gpuLayerStart {
			gpu += bytes
		} else {
			cpu += bytes
		}
	}

	return gpu, cpu + mapped, mapped
}

// cacheBlockCount includes independent loop passes without counting their
// shared weights again. Inkling's normalized arrays use native cache-slot order.
func cacheBlockCount(input Input) int64 {
	if input.ComputeKind == modelprofile.ComputeInkling {
		return max(input.BlockCount, int64(len(input.HeadCountKVByLayer)))
	}
	return input.BlockCount
}
