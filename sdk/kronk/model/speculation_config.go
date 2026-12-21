package model

import (
	"context"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	mtpengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/mtp"
)

var (
	speculationSourceNone    = internalspec.SourceNone
	speculationSourceClassic = internalspec.SourceClassic
	speculationSourceMTP     = internalspec.SourceMTP
)

// resolveSpeculationPlan coordinates source selection. Algorithm adapters own
// capability discovery and config translation; internal packages own policy.
func resolveSpeculationPlan(ctx context.Context, log applog.Logger, cfg Config) (internalspec.Plan, error) {
	mode := cfg.SpeculationMode()
	classic := cfg.PtrDraftModel != nil && cfg.PtrDraftModel.IsSeparate()
	if mode == SpeculationDisabled || classic && mode == SpeculationAuto || mode == SpeculationClassic {
		return internalspec.Resolve(internalspec.Config{
			Mode:              mode,
			ClassicConfigured: classic,
			ClassicNDraft:     configuredClassicNDraft(cfg),
		})
	}

	if mode == SpeculationDFlash2 {
		if classic || cfg.DrafterFile == "" {
			return internalspec.Resolve(internalspec.Config{Mode: mode, ClassicConfigured: classic})
		}
		return resolveDFlash2SpeculationPlan(ctx, log, cfg)
	}

	if mode == SpeculationDSpark {
		if classic || cfg.DrafterFile == "" {
			return internalspec.Resolve(internalspec.Config{Mode: mode, ClassicConfigured: classic})
		}
		return resolveDSparkSpeculationPlan(ctx, log, cfg)
	}

	var companion mtpengine.Artifact
	if cfg.DrafterFile != "" {
		var err error
		companion, err = readMTPArtifact([]string{cfg.DrafterFile})
		if err != nil && log != nil {
			log(ctx, "draft-model-mtp", "status", "probe-skip", "file", cfg.DrafterFile, "err", err)
		}
	}

	mtp, err := resolveMTPSpeculationPlan(ctx, log, cfg, companion)
	if err != nil || mtp.Active() || mode != SpeculationAuto || cfg.DrafterFile == "" || !companion.Architecture.IsZero() {
		return mtp, err
	}

	plan, err := resolveDFlash2SpeculationPlan(ctx, log, cfg)
	if err != nil || plan.Active() {
		return plan, err
	}
	plan, err = resolveDSparkSpeculationPlan(ctx, log, cfg)
	if err != nil || plan.Active() {
		return plan, err
	}
	return mtp, nil
}

func configuredClassicNDraft(cfg Config) int {
	if cfg.PtrDraftModel != nil && cfg.PtrDraftModel.NDraft > 0 {
		return cfg.PtrDraftModel.NDraft
	}
	return defNDraft
}
