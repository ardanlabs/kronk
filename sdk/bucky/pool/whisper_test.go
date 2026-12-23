package pool

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/bucky/model"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	buckymodels "github.com/ardanlabs/kronk/sdk/tools/bucky/models"
	"github.com/ardanlabs/kronk/sdk/tools/modelconfig"
	toolmodels "github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestPrepareAppliesBuckyModelConfig(t *testing.T) {
	models, err := buckymodels.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("buckymodels.NewWithPaths: %v", err)
	}
	modelPath := filepath.Join(models.Path(), "ggml-tiny.bin")
	if err := os.WriteFile(modelPath, []byte("model"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := models.BuildIndex(nil, false); err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}

	nSeqMax := 3
	queueDepth := 5
	nThreads := int32(7)
	timeout := toolmodels.Duration(45 * time.Second)
	w := newWhisper(func(context.Context, string, ...any) {}, models, map[string]modelconfig.BuckyModelConfig{
		"tiny": {
			NSeqMax:          &nSeqMax,
			QueueDepth:       &queueDepth,
			AdmissionTimeout: &timeout,
			NThreads:         &nThreads,
		},
	}, nil)

	prepared, err := w.Prepare(t.Context(), loader.LoadRequest{ModelID: "tiny", Key: "tiny"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	cfg, ok := prepared.(model.Config)
	if !ok {
		t.Fatalf("Prepare config type: got %T, want model.Config", prepared)
	}
	if cfg.ModelPath != modelPath {
		t.Errorf("ModelPath: got %q, want %q", cfg.ModelPath, modelPath)
	}
	if cfg.NSeqMax != nSeqMax {
		t.Errorf("NSeqMax: got %d, want %d", cfg.NSeqMax, nSeqMax)
	}
	if cfg.QueueDepth != queueDepth {
		t.Errorf("QueueDepth: got %d, want %d", cfg.QueueDepth, queueDepth)
	}
	if cfg.AdmissionTimeout != time.Duration(timeout) {
		t.Errorf("AdmissionTimeout: got %s, want %s", cfg.AdmissionTimeout, time.Duration(timeout))
	}
	if cfg.NThreads != nThreads {
		t.Errorf("NThreads: got %d, want %d", cfg.NThreads, nThreads)
	}
}

func TestPrepareDefaultsBuckyConcurrency(t *testing.T) {
	models, err := buckymodels.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("buckymodels.NewWithPaths: %v", err)
	}
	if err := os.WriteFile(filepath.Join(models.Path(), "ggml-tiny.bin"), []byte("model"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := models.BuildIndex(nil, false); err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}

	w := newWhisper(func(context.Context, string, ...any) {}, models, nil, nil)
	prepared, err := w.Prepare(t.Context(), loader.LoadRequest{ModelID: "tiny", Key: "tiny"})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	cfg := prepared.(model.Config)
	if cfg.NSeqMax != 1 {
		t.Errorf("NSeqMax: got %d, want 1", cfg.NSeqMax)
	}
}

func TestPlanScalesMemoryByBuckyConcurrency(t *testing.T) {
	models, err := buckymodels.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("buckymodels.NewWithPaths: %v", err)
	}
	modelData := []byte("model")
	if err := os.WriteFile(filepath.Join(models.Path(), "ggml-tiny.bin"), modelData, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := models.BuildIndex(nil, false); err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}

	rm, err := resman.New(resman.Config{
		Snapshot:      resman.Snapshot{RAMBytes: 8 << 30},
		BudgetPercent: 100,
	})
	if err != nil {
		t.Fatalf("resman.New: %v", err)
	}

	safeStates := (math.MaxInt64 - int64(len(modelData))) / whisperStateOverhead
	for _, tt := range []struct {
		name    string
		nSeqMax int64
		wantErr error
	}{
		{"two states", 2, nil},
		{"three states", 3, nil},
		{"maximum safe states", safeStates, nil},
		{"above safe states", safeStates + 1, resman.ErrInvalidPlan},
		{"wraps to zero", 1 << 41, resman.ErrInvalidPlan},
		{"maximum 32-bit int", math.MaxInt32, nil},
		{"maximum 64-bit int", math.MaxInt64, resman.ErrInvalidPlan},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.nSeqMax > int64(math.MaxInt) {
				t.Skip("state count exceeds platform int range")
			}
			nSeqMax := int(tt.nSeqMax)
			queueDepth := 7
			w := newWhisper(applog.DiscardLogger, models, map[string]modelconfig.BuckyModelConfig{
				"tiny": {
					NSeqMax:    &nSeqMax,
					QueueDepth: &queueDepth,
				},
			}, rm)
			req := loader.LoadRequest{ModelID: "tiny", Key: "tiny"}
			req.Prepared, err = w.Prepare(t.Context(), req)
			if err != nil {
				t.Fatalf("Prepare: %v", err)
			}

			plan, err := w.Plan(t.Context(), req)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Plan: got %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				if plan.RAMBytes != 0 || plan.VRAMBytes != 0 {
					t.Errorf("plan: got %+v, want no memory charge", plan)
				}
				return
			}
			want := int64(len(modelData)) + whisperStateOverhead*tt.nSeqMax
			if plan.RAMBytes != want {
				t.Errorf("RAMBytes: got %d, want %d", plan.RAMBytes, want)
			}
			if plan.VRAMBytes != 0 {
				t.Errorf("VRAMBytes: got %d, want 0", plan.VRAMBytes)
			}
		})
	}
}

