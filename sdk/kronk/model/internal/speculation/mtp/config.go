package mtp

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
)

// Artifact holds the probed MTP capability and first-shard metadata for selection.
type Artifact struct {
	Architecture modelprofile.MTPArchitecture
	Metadata     map[string]string
	TokenTable   []byte
}

// ResolvePlan validates the requested MTP artifacts before source selection.
// Automatic mode can still use the embedded head after a companion mismatch.
func ResolvePlan(ctx context.Context, log applog.Logger, file string, target, companion Artifact, cfg speculation.Config) (speculation.Plan, error) {
	// Only a separate NemoChonk head is supported. Never enable LoadMTP
	// on the target when a companion is missing or incompatible.
	if target.Architecture == modelprofile.MTPArchitectureNemoChonkOwnKV {
		target.Architecture = modelprofile.MTPArchitectureNone
	}

	// An unsupported companion must not silently select an embedded head
	// when the caller explicitly requires MTP.
	if cfg.Mode == speculation.ModeMTP && companion.Architecture.IsZero() {
		metadata := target.Metadata
		if companion.Metadata != nil {
			metadata = companion.Metadata
		}
		p := arch.Resolve(metadata)
		if p.Speculation.NextNPredictLayers > 1 && (arch.OwnKVCompanion{}).Claims(p.Architecture) {
			return speculation.Plan{}, fmt.Errorf("%s requires one MTP block, got %d", p.Architecture, p.Speculation.NextNPredictLayers)
		}
	}

	if !companion.Architecture.IsZero() {
		if err := validateCompanion(target, companion); err != nil {
			if cfg.Mode == speculation.ModeMTP {
				return speculation.Plan{}, fmt.Errorf("MTP companion %q: %w", file, err)
			}
			if log != nil {
				log(ctx, "draft-model-mtp", "status", "incompatible-companion", "file", file, "err", err)
			}
			companion.Architecture = modelprofile.MTPArchitectureNone
		}
	}
	architecture := companion.Architecture
	if architecture == modelprofile.MTPArchitectureNone {
		architecture = target.Architecture
	}
	cfg.EmbeddedMTPArchitecture = internalMTPArchitecture(target.Architecture)
	cfg.CompanionMTPArchitecture = internalMTPArchitecture(companion.Architecture)
	cfg.MTPArchitectureEnabled = modelprofile.MTPEnabled(architecture)
	return speculation.Resolve(cfg)
}

func internalMTPArchitecture(architecture modelprofile.MTPArchitecture) speculation.MTPArchitecture {
	switch architecture {
	case modelprofile.MTPArchitectureQwen35OwnKV:
		return speculation.MTPArchitectureQwen35OwnKV
	case modelprofile.MTPArchitectureQwen4ExpOwnKV:
		return speculation.MTPArchitectureQwen4ExpOwnKV
	case modelprofile.MTPArchitectureNemotronOwnKV:
		return speculation.MTPArchitectureNemotronOwnKV
	case modelprofile.MTPArchitectureNemoChonkOwnKV:
		return speculation.MTPArchitectureNemoChonkOwnKV
	case modelprofile.MTPArchitectureGemmaSharedKV:
		return speculation.MTPArchitectureGemmaSharedKV
	case modelprofile.MTPArchitectureGLM5Next:
		return speculation.MTPArchitectureGLM5Next
	default:
		return speculation.MTPArchitectureNone
	}
}

// validateCompanion checks the contracts that native loading of two independent
// files cannot establish. Draft IDs are consumed directly by the target.
func validateCompanion(target, draft Artifact) error {
	t, d := arch.Resolve(target.Metadata), arch.Resolve(draft.Metadata)
	switch d.Architecture {
	case "gemma4-assistant":
		if t.Architecture != "gemma4" {
			return fmt.Errorf("gemma4-assistant requires a gemma4 target, got %q", t.Architecture)
		}
		if err := validateSharedKV(t, d); err != nil {
			return err
		}
	case "qwen35", "qwen35moe", "qwen4exp", "nemochonk":
		if t.Architecture != d.Architecture {
			return fmt.Errorf("MTP companion architecture %q does not match target %q", d.Architecture, t.Architecture)
		}
		if d.Speculation.NextNPredictLayers != 1 {
			return fmt.Errorf("%s requires one MTP block, got %d", d.Architecture, d.Speculation.NextNPredictLayers)
		}
		tw := cmp.Or(t.Dimensions.OutputEmbeddingLength, t.Dimensions.EmbeddingLength)
		dw := cmp.Or(d.Dimensions.OutputEmbeddingLength, d.Dimensions.EmbeddingLength)
		if tw <= 0 || tw != dw {
			return fmt.Errorf("MTP output width %d does not match target %d", dw, tw)
		}
	default:
		return fmt.Errorf("unsupported MTP companion architecture %q", d.Architecture)
	}
	// Token types can differ for valid Gemma assistants. Compare the actual
	// ordered vocabulary, including the length of each token, not its display.
	if target.Metadata["tokenizer.ggml.model"] == "" || target.Metadata["tokenizer.ggml.model"] != draft.Metadata["tokenizer.ggml.model"] ||
		len(target.TokenTable) == 0 || !bytes.Equal(target.TokenTable, draft.TokenTable) {
		return errors.New("MTP companion tokenizer or token-ID mapping is missing or differs from target")
	}
	return nil
}

