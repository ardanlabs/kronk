package playgroundapp

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	kronkpool "github.com/ardanlabs/kronk/sdk/kronk/pool"
	"github.com/ardanlabs/kronk/sdk/pool"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestCreateSessionPlacement(t *testing.T) {
	mdls, err := models.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(mdls.Path(), "test", "family")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}

	// Speech metadata resolves the base config without native libraries. The
	// fixture has no dimensions or tensors, so it cannot be planned or loaded.
	var data bytes.Buffer
	write := func(v any) {
		t.Helper()
		if err := binary.Write(&data, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	write(gguf.Magic)
	write(gguf.Version)
	write(uint64(0))
	write(uint64(2))
	for k, v := range map[string]string{"general.architecture": "gpt2", "general.tags": "[text-to-speech]"} {
		write(uint64(len(k)))
		write([]byte(k))
		write(gguf.MetadataValueTypeString)
		write(uint64(len(v)))
		write([]byte(v))
	}
	if err := os.WriteFile(filepath.Join(dir, "speech.gguf"), data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	log := func(context.Context, string, ...any) {}
	if err := mdls.BuildIndex(log, false); err != nil {
		t.Fatal(err)
	}

	// A valid placement override must not reclassify a later accounting error.
	valid := SessionConfig{Devices: []string{"CUDA0"}, TensorSplit: []float32{1}, MainGPU: new(0)}
	for _, cause := range []error{resman.ErrUnknownDevice, resman.ErrInvalidPlan, resman.ErrNoCapacity} {
		if kronkpool.IsPlacementOverrideError(cause, valid.ApplyTo(model.Config{})) {
			t.Errorf("unexpected override error for %v", cause)
		}
	}

	for _, topology := range []struct {
		name    string
		unified bool
		layers  int
	}{
		{"discrete", false, 1},
		{"unified", true, 1},
		{"CPU layers", false, -1},
	} {
		rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{
			RAMBytes: 8 << 30, UnifiedMemory: topology.unified,
			Devices: []resman.Device{{Name: "CUDA0", Type: "gpu_cuda", TotalBytes: 4 << 30}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		for _, tt := range []struct {
			name       string
			baseDevice string
			config     string
			want       int
		}{
			{"unknown device", "CUDA0", `{"devices":["missing"]}`, http.StatusBadRequest},
			{"duplicate device", "CUDA0", `{"devices":["CUDA0","CUDA0"]}`, http.StatusBadRequest},
			{"split length", "CUDA0", `{"tensor_split":[1,2]}`, http.StatusBadRequest},
			{"negative weight", "CUDA0", `{"tensor_split":[-1]}`, http.StatusBadRequest},
			{"main outside selection", "CUDA0", `{"main_gpu":1}`, http.StatusBadRequest},
			{"negative main", "CUDA0", `{"main_gpu":-1}`, http.StatusBadRequest},
			{"invalid catalog device", "missing", `{}`, http.StatusInternalServerError},
			{"unrelated override", "missing", `{"nseq_max":1}`, http.StatusInternalServerError},
			{"valid split on invalid catalog device", "missing", `{"tensor_split":[1]}`, http.StatusInternalServerError},
		} {
			t.Run(topology.name+"/"+tt.name, func(t *testing.T) {
				kp, err := kronkpool.New(kronkpool.Config{
					Log: log, Models: mdls, Resman: rm, StartupDevices: &devices.Devices{Devices: []devices.DeviceInfo{{Name: "CUDA0", Type: "gpu_cuda", TotalBytes: 4 << 30}}},
					ModelConfig: map[string]models.ModelConfig{"test/speech": {Devices: []string{tt.baseDevice}, PtrNGpuLayers: new(topology.layers)}},
				})
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := kp.Shutdown(t.Context()); err != nil {
						t.Error(err)
					}
				}()
				a := app{pool: &pool.Pool{Kronk: kp}, models: mdls}
				body := strings.NewReader(`{"model_id":"test/speech","config":` + tt.config + `}`)
				r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/playground/session", body)
				w := httptest.NewRecorder()
				if err := web.Respond(t.Context(), w, a.createSession(t.Context(), r)); err != nil {
					t.Fatal(err)
				}
				if w.Code != tt.want {
					t.Errorf("status: got %d, want %d: %s", w.Code, tt.want, w.Body.String())
				}
			})
		}
	}
}
