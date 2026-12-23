package pool

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
)

// placementError records the target settings involved in a failed check.
type placementError struct {
	cause                      error
	devices, split, main, mode bool
}

func (e *placementError) Error() string { return e.cause.Error() }
func (e *placementError) Unwrap() error { return e.cause }

// IsPlacementOverrideError reports whether an explicit target override was
// involved in a placement failure. Pass only overrides, without base defaults.
func IsPlacementOverrideError(err error, overrides model.Config) bool {
	e, ok := errors.AsType[*placementError](err)
	return ok && (e.devices && len(overrides.Devices) > 0 ||
		e.split && len(overrides.TensorSplit) > 0 ||
		e.main && overrides.PtrMainGPU != nil || e.mode && overrides.PtrSplitMode != nil)
}

// automaticPlacement belongs to one load. Only implicit splits may change
// between preparation and reservation; Load uses the final configuration.
type automaticPlacement struct {
	cfg           model.Config
	target, draft bool
}

func hasSplit(weights []float32) bool {
	return slices.ContainsFunc(weights, func(w float32) bool { return w > 0 })
}

// byBudget retries an impossible free-memory split with the capacity that
// could be available after eviction. The engine checks which reservations
// can actually be reclaimed before evicting anything.
func (p *automaticPlacement) byBudget(devs []resman.DeviceUsage) model.Config {
	budget := make(map[string]float32, len(devs))
	for _, dev := range devs {
		budget[dev.Name] = float32(dev.BudgetBytes)
	}
	weights := func(names []string) []float32 {
		split := make([]float32, len(names))
		for i, name := range names {
			split[i] = budget[name]
		}
		return split
	}
	cfg := p.cfg
	if p.target {
		cfg.TensorSplit = weights(cfg.Devices)
	}
	if p.draft {
		draft := *cfg.PtrDraftModel
		draft.TensorSplit = weights(draft.Devices)
		cfg.PtrDraftModel = &draft
	}
	return cfg
}

// preparePlacement resolves device order and initial split weights without
// mutating the caller's configuration.
func (l *Llama) preparePlacement(cfg model.Config) (model.Config, error) {
	if !l.resman.HasGPUs() || l.resman.UnifiedMemory() {
		return cfg, nil
	}
	available := l.startupDevices.Devices
	if devices.Ready() {
		available = devices.List().Devices
	}
	if len(available) == 0 {
		for _, device := range l.resman.Usage().Devices {
			available = append(available, devices.DeviceInfo{Name: device.Name, Type: device.Type, FreeBytes: uint64(max(device.BudgetBytes-device.UsedBytes, 0)), TotalBytes: uint64(device.TotalBytes)})
		}
	}
	gpus := slices.DeleteFunc(slices.Clone(available), func(device devices.DeviceInfo) bool {
		return !strings.HasPrefix(device.Type, "gpu_")
	})

	var err *placementError
	if cfg.NGpuLayers() != -1 {
		cfg.Devices, cfg.TensorSplit, err = resolvePlacement(gpus, cfg.Devices, cfg.TensorSplit)
		if err != nil {
			return cfg, err
		}
		main := cfg.MainGPU()
		single := cfg.PtrSplitMode != nil && *cfg.PtrSplitMode == model.SplitModeNone
		if main >= len(cfg.Devices) || main < 0 && !single {
			return cfg, &placementError{main: true, devices: main >= 0, mode: main < 0,
				cause: fmt.Errorf("placement: main GPU[%d] outside selected devices: %w", main, resman.ErrInvalidPlan)}
		}
		if single {
			if main < 0 {
				cfg.PtrNGpuLayers = new(-1)
			} else {
				cfg.Devices = []string{cfg.Devices[main]}
				cfg.TensorSplit = nil
				cfg.PtrMainGPU = new(0)
			}
		}
	}
	if cfg.PtrDraftModel != nil && cfg.PtrDraftModel.IsSeparate() && cfg.SpeculationMode() != model.SpeculationDisabled && cfg.PtrDraftModel.NGpuLayers() != -1 {
		draft := *cfg.PtrDraftModel
		draft.Devices, draft.TensorSplit, err = resolvePlacement(gpus, draft.Devices, draft.TensorSplit)
		if err != nil {
			return cfg, fmt.Errorf("draft: %w", err.cause)
		}
		if draft.MainGPU() < 0 || draft.MainGPU() >= len(draft.Devices) {
			return cfg, fmt.Errorf("placement: draft main GPU outside selected devices: %w", resman.ErrInvalidPlan)
		}
		cfg.PtrDraftModel = &draft
	}
	if cfg.ProjFile != "" && (cfg.PtrProjOnCPU == nil || !*cfg.PtrProjOnCPU) && cfg.ProjDevice == "" && len(gpus) > 0 {
		// mtmd's default projector uses the first registered GPU, not the
		// target model's selected device or main_gpu, with an IGPU fallback.
		index := max(slices.IndexFunc(gpus, func(device devices.DeviceInfo) bool { return device.HardwareType != "IGPU" }), 0)
		cfg.ProjDevice = gpus[index].Name
	}
	return cfg, nil
}

