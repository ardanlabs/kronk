// This file provides the llama-backed loader.Loader implementation
// that plugs the llama runtime (sdk/kronk + yzma) into the generic
// pool core. It owns the GGUF-driven memory prediction, model.Config
// resolution, and *kronk.Kronk construction. The pool core invokes
// it for every load/unload/display operation, leaving the cache,
// eviction, and budget logic entirely backend-agnostic in
// sdk/pool/core.

package pool

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// Llama is the loader.Loader[*kronk.Kronk] implementation for the
// llama.cpp backend. It is constructed by sdk/pool and any future
// programs that want to build a pool around llama models manually.
type Llama struct {
	log             applog.Logger
	models          *models.Models
	modelConfig     map[string]models.ModelConfig
	resman          *resman.Manager
	startupDevices  devices.Devices
	insecureLogging bool
}

// newLlama constructs a llama loader.
//
// modelConfig may be nil; an empty map will be used.
func newLlama(log applog.Logger, mdls *models.Models, modelConfig map[string]models.ModelConfig, rm *resman.Manager, startupDevices devices.Devices, insecureLogging bool) *Llama {
	if modelConfig == nil {
		modelConfig = map[string]models.ModelConfig{}
	}

	l := Llama{
		log:             log,
		models:          mdls,
		modelConfig:     modelConfig,
		resman:          rm,
		startupDevices:  startupDevices,
		insecureLogging: insecureLogging,
	}

	return &l
}

// Models returns the underlying models system. Pool wrappers expose
// this for catalog-flavored APIs (ModelStatus, ModelConfig lookup).
func (l *Llama) Models() *models.Models {
	return l.models
}

// ModelConfig returns the loaded per-model configuration overrides.
func (l *Llama) ModelConfig() map[string]models.ModelConfig {
	return l.modelConfig
}

// ResolvedModelConfig returns the same budgeted configuration used to prepare
// a model for planning and loading.
func (l *Llama) ResolvedModelConfig(modelID string) (models.ModelConfig, error) {
	return l.models.ResolvedModelConfigWithBudget(
		modelID,
		l.modelConfig,
		l.autoTuneBudget(modelID),
	)
}

// ResolvedKronkConfig returns the same budgeted runtime configuration used to
// prepare a model for planning and loading.
func (l *Llama) ResolvedKronkConfig(modelID string) (model.Config, error) {
	return l.models.KronkResolvedConfigWithBudget(
		modelID,
		l.modelConfig,
		l.autoTuneBudget(modelID),
	)
}

// Prepare resolves the model configuration once for both planning and loading.
func (l *Llama) Prepare(ctx context.Context, req loader.LoadRequest) (any, error) {
	cfg, err := l.resolveConfig(ctx, req)
	if err != nil {
		return nil, err
	}
	cfg, err = model.ResolveCompanionConfig(ctx, l.log, cfg)
	if err != nil {
		return nil, fmt.Errorf("resolve speculation: %w", err)
	}
	placed, err := l.preparePlacement(cfg)
	if err != nil {
		return nil, err
	}
	targetAuto := len(placed.TensorSplit) > 1 && hasSplit(placed.TensorSplit) && !hasSplit(cfg.TensorSplit)
	var draftAuto bool
	if draft := placed.PtrDraftModel; draft != nil && len(draft.TensorSplit) > 1 {
		draftAuto = hasSplit(draft.TensorSplit) && !hasSplit(cfg.PtrDraftModel.TensorSplit)
	}
	if targetAuto || draftAuto {
		auto := automaticPlacement{cfg: placed, target: targetAuto, draft: draftAuto}
		return &auto, nil
	}
	return placed, nil
}