func TestPlanWhisperDevice(t *testing.T) {
	models, err := buckymodels.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("buckymodels.NewWithPaths: %v", err)
	}
	if err := os.WriteFile(filepath.Join(models.Path(), "ggml-tiny.bin"), []byte("model"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := models.BuildIndex(nil, false); err != nil {
		t.Fatalf("BuildIndex: %v", err)
	}

	rm, err := resman.New(resman.Config{
		Snapshot: resman.Snapshot{
			RAMBytes: 8 << 30,
			Devices: []resman.Device{
				{Name: "CPU", Type: "cpu"},
				{Name: "Vulkan0", Type: "gpu_vulkan", TotalBytes: 2 << 30},
				{Name: "Vulkan1", Type: "gpu_vulkan", TotalBytes: 4 << 30},
			},
		},
		BudgetPercent: 100,
		HeadroomBytes: -1,
	})
	if err != nil {
		t.Fatalf("resman.New: %v", err)
	}
	busy, _, err := rm.Reserve(resman.PlanRequest{Key: "busy", Devices: []string{"Vulkan0"}, VRAMBytes: 2 << 30})
	if err != nil {
		t.Fatalf("reserve first GPU: %v", err)
	}
	defer rm.Release(busy)

	w := newWhisper(applog.DiscardLogger, models, nil, rm)
	for _, tt := range []struct {
		name           string
		custom         any
		wantDevices    []string
		wantPlanErr    error
		wantReserveErr error
	}{
		{"catalog GPU full", nil, []string{"Vulkan0"}, nil, resman.ErrNoCapacity},
		{"second GPU free", model.Config{UseGPU: true, GPUDevice: 1}, []string{"Vulkan1"}, nil, nil},
		{"CPU only", model.Config{}, nil, nil, nil},
		{"negative index", model.Config{UseGPU: true, GPUDevice: -1}, nil, resman.ErrUnknownDevice, nil},
		{"missing GPU", model.Config{UseGPU: true, GPUDevice: 2}, nil, resman.ErrUnknownDevice, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := loader.LoadRequest{ModelID: "tiny", Key: "tiny", Custom: tt.custom}
			prepared, err := w.Prepare(t.Context(), req)
			if err != nil {
				t.Fatalf("Prepare: %v", err)
			}
			req.Prepared = prepared
			plan, err := w.Plan(t.Context(), req)
			if !errors.Is(err, tt.wantPlanErr) {
				t.Fatalf("Plan: got %v, want %v", err, tt.wantPlanErr)
			}
			if err != nil {
				return
			}
			if !slices.Equal(plan.Devices, tt.wantDevices) {
				t.Errorf("Devices: got %v, want %v", plan.Devices, tt.wantDevices)
			}
			if len(tt.wantDevices) == 0 && (plan.RAMBytes == 0 || plan.VRAMBytes != 0) {
				t.Errorf("plan: got %+v, want RAM only", plan)
			}

			ticket, _, err := rm.Reserve(plan)
			if err == nil {
				defer rm.Release(ticket)
			}
			if !errors.Is(err, tt.wantReserveErr) {
				t.Errorf("Reserve: got %v, want %v", err, tt.wantReserveErr)
			}
		})
	}
}
