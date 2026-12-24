package arch

import (
	"fmt"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

// GLMLoop describes GLM-5.4's full-context and sliding-window passes.
type GLMLoop struct{}

// Name returns the adapter's diagnostic name.
func (GLMLoop) Name() string { return "glm-loop" }

// Claims reports whether the architecture uses the GLM loop layout.
func (GLMLoop) Claims(architecture string) bool {
	return strings.EqualFold(architecture, "glm-loop")
}

// Apply keeps weight indices physical. The second pass appends independent
// sliding-window slots and never allocates another indexer.
func (GLMLoop) Apply(metadata Metadata, profile *modelprofile.Profile) error {
	profile.RequiresFileMetadata = true
	arch := profile.Architecture
	blocks := profile.Dimensions.BlockCount
	start, err := gguf.ParseInt64(metadata.values, arch+".loop.start")
	if err != nil {
		return fmt.Errorf("reading loop start: %w", err)
	}
	end := parseInt64(metadata, arch+".loop.end")
	if start < 0 || start >= end || end >= blocks || parseInt64(metadata, arch+".loop.count") != 2 {
		return fmt.Errorf("expected two passes over a nonempty loop before the final block")
	}
	if end-start > 512-blocks || profile.Speculation.NextNPredictLayers != 0 {
		return fmt.Errorf("GLM loop supports at most 512 cache slots and no NextN layers")
	}
	a := &profile.Attention
	if a.SlidingWindow <= 0 || a.SlidingWindow > profile.Dimensions.ContextLength {
		return fmt.Errorf("invalid sliding window %d for context length %d", a.SlidingWindow, profile.Dimensions.ContextLength)
	}
	if a.SharedKVLayers != 0 {
		return fmt.Errorf("GLM loop requires independent KV slots")
	}
	if metadata.value(arch+".attention.head_count_kv") != "" && len(a.HeadCountKV) != 1 && int64(len(a.HeadCountKV)) != blocks {
		return fmt.Errorf("invalid KV head count array for %d blocks", blocks)
	}
	for layer, heads := range a.HeadCountKV {
		if heads <= 0 {
			return fmt.Errorf("invalid KV head count at layer %d", layer)
		}
	}

	owners, ok := parseBoolPattern(metadata.value(arch+".attention.indexer.types"), blocks)
	if !ok || !owners[0] {
		return fmt.Errorf("expected an indexer pattern starting with a full indexer")
	}
	a.IndexerKeyLength = parseInt64(metadata, arch+".attention.indexer.key_length")
	if a.IndexerKeyLength <= 0 {
		return fmt.Errorf("invalid or missing indexer key length")
	}
	a.IndexerHeads = parseInt64(metadata, arch+".attention.indexer.head_count")
	a.IndexerTopK = parseInt64(metadata, arch+".attention.indexer.top_k")
	var source int64
	for layer, owns := range owners {
		if owns {
			source = int64(layer)
		}
		a.IndexerSources = append(a.IndexerSources, source)
	}

	a.FullAttentionLayers = blocks
	a.SlidingWindowLayers = end - start
	a.SWAPattern = make([]bool, blocks+a.SlidingWindowLayers)
	for layer := start; layer < end; layer++ {
		a.LayerReuse = append(a.LayerReuse, layer)
		a.SWAPattern[blocks+layer-start] = true
		a.IndexerSources = append(a.IndexerSources, a.IndexerSources[layer])
	}
	if int64(len(a.HeadCountKV)) == blocks {
		a.HeadCountKV = append(a.HeadCountKV, a.HeadCountKV[start:end]...)
	}
	profile.Warnings = append(profile.Warnings, "GLM Loop compute workspace is uncalibrated; verify memory headroom on the deployment hardware")
	return nil
}
