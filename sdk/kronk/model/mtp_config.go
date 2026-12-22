package model

import (
	"context"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	mtpengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/mtp"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	yzmaspec "github.com/hybridgroup/yzma/exp/speculative"
)

var (
	mtpArtifactEmbedded  = internalspec.MTPArtifactEmbedded
	mtpArtifactCompanion = internalspec.MTPArtifactCompanion
)

// defMTPNDraft is the default number of speculative tokens to draft per
// round when MTP is auto-enabled and no explicit count was configured.
// This matches llama.cpp's MTP default.
const defMTPNDraft = 3

// resolveMTPSpeculationPlan adapts model configuration and detected capabilities
// to the internal speculation plan without loading native resources.
func resolveMTPSpeculationPlan(ctx context.Context, log applog.Logger, cfg Config, companion mtpengine.Artifact) (internalspec.Plan, error) {
	target, err := readMTPArtifact(cfg.ModelFiles)
	if err != nil {
		return internalspec.Plan{}, fmt.Errorf("detect embedded MTP: %w", err)
	}

	return mtpengine.ResolvePlan(ctx, log, cfg.DrafterFile, target, companion, internalspec.Config{
		Mode:              cfg.SpeculationMode(),
		ClassicConfigured: cfg.PtrDraftModel != nil && cfg.PtrDraftModel.IsSeparate(),
		ClassicNDraft:     configuredClassicNDraft(cfg),
		MTPNDraft:         mtpNDraft(cfg),
		MTPAvailable:      yzmaspec.Available(),
	})
}

func modelFilesMTPArchitecture(modelFiles []string) (modelprofile.MTPArchitecture, error) {
	artifact, err := readMTPArtifact(modelFiles)
	return artifact.Architecture, err
}

// readMTPArtifact reports the MTP runtime contract declared by the
// first GGUF shard, including recognized contracts that Kronk does not enable.
// Qwen35 and NemoChonk require the first MTP block's projection in the directory
// of one of the shards: converted models can retain NextN metadata after
// stripping the MTP weights. This check must run before llama loads the model:
// llama.cpp skips gated MTP tensors unless ModelParams.LoadMTP is enabled.
func readMTPArtifact(modelFiles []string) (mtpengine.Artifact, error) {
	if len(modelFiles) == 0 {
		return mtpengine.Artifact{}, fmt.Errorf("no model files provided")
	}

	data, err := gguf.ReadHeaderBytes(modelFiles[0])
	if err != nil {
		return mtpengine.Artifact{}, err
	}

	metadata, tokens, err := gguf.ParseMetadataWithTokenTable(data)
	if err != nil {
		return mtpengine.Artifact{}, err
	}

	architecture, err := mtpengine.ResolveArtifactArchitecture(metadata, func(head string) (bool, error) {
		for i, file := range modelFiles {
			if i > 0 {
				data, err = gguf.ReadHeaderBytes(file)
				if err != nil {
					return false, err
				}
			}
			_, tensors, err := gguf.ParseHeaderAndTensors(data, 0)
			if err != nil {
				return false, fmt.Errorf("read MTP tensor directory %q: %w", file, err)
			}
			for _, tensor := range tensors {
				if tensor.Name == head {
					return true, nil
				}
			}
		}
		return false, nil
	})
	if err != nil {
		return mtpengine.Artifact{}, err
	}
	return mtpengine.Artifact{Architecture: architecture, Metadata: metadata, TokenTable: tokens}, nil
}

// mtpNDraft returns the starting (ceiling) number of draft tokens for the
// auto-detected MTP drafter. An MTP nDraft override — a DraftModel block
// with no model files — sets the count explicitly; otherwise the default
// defMTPNDraft is used.
func mtpNDraft(cfg Config) int {
	if cfg.PtrDraftModel != nil && !cfg.PtrDraftModel.IsSeparate() && cfg.PtrDraftModel.NDraft > 0 {
		return cfg.PtrDraftModel.NDraft
	}
	return defMTPNDraft
}

// mtpFilesEnabled applies the architecture activation gate when metadata can
// be read. Only enabled runtime contracts reserve MTP resources; NextN tensors
// alone do not activate MTP. Unreadable files retain the conservative estimate
// until model loading performs strict capability resolution.
func mtpFilesEnabled(files []string, artifact internalspec.MTPArtifact) bool {
	architecture, err := modelFilesMTPArchitecture(files)
	if artifact == mtpArtifactEmbedded {
		architecture = architecture.Embedded()
	}
	return err != nil || modelprofile.MTPEnabled(architecture)
}