// Plan implements loader.Loader.Plan for the llama backend.
//
// It charges the predicted VRAM and system-RAM footprints to the resman
// independently so MoE models — whose routed experts can live on either
// side depending on the runtime placement — are accounted for
// accurately. Charging only the GPU side silently drops the
// CPU-resident expert weights, producing under-counts of the real
// resident footprint and exposing the pool to OOM on multi-load
// scenarios.
func (l *Llama) Plan(ctx context.Context, req loader.LoadRequest) (resman.PlanRequest, error) {
	cfg, err := l.configForRequest(ctx, &req)
	if err != nil {
		return resman.PlanRequest{}, fmt.Errorf("plan: %w", err)
	}

	bpe := bytesPerElement(cfg.CacheTypeK, cfg.CacheTypeV)

	// When the resolved config leaves the context window unset (e.g. the
	// hardware analysis could not run), the model loads with the runtime
	// default applied by model.adjustContextWindow: min(trained_ctx, 8K).
	// Reserve against 8K so the plan never under-counts KV relative to what
	// the load actually uses.
	ctxWin := int64(cfg.ContextWindow())
	if ctxWin <= 0 {
		ctxWin = int64(vram.ContextWindow8K)
	}

	nseq := int64(cfg.NSeqMax())
	if nseq <= 0 {
		nseq = 1
	}

	logical, physical := plannedBatchSizes(req.ModelID, cfg)

	vramCfg := vram.Config{
		WeightLoading:          cfg.VRAMWeightLoading(devices.List(devices.WithIncludeMemory(false))),
		ComputeBackend:         devices.Backend(),
		ContextWindow:          ctxWin,
		BytesPerElement:        bpe,
		TypeK:                  cfg.CacheTypeK.ToVRAMType(),
		TypeV:                  cfg.CacheTypeV.ToVRAMType(),
		Slots:                  nseq,
		NBatch:                 int64(logical),
		NUBatch:                int64(physical),
		ExpertLayersOnGPU:      cfg.ExpertLayersOnGPU(),
		MoECacheSize:           cfg.MoECacheSize(),
		MoECacheHostSize:       cfg.MoECacheHostSize(),
		GPULayers:              int64(cfg.NGpuLayers()),
		KVCacheOnCPU:           cfg.PtrOffloadKQV != nil && !*cfg.PtrOffloadKQV,
		KVUnified:              cfg.KVCacheMode() == model.KVCacheShared,
		KVCacheOffload:         cfg.KVCacheOffload().Enabled,
		SWAFull:                cfg.SWAFull(),
		VTransposed:            cfg.FlashAttention() == model.FlashAttentionDisabled,
		RecurrentStateCopies:   model.RecurrentStateCopies(cfg, false),
		EmbeddedMTPStateCopies: model.RecurrentStateCopies(cfg, true),
		ComputeContexts:        model.SpeculativeContextCount(cfg),
	}

	if cfg.PtrSpeech != nil {
		vramCfg.Speech = &vram.SpeechConfig{MaxFrames: int64(cfg.SpeechMaxFrames())}
	}

	result, source, err := predictResult(req.ModelID, cfg, vramCfg)
	if err != nil {
		return resman.PlanRequest{}, fmt.Errorf("plan: modelID[%s]: %w", req.ModelID, err)
	}

	if !cfg.DecisionProtocol.IsZero() && source == "calculate-vram" {
		input := result.Input
		input.NBatch, input.NUBatch, input.Slots, input.OutputRows = vramCfg.NBatch, vramCfg.NUBatch, nseq, 0
		input.ApplyDecisionBatch(modelprofile.DecisionContractFor(cfg.DecisionProtocol.String()).Execution)
		result = vram.Calculate(input)
	}

	if result.Input.ComputeKind != modelprofile.ComputeGeneric && cfg.DrafterFile != "" && model.SpeculativeContextCount(cfg) > 1 {
		// A supported companion is sized independently, not as another
		// target-shaped compute arena.
		input := result.Input
		input.ComputeContexts = 1
		result = vram.Calculate(input)
	}
	placementPlan := func(cfg model.Config) (resman.PlanRequest, error) {
		plan := resman.PlanRequest{Key: req.Key}
		l.addResult(&plan, result, cfg.NGpuLayers() != -1, cfg.Devices, cfg.TensorSplit, cfg.MainGPU())
		if err := l.additionalMemory(&plan, cfg, vramCfg, result); err != nil {
			return resman.PlanRequest{}, fmt.Errorf("plan: additional memory: %w", err)
		}
		return plan, nil
	}
	planReq, err := placementPlan(cfg)
	if err != nil {
		return resman.PlanRequest{}, err
	}
	if auto, ok := req.Prepared.(*automaticPlacement); ok && errors.Is(l.resman.VRAMFeasible(planReq), resman.ErrNoCapacity) {
		candidate := auto.byBudget(l.resman.Usage().Devices)
		fallback, err := placementPlan(candidate)
		if err != nil {
			return resman.PlanRequest{}, err
		}
		if l.resman.VRAMFeasible(fallback) == nil {
			cfg, planReq = candidate, fallback
			auto.cfg = candidate
		}
	}

	memoryTopology := "cpu-only"
	switch {
	case l.resman.UnifiedMemory():
		memoryTopology = "unified"
	case l.resman.HasGPUs():
		memoryTopology = "discrete"
	}

	gpuLayerPlacement := "partial"
	switch vramCfg.GPULayers {
	case -1:
		gpuLayerPlacement = "cpu-only"
	case 0:
		gpuLayerPlacement = "all"
	}

	expertLayerPlacement := "not-applicable"
	if result.MoE != nil && result.MoE.IsMoE {
		expertLayerPlacement = "partial"
		switch vramCfg.ExpertLayersOnGPU {
		case 0:
			expertLayerPlacement = "cpu-only"
		case model.ExpertsAllOnGPU:
			expertLayerPlacement = "all"
		}
	}

	l.log(ctx, "plan-request",
		"key", req.Key,
		"model-id", req.ModelID,
		"source", source,
		"memory-topology", memoryTopology,
		"predicted-total", HumanBytes(planReq.VRAMBytes+planReq.RAMBytes),
		"predicted-vram", HumanBytes(result.TotalVRAM),
		"predicted-system", HumanBytes(result.TotalSystemRAMEst),
		"lazy-table", HumanBytes(result.LazyTableBytes),
		"lazy-resident", HumanBytes(result.LazyResidentBytes),
		"context-window", ctxWin,
		"slots", nseq,
		"bytes-per-element", bpe,
		"expert-layer-placement", expertLayerPlacement,
		"experts-on-gpu-config", vramCfg.ExpertLayersOnGPU,
		"gpu-layer-placement", gpuLayerPlacement,
		"gpu-layers-config", vramCfg.GPULayers,
		"kv-cache-on-cpu", vramCfg.KVCacheOnCPU,
		"swa-full", vramCfg.SWAFull,
		"reserved-vram", HumanBytes(planReq.VRAMBytes),
		"reserved-ram", HumanBytes(planReq.RAMBytes),
		"devices", planReq.Devices,
		"device-bytes", planReq.DeviceBytes,
		"tensor-split", cfg.TensorSplit,
	)

	return planReq, nil
}

