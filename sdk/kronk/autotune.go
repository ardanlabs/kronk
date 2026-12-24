package kronk

import (
	"cmp"
	"context"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// AutoTuneConfig seeds unset settings from a hardware-aware analysis of the model and
// returns the resulting Config. It uses the same shared models.AutoTune logic as
// the model pool so the SDK and pool seed defaults identically; the only
// SDK-specific part is preserving all settings outside AutoTune's ownership.
// On failure this preview returns cfg unchanged. New checks the error before
// loading. Speech models resolve supported runtime limits instead of
// hardware-derived recommendations; speech memory-aware tuning is not supported.
func AutoTuneConfig(ctx context.Context, cfg model.Config) model.Config {
	return previewAutoTuneConfig(ctx, cfg, nil)
}

// AutoTuneConfigWithBudget seeds unset settings using a stable memory budget.
// Like AutoTuneConfig, it returns cfg unchanged if analysis fails.
func AutoTuneConfigWithBudget(ctx context.Context, cfg model.Config, budget models.AutoTuneBudget) model.Config {
	return previewAutoTuneConfig(ctx, cfg, &budget)
}

func previewAutoTuneConfig(ctx context.Context, cfg model.Config, budget *models.AutoTuneBudget) model.Config {
	tuned, err := ResolveAutoTuneConfig(ctx, cfg, budget)
	if err != nil {
		logAutoTune(ctx, cfg.Log, "status", "skipped", "error", err.Error())
		return cfg
	}
	return tuned
}

// ResolveAutoTuneConfig fills unset settings or returns an error before loading
// when analysis fails or the requested placement does not fit. A nil budget
// uses the current device snapshot.
func ResolveAutoTuneConfig(ctx context.Context, cfg model.Config, budget *models.AutoTuneBudget) (model.Config, error) {
	// Analyze only the selected artifacts. Preserve the caller's settings on
	// the returned config so loading can revalidate the final tuned shape.
	selectedCfg, err := model.ResolveCompanionConfig(ctx, cfg.Log, cfg)
	if err != nil {
		return model.Config{}, fmt.Errorf("auto-tune: speculation: %w", err)
	}
	info, err := models.ModelInfoFromPath("", cfg.ModelFiles, cfg.ProjFile, selectedCfg.DrafterFile)
	if err != nil {
		return model.Config{}, fmt.Errorf("auto-tune: model-info: %w", err)
	}

	// Speech currently resolves fixed supported limits, not hardware-derived
	// recommendations. Preserve all other options, including its frame budget.
	if info.IsSpeechModel {
		resolved, err := model.ResolveSpeechConfig(cfg)
		if err != nil {
			return model.Config{}, err
		}
		resolved.AutoTune = true
		resolved.AutoTuned = true
		logAutoTune(ctx, cfg.Log, "status", "resolved", "reason", "speech runtime limits")
		return resolved, nil
	}

	constraints := models.ModelConfig{
		Devices:                    cfg.Devices,
		MoE:                        cfg.PtrMoE,
		PtrLazyMode:                &cfg.LazyMode,
		PtrLoadMode:                &cfg.LoadMode,
		PtrMainGPU:                 cfg.PtrMainGPU,
		TensorSplit:                cfg.TensorSplit,
		PtrContextWindow:           cfg.PtrContextWindow,
		PtrPrefillBatchSize:        cfg.PtrPrefillBatchSize,
		PtrPhysicalBatchSize:       cfg.PtrPhysicalBatchSize,
		PtrImageBatchTokenCapacity: cfg.PtrImageBatchTokenCapacity,
		PtrImageTokenBudget:        cfg.PtrImageTokenBudget,
		PtrNSeqMax:                 cfg.PtrNSeqMax,
		CacheTypeK:                 cfg.CacheTypeK,
		CacheTypeV:                 cfg.CacheTypeV,
		PtrKVCacheMode:             cfg.PtrKVCacheMode,
		PtrKVCacheOffload:          cfg.PtrKVCacheOffload,
		FlashAttention:             cfg.PtrFlashAttention,
		PtrSplitMode:               cfg.PtrSplitMode,
		PtrNGpuLayers:              cfg.PtrNGpuLayers,
		PtrOffloadKQV:              cfg.PtrOffloadKQV,
		PtrSWAFull:                 cfg.PtrSWAFull,
		Speculation:                cfg.Speculation,
		TensorBuftOverrides:        cfg.TensorBuftOverrides,
	}
	if draft := selectedCfg.PtrDraftModel; draft != nil {
		constraints.DraftModel = &models.DraftModelConfig{NDraft: draft.NDraft}
		if draft.IsSeparate() {
			constraints.DraftModel.ModelID = draft.ModelFiles[0]
		}
	}
	var base models.ModelConfig
	if budget == nil {
		base, err = models.AutoTuneWithConfig(info, devices.List(), constraints)
	} else {
		base, err = models.AutoTuneWithConfigAndBudget(info, budget.Devices, constraints, *budget)
	}
	if err != nil {
		return model.Config{}, err
	}

	// Preserve every setting outside AutoTune's ownership, then copy the exact
	// values used by the analysis into the runtime config.
	recommended := base.ToKronkConfig()
	tuned := cfg
	restoreAutoTunedFields(&tuned, recommended)
	tuned.AutoTune = true
	tuned.AutoTuned = true

	selected, constrained := autoTuneLogValues(tuned, constraints)
	logAutoTune(ctx, cfg.Log,
		"status", "applied",
		"context_window", tuned.ContextWindow(),
		"nseq_max", tuned.NSeqMax(),
		"cache_type_k", tuned.CacheTypeK,
		"cache_type_v", tuned.CacheTypeV,
		"flash_attention", tuned.FlashAttention(),
		"split_mode", splitModeName(tuned.PtrSplitMode),
		"ngpu_layers", nGpuLayersName(tuned.PtrNGpuLayers),
		"selected", selected,
		"constraints", constrained,
	)

	return tuned, nil
}

// Only fill fields the caller left to AutoTune, including explicit auto caches.
func restoreAutoTunedFields(tuned *model.Config, recommended model.Config) {
	tuned.PtrContextWindow = cmp.Or(tuned.PtrContextWindow, recommended.PtrContextWindow)
	tuned.PtrNSeqMax = cmp.Or(tuned.PtrNSeqMax, recommended.PtrNSeqMax)
	tuned.CacheTypeK = cmp.Or(tuned.CacheTypeK, recommended.CacheTypeK)
	tuned.CacheTypeV = cmp.Or(tuned.CacheTypeV, recommended.CacheTypeV)
	tuned.PtrFlashAttention = cmp.Or(tuned.PtrFlashAttention, recommended.PtrFlashAttention)
	tuned.PtrSplitMode = cmp.Or(tuned.PtrSplitMode, recommended.PtrSplitMode)
	tuned.PtrPhysicalBatchSize = cmp.Or(tuned.PtrPhysicalBatchSize, recommended.PtrPhysicalBatchSize)
}

func autoTuneLogValues(cfg model.Config, constraints models.ModelConfig) ([]string, []string) {
	selected := make([]string, 0, 7)
	constrained := make([]string, 0, 7)
	add := func(explicit bool, value string) {
		if explicit {
			constrained = append(constrained, value)
			return
		}
		selected = append(selected, value)
	}

	add(constraints.PtrContextWindow != nil, fmt.Sprintf("context_window=%d", cfg.ContextWindow()))
	add(constraints.PtrNSeqMax != nil, fmt.Sprintf("nseq_max=%d", cfg.NSeqMax()))
	if cfg.PtrPhysicalBatchSize != nil {
		add(constraints.PtrPhysicalBatchSize != nil, fmt.Sprintf("physical_batch_size=%d", cfg.PhysicalBatchSize()))
	}
	add(constraints.CacheTypeK != model.GGMLTypeAuto, fmt.Sprintf("cache_type_k=%s", cfg.CacheTypeK))
	add(constraints.CacheTypeV != model.GGMLTypeAuto, fmt.Sprintf("cache_type_v=%s", cfg.CacheTypeV))
	add(constraints.FlashAttention != nil, fmt.Sprintf("flash_attention=%s", cfg.FlashAttention()))
	add(constraints.PtrSplitMode != nil, fmt.Sprintf("split_mode=%s", splitModeName(cfg.PtrSplitMode)))
	add(constraints.PtrNGpuLayers != nil, fmt.Sprintf("ngpu_layers=%s", nGpuLayersName(cfg.PtrNGpuLayers)))

	return selected, constrained
}

// splitModeName renders a split-mode pointer for logging; nil means the
// device-aware default is left to apply at load time.
func splitModeName(p *model.SplitMode) string {
	if p == nil {
		return "auto"
	}
	return p.String()
}

func nGpuLayersName(p *int) string {
	if p == nil {
		return "all"
	}
	return fmt.Sprintf("%d", *p)
}

// logAutoTune emits an auto-tune log line when a logger is configured.
func logAutoTune(ctx context.Context, l applog.Logger, args ...any) {
	if l == nil {
		return
	}
	l(ctx, "AUTO-TUNE", args...)
}
