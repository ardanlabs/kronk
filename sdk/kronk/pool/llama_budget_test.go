package pool

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestAutoTuneBudgetUsesStartupAvailability(t *testing.T) {
	rm, err := resman.New(resman.Config{
		Snapshot: resman.Snapshot{
			Devices: []resman.Device{
				{Name: "CUDA0", Type: "gpu_cuda", TotalBytes: 1_000},
				{Name: "CUDA1", Type: "gpu_cuda", TotalBytes: 2_000},
			},
			RAMBytes: 1_000,
		},
		HeadroomBytes: 450, // Only CUDA0's pool budget is below startup free memory.
	})
	if err != nil {
		t.Fatalf("resman.New: %v", err)
	}

	startup := devices.Devices{
		Devices: []devices.DeviceInfo{
			{Name: "CUDA0", Type: "gpu_cuda", FreeBytes: 600, TotalBytes: 1_000},
			{Name: "CUDA1", Type: "gpu_cuda", FreeBytes: 1_000, TotalBytes: 2_000},
		},
		SystemRAMBytes: 800,
	}
	l := Llama{
		resman:         rm,
		startupDevices: startup,
		modelConfig: map[string]models.ModelConfig{
			"selected":     {Devices: []string{"CUDA0"}},
			"single":       {PtrSplitMode: new(model.SplitModeNone)},
			"second":       {PtrSplitMode: new(model.SplitModeNone), PtrMainGPU: new(1)},
			"reordered":    {PtrSplitMode: new(model.SplitModeNone), Devices: []string{"CUDA1", "CUDA0"}, PtrMainGPU: new(1)},
			"equal-split":  {TensorSplit: []float32{0.5, 0.5}},
			"device-split": {Devices: []string{"CUDA0", "CUDA1"}, TensorSplit: []float32{0.5, 0.5}},
			"fixed":        {Devices: []string{"CUDA0"}, PtrContextWindow: new(262144), PtrNSeqMax: new(6)},
			"fixed-second": {Devices: []string{"CUDA1"}, PtrContextWindow: new(262144), PtrNSeqMax: new(6)},
			"context-only": {Devices: []string{"CUDA0"}, PtrContextWindow: new(262144)},
			"slots-only":   {Devices: []string{"CUDA0"}, PtrNSeqMax: new(6)},
		},
	}

	tests := []struct {
		name         string
		modelID      string
		wantGPUBytes int64
	}{
		{name: "automatic split", modelID: "unselected", wantGPUBytes: 1_275},
		{name: "selected device", modelID: "selected", wantGPUBytes: 510},
		{name: "split disabled uses GPU zero", modelID: "single", wantGPUBytes: 510},
		{name: "explicit main GPU", modelID: "second", wantGPUBytes: 850},
		{name: "main GPU indexes selection", modelID: "reordered", wantGPUBytes: 510},
		{name: "automatic devices with equal split", modelID: "equal-split", wantGPUBytes: 1_020},
		{name: "selected devices with equal split", modelID: "device-split", wantGPUBytes: 1_020},
		{name: "fixed sizing respects pool budget", modelID: "fixed", wantGPUBytes: 550},
		{name: "fixed sizing respects startup free memory", modelID: "fixed-second", wantGPUBytes: 1_000},
		{name: "automatic slots keep margin", modelID: "context-only", wantGPUBytes: 510},
		{name: "automatic context keeps margin", modelID: "slots-only", wantGPUBytes: 510},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			budget := l.autoTuneBudget(tt.modelID)
			if budget.GPUBytes != tt.wantGPUBytes {
				t.Errorf("GPUBytes: got %d, want %d", budget.GPUBytes, tt.wantGPUBytes)
			}
			if budget.SystemRAMBytes != 680 {
				t.Errorf("SystemRAMBytes: got %d, want 680", budget.SystemRAMBytes)
			}
		})
	}

	empty := l.autoTuneBudget("unselected")
	if _, _, err := rm.Reserve(resman.PlanRequest{Key: "resident", Devices: []string{"CUDA0"}, VRAMBytes: 100, RAMBytes: 100}); err != nil {
		t.Fatalf("Reserve resident: %v", err)
	}
	resident := l.autoTuneBudget("unselected")
	if resident.GPUBytes != empty.GPUBytes || resident.SystemRAMBytes != empty.SystemRAMBytes {
		t.Errorf("resident budget: got gpu=%d ram=%d, want gpu=%d ram=%d", resident.GPUBytes, resident.SystemRAMBytes, empty.GPUBytes, empty.SystemRAMBytes)
	}
}

func TestAutoTuneExplicitBudget(t *testing.T) {
	startup := devices.Devices{Devices: []devices.DeviceInfo{
		{Name: "GPU0", Type: "gpu_cuda", FreeBytes: 950, TotalBytes: 1_000},
	}}
	for _, tt := range []struct {
		percent int
		want    int64
	}{
		{80, 800},
		{90, 900}, // Explicit 90 differs from the default even during automatic sizing.
		{100, 950},
	} {
		rm, err := resman.New(resman.Config{Snapshot: resman.FromDevices(startup), BudgetPercent: tt.percent, HeadroomBytes: -1})
		if err != nil {
			t.Fatal(err)
		}
		l := Llama{resman: rm, startupDevices: startup}
		if got := l.autoTuneBudget("unselected").GPUBytes; got != tt.want {
			t.Errorf("budget-percent %d: got %d, want %d", tt.percent, got, tt.want)
		}
	}
}

func TestCloneDevicesCopiesDeviceSlice(t *testing.T) {
	src := devices.Devices{
		Devices: []devices.DeviceInfo{{Name: "CUDA0"}},
	}
	dst := cloneDevices(src)
	src.Devices[0].Name = "changed"

	if dst.Devices[0].Name != "CUDA0" {
		t.Errorf("device name: got %q, want CUDA0", dst.Devices[0].Name)
	}
}