func (l *Llama) additionalMemory(plan *resman.PlanRequest, cfg model.Config, targetCfg vram.Config, target vram.Result) error {
	// Only the target uses disk-backed KV, never a projector or drafter.
	targetCfg.KVCacheOffload = false
	cfg.PtrKVCacheOffload = nil

	addFile := func(path string, onCPU bool, names []string, split []float32, main int) error {
		if path == "" {
			return nil
		}
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("stat %s: %w", path, err)
		}
		result := vram.Result{
			Input:     vram.Input{ModelSizeBytes: info.Size()},
			TotalVRAM: info.Size(), ModelWeightsGPU: info.Size(),
		}
		switch {
		case path == cfg.ProjFile:
			data, err := gguf.ReadHeaderBytes(path)
			if err != nil {
				return fmt.Errorf("read projector %s: %w", path, err)
			}
			// Preserve file-size accounting for opaque companion files.
			if !gguf.IsValidHeaderBytes(data) {
				break
			}
			// Projector placement is independent of backbone offloading.
			fileCfg := targetCfg
			fileCfg.GPULayers = 0
			if onCPU {
				fileCfg.GPULayers = -1
			}
			result, err = vram.ProjectorFromBytes(data, info.Size(), fileCfg)
			if err != nil {
				return fmt.Errorf("projector %s: %w", path, err)
			}

		case target.Input.ComputeKind != modelprofile.ComputeGeneric:
			fileCfg := targetCfg
			placementCfg := cfg
			placementCfg.Devices = names
			fileCfg.WeightLoading = placementCfg.VRAMWeightLoading(devices.List(devices.WithIncludeMemory(false)))

			if onCPU {
				fileCfg.GPULayers = -1
			}

			fileCfg.ComputeContexts = 1
			fileCfg.RecurrentStateCopies = 1
			fileCfg.EmbeddedMTPStateCopies = 1
			fileCfg.MoECacheSize = 0
			fileCfg.MoECacheHostSize = 0
			fileCfg.MTPContext = target.Input.ComputeKind == modelprofile.ComputeIndexed ||
				target.Input.ComputeKind == modelprofile.ComputeQwen35 || target.Input.ComputeKind == modelprofile.ComputeNemoChonk

			result, err = vram.FromFiles([]string{path}, fileCfg)
			if err != nil {
				return fmt.Errorf("companion %s: %w", path, err)
			}
		}

		l.addResult(plan, result, !onCPU, names, split, main)
		return nil
	}

	// Unified-memory accounting omits GPU buckets, not GPU execution.
	projOnCPU := (!l.resman.HasGPUs() && !l.resman.UnifiedMemory()) || (cfg.PtrProjOnCPU != nil && *cfg.PtrProjOnCPU)
	if err := addFile(cfg.ProjFile, projOnCPU, []string{cfg.ProjDevice}, nil, 0); err != nil {
		return err
	}

	if model.SpeculativeContextCount(cfg) > 1 {
		drafterOnCPU := !l.resman.HasGPUs() || cfg.NGpuLayers() == -1
		if err := addFile(cfg.DrafterFile, drafterOnCPU, cfg.Devices, cfg.TensorSplit, cfg.MainGPU()); err != nil {
			return err
		}
	}

	companion, err := model.CompanionMemory(cfg, targetCfg)
	if err != nil {
		return fmt.Errorf("companion memory: %w", err)
	}
	l.addResult(plan, companion, cfg.NGpuLayers() != -1, cfg.Devices, cfg.TensorSplit, cfg.MainGPU())

	if cfg.PtrDraftModel == nil || !cfg.PtrDraftModel.IsSeparate() || cfg.SpeculationMode() == model.SpeculationDisabled {
		return nil
	}

	// The classic context starts from llama.cpp defaults (F16, layer-local
	// KV). Only copy the target settings shared by the draft context builder.
	draftCfg := vram.Config{
		ComputeBackend: targetCfg.ComputeBackend,
		ContextWindow:  targetCfg.ContextWindow,
		NBatch:         targetCfg.NBatch, NUBatch: targetCfg.NUBatch,
		KVUnified: targetCfg.KVUnified, VTransposed: targetCfg.VTransposed,
		TypeK: model.GGMLTypeF16.ToVRAMType(), TypeV: model.GGMLTypeF16.ToVRAMType(),
		BytesPerElement:   2,
		ExpertLayersOnGPU: model.ExpertsAllOnGPU, // Experts follow draft layer placement.
	}
	draftPlacementCfg := cfg
	draftPlacementCfg.Devices = cfg.PtrDraftModel.Devices
	draftPlacementCfg.PtrSplitMode = nil // Separate drafts use native layer splitting.
	draftCfg.WeightLoading = draftPlacementCfg.VRAMWeightLoading(devices.List(devices.WithIncludeMemory(false)))
	draftCfg.Slots = 1
	draftCfg.GPULayers = int64(cfg.PtrDraftModel.NGpuLayers())
	draftCfg.RecurrentStateCopies = 1
	draftCfg.EmbeddedMTPStateCopies = 1
	draftCfg.ComputeContexts = 1
	draft, err := vram.FromFiles(cfg.PtrDraftModel.ModelFiles, draftCfg)
	if err != nil {
		return fmt.Errorf("draft: %w", err)
	}

	draftPlacement := cfg.PtrDraftModel
	l.addResult(plan, draft, draftPlacement.NGpuLayers() != -1, draftPlacement.Devices, draftPlacement.TensorSplit, draftPlacement.MainGPU())

	return nil
}

