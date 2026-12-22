package models

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	malinavram "github.com/ardanlabs/kronk/sdk/malina/vram"
	"github.com/ardanlabs/kronk/sdk/tools/backend"
	getter "github.com/hashicorp/go-getter"
)

func TestCalculateVRAM(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths() error = %v", err)
	}

	const (
		diffusionSize = int64(2_500_000_000)
		vaeSize       = int64(335_000_000)
		llmSize       = int64(2_500_000_000)
		contexts      = int64(2)
	)
	m.index[BundleFlux2KleinBase4B.String()] = backend.ModelPath{
		FileSizes: []int64{diffusionSize, vaeSize, llmSize},
	}

	got, err := m.CalculateVRAM(BundleFlux2KleinBase4B.String(), malinavram.Config{Contexts: contexts})
	if err != nil {
		t.Fatalf("CalculateVRAM() error = %v", err)
	}

	wantModel := (diffusionSize + vaeSize + llmSize) * contexts
	if got.ModelBytes != wantModel {
		t.Errorf("ModelBytes: got %d, want %d", got.ModelBytes, wantModel)
	}
	wantTotal := wantModel + malinavram.RuntimeOverhead*contexts
	if got.TotalVRAM != wantTotal {
		t.Errorf("TotalVRAM: got %d, want %d", got.TotalVRAM, wantTotal)
	}
}

func TestCalculateVRAMInstalledComponents(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	originalDownload := downloadModelFile
	t.Cleanup(func() { downloadModelFile = originalDownload })
	downloadModelFile = func(ctx context.Context, source, target string, progress getter.ProgressTracker) error {
		return os.WriteFile(target, []byte(filepath.Base(target)), 0o644)
	}

	for _, name := range []BundleName{BundleFlux2Klein4B, BundleWan21T2V13B, BundleKandinskyImageSR20INT8, BundleKandinskyImageSR20Flash} {
		t.Run(name.String(), func(t *testing.T) {
			manifest, err := m.DownloadBundle(t.Context(), name)
			if err != nil {
				t.Fatal(err)
			}
			bundle, _ := BundleByName(name)
			var want int64
			for _, file := range bundle.Files {
				path := filepath.Join(m.Path(), name.String(), file.Filename)
				if got := manifest.Files[file.Role.String()]; got != path {
					t.Errorf("%s path: got %q, want %q", file.Role, got, path)
				}
				want += int64(len(file.Filename))
			}
			got, err := m.CalculateVRAM(name.String(), malinavram.Config{Contexts: 1})
			if err != nil {
				t.Fatal(err)
			}
			if got.ModelBytes != want {
				t.Errorf("ModelBytes: got %d, want %d", got.ModelBytes, want)
			}
		})
	}
}

func TestCalculateVRAMRejectsMissingModel(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths() error = %v", err)
	}

	_, err = m.CalculateVRAM(BundleSD15.String(), malinavram.Config{})
	if !errors.Is(err, ErrModelNotFound) {
		t.Errorf("CalculateVRAM() error = %v, want ErrModelNotFound", err)
	}
}
