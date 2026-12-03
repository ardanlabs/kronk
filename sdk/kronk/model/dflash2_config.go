package model

import (
	"context"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	dflash2engine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dflash2"
)

// resolveDFlash2SpeculationPlan adapts artifacts to algorithm-owned policy.
// Automatic selection records compatible companions without enabling execution.
func resolveDFlash2SpeculationPlan(ctx context.Context, log applog.Logger, cfg Config) (internalspec.Plan, error) {
	if err := verifyConfiguredArtifact(ctx, cfg, log, cfg.DrafterFile); err != nil {
		return internalspec.Plan{}, fmt.Errorf("drafter artifact %q: %w", cfg.DrafterFile, err)
	}
	nDraft, err := dflash2ProposalLimit(cfg)
	if err != nil {
		if cfg.SpeculationMode() == SpeculationDFlash2 {
			return internalspec.Plan{}, fmt.Errorf("DFlash2 companion %q: %w", cfg.DrafterFile, err)
		}
		if log != nil {
			log(ctx, "speculation", "source", internalspec.SourceDFlash2, "file", cfg.DrafterFile,
				"reason", "ignoring incompatible DFlash2 companion", "ERROR", err)
		}
		return internalspec.Plan{}, nil
	}
	plan, err := internalspec.Resolve(internalspec.Config{
		Mode: cfg.SpeculationMode(), DFlash2Configured: true, DFlash2NDraft: nDraft,
	})
	if log != nil && err == nil {
		log(ctx, "speculation", "source", plan.Source, "active", plan.Active(),
			"reason", "DFlash2 execution is not yet available")
	}
	return plan, err
}

// dflash2ProposalLimit reads model-owned files; the algorithm owns compatibility.
func dflash2ProposalLimit(cfg Config) (int, error) {
	metadata, tensors, err := readDFlash2Artifacts(cfg)
	if err != nil {
		return 0, err
	}
	requested := 0
	if cfg.PtrDraftModel != nil && !cfg.PtrDraftModel.IsSeparate() {
		requested = cfg.PtrDraftModel.NDraft
	}
	return dflash2engine.ProposalLimit(metadata[0], metadata[1], tensors, requested)
}

func readDFlash2Artifacts(cfg Config) ([2]map[string]string, []gguf.TensorInfo, error) {
	var metadata [2]map[string]string
	var tensors []gguf.TensorInfo
	if len(cfg.ModelFiles) == 0 {
		return metadata, nil, fmt.Errorf("no target model files provided")
	}
	for i, file := range []string{cfg.ModelFiles[0], cfg.DrafterFile} {
		data, err := gguf.ReadHeaderBytes(file)
		if err != nil {
			return metadata, nil, fmt.Errorf("read %q: %w", file, err)
		}
		metadata[i], err = gguf.ParseMetadata(data)
		if err != nil {
			return metadata, nil, fmt.Errorf("parse %q: %w", file, err)
		}
		if i == 1 {
			_, tensors, err = gguf.ParseHeaderAndTensors(data, 0)
			if err != nil {
				return metadata, nil, fmt.Errorf("parse tensor directory %q: %w", file, err)
			}
		}
	}
	return metadata, tensors, nil
}