// Load implements loader.Loader.Load for the llama backend.
func (l *Llama) Load(ctx context.Context, req loader.LoadRequest) (*kronk.Kronk, error) {
	cfg, err := l.configForRequest(ctx, &req)
	if err != nil {
		return nil, fmt.Errorf("load: %w", err)
	}

	if l.insecureLogging {
		cfg.PtrInsecureLogging = new(true)
	}

	cfg.Log = l.log
	status := "disabled"
	if cfg.AutoTune {
		status = "deferred-to-sdk"
		if cfg.AutoTuned {
			status = "pre-applied"
		}
	}
	l.log(ctx, "AUTO-TUNE",
		"status", status,
		"enabled", cfg.AutoTune,
		"pre_applied", cfg.AutoTuned,
		"model_id", req.ModelID,
		"context_window", cfg.ContextWindow(),
		"nseq_max", cfg.NSeqMax(),
		"cache_type_k", cfg.CacheTypeK,
		"cache_type_v", cfg.CacheTypeV,
		"flash_attention", cfg.FlashAttention(),
		"split_mode", splitModeName(cfg.PtrSplitMode),
		"ngpu_layers", nGpuLayersName(cfg.PtrNGpuLayers),
	)

	krn, err := kronk.NewWithContext(ctx, model.WithConfig(cfg))
	if err != nil {
		return nil, fmt.Errorf("load: unable to create inference model: %w", err)
	}
	effective := krn.ModelConfig()
	l.log(ctx, "AUTO-TUNE",
		"status", "effective",
		"enabled", effective.AutoTune,
		"applied", effective.AutoTuned,
		"model_id", req.ModelID,
		"context_window", effective.ContextWindow(),
		"nseq_max", effective.NSeqMax(),
		"prefill_batch_size", effective.PrefillBatchSize(),
		"physical_batch_size", effective.PhysicalBatchSize(),
		"effective_nbatch", effective.EffectiveNBatch(),
		"effective_nubatch", effective.EffectiveNUBatch(),
		"cache_type_k", effective.CacheTypeK,
		"cache_type_v", effective.CacheTypeV,
		"flash_attention", effective.FlashAttention(),
		"split_mode", splitModeName(effective.PtrSplitMode),
		"ngpu_layers", nGpuLayersName(effective.PtrNGpuLayers),
	)

	totalEntries := len(krn.SystemInfo())*2 + (5 * 2)
	info := make([]any, 0, totalEntries)
	for k, v := range krn.SystemInfo() {
		info = append(info, k)
		info = append(info, v)
	}

	info = append(info, "status")
	info = append(info, "load new model")
	info = append(info, "model-name")
	info = append(info, req.ModelID)
	info = append(info, "contextWindow")
	info = append(info, krn.ModelConfig().ContextWindow())
	info = append(info, "isEmbedModel")
	info = append(info, krn.ModelInfo().IsEmbedModel)
	info = append(info, "isRerankModel")
	info = append(info, krn.ModelInfo().IsRerankModel)

	l.log(ctx, "load", info...)

	return krn, nil
}

