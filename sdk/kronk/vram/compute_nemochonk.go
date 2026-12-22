package vram

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

func configureNemoChonk(input *Input, profile modelprofile.Profile, metadata map[string]string) error {
	widths, err := gguf.ParseInt64OrArray(metadata, profile.Architecture+".expert_feed_forward_length")
	if err != nil {
		return fmt.Errorf("reading NemoChonk expert widths: %w", err)
	}
	latent, err := gguf.ParseInt64(metadata, profile.Architecture+".moe_latent_size")
	if err != nil {
		return fmt.Errorf("reading NemoChonk latent width: %w", err)
	}
	width := slices.Max(widths)
	moe := profile.MoE
	if width <= 0 || latent <= 0 || moe.ExpertUsedCount <= 0 || moe.ExpertUsedCount > moe.ExpertCount {
		return fmt.Errorf("invalid NemoChonk expert dimensions")
	}
	// Router logits, probabilities and indices cover all experts. Metal's
	// measured peak fits one live up/activation row per selected expert.
	up := 2 * width
	if strings.EqualFold(input.ComputeBackend, "metal") {
		up = width
	}
	routed := 3*moe.ExpertCount + moe.ExpertUsedCount*(up+latent)
	input.nemoChonkFFNBytes = 4 * max(2*profile.Dimensions.FeedForwardLength, routed+2*width)
	return nil
}

// nemoChonkComputeMemory estimates b13557's peak live tensors. The graph
// reuses storage across blocks; persistent GDP state and indexer keys are
// already charged by genericCache. Backend fusion and reuse remain estimates.
func nemoChonkComputeMemory(input Input) ComputeMemory {
	slots := max(input.Slots, 1)
	batch := input.NUBatch
	if batch <= 0 {
		batch = DefaultNUBatch
	}
	capacity := max(input.ContextWindow, 1) * slots
	batch = min(batch, capacity)
	batch = ((batch + slots - 1) / slots) * slots
	streams := slots
	if input.KVUnified {
		streams = 1
	}
	cells := ((capacity + 255) / 256) * 256
	cells = ((cells/streams + 255) / 256) * 256
	maskWidth := int64(2)
	if input.VTransposed {
		maskWidth = 4
	}
	mask := maskWidth * cells * batch
	var attention int64
	if input.VTransposed {
		// Non-flash attention materializes F32 scores and softmax per head.
		attention = 8 * cells * batch * input.HeadCount
	} else if strings.EqualFold(input.ComputeBackend, "metal") && !input.KVCacheOnCPU && input.GPULayers != -1 {
		attention = 2 * (input.KeyLength + input.ValueLength) * cells * streams
	}
	if cells > input.IndexerTopK {
		// build_indexer_mask scores every cell, then scatters I32 top-k
		// indices and F32 zeros into a dense mask. No pooled keys or row lists.
		scores := 4 * batch * (cells + input.IndexerHeads*input.IndexerKeyLength)
		selection := 8 * input.IndexerTopK * batch
		attention = max(scores+selection, 2*mask+selection, mask+attention)
	}

	// One GDP column includes the convolution input and three padded K/V
	// updates. Allow another column for intermediate projections and mixing.
	var gdp int64
	if !input.MTPContext && len(input.RecurrentReplayBytesByLayer) > 0 {
		gdp = 2 * batch * slices.Max(input.RecurrentReplayBytesByLayer)
	}
	rows := input.OutputRows
	if rows <= 0 {
		rows = batch
	}
	logits := 4 * input.VocabularySize * min(rows, batch)
	// The residual streams and their updates coexist with the active block.
	hidden := 4 * input.EmbeddingLength * batch
	gpu := mask + 2*input.HyperConnections*hidden + max(attention, gdp, input.nemoChonkFFNBytes*batch, logits)
	// b13557 Metal reserves the host mask plus about five hidden rows per
	// query. Quantized keys add another mask-sized host buffer for indexing.
	cpu := mask + 5*hidden + 32*batch
	if cells > input.IndexerTopK && gguf.BytesPerElement(input.TypeK) < gguf.BytesPerElementF16 {
		cpu += mask
	}

	runtime := int64(256 << 20)
	if input.ModelSizeBytes > 50<<30 {
		runtime = 512 << 20
	}
	return ComputeMemory{
		WorkspaceGPU:        gpu,
		WorkspaceCPU:        cpu,
		RuntimeAllowanceGPU: runtime,
		MarginGPU:           (gpu + runtime) / 10,
		MarginCPU:           cpu / 10,
	}
}
