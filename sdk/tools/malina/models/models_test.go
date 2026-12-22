package models

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/tools/backend"
	malinadownload "github.com/ardanlabs/malina/pkg/download"
	getter "github.com/hashicorp/go-getter"
)

func TestCatalogValidity(t *testing.T) {
	for _, bundle := range Catalog() {
		if err := bundle.Validate(); err != nil {
			t.Errorf("bundle %q: %v", bundle.Name, err)
		}
	}
}

func TestCatalogMatchesMalinaCatalog(t *testing.T) {
	malinaCatalog := malinadownload.Catalog()
	kronkCatalog := Catalog()
	if len(kronkCatalog) != len(malinaCatalog) {
		t.Fatalf("Catalog length: got %d, want %d", len(kronkCatalog), len(malinaCatalog))
	}

	for _, malinaBundle := range malinaCatalog {
		name, err := ParseBundleName(malinaBundle.Name)
		if err != nil {
			t.Fatalf("ParseBundleName(%q): %v", malinaBundle.Name, err)
		}
		kronkBundle, ok := BundleByName(name)
		if !ok {
			t.Fatalf("BundleByName(%q): not found", name)
		}

		if kronkBundle.Description != malinaBundle.Description || kronkBundle.License != malinaBundle.License || kronkBundle.Gated != malinaBundle.Gated {
			t.Errorf("Kronk bundle %q metadata does not match the Malina catalog", name)
		}
		if len(kronkBundle.Files) != len(malinaBundle.Files) {
			t.Errorf("Kronk bundle %q file count: got %d, want %d", name, len(kronkBundle.Files), len(malinaBundle.Files))
			continue
		}
		for i, malinaFile := range malinaBundle.Files {
			kronkFile := kronkBundle.Files[i]
			if kronkFile.Role.String() != string(malinaFile.Role) || kronkFile.Filename != malinaFile.Filename || kronkFile.URL != malinaFile.URL || kronkFile.Size != malinaFile.Size {
				t.Errorf("Kronk bundle %q file %d: got %+v, want %+v", name, i, kronkFile, malinaFile)
			}
		}
	}
}

func TestBundleNameConstants(t *testing.T) {
	want := []BundleName{
		BundleADetailerFaceYOLOv8N,
		BundleAnimateDiffSD15,
		BundleControlNetCannySD15,
		BundleControlNetUnionSDXL,
		BundleFastWan22TI2V5B,
		BundleFlux2Klein4B,
		BundleFlux2KleinBase4B,
		BundleKandinskyImageSR20,
		BundleKandinskyImageSR20Flash,
		BundleKandinskyImageSR20INT8,
		BundleLLaDAImageTurbo,
		BundleMageFlowEditTurbo,
		BundleMageFlowTurbo,
		BundleMiniT2IB16,
		BundleMOSSImageEditHQ,
		BundleMOSSImageSFT,
		BundleNucleusImage,
		BundleRealESRGANX4Anime,
		BundleSD15,
		BundleSDXLBase10,
		BundleWan21T2V13B,
		BundleWan22S2V14B,
		BundleZImageTurbo,
		BundleZImageTurboControlNetUnion,
	}
	if !slices.Equal(SupportedBundles(), want) {
		t.Errorf("SupportedBundles(): got %v, want %v", SupportedBundles(), want)
	}
}

func TestParseBundleName(t *testing.T) {
	name, err := ParseBundleName("sd-1.5")
	if err != nil {
		t.Fatalf("ParseBundleName() error = %v", err)
	}
	if !name.Equal(BundleSD15) {
		t.Errorf("ParseBundleName(): got %q, want %q", name, BundleSD15)
	}
	if _, err := ParseBundleName("custom"); err == nil {
		t.Fatal("ParseBundleName() error = nil, want unknown bundle error")
	}
}

func TestBundleNameTextRoundTrip(t *testing.T) {
	data, err := BundleMageFlowTurbo.MarshalText()
	if err != nil {
		t.Fatalf("MarshalText() error = %v", err)
	}
	var name BundleName
	if err := name.UnmarshalText(data); err != nil {
		t.Fatalf("UnmarshalText() error = %v", err)
	}
	if !name.Equal(BundleMageFlowTurbo) {
		t.Errorf("UnmarshalText(): got %q, want %q", name, BundleMageFlowTurbo)
	}
}

