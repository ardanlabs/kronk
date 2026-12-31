package libs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ardanlabs/malina/pkg/download"
	"github.com/hashicorp/go-getter"
)

func TestWithValidation(t *testing.T) {
	var options Options
	WithValidation(true)(&options)

	if !options.Validation {
		t.Error("Validation: got false, want true")
	}
}

func TestDownloadValidationRequiresInstallRecord(t *testing.T) {
	originalNetwork := networkAvailable
	t.Cleanup(func() { networkAvailable = originalNetwork })
	networkAvailable = func(context.Context) bool { return true }

	lib, err := New(
		WithBasePath(t.TempDir()),
		WithArch("arm64"),
		WithOS("darwin"),
		WithProcessor("metal"),
		WithValidation(true),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := os.MkdirAll(lib.LibsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeVersionFile(lib.LibsPath(), defaultVersion, lib.Arch(), lib.OS(), lib.Processor()); err != nil {
		t.Fatal(err)
	}

	if _, err := lib.Download(t.Context(), nil); !errors.Is(err, download.ErrNoInstallRecord) {
		t.Errorf("Download() error = %v, want ErrNoInstallRecord", err)
	}
}

func TestChooseVersion(t *testing.T) {
	tests := []struct {
		name         string
		override     string
		allowUpgrade bool
		latest       string
		want         string
	}{
		{name: "default", want: defaultVersion},
		{name: "explicit", override: "master-900-explicit", allowUpgrade: true, latest: "master-999-latest", want: "master-900-explicit"},
		{name: "latest", allowUpgrade: true, latest: "master-999-latest", want: "master-999-latest"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := chooseVersion(tt.override, tt.allowUpgrade, tt.latest, defaultVersion); got != tt.want {
				t.Errorf("chooseVersion(): got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDownloadReplacesIncompatibleManagedVersion(t *testing.T) {
	originalNetwork := networkAvailable
	originalDownload := downloadLibraries
	t.Cleanup(func() {
		networkAvailable = originalNetwork
		downloadLibraries = originalDownload
	})
	networkAvailable = func(context.Context) bool { return true }
	downloadLibraries = func(ctx context.Context, architecture, osName, processor, version, dest string, progress getter.ProgressTracker) error {
		if version != defaultVersion {
			t.Fatalf("download version: got %q, want %q", version, defaultVersion)
		}
		return os.WriteFile(filepath.Join(dest, "libstable-diffusion.dylib"), []byte(version), 0o644)
	}

	for _, installed := range []string{
		"master-908-88411ef",
		"master-929-3f8527a@sha256:9c82e359dc51b80b8b598d803f6783364e64de0cd3887356e71b6f41bc7ffa2c",
		"master-1052-f5df5f8@sha256:f3ed77571fd835ec2b712733fabbf7fe8e7fbe1f7e46493779a2d829548e5d0a",
		"master-1088-32d516c@sha256:5f91839d47bc65edda35fafb9e6943db249c69c1d91f42f68d007c1eaa96770c",
		"master-1122-3b12781@sha256:87e0e9129ee82472c8f415db6bcf58c6198d7d282113db9731554ffedafc846b",
		"master-1171-f93d45b@sha256:8f7564514af5151ba20a04693ef3b375db9b4fdaa5a8ed4be026c200df1dadf9",
		"master-1218-1f84309@sha256:d3e0c33435481a453881c2825e7797429603a005d42152a12ab014c33e13aa28",
		"master-1254-25168e5@sha256:882fbc09f316fc462d89ffba0e363154014b3681f5864a40653eb5c032464fa0",
		"master-1288-addada6@sha256:4b770134c949541f7347c6ac8564c67281ef66fb7f5f62cedc930e782e5db4a0",
		"master-9999-fffffff",
	} {
		t.Run(installed, func(t *testing.T) {
			lib, err := New(
				WithBasePath(t.TempDir()),
				WithArch("arm64"),
				WithOS("darwin"),
				WithProcessor("metal"),
			)
			if err != nil {
				t.Fatalf("New() error = %v", err)
			}
			if err := os.MkdirAll(lib.LibsPath(), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := writeVersionFile(lib.LibsPath(), installed, lib.Arch(), lib.OS(), lib.Processor()); err != nil {
				t.Fatal(err)
			}
			if err := CheckCompatibility(lib.LibsPath()); err == nil {
				t.Fatalf("CheckCompatibility accepted %q", installed)
			}

			tag, err := lib.Download(t.Context(), nil)
			if err != nil {
				t.Fatalf("Download() error = %v", err)
			}
			if tag.Version != defaultVersion {
				t.Errorf("Version: got %q, want %q", tag.Version, defaultVersion)
			}
		})
	}
}

func TestCheckCompatibility(t *testing.T) {
	dir := t.TempDir()
	if err := CheckCompatibility(dir); err != nil {
		t.Fatalf("unmarked user build: %v", err)
	}
	tag, digest, err := download.ParsePinnedVersion(defaultVersion)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, version, hash string
		wantErr             bool
	}{
		{"matching", tag, digest, false},
		{"wrong digest", tag, "incorrect", true},
		{"wrong release", "master-9999-fffffff", digest, true},
	} {
		record := `{"version":1,"tag":"` + tt.version + `","manifest_sha256":"` + tt.hash + `","assets":[{}]}`
		if err := os.WriteFile(filepath.Join(dir, download.InstallRecordName), []byte(record), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := CheckCompatibility(dir); (err != nil) != tt.wantErr {
			t.Errorf("%s: got %v, wantErr %t", tt.name, err, tt.wantErr)
		}
	}
}

func TestDownloadOfflineRequiresCompatibleManagedVersion(t *testing.T) {
	originalNetwork := networkAvailable
	t.Cleanup(func() { networkAvailable = originalNetwork })
	networkAvailable = func(context.Context) bool { return false }

	lib, err := New(
		WithBasePath(t.TempDir()),
		WithArch("arm64"),
		WithOS("darwin"),
		WithProcessor("metal"),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := os.MkdirAll(lib.LibsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeVersionFile(lib.LibsPath(), "master-999-fffffff", lib.Arch(), lib.OS(), lib.Processor()); err != nil {
		t.Fatal(err)
	}

	if _, err := lib.Download(t.Context(), nil); err == nil {
		t.Fatal("Download() error = nil, want incompatible offline installation error")
	}
}

func TestExplicitRuntimeSelection(t *testing.T) {
	if _, err := New(WithArch("arm64"), WithOS("linux"), WithProcessor("cuda")); err == nil {
		t.Fatal("New() error = nil, want unsupported tuple error")
	}
	lib, err := New(WithArch("amd64"), WithOS("linux"), WithProcessor("rocm"))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if got := lib.Processor(); got != "rocm" {
		t.Errorf("Processor(): got %q, want rocm", got)
	}
}

func TestLinuxCUDASelection(t *testing.T) {
	for _, tt := range []struct {
		version    string
		capability string
		want       string
	}{
		{"12.8", "5.0", "cuda"},
		{"12.7", "8.6", "vulkan"},
		{"12.8", "3.7", "vulkan"},
	} {
		probes := runtimeProbes{
			cuda: func(_ context.Context, opSys string) bool {
				return compatibleCUDAOutput("0, GPU-123, "+tt.capability, "CUDA Version: "+tt.version, "", false, opSys)
			},
			vulkan: func(context.Context) bool { return true },
		}
		got, _, _ := selectRuntime(t.Context(), "amd64", "linux", "cuda", probes)
		if got != tt.want {
			t.Errorf("CUDA %s, compute %s: got %q, want %q", tt.version, tt.capability, got, tt.want)
		}
	}
}

func TestAutomaticRuntimeUnavailable(t *testing.T) {
	t.Setenv("KRONK_ARCH", "arm64")
	t.Setenv("KRONK_OS", "linux")
	t.Setenv("KRONK_PROCESSOR", "cpu")
	basePath := t.TempDir()

	if lib, err := New(WithBasePath(basePath)); !errors.Is(err, ErrNoSupportedRuntime) || lib != nil {
		t.Fatalf("New(): got (%v, %v), want (nil, ErrNoSupportedRuntime)", lib, err)
	}

	// A caller-managed library path remains authoritative on the same host.
	if _, err := New(WithBasePath(basePath), WithLibPath(t.TempDir())); err != nil {
		t.Errorf("New(custom path): got %v, want nil", err)
	}

	if _, err := New(WithBasePath(basePath), WithProcessor("cpu")); err == nil || errors.Is(err, ErrNoSupportedRuntime) {
		t.Errorf("New(explicit unsupported tuple): got %v, want a configuration error", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := New(WithBasePath(basePath), WithDetect(ctx, nil)); !errors.Is(err, context.Canceled) || errors.Is(err, ErrNoSupportedRuntime) {
		t.Errorf("New(canceled): got %v, want context.Canceled", err)
	}

	t.Setenv("KRONK_OS", "darwin")
	if _, err := New(WithBasePath(basePath)); err != nil {
		t.Errorf("New(supported host): got %v, want nil", err)
	}
}

func TestSupportedCombinationsCopy(t *testing.T) {
	first := SupportedCombinations()
	first[0].Arch = "changed"
	if got := SupportedCombinations()[0].Arch; got == "changed" {
		t.Fatal("SupportedCombinations returned shared storage")
	}
}

func TestExplicitPathRejectsInvalidVersionMarker(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, versionFile), []byte(`{"version":"813","arch":"arm64","os":"darwin","processor":"metal"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := New(WithLibPath(dir)); err == nil {
		t.Fatal("New() error = nil, want invalid version marker error")
	}
}

func TestExplicitPathIsCleaned(t *testing.T) {
	dir := t.TempDir()
	lib, err := New(WithLibPath(dir + string(filepath.Separator)))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if lib.Root() != filepath.Clean(dir) {
		t.Errorf("Root(): got %q, want %q", lib.Root(), filepath.Clean(dir))
	}
}

func TestDownloadInstallsStagedBundle(t *testing.T) {
	originalNetwork := networkAvailable
	originalDownload := downloadLibraries
	t.Cleanup(func() {
		networkAvailable = originalNetwork
		downloadLibraries = originalDownload
	})
	networkAvailable = func(context.Context) bool { return true }
	downloadLibraries = func(ctx context.Context, architecture, osName, processor, version, dest string, progress getter.ProgressTracker) error {
		return os.WriteFile(filepath.Join(dest, "libstable-diffusion.dylib"), []byte("native"), 0o644)
	}

	lib, err := New(
		WithBasePath(t.TempDir()),
		WithArch("arm64"),
		WithOS("darwin"),
		WithProcessor("metal"),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	tag, err := lib.Download(t.Context(), nil)
	if err != nil {
		t.Fatalf("Download() error = %v", err)
	}
	if tag.Version != defaultVersion {
		t.Errorf("Version: got %q, want %q", tag.Version, defaultVersion)
	}
	data, err := os.ReadFile(filepath.Join(lib.LibsPath(), "libstable-diffusion.dylib"))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(data) != "native" {
		t.Errorf("library contents: got %q, want native", data)
	}
	if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(lib.LibsPath()), ".metal.stage-*")); len(matches) != 0 {
		t.Errorf("staging directories: got %v, want none", matches)
	}
}

func TestDownloadFailurePreservesExistingInstall(t *testing.T) {
	originalNetwork := networkAvailable
	originalDownload := downloadLibraries
	t.Cleanup(func() {
		networkAvailable = originalNetwork
		downloadLibraries = originalDownload
	})
	networkAvailable = func(context.Context) bool { return true }
	downloadLibraries = func(ctx context.Context, architecture, osName, processor, version, dest string, progress getter.ProgressTracker) error {
		if err := os.WriteFile(filepath.Join(dest, "partial"), []byte("partial"), 0o644); err != nil {
			return err
		}
		return errors.New("download failed")
	}

	lib, err := New(
		WithBasePath(t.TempDir()),
		WithArch("arm64"),
		WithOS("darwin"),
		WithProcessor("metal"),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := os.MkdirAll(lib.LibsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(lib.LibsPath(), "existing.dylib")
	if err := os.WriteFile(existing, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := lib.Download(t.Context(), nil); err == nil {
		t.Fatal("Download() error = nil, want download failure")
	}
	data, err := os.ReadFile(existing)
	if err != nil {
		t.Fatalf("existing installation was removed: %v", err)
	}
	if string(data) != "keep" {
		t.Errorf("existing installation: got %q, want keep", data)
	}
	if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(lib.LibsPath()), ".metal.stage-*")); len(matches) != 0 {
		t.Errorf("staging directories: got %v, want none", matches)
	}
}

func TestDownloadHonorsCancellation(t *testing.T) {
	originalNetwork := networkAvailable
	originalDownload := downloadLibraries
	t.Cleanup(func() {
		networkAvailable = originalNetwork
		downloadLibraries = originalDownload
	})
	networkAvailable = func(context.Context) bool { return true }
	ctx, cancel := context.WithCancel(t.Context())
	downloadLibraries = func(ctx context.Context, architecture, osName, processor, version, dest string, progress getter.ProgressTracker) error {
		cancel()
		return errors.New("metadata request failed")
	}

	lib, err := New(
		WithBasePath(t.TempDir()),
		WithArch("arm64"),
		WithOS("darwin"),
		WithProcessor("metal"),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if _, err := lib.Download(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("Download() error = %v, want context.Canceled", err)
	}
}

func TestDownloadLatestVersionCancellationOverridesFallback(t *testing.T) {
	originalNetwork := networkAvailable
	originalLatest := latestVersion
	t.Cleanup(func() {
		networkAvailable = originalNetwork
		latestVersion = originalLatest
	})
	networkAvailable = func(context.Context) bool { return true }
	ctx, cancel := context.WithCancel(t.Context())
	latestVersion = func() (string, error) {
		cancel()
		return "", errors.New("latest version failed")
	}

	lib, err := New(
		WithBasePath(t.TempDir()),
		WithArch("arm64"),
		WithOS("darwin"),
		WithProcessor("metal"),
		WithAllowUpgrade(true),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := os.MkdirAll(lib.LibsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeVersionFile(lib.LibsPath(), defaultVersion, lib.Arch(), lib.OS(), lib.Processor()); err != nil {
		t.Fatal(err)
	}

	if _, err := lib.Download(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("Download() error = %v, want context.Canceled", err)
	}
}
