package model

import (
	"context"
	"os"
	"testing"
)

func TestNativeMemoryAtLoad(t *testing.T) {
	if testing.Short() || os.Getenv("KRONK_TEST_LIB_PATH") == "" {
		t.Skip("set KRONK_TEST_LIB_PATH to exercise load-time memory diagnostics")
	}
	loadYzmaBindings(t)
	file := installedTestModel(t, "KRONK_TEST_MODEL", "Qwen3-0.6B-Q8_0.gguf")
	var summary, target map[string]any
	var devices int32
	log := func(_ context.Context, msg string, args ...any) {
		switch msg {
		case "model-memory", "context-memory", "device-memory":
		default:
			return
		}
		t.Log(msg, args)
		fields := make(map[string]any)
		for i := 0; i < len(args); i += 2 {
			fields[args[i].(string)] = args[i+1]
		}
		switch msg {
		case "model-memory":
			summary = fields
		case "context-memory":
			target = fields
		case "device-memory":
			devices++
			if fields["moe_borrow_max_tokens"] == nil || fields["moe_borrow_bytes"] == nil {
				t.Errorf("missing device observations: %v", fields)
			}
		}
	}
	m, err := NewModel(t.Context(), NewConfig(WithModelFiles([]string{file}), WithLog(log),
		WithContextWindow(512), WithPrefillBatchSize(128), WithNSeqMax(1), WithSpeculationMode(SpeculationDisabled)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.Unload(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	if summary["tensor_bytes"] != m.modelInfo.Size || summary["estimated_slot_bytes"] != m.modelInfo.SlotMemory || summary["lazy_bytes"] == nil {
		t.Fatalf("missing model observations: %v", summary)
	}
	if got := summary["moe_cache_host_experts_bytes"]; !m.modelInfo.profile.MoE.IsMoE && got != uint64(0) {
		t.Errorf("dense model eligible expert bytes: got %v, want 0", got)
	}
	blocks := m.modelInfo.profile.Dimensions.BlockCount
	if got := summary["placement_layers"]; got != uint32(blocks) {
		t.Errorf("placement layers: got %v, want %d", got, blocks)
	}
	if got := summary["estimated_block_count"]; got != blocks {
		t.Errorf("estimated block count: got %v, want %d", got, blocks)
	}
	if target["context"] != "target" || target["paired"] != false || target["compute_shareable"] == nil || target["uses_kv_rows"] == nil || target["device_count"] == nil {
		t.Fatalf("missing context observations: %v", target)
	}
	if target["device_count"] != devices {
		t.Errorf("device observations: got %d, want %v", devices, target["device_count"])
	}
}
