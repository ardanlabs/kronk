package vram

import (
	"errors"
	"slices"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
)

type dsparkInput struct {
	BlockSize    int64 // Qualified Markov sidecar's block capacity.
	FeatureWidth int64 // Concatenated target extraction width.
	DeviceRows   bool  // The layer order permits native row references.
}

// configureDSpark recognizes the own-KV Markov sidecar.
// Borrowed token/output tables are not part of this model's weight residency.
func configureDSpark(input *Input, metadata map[string]string, tensors []gguf.TensorInfo) error {
	if input.Architecture != "dflash" {
		return nil
	}
	var vocabulary int64
	for _, tensor := range tensors {
		if tensor.Name == "markov_w1.weight" && tensor.FitsRank(2) {
			vocabulary = tensor.Dims[1]
		}
	}
	if vocabulary <= 0 || metadata["dflash.has_markov_context"] != "true" ||
		metadata["dflash.has_confidence_head"] != "false" || metadata["dflash.sample_from_anchor"] != "false" {
		return nil
	}
	block, err := gguf.ParseInt64(metadata, "dflash.block_size")
	if err != nil || block <= 0 {
		return errors.New("dspark requires a positive block_size")
	}
	layers, err := gguf.ParseInt64OrArray(metadata, "dflash.target_layers")
	if err != nil || len(layers) == 0 || input.EmbeddingLength <= 0 {
		return errors.New("dspark requires extraction and embedding dimensions")
	}
	input.VocabularySize = max(input.VocabularySize, vocabulary)
	input.dspark = dsparkInput{BlockSize: block, FeatureWidth: int64(len(layers)) * input.EmbeddingLength, DeviceRows: slices.IsSorted(layers)}
	input.OutputRows = min(block*max(input.Slots, 1), companionBatch(*input))
	// No target rollback state or appended MTP layers live in this context.
	input.RecurrentStateCopies = 1
	input.ComputeContexts = 1
	input.MTPContext = false
	input.NextNPredictLayers = 0
	input.NoPersistentCache = false
	return nil
}

func companionBatch(input Input) int64 {
	if input.NBatch > 0 {
		return input.NBatch
	}
	if input.NUBatch > 0 {
		return input.NUBatch
	}
	return DefaultNUBatch
}

// companionGraph sizes the native reservation without changing host output
// limits. llama.cpp rounds tokens across slots. A graph that fits a trained
// block per slot keeps every row, even with a smaller proposal limit. Larger
// graphs slice logits and reserve the draft head separately within that limit.
func companionGraph(input Input, trainedBlock int64) Input {
	physical := input.NUBatch
	if physical <= 0 {
		physical = DefaultNUBatch
	}
	// Only the DFlash2 loader raises the minimum to an unsplit proposal block.
	slots := max(input.Slots, 1)
	physical = min(max(physical, input.dflash2.BlockSize), companionBatch(input), max(input.ContextWindow, 1)*slots)
	perSlot := (physical + slots - 1) / slots
	input.NUBatch = perSlot * slots
	input.OutputRows = min(input.OutputRows, physical)
	if perSlot <= trainedBlock {
		input.OutputRows = input.NUBatch
	}
	return input
}

// dsparkComputeMemory separates allocation-shaped host storage from unmeasured
// graph allowances. KV uses the ordinary independent per-layer cache policy.
func dsparkComputeMemory(input Input) ComputeMemory {
	batch := companionBatch(input)
	graph := companionGraph(input, input.dspark.BlockSize)
	memory := llamaComputeMemory(graph)
	width, features := input.EmbeddingLength, input.dspark.FeatureWidth
	rows := min(input.OutputRows, batch)
	// Reserve the target feature buffer on the output device when eligible.
	// Placement is checked at load time: retain the host copy and BatchExt
	// allowances for fallback, without counting extraction twice on Metal.
	tray := 4 * batch * features
	host := 2*tray + 4*batch*width // Dense NextN remains a separate host slab.
	if input.dspark.DeviceRows && input.GPULayers != -1 {
		memory.WorkspaceGPU += tray
	} else {
		host += tray
	}
	// One reusable anchor/prediction state block, independent of sequence count.
	host += 4 * input.dspark.BlockSize * width
	// Shared target sampling may retain a float32 law, native-int indices and
	// a padded index/logit heap. Sparse proposal copies are bounded by their
	// packed native row width. One duplicate-ID bitset serves all sequences.
	host += 28*input.VocabularySize + 8*((input.VocabularySize+63)/64)
	// Each retained mapping can grow to a full tray of feature rows.
	host += 16 * batch * max(input.Slots, 1)
	host += 4 * max(input.Slots, 1) * (input.dspark.BlockSize - 1) * width
	// Each sequence retains one Markov vector and its accepted boundary.
	host += max(input.Slots, 1) * (4*width + 8)
	// Native output buffers coexist with graph logits and dense NextN rows.
	host += 4 * rows * input.VocabularySize
	memory.WorkspaceCPU += host
	// Feature inputs plus Markov intermediates and borrowed-head projection
	// scratch. Two public-vocab logits slabs are a HEURISTIC allowance, not
	// an exact padded-row formula (the qualified pair has 201024 vs 200058
	// rows). This covers its padded head without charging the borrowed weights.
	memory.WorkspaceGPU += 4*graph.NUBatch*features + 8*graph.OutputRows*(width+input.VocabularySize)
	if input.GPULayers == -1 {
		memory.WorkspaceCPU += memory.WorkspaceGPU + memory.RuntimeAllowanceGPU
		memory.WorkspaceGPU, memory.RuntimeAllowanceGPU = 0, 0
	}
	memory.MarginGPU = (memory.WorkspaceGPU + memory.RuntimeAllowanceGPU) / 10
	memory.MarginCPU = memory.WorkspaceCPU / 10
	return memory
}