func resolvePlacement(available []devices.DeviceInfo, names []string, split []float32) ([]string, []float32, *placementError) {
	names = slices.Clone(names)
	if len(names) == 0 {
		// Native automatic placement prefers RPC devices, then local discrete
		// GPUs. Integrated GPUs are used only without local discrete GPUs.
		hasDiscrete := slices.ContainsFunc(available, func(device devices.DeviceInfo) bool {
			return device.HardwareType != "IGPU" && device.Backend != "RPC"
		})
		for _, device := range available {
			if device.Backend == "RPC" {
				names = append(names, device.Name)
			}
		}
		for _, device := range available {
			if device.Backend != "RPC" && (!hasDiscrete || device.HardwareType != "IGPU") {
				names = append(names, device.Name)
			}
		}
	}
	if len(split) > 0 && len(split) != len(names) {
		return nil, nil, &placementError{devices: true, split: true, cause: fmt.Errorf("placement: devices[%d] != tensor split[%d]: %w", len(names), len(split), resman.ErrInvalidPlan)}
	}
	var sum float32
	for _, weight := range split {
		if weight < 0 || math.IsNaN(float64(weight)) || math.IsInf(float64(weight), 0) {
			return nil, nil, &placementError{split: true, cause: fmt.Errorf("placement: invalid tensor split: %w", resman.ErrInvalidPlan)}
		}
		sum += weight
	}
	weights := slices.Clone(split)
	if sum == 0 {
		weights = make([]float32, len(names))
	}
	for i, name := range names {
		index := slices.IndexFunc(available, func(device devices.DeviceInfo) bool { return device.Name == name })
		if index < 0 {
			return nil, nil, &placementError{devices: true, cause: fmt.Errorf("placement: device[%s]: %w", name, resman.ErrUnknownDevice)}
		}
		if slices.Contains(names[:i], name) {
			return nil, nil, &placementError{devices: true, cause: fmt.Errorf("placement: duplicate device[%s]: %w", name, resman.ErrInvalidPlan)}
		}
		if sum == 0 {
			weights[i] = float32(available[index].FreeBytes)
		}
	}
	if sum == 0 {
		var free float32
		for _, weight := range weights {
			free += weight
		}
		if free == 0 {
			// A full resident cache may be evicted after planning. Freeze a
			// capacity-weighted split rather than rejecting before eviction.
			for i, name := range names {
				index := slices.IndexFunc(available, func(device devices.DeviceInfo) bool { return device.Name == name })
				weights[i] = float32(available[index].TotalBytes)
				free += weights[i]
			}
			if free == 0 {
				return nil, nil, &placementError{cause: fmt.Errorf("placement: no GPU capacity available: %w", resman.ErrNoGPUs)}
			}
		}
	}
	return names, weights, nil
}

// addResult maps the calculator's components to physical resource pools. Only
// the calculator derives per-device byte counts; resman receives named amounts.
func (l *Llama) addResult(plan *resman.PlanRequest, result vram.Result, gpu bool, names []string, split []float32, main int) {
	switch {
	case l.resman.UnifiedMemory():
		plan.RAMBytes += result.UnifiedFootprint()
	case !l.resman.HasGPUs() || !gpu:
		plan.RAMBytes += result.TotalVRAM + result.TotalSystemRAMEst
	default:
		plan.RAMBytes += result.TotalSystemRAMEst
		ratios := make([]float64, len(split))
		for i, weight := range split {
			ratios[i] = float64(weight)
		}
		for i, device := range result.CalculatePerDevice(int64(len(names)), ratios, names, main) {
			addDeviceBytes(plan, names[i], device.TotalBytes)
		}
	}
}

func addDeviceBytes(plan *resman.PlanRequest, name string, bytes int64) {
	index := slices.Index(plan.Devices, name)
	if index < 0 {
		plan.Devices = append(plan.Devices, name)
		plan.DeviceBytes = append(plan.DeviceBytes, bytes)
	} else {
		plan.DeviceBytes[index] += bytes
	}
	plan.VRAMBytes += bytes
}
