package vram

// qwen4expComputeMemory owns the Qwen4Exp activation, runtime-allowance, and
// margin policies. Matching fallback formulas are deliberately kept local so
// tuning another architecture or the generic estimate cannot change Qwen sizing.
func qwen4expComputeMemory(input Input) ComputeMemory {
	runtime := int64(256 * 1024 * 1024)
	if input.ModelSizeBytes > 50*1024*1024*1024 {
		runtime = 512 * 1024 * 1024
	}
	gpu, cpu := qwen4expWorkspace(input)
	memory := ComputeMemory{
		WorkspaceGPU:        gpu,
		WorkspaceCPU:        cpu,
		RuntimeAllowanceGPU: runtime,
		MarginGPU:           (gpu + runtime) / 10,
		MarginCPU:           cpu / 10,
	}
	return memory
}

// qwen4expWorkspace estimates the dominant QSA and PLE tensors, not a
// per-layer arena: the scheduler reuses scratch storage between layers.
// Reserve the larger of dense selection/scatter masks and b13171's padded
// row-list selection, plus F32 pooled scores. Native fused-op probes can fall
// back regardless of the selected backend, so neither path is assumed away.
// Input causal/pool masks, pool indices, and hidden-state rows live on the host.
// Actual peaks depend on backend scheduling; qwen4expComputeMemory applies its
// compute margin to this leading-order tensor inventory.
// Model residency and persistent slot state are not part of this workspace.
func qwen4expWorkspace(input Input) (gpu, cpu int64) {
	gpu = qwen4expActivationWorkspace(input)
	if input.IndexerKeyLength <= 0 || input.IndexerCompression <= 0 {
		return gpu, 0
	}
	batch := input.NUBatch
	if batch <= 0 {
		batch = DefaultNUBatch
	}
	slots := max(input.Slots, 1)
	cells := ((max(input.ContextWindow, 1) + 255) / 256) * 256
	ratio := input.IndexerCompression
	// A unified cache's dense fallback spans the aggregate capacity;
	// partitioned masks use one stream. The native full-reserve k-pool
	// context bounds pools by cache size / ratio times n_seq_max, including
	// for a unified cache (llama-memory-hybrid-idx.cpp).
	if input.KVUnified {
		cells *= slots
	}
	pools := max(64, ((cells/ratio*slots+1+63)/64)*64)
	selected := min(pools, max(input.IndexerTopK, 0)/ratio)*ratio + ratio - 1
	maskWidth := int64(2)
	if input.VTransposed {
		maskWidth = 4
	}
	selection := maskWidth * (2*cells + selected) * batch
	if !input.VTransposed && (input.KVUnified || slots == 1) {
		// build_inp_kpool/n_sel_rows and build_attn_qsa in b13171:
		// decode/drafts use one token per list, prompts use groups of eight.
		// A single-sequence ubatch can take the grouped path above 8 tokens,
		// even when a multi-sequence reserve graph uses one-token lists.
		group := int64(1)
		if batch > 8 {
			group = 8
		}
		groups := (batch + group - 1) / group
		queries := groups * group
		rows := group * ((selected + 255) / 256) * 256
		// I32 lists, F16 per-query group masks, the full F32 padded query
		// copy, and extra attention-output rows in a partial last group.
		rowSelection := 4*rows*groups + 2*rows*queries +
			4*max(input.KeyLength, 0)*max(input.HeadCount, 1)*queries +
			4*max(input.ValueLength, 0)*max(input.HeadCount, 1)*(group-1)
		selection = max(selection, rowSelection)
	}
	gpu += selection + 4*pools*batch
	if input.VTransposed {
		// Without flash attention, KQ and softmax are F32 and have a query
		// head dimension. Use the normalized query head count when known.
		gpu += 8 * cells * batch * max(input.HeadCount, 1)
	}
	hiddenWidth := max(input.OutputEmbeddingLength, input.EmbeddingLength)
	cpu = maskWidth*cells*batch + 2*pools*batch + 4*ratio*pools + 4*hiddenWidth*batch
	return gpu, cpu
}

// qwen4expActivationWorkspace reserves the activation allowance plus the F32
// PLE im2col fallback buffer. b13171's direct depthwise convolution avoids
// im2col only after native fused-op probing; keep the fallback allowance.
// Physical batch size already spans sequence streams;
// the PLE buffer is neither per layer nor multiplied by the slot heuristic.
func qwen4expActivationWorkspace(input Input) int64 {
	slotMultiplier := 1.0 + 0.25*float64(max(input.Slots, 1)-1)
	batch := input.NUBatch
	if batch <= 0 {
		batch = DefaultNUBatch
	}
	var embeddingComponent int64
	if input.EmbeddingLength > 0 {
		base := int64(8) * batch * input.EmbeddingLength * 4
		embeddingComponent = int64(float64(base) * slotMultiplier)
	}
	if input.PLEConvKernel > 0 && !input.MTPContext {
		hiddenWidth := max(input.OutputEmbeddingLength, input.EmbeddingLength)
		embeddingComponent += 4 * input.PLEConvKernel * hiddenWidth * batch
	}
	return embeddingComponent
}