// Validate checks live backend headroom after every native context has been
// created but before the pool publishes the handle. CUDA and HIP report
// runtime device memory. Metal remains advisory because GGML reports
// recommendedMaxWorkingSetSize rather than physical unified-memory capacity.
// Vulkan also remains advisory because drivers without VK_EXT_memory_budget
// report the whole heap as free.
func (l *Llama) Validate(ctx context.Context, req loader.LoadRequest, _ *kronk.Kronk) error {
	cfg, err := l.configForRequest(ctx, &req)
	if err != nil {
		return fmt.Errorf("validate: %w", err)
	}

	checks := backendMemoryChecks(cfg, devices.List(), l.resman.GPURequiredFree)
	for _, check := range checks {
		status := "ok"
		if !check.enforced {
			status = "advisory"
		}
		if check.exhausted {
			status = "insufficient"
		}
		l.log(ctx, "backend-memory",
			"status", status,
			"model-id", req.ModelID,
			"device", check.name,
			"backend", check.backend,
			"free", backendMemoryBytes(check.displayFree()),
			"total", backendMemoryBytes(check.total),
			"required-free", backendMemoryBytes(check.requiredFree),
			"report-wrapped", check.wrapped,
			"context-window", cfg.ContextWindow(),
			"slots", cfg.NSeqMax(),
		)
		if check.enforced && check.exhausted {
			return fmt.Errorf("validate: model[%s] does not fit backend memory budget: device[%s] backend[%s] free[%s] total[%s] required-free[%s] report-wrapped[%t] context-window[%d] slots[%d]: reduce nseq-max, context-window, or cache precision: %w",
				req.ModelID, check.name, check.backend,
				backendMemoryBytes(check.displayFree()), backendMemoryBytes(check.total), backendMemoryBytes(check.requiredFree), check.wrapped,
				cfg.ContextWindow(), cfg.NSeqMax(), resman.ErrNoCapacity)
		}
	}

	return nil
}

type backendMemoryCheck struct {
	name         string
	backend      string
	free         uint64
	total        uint64
	requiredFree uint64
	enforced     bool
	exhausted    bool
	wrapped      bool
}

func (check backendMemoryCheck) displayFree() uint64 {
	if check.wrapped {
		return 0
	}
	return check.free
}

func backendMemoryBytes(value uint64) string {
	return HumanBytes(int64(min(value, uint64(math.MaxInt64))))
}

func backendMemoryChecks(cfg model.Config, snapshot devices.Devices, requiredFree func(devices.DeviceInfo) uint64) []backendMemoryCheck {
	if !configUsesGPU(cfg) {
		return nil
	}

	selected := selectedBackendDevices(cfg, snapshot.Devices)
	checks := make([]backendMemoryCheck, 0, len(selected))
	for _, device := range selected {
		if check, ok := backendMemoryCheckForDevice(device, requiredFree(device)); ok {
			checks = append(checks, check)
		}
	}

	return checks
}