func TestBundleLLaDAImageTurbo(t *testing.T) {
	bundle, ok := BundleByName(BundleLLaDAImageTurbo)
	if !ok {
		t.Fatal("BundleByName(BundleLLaDAImageTurbo): not found")
	}
	if bundle.Gated || !bundle.BasicTextToImage {
		t.Errorf("bundle capabilities: got gated=%t basic=%t, want false/true", bundle.Gated, bundle.BasicTextToImage)
	}

	wantRoles := []FileRole{RoleDiffusion, RoleLLM, RoleEmbeddingsConn, RoleVAE, RoleTokenizer}
	gotRoles := make([]FileRole, len(bundle.Files))
	for i, file := range bundle.Files {
		gotRoles[i] = file.Role
	}
	if !slices.Equal(gotRoles, wantRoles) {
		t.Errorf("roles: got %v, want %v", gotRoles, wantRoles)
	}
}

func TestBundleWan22S2V14B(t *testing.T) {
	bundle, ok := BundleByName(BundleWan22S2V14B)
	if !ok {
		t.Fatal("BundleByName(BundleWan22S2V14B): not found")
	}

	wantRoles := []FileRole{RoleDiffusion, RoleVAE, RoleT5XXL, RoleAudioEncoder}
	gotRoles := make([]FileRole, len(bundle.Files))
	for i, file := range bundle.Files {
		gotRoles[i] = file.Role
	}
	if !slices.Equal(gotRoles, wantRoles) {
		t.Errorf("roles: got %v, want %v", gotRoles, wantRoles)
	}
}

func TestBundleBasicTextToImage(t *testing.T) {
	tests := []struct {
		name string
		id   BundleName
		want bool
	}{
		{name: "stable diffusion", id: BundleSD15, want: true},
		{name: "diffusion components", id: BundleMageFlowTurbo, want: true},
		{name: "LLaDA image", id: BundleLLaDAImageTurbo, want: true},
		{name: "MOSS image", id: BundleMOSSImageSFT, want: true},
		{name: "MOSS image edit workflow", id: BundleMOSSImageEditHQ, want: false},
		{name: "Mage reference edit", id: BundleMageFlowEditTurbo, want: false},
		{name: "MiniT2I", id: BundleMiniT2IB16, want: true},
		{name: "FLUX Klein distilled", id: BundleFlux2Klein4B, want: true},
		{name: "FLUX Klein base", id: BundleFlux2KleinBase4B, want: true},
		{name: "Z-Image turbo", id: BundleZImageTurbo, want: true},
		{name: "Z-Image turbo control net workflow", id: BundleZImageTurboControlNetUnion, want: false},
		{name: "control net workflow", id: BundleControlNetCannySD15, want: false},
		{name: "SDXL union workflow", id: BundleControlNetUnionSDXL, want: false},
		{name: "adetailer workflow", id: BundleADetailerFaceYOLOv8N, want: false},
		{name: "animation workflow", id: BundleAnimateDiffSD15, want: false},
		{name: "text to video workflow", id: BundleWan21T2V13B, want: false},
		{name: "speech to video workflow", id: BundleWan22S2V14B, want: false},
		{name: "FastWan download only", id: BundleFastWan22TI2V5B, want: false},
		{name: "Nucleus download only", id: BundleNucleusImage, want: false},
		{name: "upscaler only", id: BundleRealESRGANX4Anime, want: false},
		{name: "diffusion super-resolution only", id: BundleKandinskyImageSR20, want: false},
		{name: "INT8 super-resolution", id: BundleKandinskyImageSR20INT8, want: false},
		{name: "Flash super-resolution", id: BundleKandinskyImageSR20Flash, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bundle, ok := BundleByName(tt.id)
			if !ok {
				t.Fatalf("BundleByName(%q) not found", tt.id)
			}
			if got := bundle.BasicTextToImage; got != tt.want {
				t.Errorf("BasicTextToImage: got %t, want %t", got, tt.want)
			}
		})
	}
}

