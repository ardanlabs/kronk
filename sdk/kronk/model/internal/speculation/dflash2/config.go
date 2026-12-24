// Package dflash2 provides DFlash2 compatibility and speculative-decoding policy.
package dflash2

import (
	"fmt"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
)

// ProposalLimit validates the DFlash2 selector-companion contract and caps the
// default of 3 or a positive override at the trained proposal limit. Native
// loading must still validate the variant, vocabulary, and remaining tensors.
func ProposalLimit(target, draft map[string]string, tensors []gguf.TensorInfo, requested int) (int, error) {
	profile := arch.Resolve(target)
	draftProfile := arch.Resolve(draft)
	if profile.Role != modelprofile.RoleLanguage || profile.Purpose != modelprofile.PurposeGeneration ||
		profile.Architecture == "dflash" || draftProfile.Architecture != "dflash" {
		return 0, fmt.Errorf("unsupported target/DFlash2 architectures %q/%q", profile.Architecture, draftProfile.Architecture)
	}
	if err := gguf.ValidateDFlashFeatureTap(draft); err != nil {
		return 0, err
	}
	if err := profile.ValidateForAnalysis(); err != nil {
		return 0, fmt.Errorf("DFlash2 target profile: %w", err)
	}
	for _, key := range []string{"dflash.has_markov_context", "dflash.has_confidence_head", "dflash.sample_from_anchor", "dflash.attention.causal"} {
		if value := draft[key]; value != "" && value != "false" {
			return 0, fmt.Errorf("unsupported DFlash2 %s=%q", key, value)
		}
	}
	lastInput := profile.Dimensions.BlockCount - 1
	inklingLoop := profile.Architecture == "inkling2_loop"
	if inklingLoop {
		// Inkling exposes expanded logical visits and the terminal norm.
		lastInput = profile.Attention.RecurrentLayers
		if draft["dflash.selector_softcap_after_correction"] != "true" {
			return 0, fmt.Errorf("Inkling2 DFlash2 requires selector_softcap_after_correction=true")
		}
	}
	width, err := gguf.ParseInt64(draft, "dflash.embedding_length")
	if err != nil || width <= 0 || width != profile.Dimensions.EmbeddingLength {
		return 0, fmt.Errorf("DFlash2 embedding width %q does not match target width %d", draft["dflash.embedding_length"], profile.Dimensions.EmbeddingLength)
	}
	layers, err := gguf.ParseInt64OrArray(draft, "dflash.target_layers")
	if err != nil {
		return 0, fmt.Errorf("DFlash2 target layers: %w", err)
	}
	seen := make(map[int64]bool, len(layers))
	for _, layer := range layers {
		if layer < 0 || layer > lastInput || seen[layer] {
			return 0, fmt.Errorf("invalid or duplicate DFlash2 target layer %d", layer)
		}
		seen[layer] = true
	}
	if target["tokenizer.ggml.model"] == "" || target["tokenizer.ggml.tokens"] == "" {
		return 0, fmt.Errorf("target tokenizer metadata is missing")
	}
	mask, err := gguf.ParseInt64(draft, "tokenizer.ggml.mask_token_id")
	if err != nil || mask < 0 || mask > 1<<31-1 {
		return 0, fmt.Errorf("invalid DFlash2 mask token ID %q", draft["tokenizer.ggml.mask_token_id"])
	}
	for _, values := range []map[string]string{target, draft} {
		for key := range values {
			// The sidecar can designate a mask without changing token identity.
			if key != "tokenizer.ggml.mask_token_id" && strings.HasPrefix(key, "tokenizer.ggml.") && target[key] != draft[key] {
				return 0, fmt.Errorf("DFlash2 tokenizer metadata %q differs from target", key)
			}
		}
	}
	values := make(map[string]int64)
	for _, key := range []string{"dflash.block_size", "dflash.selector_rank", "dflash.selector_top_k", "dflash.conv_kernel_size", "dflash.conv_group_size"} {
		value, err := gguf.ParseInt64(draft, key)
		if err != nil || value <= 0 || value > 1<<31-1 {
			return 0, fmt.Errorf("invalid DFlash2 %s=%q", key, draft[key])
		}
		values[key] = value
	}
	block, topK := values["dflash.block_size"], values["dflash.selector_top_k"]
	if block < 2 || topK*(topK+1) > width || width%values["dflash.conv_group_size"] != 0 {
		return 0, fmt.Errorf("incompatible DFlash2 block, selector lattice, or convolution dimensions")
	}
	byName := make(map[string]gguf.TensorInfo, len(tensors))
	for _, tensor := range tensors {
		switch {
		case strings.HasPrefix(tensor.Name, "markov_"), tensor.Name == "d2t", tensor.Name == "conf_proj.weight":
			return 0, fmt.Errorf("unqualified DFlash2 graph tensor %q", tensor.Name)
		}
		byName[tensor.Name] = tensor
	}
	rank := values["dflash.selector_rank"]
	if norm, ok := byName["token_embd_norm.weight"]; (ok || inklingLoop) && !norm.MatchesShape(width) {
		return 0, fmt.Errorf("DFlash2 token_embd_norm.weight has dimensions %v, require [%d]", norm.Dims, width)
	}
	if hidden := byName["selector_hidden.weight"]; !hidden.MatchesShape(width, rank) {
		return 0, fmt.Errorf("DFlash2 selector_hidden.weight has dimensions %v, require [%d %d]", hidden.Dims, width, rank)
	}
	prev, next := byName["selector_predecessor.weight"], byName["selector_successor.weight"]
	if !prev.FitsRank(2) || prev.Dims[0] != rank || prev.Dims[1] < topK || !next.MatchesShape(rank, prev.Dims[1]) {
		return 0, fmt.Errorf("DFlash2 selector codebooks have incompatible dimensions %v/%v", prev.Dims, next.Dims)
	}
	if requested <= 0 {
		requested = 3
	}
	return min(int(block-1), requested), nil
}
