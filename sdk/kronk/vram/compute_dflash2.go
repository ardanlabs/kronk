package vram

import (
	"errors"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
)

type dflash2Input struct {
	BlockSize    int64 // Anchor plus effective proposals, bounded by training.
	DeviceRows   bool  // Native row references require ascending layer order.
	FeatureWidth int64 // Concatenated target extraction width.
	SelectorRank int64 // Selector codebook embedding width.
	SelectorTopK int64 // Candidates per proposal position.
	ConvKernel   int64 // Dynamic convolution tap count.
	ConvWidth    int64 // Dynamic convolution coefficient width.
}

// configureDFlash2 recognizes selector sidecars without treating their borrowed
// target weights or independent KV as DSpark Markov state.
func configureDFlash2(input *Input, metadata map[string]string, tensors []gguf.TensorInfo) error {
	if input.Architecture != "dflash" {
		return nil
	}
	var predecessor, successor, hidden gguf.TensorInfo
	for _, tensor := range tensors {
		switch tensor.Name {
		case "selector_predecessor.weight":
			predecessor = tensor
		case "selector_successor.weight":
			successor = tensor
		case "selector_hidden.weight":
			hidden = tensor
		}
	}
	if hidden.Name == "" {
		return nil
	}
	for _, tensor := range tensors {
		if strings.HasPrefix(tensor.Name, "markov_") || tensor.Name == "d2t" || tensor.Name == "conf_proj.weight" {
			return errors.New("dflash2 estimate does not support Markov, reduced-vocabulary, or confidence tensors")
		}
	}
	for _, key := range []string{"dflash.has_markov_context", "dflash.has_confidence_head", "dflash.sample_from_anchor", "dflash.attention.causal"} {
		if value := metadata[key]; value != "" && value != "false" {
			return errors.New("dflash2 estimate requires a noncausal selector-only companion")
		}
	}
	values := make(map[string]int64)
	for _, key := range []string{"dflash.block_size", "dflash.selector_rank", "dflash.selector_top_k", "dflash.conv_kernel_size", "dflash.conv_group_size"} {
		value, err := gguf.ParseInt64(metadata, key)
		if err != nil || value <= 0 || value > 1<<31-1 {
			return errors.New("dflash2 estimate requires positive bounded block, selector, and convolution dimensions")
		}
		values[key] = value
	}
	block, rank, topK := values["dflash.block_size"], values["dflash.selector_rank"], values["dflash.selector_top_k"]
	width := input.EmbeddingLength
	if block < 2 || width <= 0 || topK*(topK+1) > width || width%values["dflash.conv_group_size"] != 0 ||
		!hidden.MatchesShape(width, rank) || !predecessor.FitsRank(2) || predecessor.Dims[0] != rank ||
		predecessor.Dims[1] < topK || !successor.MatchesShape(rank, predecessor.Dims[1]) {
		return errors.New("dflash2 estimate has incompatible selector or convolution dimensions")
	}
	layers, err := gguf.ParseInt64OrArray(metadata, "dflash.target_layers")
	if err != nil {
		return errors.New("dflash2 estimate requires target extraction layers")
	}
	input.VocabularySize = max(input.VocabularySize, predecessor.Dims[1])
	// The resolved plan supplies whole per-sequence blocks before the batch
	// cap. Without a usable plan, reserve the trained maximum.
	slots := max(input.Slots, 1)
	if input.OutputRows/slots >= 2 && input.OutputRows%slots == 0 {
		block = min(block, input.OutputRows/slots)
	}
	input.dflash2 = dflash2Input{
		BlockSize: block, FeatureWidth: int64(len(layers)) * width,
		DeviceRows:   slices.IsSorted(layers),
		SelectorRank: rank, SelectorTopK: topK,
		ConvKernel: values["dflash.conv_kernel_size"],
		ConvWidth:  2 * values["dflash.conv_kernel_size"] * (width / values["dflash.conv_group_size"]),
	}
	input.OutputRows = min(block*slots, companionBatch(*input))
	input.RecurrentStateCopies, input.ComputeContexts = 1, 1
	input.MTPContext = false
	input.NextNPredictLayers = 0
	input.NoPersistentCache = false
	return nil
}

// dflash2ComputeMemory separates dimension-shaped host storage from heuristic
// graph allowances. The ordinary cache policy sizes its independent per-layer KV.
func dflash2ComputeMemory(input Input) ComputeMemory {
	batch := companionBatch(input)
	physical := input.NUBatch
	if physical <= 0 {
		physical = DefaultNUBatch
	}
	// The loader raises the physical capacity to hold a whole proposal block.
	physical = min(batch, max(physical, input.dflash2.BlockSize))
	graph := input
	graph.NUBatch = physical
	// llama.cpp treats DFlash as an encoder and reserves graph outputs for
	// the full microbatch, independently of the host logits limit.
	graph.OutputRows = physical
	memory := llamaComputeMemory(graph)
	width, features := input.EmbeddingLength, input.dflash2.FeatureWidth
	block, slots, topK := input.dflash2.BlockSize, max(input.Slots, 1), input.dflash2.SelectorTopK
	rows := min(input.OutputRows, batch)
	// Keep the host fallback copy and BatchExt input allowances. Native
	// extraction lives on one side only, including on unified memory.
	tray := 4 * batch * features
	host := 2 * tray
	if input.dflash2.DeviceRows && input.GPULayers != -1 {
		memory.WorkspaceGPU += tray
	} else {
		host += tray
	}
	// The selector borrows the unmasked NextN lattice. Each proposal keeps
	// a token, a 64-bit slice header and up to topK (token, probability) pairs.
	host += 4*batch*width + slots*(block-1)*(4+24+8*topK)
	// Per-sequence boundary, shared softmax weights and target verifier.
	host += 8*slots + 8*topK + 28*input.VocabularySize
	host += 4 * rows * input.VocabularySize
	memory.WorkspaceCPU += host
	// Heuristic liveness allowance: feature fusion, borrowed padded projection,
	// selector codebook gathers/scores, and dynamic convolution intermediates.
	memory.WorkspaceGPU += 4*physical*features + 8*physical*input.VocabularySize
	memory.WorkspaceGPU += 8*physical*input.dflash2.SelectorRank*topK + 4*physical*topK*(topK+1)
	memory.WorkspaceGPU += 8*physical*input.dflash2.ConvWidth + 16*physical*width*min(input.dflash2.ConvKernel, block)
	if input.GPULayers == -1 {
		memory.WorkspaceCPU += memory.WorkspaceGPU + memory.RuntimeAllowanceGPU
		memory.WorkspaceGPU, memory.RuntimeAllowanceGPU = 0, 0
	}
	memory.MarginGPU = (memory.WorkspaceGPU + memory.RuntimeAllowanceGPU) / 10
	memory.MarginCPU = memory.WorkspaceCPU / 10
	return memory
}