func TestDownloadFileDoesNotAuthorizeOtherHosts(t *testing.T) {
	tests := []struct {
		name       string
		kronkToken string
		hfToken    string
	}{
		{name: "Kronk token", kronkToken: "kronk"},
		{name: "HF token fallback", hfToken: "hf"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("KRONK_HF_TOKEN", tt.kronkToken)
			t.Setenv("HF_TOKEN", tt.hfToken)
			var authorization string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				authorization = r.Header.Get("Authorization")
				_, _ = w.Write([]byte("model"))
			}))
			defer server.Close()

			target := filepath.Join(t.TempDir(), "model.gguf")
			if err := downloadFile(t.Context(), server.URL+"/model.gguf", target, nil); err != nil {
				t.Fatalf("downloadFile() error = %v", err)
			}
			if authorization != "" {
				t.Errorf("Authorization: got %q, want empty for non-Hugging Face host", authorization)
			}
		})
	}
}

func TestDownloadFileCancellation(t *testing.T) {
	requestStarted := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(requestStarted)
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() {
		result <- downloadFile(ctx, server.URL+"/model.gguf", filepath.Join(t.TempDir(), "model.gguf"), nil)
	}()
	<-requestStarted
	cancel()

	select {
	case err := <-result:
		if err == nil {
			t.Fatal("downloadFile() error = nil, want cancellation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("downloadFile() did not return after cancellation")
	}
}

func TestDownloadBundleWritesManifestAfterCompletion(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths() error = %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "missing") {
			http.Error(w, "missing", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("model"))
	}))
	defer server.Close()

	bundle := Bundle{
		Name:    BundleName{value: "test-bundle"},
		License: "test",
		Files: []BundleFile{
			{Role: RoleModel, Filename: "model.gguf", URL: server.URL + "/model"},
			{Role: RoleVAE, Filename: "vae.safetensors", URL: server.URL + "/missing"},
		},
	}
	if _, err := m.downloadBundle(t.Context(), applog.DiscardLogger, bundle, nil); err == nil {
		t.Fatal("downloadBundle() error = nil, want download failure")
	}
	manifest := filepath.Join(m.Path(), bundle.Name.String(), ManifestFilename)
	if _, err := os.Stat(manifest); !os.IsNotExist(err) {
		t.Fatalf("manifest stat error = %v, want not exist", err)
	}
}

func TestDownloadBundlePersistsRelativePaths(t *testing.T) {
	originalDownload := downloadModelFile
	t.Cleanup(func() { downloadModelFile = originalDownload })
	downloadModelFile = func(ctx context.Context, source string, target string, progress getter.ProgressTracker) error {
		return os.WriteFile(target, []byte("model"), 0o644)
	}

	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths() error = %v", err)
	}
	bundle, _ := BundleByName(BundleSD15)
	manifest, err := m.downloadBundle(t.Context(), applog.DiscardLogger, bundle, nil)
	if err != nil {
		t.Fatalf("downloadBundle() error = %v", err)
	}
	wantPath := filepath.Join(m.Path(), bundle.Name.String(), bundle.Files[0].Filename)
	if got := manifest.Files[RoleModel.String()]; got != wantPath {
		t.Errorf("returned model path = %q, want %q", got, wantPath)
	}

	data, err := os.ReadFile(filepath.Join(m.Path(), bundle.Name.String(), ManifestFilename))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	var stored Manifest
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if got := stored.Files[RoleModel.String()]; got != bundle.Files[0].Filename {
		t.Errorf("stored model path = %q, want relative filename %q", got, bundle.Files[0].Filename)
	}
}

