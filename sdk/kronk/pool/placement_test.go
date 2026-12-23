package pool

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
)

func TestPlacementWithoutFreeMemory(t *testing.T) {
	gpus := []devices.DeviceInfo{{Name: "small", TotalBytes: 2 << 30}, {Name: "large", TotalBytes: 6 << 30}}
	order := []string{"large", "small"}
	names, weights, err := resolvePlacement(gpus, order, nil, true)
	if err != nil || !slices.Equal(names, order) || !slices.Equal(weights, []float32{6 << 30, 2 << 30}) {
		t.Fatalf("full devices: got %v %v, %v, want large then small weighted by capacity", names, weights, err)
	}
	gpus[0].TotalBytes, gpus[1].TotalBytes = 0, 0
	if _, _, err := resolvePlacement(gpus, order, nil, true); err == nil || !errors.Is(err, resman.ErrNoGPUs) {
		t.Fatalf("zero capacity: got %v, want ErrNoGPUs", err)
	}
}

func TestRAMPlacement(t *testing.T) {
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 8 << 30}})
	if err != nil {
		t.Fatal(err)
	}
	l := newLlama(nil, nil, nil, rm, devices.Devices{Devices: []devices.DeviceInfo{{Name: "CPU", Type: "cpu"}}}, false)
	for _, cfg := range []model.Config{{}, {Devices: []string{"CPU"}}, {Devices: []string{"CPU"}, TensorSplit: []float32{0}}} {
		got, err := l.preparePlacement(cfg)
		if err != nil || !slices.Equal(got.Devices, cfg.Devices) || !slices.Equal(got.TensorSplit, cfg.TensorSplit) {
			t.Errorf("got %v %v, %v, want unchanged %v %v", got.Devices, got.TensorSplit, err, cfg.Devices, cfg.TensorSplit)
		}
	}
}

func TestPreparePlacementInputs(t *testing.T) {
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{
		RAMBytes: 8 << 30,
		Devices: []resman.Device{
			{Name: "CUDA0", Type: "gpu_cuda", TotalBytes: 4 << 30},
			{Name: "CUDA1", Type: "gpu_cuda", TotalBytes: 4 << 30},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	l := newLlama(nil, nil, nil, rm, devices.Devices{}, false)

	for _, tt := range []struct {
		name    string
		devices []string
		split   []float32
		main    int
		wantErr error
	}{
		{"main outside selection", []string{"CUDA1"}, nil, 1, resman.ErrInvalidPlan},
		{"corrected main", []string{"CUDA1"}, nil, 0, nil},
		{"unknown device", []string{"missing"}, nil, 0, resman.ErrUnknownDevice},
		{"duplicate device", []string{"CUDA0", "CUDA0"}, nil, 0, resman.ErrInvalidPlan},
		{"split length", []string{"CUDA0", "CUDA1"}, []float32{1}, 0, resman.ErrInvalidPlan},
		{"negative weight", []string{"CUDA0"}, []float32{-1}, 0, resman.ErrInvalidPlan},
		{"NaN weight", []string{"CUDA0"}, []float32{float32(math.NaN())}, 0, resman.ErrInvalidPlan},
		{"infinite weight", []string{"CUDA0"}, []float32{float32(math.Inf(1))}, 0, resman.ErrInvalidPlan},
	} {
		t.Run("target/"+tt.name, func(t *testing.T) {
			cfg := model.Config{Devices: tt.devices, TensorSplit: tt.split, PtrMainGPU: new(tt.main)}
			if _, err := l.Prepare(t.Context(), loader.LoadRequest{Custom: cfg}); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Prepare: got %v, want %v", err, tt.wantErr)
			}
		})
		t.Run("draft/"+tt.name, func(t *testing.T) {
			cfg := model.Config{Devices: []string{"CUDA0"}, PtrDraftModel: &model.DraftModelConfig{
				ModelFiles: []string{"draft.gguf"}, Devices: tt.devices, TensorSplit: tt.split, PtrMainGPU: new(tt.main),
			}}
			if _, err := l.Prepare(t.Context(), loader.LoadRequest{Custom: cfg}); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Prepare: got %v, want %v", err, tt.wantErr)
			}
		})
	}
}
