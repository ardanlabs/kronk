package pool

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/malina/model"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	malinamodels "github.com/ardanlabs/kronk/sdk/tools/malina/models"
	"github.com/ardanlabs/kronk/sdk/tools/modelconfig"
	toolmodels "github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestPlanMemoryTopology(t *testing.T) {
	models, _ := testModels(t, malinamodels.BundleSD15, 5_335_000_000)

	tests := []struct {
		name     string
		snapshot resman.Snapshot
		wantVRAM bool
	}{
		{
			name: "discrete gpu",
			snapshot: resman.Snapshot{
				Devices:  []resman.Device{{Name: "CUDA0", Type: "gpu_cuda", TotalBytes: 16 << 30}},
				RAMBytes: 32 << 30,
			},
			wantVRAM: true,
		},
		{
			name:     "unified memory",
			snapshot: resman.Snapshot{UnifiedMemory: true, RAMBytes: 32 << 30},
		},
		{
			name:     "cpu only",
			snapshot: resman.Snapshot{RAMBytes: 32 << 30},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rm, err := resman.New(resman.Config{Snapshot: tt.snapshot, BudgetPercent: 100})
			if err != nil {
				t.Fatalf("resman.New() error = %v", err)
			}
			sd := newStableDiffusion(discardLog, models, nil, rm)
			req := loader.LoadRequest{ModelID: malinamodels.BundleSD15.String(), Key: "model"}
			req.Prepared, err = sd.Prepare(context.Background(), req)
			if err != nil {
				t.Fatalf("Prepare() error = %v", err)
			}

			plan, err := sd.Plan(context.Background(), req)
			if err != nil {
				t.Fatalf("Plan() error = %v", err)
			}
			want := req.Prepared.(preparedModel).memory.TotalVRAM
			if tt.wantVRAM {
				if plan.VRAMBytes != want || plan.RAMBytes != 0 {
					t.Errorf("memory: got vram=%d ram=%d, want vram=%d ram=0", plan.VRAMBytes, plan.RAMBytes, want)
				}
			} else if plan.VRAMBytes != 0 || plan.RAMBytes != want {
				t.Errorf("memory: got vram=%d ram=%d, want vram=0 ram=%d", plan.VRAMBytes, plan.RAMBytes, want)
			}
		})
	}
}

func TestResolveConfigMapsBundleComponents(t *testing.T) {
	models, files := testModels(t, malinamodels.BundleLLaDAImageTurbo, 1)
	sd := newStableDiffusion(discardLog, models, nil, nil)

	cfg, err := sd.resolveConfig(malinamodels.BundleLLaDAImageTurbo.String())
	if err != nil {
		t.Fatalf("resolveConfig() error = %v", err)
	}
	if cfg.DiffusionModelPath != files[malinamodels.RoleDiffusion.String()] {
		t.Errorf("DiffusionModelPath: got %q, want %q", cfg.DiffusionModelPath, files[malinamodels.RoleDiffusion.String()])
	}
	if cfg.VAEPath != files[malinamodels.RoleVAE.String()] {
		t.Errorf("VAEPath: got %q, want %q", cfg.VAEPath, files[malinamodels.RoleVAE.String()])
	}
	if cfg.LLMPath != files[malinamodels.RoleLLM.String()] {
		t.Errorf("LLMPath: got %q, want %q", cfg.LLMPath, files[malinamodels.RoleLLM.String()])
	}
	if cfg.EmbeddingsConnectorsPath != files[malinamodels.RoleEmbeddingsConn.String()] {
		t.Errorf("EmbeddingsConnectorsPath: got %q, want %q", cfg.EmbeddingsConnectorsPath, files[malinamodels.RoleEmbeddingsConn.String()])
	}
	if cfg.TokenizerPath != files[malinamodels.RoleTokenizer.String()] {
		t.Errorf("TokenizerPath: got %q, want %q", cfg.TokenizerPath, files[malinamodels.RoleTokenizer.String()])
	}
}

