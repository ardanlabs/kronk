package vram

import (
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

func configureClefOmni(input *Input, profile modelprofile.Profile, metadata map[string]string) {
	// The Qwen3VL MoE loader accepts per-layer expert widths and
	// otherwise divides the aggregate FFN width by experts used.
	widths, _ := gguf.ParseInt64OrArray(metadata, profile.Architecture+".expert_feed_forward_length")
	for _, width := range widths {
		input.clefOmniExpertFFNLength = max(input.clefOmniExpertFFNLength, width)
	}
	if input.clefOmniExpertFFNLength <= 0 && profile.MoE.ExpertUsedCount > 0 {
		input.clefOmniExpertFFNLength = profile.Dimensions.FeedForwardLength / profile.MoE.ExpertUsedCount
	}
}

// clefOmniComputeMemory reserves batch-local attention like Clef, but adds the
// routed Qwen3-Omni thinker FFN rather than assuming Clef's Qwen3.5 backbone.
// This is a source-derived allowance, not a measured native allocation peak.
func clefOmniComputeMemory(input Input) ComputeMemory {
	memory := clefComputeMemory(input)
	if input.ModelSizeBytes > 50*1024*1024*1024 {
		memory.RuntimeAllowanceGPU = 512 * 1024 * 1024
	}
	batch := input.NUBatch
	if batch <= 0 {
		batch = DefaultNUBatch
	}
	batch = min(batch, max(input.ContextWindow, 1)*max(input.Slots, 1))
	// The no-cache Clef mask pads its key axis to 256 cells even for
	// smaller physical batches. Charge the padding on host and device.
	maskWidth := int64(2)
	if input.VTransposed {
		maskWidth = 4
	}
	maskPadding := maskWidth * (((batch+255)/256)*256 - batch) * batch
	memory.WorkspaceGPU += maskPadding
	memory.WorkspaceCPU += maskPadding
	if input.MoE != nil && input.MoE.IsMoE {
		// Router logits/probabilities and sorting use all experts. Up,
		// gate and SiLU intermediates use only the selected experts, as
		// does the hidden-width down projection. Layers reuse the arena.
		routing := 12 * batch * input.MoE.ExpertCount
		selected := batch * input.MoE.ExpertUsedCount
		ffn := 4 * selected * (3*input.clefOmniExpertFFNLength + input.EmbeddingLength)
		memory.WorkspaceGPU += routing + ffn
	}
	memory.MarginGPU = (memory.WorkspaceGPU + memory.RuntimeAllowanceGPU) / 10
	memory.MarginCPU = memory.WorkspaceCPU / 10
	return memory
}
