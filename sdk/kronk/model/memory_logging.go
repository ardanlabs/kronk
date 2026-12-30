package model

import (
	"context"

	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Sample once before publishing the model. Native handles never escape to
// asynchronous metrics collectors, and no query runs in the decode loop.
func (m *Model) recordNativeMemory(ctx context.Context, estimate *vram.Result) {
	args := []any{"model_id", m.modelInfo.ID, "tensor_bytes", m.modelInfo.Size}
	if available, err := llama.GetMemoryAvailable(); err == nil && available != 0 {
		args = append(args, "available_ram_bytes", available)
	}
	args = appendWeightObservations(args, m.model)
	if estimate != nil {
		args = append(args, "estimated_block_count", estimate.Input.BlockCount,
			"estimated_vram_bytes", estimate.TotalVRAM, "estimated_slot_bytes", estimate.SlotMemory,
			"estimated_lazy_table_bytes", estimate.LazyTableBytes, "estimated_lazy_resident_bytes", estimate.LazyResidentBytes,
			"estimated_moe_cache_bytes", estimate.MoECacheBytes, "estimated_moe_cache_host_bytes", estimate.MoECacheHostBytes)
	}
	m.log(ctx, "model-memory", args...)

	m.recordContextMemory(ctx, "target", m.lctx, false)
	if m.draft != nil {
		draft := m.draft.core().lctx
		m.recordContextMemory(ctx, "draft", draft, llama.GetModel(draft) == m.model)
	}
}

func appendWeightObservations(args []any, mdl llama.Model) []any {
	if lazy, err := llama.ModelLazySize(mdl); err == nil {
		args = append(args, "lazy_bytes", lazy)
	}
	if layers, err := llama.ModelNLayerOffload(mdl); err == nil {
		args = append(args, "placement_layers", layers)
	}
	if size, err := llama.ModelMoECacheHostExpertsSize(mdl); err == nil {
		args = append(args, "moe_cache_host_experts_bytes", size)
	}
	return args
}

func (m *Model) recordContextMemory(ctx context.Context, role string, lctx llama.Context, sharedModel bool) {
	if lctx == 0 {
		return
	}
	mdl := llama.GetModel(lctx)
	count, err := llama.ModelNDevices(mdl)
	args := []any{"model_id", m.modelInfo.ID, "context", role, "shared_model", sharedModel,
		"paired", llama.GetCtxOther(lctx) != 0}
	if err == nil {
		args = append(args, "device_count", count)
	}
	if shareable, err := llama.GetComputeShareable(lctx); err == nil {
		args = append(args, "compute_shareable", shareable)
	}
	if rows, err := llama.UsesKVRows(lctx); err == nil {
		args = append(args, "uses_kv_rows", rows)
	}
	if mdl != m.model {
		args = append(args, "tensor_bytes", llama.ModelSize(mdl))
		args = appendWeightObservations(args, mdl)
	}
	m.log(ctx, "context-memory", args...)
	for i := range count {
		dev, err := llama.ModelGetDevice(mdl, i)
		if err != nil || dev == 0 {
			continue
		}
		deviceArgs := []any{"model_id", m.modelInfo.ID, "context", role, "device", llama.GGMLBackendDeviceName(dev)}
		if tokens, err := llama.ModelMoECacheBorrowNTokens(mdl, dev); err == nil {
			deviceArgs = append(deviceArgs, "moe_borrow_max_tokens", tokens)
		}
		if size, err := llama.GetMoECacheBorrowSize(lctx, dev); err == nil {
			deviceArgs = append(deviceArgs, "moe_borrow_bytes", size)
		}
		m.log(ctx, "device-memory", deviceArgs...)
	}
}