func validateSharedKV(target, draft modelprofile.Profile) error {
	if target.Dimensions.EmbeddingLength <= 0 || draft.Dimensions.OutputEmbeddingLength != target.Dimensions.EmbeddingLength {
		return fmt.Errorf("assistant output width %d does not match target embedding width %d", draft.Dimensions.OutputEmbeddingLength, target.Dimensions.EmbeddingLength)
	}
	t, d := target.Attention, draft.Attention
	if t.SlidingWindow <= 0 || t.SlidingWindow != d.SlidingWindow ||
		t.FullKeyLength <= 0 || t.FullKeyLength != t.FullValueLength || t.FullKeyLength != d.FullKeyLength || t.FullValueLength != d.FullValueLength ||
		t.SWAKeyLength <= 0 || t.SWAKeyLength != t.SWAValueLength || t.SWAKeyLength != d.SWAKeyLength || t.SWAValueLength != d.SWAValueLength {
		return errors.New("incompatible Gemma shared KV window or key/value widths")
	}
	for _, p := range []modelprofile.Profile{target, draft} {
		n := len(p.Attention.SWAPattern)
		if n < 2 || int64(n) != p.Dimensions.BlockCount || p.Attention.SlidingWindowLayers == 0 ||
			len(p.Attention.HeadCountKV) != 1 && len(p.Attention.HeadCountKV) != n {
			return fmt.Errorf("invalid %s shared KV layer layout", p.Architecture)
		}
	}
	// llama.cpp b13372 maps sliding layers to the penultimate target layer
	// and full attention to the final layer. The patterns need not be equal.
	last := len(t.SWAPattern) - 1
	if !t.SWAPattern[last-1] || t.SWAPattern[last] {
		return errors.New("shared KV requires the Gemma target to end in sliding then full attention")
	}
	if draft.Dimensions.HeadCount <= 0 || draft.Speculation.NextNPredictLayers != draft.Dimensions.BlockCount {
		return errors.New("invalid Gemma assistant head or layer count")
	}
	for i, sliding := range d.SWAPattern {
		source := last
		if sliding {
			source--
		}
		heads := t.HeadCountKV[min(source, len(t.HeadCountKV)-1)]
		if heads <= 0 || heads != d.HeadCountKV[min(i, len(d.HeadCountKV)-1)] || draft.Dimensions.HeadCount%heads != 0 {
			return fmt.Errorf("incompatible Gemma KV heads at assistant layer %d and target layer %d", i, source)
		}
	}
	return nil
}

// ResolveArtifactArchitecture validates the profile's declared MTP contract,
// including disabled architectures. Qwen35 and NemoChonk require the first
// MTP projection tensor; hasTensor searches shards without loading weights.
func ResolveArtifactArchitecture(metadata map[string]string, hasTensor func(string) (bool, error)) (modelprofile.MTPArchitecture, error) {
	architecture := MetadataArchitecture(metadata)
	if architecture != modelprofile.MTPArchitectureQwen35OwnKV && architecture != modelprofile.MTPArchitectureNemoChonkOwnKV {
		return architecture, nil
	}

	profile := arch.Resolve(metadata)
	blocks := profile.Dimensions.BlockCount
	nextN := profile.Speculation.NextNPredictLayers
	if blocks < nextN {
		return modelprofile.MTPArchitectureNone, fmt.Errorf("MTP layer count %d exceeds block count %d", nextN, blocks)
	}

	// Match llama.cpp's nextn_flags probe. Native loading validates the
	// remaining weights after this probe enables LoadMTP.
	found, err := hasTensor(fmt.Sprintf("blk.%d.nextn.eh_proj.weight", blocks-nextN))
	if err != nil {
		return modelprofile.MTPArchitectureNone, err
	}
	if !found {
		return modelprofile.MTPArchitectureNone, nil
	}
	return architecture, nil
}

// MetadataArchitecture reports a positive MTP layer count for a recognized
// architecture. It does not verify tensor presence or enable the runtime.
func MetadataArchitecture(metadata map[string]string) modelprofile.MTPArchitecture {
	speculation := arch.Resolve(metadata).Speculation
	if speculation.NextNPredictLayers <= 0 {
		return modelprofile.MTPArchitectureNone
	}
	return speculation.MTPArchitecture
}

// MetadataHasAssistant reports a separate-file shared-KV MTP assistant.
func MetadataHasAssistant(metadata map[string]string) bool {
	return arch.Resolve(metadata).Speculation.SharedKVCompanion
}

// ResolveEmbeddedCompatibility checks the hidden-state width consumed by an
// embedded MTP head. Automatic mode falls back on mismatch; explicit MTP fails.
// Qwen4Exp can expose an integral multiple of the target embedding width.
func ResolveEmbeddedCompatibility(plan speculation.Plan, targetEmbeddingWidth, mtpOutputWidth int32) (speculation.Plan, error) {
	if plan.Source != speculation.SourceMTP || plan.MTPArtifact != speculation.MTPArtifactEmbedded {
		return plan, nil
	}
	compatible := targetEmbeddingWidth > 0 && targetEmbeddingWidth == mtpOutputWidth
	if plan.MTPArchitecture == speculation.MTPArchitectureQwen4ExpOwnKV {
		compatible = targetEmbeddingWidth > 0 && mtpOutputWidth >= targetEmbeddingWidth && mtpOutputWidth%targetEmbeddingWidth == 0
	}
	if compatible {
		return plan, nil
	}

	if plan.Mode == speculation.ModeMTP {
		return speculation.Plan{}, fmt.Errorf("embedded MTP output width %d does not match target embedding width %d", mtpOutputWidth, targetEmbeddingWidth)
	}

	return speculation.Plan{Mode: plan.Mode}, nil
}