func backendMemoryCheckForDevice(device devices.DeviceInfo, requiredFree uint64) (backendMemoryCheck, bool) {
	if device.TotalBytes == 0 && device.FreeBytes == 0 {
		return backendMemoryCheck{}, false
	}

	enforced := false
	switch device.Type {
	case "gpu_cuda", "gpu_rocm":
		enforced = true
	case "gpu_metal", "gpu_vulkan":
		// Only advisory: Metal reports a working-set recommendation and
		// Vulkan may not have a live memory-budget extension.
	default:
		return backendMemoryCheck{}, false
	}

	return backendMemoryCheck{
		name:         device.Name,
		backend:      device.Backend,
		free:         device.FreeBytes,
		total:        device.TotalBytes,
		requiredFree: requiredFree,
		enforced:     enforced,
		exhausted:    device.FreeBytes > device.TotalBytes || device.FreeBytes < requiredFree,
		wrapped:      device.FreeBytes > device.TotalBytes,
	}, true
}

func configUsesGPU(cfg model.Config) bool {
	if cfg.NGpuLayers() != -1 {
		return true
	}
	if cfg.ProjFile != "" && (cfg.PtrProjOnCPU == nil || !*cfg.PtrProjOnCPU) {
		return true
	}
	return cfg.PtrDraftModel != nil && cfg.PtrDraftModel.IsSeparate() && cfg.PtrDraftModel.NGpuLayers() != -1
}

func selectedBackendDevices(cfg model.Config, available []devices.DeviceInfo) []devices.DeviceInfo {
	gpus := slices.DeleteFunc(slices.Clone(available), func(device devices.DeviceInfo) bool {
		return !strings.HasPrefix(device.Type, "gpu_")
	})

	names := append([]string(nil), cfg.Devices...)
	if cfg.NGpuLayers() != -1 && len(gpuDevices(cfg.Devices)) == 0 {
		if cfg.PtrSplitMode == nil || *cfg.PtrSplitMode != model.SplitModeNone {
			return gpus
		}
		if mainGPU := cfg.MainGPU(); mainGPU >= 0 && mainGPU < len(gpus) {
			names = append(names, gpus[mainGPU].Name)
		}
	}

	if cfg.PtrDraftModel != nil && cfg.PtrDraftModel.IsSeparate() {
		if cfg.PtrDraftModel.NGpuLayers() != -1 && len(gpuDevices(cfg.PtrDraftModel.Devices)) == 0 {
			return gpus
		}
		names = append(names, cfg.PtrDraftModel.Devices...)
	}
	if cfg.ProjDevice != "" {
		names = append(names, cfg.ProjDevice)
	} else if cfg.ProjFile != "" && (cfg.PtrProjOnCPU == nil || !*cfg.PtrProjOnCPU) {
		return gpus
	}

	if len(names) > 0 {
		return slices.DeleteFunc(slices.Clone(available), func(device devices.DeviceInfo) bool {
			return !slices.Contains(names, device.Name)
		})
	}

	if cfg.PtrSplitMode != nil && *cfg.PtrSplitMode == model.SplitModeNone {
		if mainGPU := cfg.MainGPU(); mainGPU >= 0 && mainGPU < len(gpus) {
			return gpus[mainGPU : mainGPU+1]
		}
	}

	return gpus
}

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

// Display implements loader.Loader.Display for the llama backend.
//
// It returns the KV cache and total VRAM values to surface in
// BUI/observability output for a loaded model. The SDK calculated and stored
// these values while loading the model, so status queries do not need to read
// and parse the GGUF header again.
func (l *Llama) Display(krn *kronk.Kronk, _ string) loader.Display {
	cfg := krn.ModelConfig()
	mi := krn.ModelInfo()

	return loader.Display{
		KVCache:   mi.SlotMemory,
		VRAMTotal: mi.VRAMTotal,
		Slots:     max(int(cfg.NSeqMax()), 1),
	}
}

