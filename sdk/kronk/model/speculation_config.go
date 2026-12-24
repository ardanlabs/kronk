package model

import (
	"context"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	mtpengine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/mtp"
)

var (
	speculationSourceNone    = internalspec.SourceNone
	speculationSourceClassic = internalspec.SourceClassic
	speculationSourceMTP     = internalspec.SourceMTP
)

// ResolveCompanionConfig returns a copy with the companion selection used for
// memory planning. Pass the same configuration to the loader, which verifies
// the selection again before allocating native resources.
func ResolveCompanionConfig(ctx context.Context, log applog.Logger, cfg Config) (Config, error) {
	cfg.speculationPlan = internalspec.Plan{}
	cfg.companionPrepared = false
	if log == nil {
		log = func(context.Context, string, ...any) {}
	}
	plan, err := resolveSpeculationPlan(ctx, log, cfg)
	if err != nil {
		// With no draft files, auto can only probe the target for embedded
		// MTP. Preserve conservative sizing for unreadable targets when the
		// full reserve fits; the loader still requires a successful probe.
		classic := cfg.PtrDraftModel != nil && cfg.PtrDraftModel.IsSeparate()
		if cfg.SpeculationMode() == SpeculationAuto && !classic && cfg.DrafterFile == "" &&
			generationBatchSize(cfg.BatchBaseSize(), cfg.NSeqMax(), internalspec.ProposalRows(mtpNDraft(cfg))) != 0 {
			log(ctx, "draft-model-mtp", "status", "probe-skip", "err", err)
			return cfg, nil
		}
		return Config{}, err
	}

	// Only disabled and classic categorically ignore a companion. Keep
	// rejected auto candidates so loading can detect a changed selection.
	switch {
	case plan.Mode == SpeculationDisabled:
		cfg.PtrDraftModel = nil
		cfg.DrafterFile = ""
	case plan.Source == speculationSourceClassic:
		cfg.DrafterFile = ""
	}
	cfg.speculationPlan = plan
	cfg.companionPrepared = true
	return cfg, nil
}

// Check the selected count after trained limits, before either pool memory
// planning or direct native loading can consume the generation reserve.
func resolveSpeculationPlan(ctx context.Context, log applog.Logger, cfg Config) (internalspec.Plan, error) {
	plan, err := selectSpeculationPlan(ctx, log, cfg)
	if err != nil {
		return internalspec.Plan{}, err
	}
	base, slots, rows := cfg.BatchBaseSize(), max(cfg.NSeqMax(), 1), plan.RowsPerSequence()
	if generationBatchSize(base, slots, rows) == 0 {
		return internalspec.Plan{}, fmt.Errorf("native batch capacity exceeded: base=%d NSeqMax=%d rows per sequence=%d", base, slots, rows)
	}
	return plan, nil
}

// selectSpeculationPlan coordinates source selection. Algorithm adapters own
// capability discovery and config translation; internal packages own policy.
func selectSpeculationPlan(ctx context.Context, log applog.Logger, cfg Config) (internalspec.Plan, error) {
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
	var probeErr error
	if cfg.DrafterFile != "" {
		companion, probeErr = readMTPArtifact([]string{cfg.DrafterFile})
		if probeErr != nil && log != nil {
			log(ctx, "draft-model-mtp", "status", "probe-skip", "file", cfg.DrafterFile, "err", probeErr)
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
	mtp.CompanionUnknown = probeErr != nil
	return mtp, nil
}

func configuredClassicNDraft(cfg Config) int {
	if cfg.PtrDraftModel != nil && cfg.PtrDraftModel.NDraft > 0 {
		return cfg.PtrDraftModel.NDraft
	}
	return defNDraft
}