func TestPrepareAppliesMalinaModelConfig(t *testing.T) {
	models, _ := testModels(t, malinamodels.BundleSD15, 10)
	concurrency := 3
	queueDepth := 4
	cpuThreads := int32(6)
	timeout := toolmodels.Duration(45 * time.Second)
	sd := newStableDiffusion(discardLog, models, map[string]modelconfig.MalinaModelConfig{
		malinamodels.BundleSD15.String(): {
			Concurrency:      &concurrency,
			QueueDepth:       &queueDepth,
			AdmissionTimeout: &timeout,
			CPUThreads:       &cpuThreads,
		},
	}, nil)

	req := loader.LoadRequest{ModelID: malinamodels.BundleSD15.String(), Key: "model"}
	prepared, err := sd.Prepare(t.Context(), req)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	got := prepared.(preparedModel)
	if got.config.Concurrency != concurrency {
		t.Errorf("Concurrency: got %d, want %d", got.config.Concurrency, concurrency)
	}
	if got.config.QueueDepth != queueDepth {
		t.Errorf("QueueDepth: got %d, want %d", got.config.QueueDepth, queueDepth)
	}
	if got.config.AdmissionTimeout != time.Duration(timeout) {
		t.Errorf("AdmissionTimeout: got %s, want %s", got.config.AdmissionTimeout, time.Duration(timeout))
	}
	if got.config.CPUThreads != cpuThreads {
		t.Errorf("CPUThreads: got %d, want %d", got.config.CPUThreads, cpuThreads)
	}
	if got.memory.Input.Contexts != int64(concurrency) {
		t.Errorf("memory Contexts: got %d, want %d", got.memory.Input.Contexts, concurrency)
	}
}

func TestResolveConfigMapsAudioEncoder(t *testing.T) {
	models, files := testModels(t, malinamodels.BundleWan22S2V14B, 1)
	sd := newStableDiffusion(discardLog, models, nil, nil)

	cfg, err := sd.resolveConfig(malinamodels.BundleWan22S2V14B.String())
	if err != nil {
		t.Fatalf("resolveConfig() error = %v", err)
	}
	if cfg.AudioEncoderPath != files[malinamodels.RoleAudioEncoder.String()] {
		t.Errorf("AudioEncoderPath: got %q, want %q", cfg.AudioEncoderPath, files[malinamodels.RoleAudioEncoder.String()])
	}
}

func TestResolveConfigRejectsUpscaler(t *testing.T) {
	models, _ := testModels(t, malinamodels.BundleRealESRGANX4Anime, 1)
	sd := newStableDiffusion(discardLog, models, nil, nil)

	if _, err := sd.resolveConfig(malinamodels.BundleRealESRGANX4Anime.String()); err == nil {
		t.Fatal("resolveConfig() error = nil, want unsupported upscaler error")
	}
}

func TestAcquireRejectsNonPoolBundles(t *testing.T) {
	for _, bundle := range []malinamodels.BundleName{
		malinamodels.BundleKandinskyImageSR20,
		malinamodels.BundleKandinskyImageSR20INT8,
		malinamodels.BundleKandinskyImageSR20Flash,
		malinamodels.BundleNucleusImage,
		malinamodels.BundleFastWan22TI2V5B,
	} {
		t.Run(bundle.String(), func(t *testing.T) {
			models, _ := testModels(t, bundle, 1)
			rm, err := resman.New(resman.Config{
				Snapshot:      resman.Snapshot{UnifiedMemory: true, RAMBytes: 32 << 30},
				BudgetPercent: 100,
			})
			if err != nil {
				t.Fatal(err)
			}
			p, err := New(Config{Log: discardLog, Models: models, Resman: rm})
			if err != nil {
				t.Fatal(err)
			}

			if _, err := p.AcquireModel(t.Context(), bundle.String()); !errors.Is(err, model.ErrInvalidRequest) {
				t.Errorf("AcquireModel() error = %v, want ErrInvalidRequest", err)
			}
			if len(rm.Usage().Reservations) != 0 {
				t.Errorf("Reservations: got %d, want 0", len(rm.Usage().Reservations))
			}
		})
	}
}