func plannedBatchSizes(modelID string, cfg model.Config) (int, int) {
	if cfg.EffectiveNBatch() > 0 {
		return cfg.EffectiveNBatch(), cfg.EffectiveNUBatch()
	}
	// A renamed evaluation model may not have a purpose hint in its path.
	// Preserve the normal file-size fallback if metadata isn't available.
	var profile modelprofile.Profile
	if len(cfg.ModelFiles) > 0 && cfg.DecisionProtocol.IsZero() {
		data, err := gguf.ReadHeaderBytes(cfg.ModelFiles[0])
		if err == nil {
			if md, err := gguf.ParseMetadata(data); err == nil {
				profile = arch.ResolveForModel(md, modelID)
			}
		}
	}
	switch {
	case !cfg.DecisionProtocol.IsZero(), profile.Decision.Type != "":
		return cfg.BatchBaseSize(), cfg.BatchBaseSize()
	case profile.Purpose == modelprofile.PurposeEmbedding, profile.Purpose == modelprofile.PurposeRerank:
		prefill := cfg.PrefillBatchSize()
		if prefill <= 0 {
			prefill = model.DefaultPrefillBatchSize
		}
		return prefill, prefill
	}
	embedded := model.RecurrentStateCopies(cfg, true)
	if embedded > 1 || model.SpeculativeContextCount(cfg) > 1 {
		return cfg.GenerationBatchSizes(0, true)
	}
	return cfg.GenerationBatchSizes(int(model.RecurrentStateCopies(cfg, false)), false)
}

// =============================================================================

// resolveConfig tunes custom configs inside the shared load, before placement.
// The catalog resolver handles tuning for ordinary requests.
func (l *Llama) resolveConfig(ctx context.Context, req loader.LoadRequest) (model.Config, error) {
	if req.Custom != nil {
		cfg, ok := req.Custom.(model.Config)
		if !ok {
			return model.Config{}, fmt.Errorf("resolve-config: custom config is %T, want model.Config", req.Custom)
		}
		if cfg.BasePath == "" && cfg.KVCacheOffload().Enabled && l.models != nil {
			cfg.BasePath = l.models.BasePath()
		}
		if cfg.AutoTune && !cfg.AutoTuned {
			budget := l.autoTuneBudgetFor(cfg)
			return kronk.ResolveAutoTuneConfig(ctx, cfg, &budget)
		}

		// Preserve the existing planning/load error path when metadata cannot
		// be read; only positively classified speech changes configuration here.
		info, err := models.ModelInfoFromPath(req.ModelID, cfg.ModelFiles, cfg.ProjFile, cfg.DrafterFile)
		if err == nil && info.IsSpeechModel {
			return model.ResolveSpeechConfig(cfg)
		}
		return cfg, nil
	}

	cfg, err := l.models.KronkResolvedConfigWithBudget(req.ModelID, l.modelConfig, l.autoTuneBudget(req.ModelID))
	if err != nil {
		return model.Config{}, fmt.Errorf("resolve-config: unable to retrieve model config: %w", err)
	}
	cfg.ResponseModelID = req.ModelID

	return cfg, nil
}

func (l *Llama) configForRequest(ctx context.Context, req *loader.LoadRequest) (model.Config, error) {
	if req.Prepared == nil {
		prepared, err := l.Prepare(ctx, *req)
		if err != nil {
			return model.Config{}, err
		}
		req.Prepared = prepared
	}
	switch cfg := req.Prepared.(type) {
	case model.Config:
		return cfg, nil
	case *automaticPlacement:
		return cfg.cfg, nil
	default:
		return model.Config{}, fmt.Errorf("prepared config is %T, want model.Config", req.Prepared)
	}
}

func (l *Llama) autoTuneBudget(modelID string) models.AutoTuneBudget {
	return l.autoTuneBudgetFor(l.modelConfig[modelID].ToKronkConfig())
}

func (l *Llama) autoTuneBudgetFor(cfg model.Config) models.AutoTuneBudget {
	usage := l.resman.Usage()
	budget := models.AutoTuneBudget{
		Devices: l.startupDevices,

		SystemRAMBytes: min(
			int64(float64(l.startupDevices.SystemRAMBytes)*models.AutoTuneBudgetPercent/100),
			usage.RAMBudget,
		)}

	selected := gpuDevices(cfg.Devices)
	devicesInUse := usage.Devices
	if len(selected) > 0 {
		devicesInUse = make([]resman.DeviceUsage, 0, len(selected))
		for _, name := range selected {
			idx := slices.IndexFunc(usage.Devices, func(device resman.DeviceUsage) bool {
				return device.Name == name
			})
			if idx >= 0 {
				devicesInUse = append(devicesInUse, usage.Devices[idx])
			}
		}
	}

	// On dedicated GPUs, apply the tuning margin only when the pool budget
	// is implicit and AutoTune chooses the window or slot count.
	autoSize := cfg.ContextWindow() <= 0 || cfg.NSeqMax() <= 0
	useMargin := autoSize && !l.resman.HasExplicitBudget()
	availableDevices := make([]resman.DeviceUsage, 0, len(devicesInUse))
	deviceBudgets := make([]int64, 0, len(devicesInUse))
	for _, device := range devicesInUse {
		startup := slices.IndexFunc(l.startupDevices.Devices, func(candidate devices.DeviceInfo) bool {
			return candidate.Name == device.Name
		})
		if startup < 0 {
			continue
		}

		gpu := l.startupDevices.Devices[startup]
		startupBudget := int64(gpu.FreeBytes)
		if useMargin || gpu.UsesUnifiedMemory() {
			startupBudget = int64(float64(gpu.FreeBytes) * models.AutoTuneBudgetPercent / 100)
		}
		availableDevices = append(availableDevices, device)
		deviceBudgets = append(deviceBudgets, min(startupBudget, device.BudgetBytes))
	}

	budget.GPUBytes = autoTuneGPUCapacity(cfg, availableDevices, deviceBudgets)

	return budget
}

