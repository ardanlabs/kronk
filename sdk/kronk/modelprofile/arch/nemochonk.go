package arch

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

// NemoChonk normalizes GDP recurrent layers and indexed multi-query attention.
type NemoChonk struct{}

// Name returns the adapter's diagnostic name.
func (NemoChonk) Name() string { return "nemochonk" }

// Claims reports whether the model uses the NemoChonk graph.
func (NemoChonk) Claims(architecture string) bool {
	return strings.EqualFold(architecture, "nemochonk")
}

// Apply follows b13557's nemochonk.cpp. Zero KV heads select GDP. Each
// attention layer owns one K/V head and a separate, unpooled indexer key.
func (NemoChonk) Apply(metadata Metadata, profile *modelprofile.Profile) error {
	profile.RequiresFileMetadata = true
	profile.MemorySemantics = modelprofile.MemoryRecurrent
	profile.ComputeKind = modelprofile.ComputeNemoChonk
	// Reordering tool arguments can invalidate even short reasoning turns.
	profile.ResidentRecovery = modelprofile.ResidentRecovery{MinReasoningTokens: 256, CompanionMTP: true}
	// The template closes the instruction even when add_generation_prompt
	// is false. Reserve that token for the decode that produces logits.
	profile.MediaGenerationSuffix = "[/INST]"
	profile.Warnings = append(profile.Warnings, "NemoChonk compute workspace is an estimate; validate memory use on the deployment hardware")

	arch := profile.Architecture
	a := &profile.Attention
	blocks := profile.Dimensions.BlockCount
	trunk := blocks - profile.Speculation.NextNPredictLayers
	if blocks <= 0 || int64(len(a.HeadCountKV)) != blocks || trunk <= 0 || profile.Speculation.NextNPredictLayers > 1 {
		return fmt.Errorf("invalid block count, NextN count or per-layer KV heads")
	}
	a.RecurrentPattern = make([]bool, blocks)
	a.FullAttentionLayers = 0
	for layer, heads := range a.HeadCountKV {
		switch {
		case heads == 0 && int64(layer) < trunk:
			a.RecurrentPattern[layer] = true
			a.RecurrentLayers++
		case heads != 1:
			return fmt.Errorf("invalid KV head count %d at layer %d", heads, layer)
		case int64(layer) < trunk:
			a.FullAttentionLayers++
		}
	}
	if a.FullAttentionLayers == 0 {
		return fmt.Errorf("missing attention layers")
	}
	a.FullHeadCountKV = 1
	profile.Dimensions.HeadCountKV = 1
	a.IndexerHeads = parseInt64(metadata, arch+".attention.indexer.head_count")
	a.IndexerKeyLength = parseInt64(metadata, arch+".attention.indexer.key_length")
	a.IndexerTopK = parseInt64(metadata, arch+".attention.indexer.top_k")
	if a.IndexerHeads <= 0 || a.IndexerKeyLength <= 0 || a.IndexerTopK <= 0 {
		return fmt.Errorf("invalid or missing indexer dimensions")
	}
	profile.MoE.HasSharedExperts = parseInt64(metadata, arch+".expert_shared_count") > 0
	if widths, err := gguf.ParseInt64OrArray(metadata.values, arch+".feed_forward_length"); err == nil {
		profile.Dimensions.FeedForwardLength = slices.Max(widths)
	}

	a.HyperConnections = parseInt64(metadata, arch+".hyper_connection.count")
	groups := parseInt64(metadata, arch+".ssm.group_count")
	dim := parseInt64(metadata, arch+".ssm.state_size")
	inner := parseInt64(metadata, arch+".ssm.inner_size")
	rank := parseInt64(metadata, arch+".ssm.time_step_rank")
	kernel := parseInt64(metadata, arch+".ssm.conv_kernel")
	if groups <= 0 || groups > 256 || dim != 128 || inner != 64*groups || rank != groups || kernel != 4 || a.HyperConnections != 3 {
		return fmt.Errorf("unsupported NemoChonk recurrent or hyper-connection dimensions")
	}

	// The loader fixes three Householder updates per token independently of
	// the hyper-connection count. GDP pads V to the square state width for
	// replay, but the convolution history stores the original narrow V.
	const steps = 3
	q := groups * dim
	channels := q + steps*(q+inner)
	a.RecurrentStateBytes = 4 * ((kernel-1)*channels + dim*q)
	setRecurrentReplay(a, 4*(channels+steps*(2*q+2*rank)))
	return nil
}