func TestDownloadBundleRejectsEmptyStagedFile(t *testing.T) {
	originalDownload := downloadModelFile
	t.Cleanup(func() { downloadModelFile = originalDownload })
	downloadModelFile = func(ctx context.Context, source string, target string, progress getter.ProgressTracker) error {
		return os.WriteFile(target, nil, 0o644)
	}

	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths() error = %v", err)
	}
	bundle := Bundle{Name: BundleName{value: "test-bundle"}, Files: []BundleFile{{Role: RoleModel, Filename: "model.gguf", URL: "unused"}}}
	dir := filepath.Join(m.Path(), bundle.Name.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(dir, "existing")
	if err := os.WriteFile(existing, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := m.downloadBundle(t.Context(), applog.DiscardLogger, bundle, nil); err == nil {
		t.Fatal("downloadBundle() error = nil, want empty staged file error")
	}
	data, err := os.ReadFile(existing)
	if err != nil {
		t.Fatalf("existing bundle was removed: %v", err)
	}
	if string(data) != "keep" {
		t.Errorf("existing bundle: got %q, want keep", data)
	}
}

func TestGatedDownloadError(t *testing.T) {
	bundle := Bundle{Name: BundleName{value: "gated"}, Gated: true}
	file := BundleFile{Filename: "model.gguf"}
	err := bundleDownloadError(bundle, file, errors.New("request failed: 403 Forbidden"))
	if !strings.Contains(err.Error(), "KRONK_HF_TOKEN") || !strings.Contains(err.Error(), "accept the Hugging Face license") {
		t.Errorf("bundleDownloadError() = %q, want license and token guidance", err)
	}
}

func TestLoadManifestRoundTrip(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths() error = %v", err)
	}
	bundle, _ := BundleByName(BundleSD15)
	dir := filepath.Join(m.Path(), bundle.Name.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := Manifest{Bundle: bundle.Name, License: bundle.License, Files: map[string]string{RoleModel.String(): filepath.Join(dir, bundle.Files[0].Filename)}}
	if err := os.WriteFile(want.Files[RoleModel.String()], []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestFilename), data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := m.LoadManifest(BundleSD15)
	if err != nil {
		t.Fatalf("LoadManifest() error = %v", err)
	}
	if got.Bundle != want.Bundle || got.Files[RoleModel.String()] != want.Files[RoleModel.String()] {
		t.Errorf("LoadManifest() = %+v, want %+v", got, want)
	}
}

func TestFlux2Klein4BReplacesLegacyManifest(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	originalDownload := downloadModelFile
	t.Cleanup(func() { downloadModelFile = originalDownload })
	downloadModelFile = func(ctx context.Context, source, target string, progress getter.ProgressTracker) error {
		return os.WriteFile(target, []byte("model"), 0o644)
	}

	// Before v1.33.5 the same ID used a gated FLUX.2-dev VAE.
	legacy, _ := BundleByName(BundleFlux2Klein4B)
	legacy.License, legacy.Gated = "FLUX Non-Commercial", true
	for i, file := range legacy.Files {
		if file.Role == RoleVAE {
			legacy.Files[i].Filename = "ae.safetensors"
		}
	}
	if _, err := m.downloadBundle(t.Context(), applog.DiscardLogger, legacy, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.LoadManifest(BundleFlux2Klein4B); err == nil {
		t.Fatal("LoadManifest accepted the legacy VAE")
	}

	manifest, err := m.DownloadBundle(t.Context(), BundleFlux2Klein4B)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Gated || manifest.License != "Apache-2.0" || filepath.Base(manifest.Files[RoleVAE.String()]) != "flux2-vae.safetensors" {
		t.Errorf("got %+v, want ungated Apache-2.0 bundle with flux2-vae.safetensors", manifest)
	}
}

func TestLoadManifestRelocatesLegacyAbsolutePath(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths() error = %v", err)
	}
	bundle, _ := BundleByName(BundleSD15)
	dir := filepath.Join(m.Path(), bundle.Name.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(dir, bundle.Files[0].Filename)
	if err := os.WriteFile(current, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacy := Manifest{Bundle: bundle.Name, Files: map[string]string{
		RoleModel.String(): filepath.Join(t.TempDir(), bundle.Files[0].Filename),
	}}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestFilename), data, 0o644); err != nil {
		t.Fatal(err)
	}

	manifest, err := m.LoadManifest(BundleSD15)
	if err != nil {
		t.Fatalf("LoadManifest() error = %v", err)
	}
	if got := manifest.Files[RoleModel.String()]; got != current {
		t.Errorf("model path = %q, want relocated path %q", got, current)
	}
}

func TestIndexFullPathRemoveLifecycle(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths() error = %v", err)
	}
	bundle, _ := BundleByName(BundleSD15)
	dir := filepath.Join(m.Path(), bundle.Name.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{Bundle: bundle.Name, Files: map[string]string{}}
	for _, file := range bundle.Files {
		path := filepath.Join(dir, file.Filename)
		if err := os.WriteFile(path, []byte("model"), 0o644); err != nil {
			t.Fatal(err)
		}
		manifest.Files[file.Role.String()] = path
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestFilename), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.BuildIndex(nil, false); err != nil {
		t.Fatalf("BuildIndex() error = %v", err)
	}
	mp, err := m.FullPath(bundle.Name.String())
	if err != nil {
		t.Fatalf("FullPath() error = %v", err)
	}
	installed, err := m.Installed()
	if err != nil {
		t.Fatalf("Installed() error = %v", err)
	}
	if len(installed) != 1 || !installed[0].Name.Equal(bundle.Name) || installed[0].Size != int64(len("model")) || !installed[0].BasicTextToImage {
		t.Errorf("Installed(): got %+v, want bundle %q with size %d", installed, bundle.Name, len("model"))
	}
	originalDownload := downloadModelFile
	t.Cleanup(func() { downloadModelFile = originalDownload })
	called := false
	downloadModelFile = func(ctx context.Context, source string, target string, progress getter.ProgressTracker) error {
		called = true
		return errors.New("unexpected download")
	}
	if _, err := m.DownloadBundleWithProgress(t.Context(), bundle.Name, nil); err != nil {
		t.Fatalf("DownloadBundleWithProgress() reuse error = %v", err)
	}
	if called {
		t.Fatal("DownloadBundleWithProgress() downloaded an already valid bundle")
	}
	if err := m.Remove(mp, nil); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if _, err := m.FullPath(bundle.Name.String()); !errors.Is(err, ErrModelNotFound) {
		t.Errorf("FullPath() error = %v, want ErrModelNotFound", err)
	}
	installed, err = m.Installed()
	if err != nil {
		t.Fatalf("Installed() after remove error = %v", err)
	}
	if len(installed) != 0 {
		t.Errorf("Installed() after remove: got %+v, want empty", installed)
	}
}

func TestRemoveRejectsOutsidePath(t *testing.T) {
	base := t.TempDir()
	m, err := NewWithPaths(base)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside", "file")
	if err := os.MkdirAll(filepath.Dir(outside), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(backend.ModelPath{ModelFiles: []string{outside}}, nil); err == nil {
		t.Fatal("Remove() error = nil, want containment error")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file removed: %v", err)
	}
}

func TestBuildIndexRejectsInvalidManifest(t *testing.T) {
	tests := []struct {
		name       string
		manifestID BundleName
		modelPath  func(bundleDir string, expected string) string
		writeModel bool
	}{
		{
			name:       "mismatched bundle",
			manifestID: BundleSDXLBase10,
			modelPath:  func(_ string, expected string) string { return expected },
			writeModel: true,
		},
		{
			name:       "outside path",
			manifestID: BundleSD15,
			modelPath: func(bundleDir string, _ string) string {
				return filepath.Join(filepath.Dir(bundleDir), "outside.safetensors")
			},
			writeModel: true,
		},
		{
			name:       "missing model",
			manifestID: BundleSD15,
			modelPath:  func(_ string, expected string) string { return expected },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := NewWithPaths(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			bundle, _ := BundleByName(BundleSD15)
			dir := filepath.Join(m.Path(), bundle.Name.String())
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			expected := filepath.Join(dir, bundle.Files[0].Filename)
			path := tt.modelPath(dir, expected)
			if tt.writeModel {
				if err := os.WriteFile(path, []byte("model"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			manifest := Manifest{Bundle: tt.manifestID, Files: map[string]string{RoleModel.String(): path}}
			data, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, ManifestFilename), data, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := m.BuildIndex(nil, false); err != nil {
				t.Fatalf("BuildIndex() error = %v", err)
			}
			if _, err := m.FullPath(bundle.Name.String()); !errors.Is(err, ErrModelNotFound) {
				t.Errorf("FullPath() error = %v, want ErrModelNotFound", err)
			}
		})
	}
}

func TestRemoveRejectsFabricatedKnownBundlePath(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bundle, _ := BundleByName(BundleSD15)
	dir := filepath.Join(m.Path(), bundle.Name.String())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	malicious := backend.ModelPath{ModelFiles: []string{filepath.Join(dir, "not-an-installed-model")}}
	if err := m.Remove(malicious, nil); err == nil {
		t.Fatal("Remove() error = nil, want installed-bundle validation error")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("known bundle directory was removed: %v", err)
	}
}