func autoTuneGPUCapacity(cfg model.Config, devs []resman.DeviceUsage, budgets []int64) int64 {
	if len(budgets) == 0 {
		return 0
	}

	if cfg.PtrSplitMode != nil && *cfg.PtrSplitMode == model.SplitModeNone {
		main := cfg.MainGPU()
		if main < 0 || main >= len(budgets) {
			return 0
		}
		return budgets[main]
	}
	if len(budgets) == 1 {
		return budgets[0]
	}

	weights := make([]float64, len(budgets))
	var weightTotal float64
	if len(cfg.TensorSplit) == len(budgets) {
		for i, split := range cfg.TensorSplit {
			weights[i] = float64(split)
			weightTotal += weights[i]
		}
	}
	if weightTotal <= 0 {
		for i, device := range devs {
			weights[i] = float64(device.TotalBytes)
			weightTotal += weights[i]
		}
	}

	capacity := int64(math.MaxInt64)
	for i, weight := range weights {
		if weight <= 0 {
			continue
		}

		deviceCapacity := int64(float64(budgets[i]) * weightTotal / weight)
		capacity = min(capacity, deviceCapacity)
	}
	if capacity == math.MaxInt64 {
		return 0
	}
	return capacity
}

// predictResult returns the full VRAM calculator result for a given
// model along with a source label identifying which estimator produced
// it.
//
// "calculate-vram" is the preferred path: it understands KV cache,
// compute buffer, and MoE expert placement for standard transformer
// architectures.
//
// "file-size" is the fallback used when the model's metadata is
// missing the keys that the calculator needs (e.g. BERT-based
// rerankers and embedders). The raw on-disk size is returned in
// TotalVRAM so the caller's bucket-mapping logic still gates
// concurrent loads, even though the breakdown is unavailable.
func predictResult(modelID string, target model.Config, cfg vram.Config) (vram.Result, string, error) {
	// A custom workload can use different files than its catalog ID.
	v, estimateErr := vram.FromFiles(target.ModelFiles, cfg)
	if estimateErr == nil {
		if cfg.Speech != nil && v.Input.Speech == nil {
			return vram.Result{}, "", fmt.Errorf("predict-result: resolved speech runtime has no supported allocation family")
		}
		return v, "calculate-vram", nil
	}

	if cfg.Speech != nil {
		return vram.Result{}, "", fmt.Errorf("predict-result: speech memory: %w", estimateErr)
	}

	info, err := models.ModelInfoFromPath(modelID, target.ModelFiles, target.ProjFile, target.DrafterFile)
	if err != nil {
		return vram.Result{}, "", fmt.Errorf("predict-result: model-information: %w", err)
	}

	if info.IsSpeechModel {
		return vram.Result{}, "", fmt.Errorf("predict-result: speech memory: %w", estimateErr)
	}

	return vram.Result{
		Input:           vram.Input{ModelSizeBytes: int64(info.Size)},
		TotalVRAM:       int64(info.Size),
		ModelWeightsGPU: int64(info.Size),
	}, "file-size", nil
}

// bytesPerElement returns the per-element width to use for KV-cache
// budgeting given the K and V cache types. When either type is unset
// (GGMLTypeAuto) F16 is assumed, mirroring llama.cpp's default. The
// max of K and V is used so a budget never undercounts the heavier
// half.
func bytesPerElement(k, v model.GGMLType) int64 {
	return int64(gguf.MaxBytesPerElement(k.ToVRAMType(), v.ToVRAMType()))
}

// gpuDevices filters out a "CPU" entry that some configs leave
// alongside real GPU device names. resman only tracks GPUs so we drop
// CPU here.
func gpuDevices(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, d := range in {
		if strings.EqualFold(d, "CPU") {
			continue
		}
		out = append(out, d)
	}
	return out
}