func TestResolveConfigMapsMOSSImageEdit(t *testing.T) {
	models, files := testModels(t, malinamodels.BundleMOSSImageEditHQ, 1)
	sd := newStableDiffusion(discardLog, models, nil, nil)
	cfg, err := sd.resolveConfig(malinamodels.BundleMOSSImageEditHQ.String())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MOSSImageEditLoraPath != files[malinamodels.RoleLora.String()] || cfg.LLMVisionPath != files[malinamodels.RoleLLMVision.String()] {
		t.Errorf("MOSS workflow paths: got %+v, want LoRA and vision projector from manifest", cfg)
	}
}

func TestFailedLoadReleasesReservation(t *testing.T) {
	models, files := testModels(t, malinamodels.BundleSD15, 1)
	if err := os.Remove(files[malinamodels.RoleModel.String()]); err != nil {
		t.Fatal(err)
	}
	rm, err := resman.New(resman.Config{
		Snapshot:      resman.Snapshot{UnifiedMemory: true, RAMBytes: 32 << 30},
		BudgetPercent: 100,
	})
	if err != nil {
		t.Fatalf("resman.New() error = %v", err)
	}
	p, err := New(Config{Log: discardLog, Models: models, Resman: rm, ModelsInPool: 2})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	_, err = p.AcquireModel(context.Background(), malinamodels.BundleSD15.String())
	if err == nil {
		t.Fatal("AcquireModel() error = nil, want model load error")
	}
	usage := rm.Usage()
	if len(usage.Reservations) != 0 || usage.RAMUsed != 0 {
		t.Errorf("usage after failed load: got reservations=%d ram=%d, want 0/0", len(usage.Reservations), usage.RAMUsed)
	}
}

func TestAcquireRejectsModelOutsideBudget(t *testing.T) {
	models, _ := testModels(t, malinamodels.BundleSD15, 1)
	rm, err := resman.New(resman.Config{
		Snapshot:      resman.Snapshot{UnifiedMemory: true, RAMBytes: 1 << 30},
		BudgetPercent: 100,
	})
	if err != nil {
		t.Fatalf("resman.New() error = %v", err)
	}
	p, err := New(Config{Log: discardLog, Models: models, Resman: rm})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	_, err = p.AcquireModel(context.Background(), malinamodels.BundleSD15.String())
	if !errors.Is(err, ErrNoCapacity) {
		t.Errorf("AcquireModel() error = %v, want ErrNoCapacity", err)
	}
	if len(rm.Usage().Reservations) != 0 {
		t.Errorf("Reservations: got %d, want 0", len(rm.Usage().Reservations))
	}
}

func testModels(t *testing.T, name malinamodels.BundleName, size int64) (*malinamodels.Models, map[string]string) {
	t.Helper()

	models, err := malinamodels.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("malinamodels.NewWithPaths() error = %v", err)
	}
	bundle, ok := malinamodels.BundleByName(name)
	if !ok {
		t.Fatalf("BundleByName(%q) not found", name)
	}
	dir := filepath.Join(models.Path(), name.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := malinamodels.Manifest{Bundle: name, Files: make(map[string]string, len(bundle.Files))}
	for _, file := range bundle.Files {
		path := filepath.Join(dir, file.Filename)
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		manifest.Files[file.Role.String()] = path
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, malinamodels.ManifestFilename), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := models.BuildIndex(nil, false); err != nil {
		t.Fatalf("BuildIndex() error = %v", err)
	}

	return models, manifest.Files
}

func discardLog(context.Context, string, ...any) {}
