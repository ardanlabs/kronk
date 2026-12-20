package model

import (
	"context"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Sample once before publishing the model. Native handles never escape to
// asynchronous metrics collectors, and no query runs in the decode loop.
func (m *Model) recordNativeMemory(ctx context.Context, estimate *vram.Result) {
	args := []any{"model_id", m.modelInfo.ID, "tensor_bytes", m.modelInfo.Size}
	if available, ok := getMemoryAvailable(); ok && available != 0 {
		args = append(args, "available_ram_bytes", available)
	}
	if lazy, ok := modelLazySize(m.model); ok {
		args = append(args, "lazy_bytes", lazy)
	}
	if estimate != nil {
		args = append(args, "estimated_vram_bytes", estimate.TotalVRAM, "estimated_slot_bytes", estimate.SlotMemory,
			"estimated_lazy_table_bytes", estimate.LazyTableBytes, "estimated_lazy_resident_bytes", estimate.LazyResidentBytes,
			"estimated_moe_cache_bytes", estimate.MoECacheBytes)
	}
	m.log(ctx, "model-memory", args...)

	if m.pool != nil {
		for i, lctx := range m.pool.contexts {
			m.recordContextMemory(ctx, fmt.Sprintf("pool-%d", i), lctx, i > 0)
		}
		return
	}
	m.recordContextMemory(ctx, "target", m.lctx, false)
	if m.draft != nil {
		draft := m.draft.core().lctx
		m.recordContextMemory(ctx, "draft", draft, llama.GetModel(draft) == m.model)
	}
}

func (m *Model) recordContextMemory(ctx context.Context, role string, lctx llama.Context, sharedModel bool) {
	if lctx == 0 {
		return
	}
	mdl := llama.GetModel(lctx)
	devices, known := modelDevices(mdl)
	args := []any{"model_id", m.modelInfo.ID, "context", role, "shared_model", sharedModel,
		"paired", llama.GetCtxOther(lctx) != 0}
	if known {
		args = append(args, "device_count", len(devices))
	}
	if shareable, ok := getComputeShareable(lctx); ok {
		args = append(args, "compute_shareable", shareable)
	}
	if rows, ok := usesKVRows(lctx); ok {
		args = append(args, "uses_kv_rows", rows)
	}
	if mdl != m.model {
		args = append(args, "tensor_bytes", llama.ModelSize(mdl))
		if lazy, ok := modelLazySize(mdl); ok {
			args = append(args, "lazy_bytes", lazy)
		}
	}
	m.log(ctx, "context-memory", args...)
	for _, dev := range devices {
		deviceArgs := []any{"model_id", m.modelInfo.ID, "context", role, "device", llama.GGMLBackendDeviceName(dev)}
		if tokens, ok := modelMoeCacheBorrowNTokens(mdl, dev); ok {
			deviceArgs = append(deviceArgs, "moe_borrow_max_tokens", tokens)
		}
		if size, ok := getMoeCacheBorrowSize(lctx, dev); ok {
			deviceArgs = append(deviceArgs, "moe_borrow_bytes", size)
		}
		m.log(ctx, "device-memory", deviceArgs...)
	}
}
