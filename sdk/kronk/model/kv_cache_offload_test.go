//go:build linux || darwin

package model

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestKVCacheOffload(t *testing.T) {
	if got := NewConfig().KVCacheOffload(); got != (KVCacheOffload{}) {
		t.Fatalf("default offload: got %+v, want disabled with no directory", got)
	}
	base := t.TempDir()
	t.Setenv("KRONK_BASE_PATH", base)
	for _, dir := range []string{"relative", "/tmp/invalid\x00path"} {
		cfg := NewConfig(WithModelFiles([]string{"model.gguf"}), WithKVCacheOffload(KVCacheOffload{Enabled: true, Directory: dir}))
		if err := validateConfig(t.Context(), cfg, nil); err == nil || !strings.Contains(err.Error(), "kv-cache-offload") {
			t.Errorf("directory %q: got %v, want path error", dir, err)
		}
	}

	for _, tt := range []struct {
		name, root, dir, want string
	}{
		{"environment", "", "", filepath.Join(base, "kv-cache-offload")},
		{"base path", filepath.Join(base, "other"), "", filepath.Join(base, "other", "kv-cache-offload")},
		{"custom", base, filepath.Join(base, "custom"), filepath.Join(base, "custom")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithBasePath(tt.root), WithKVCacheOffload(KVCacheOffload{Enabled: true, Directory: tt.dir}))
			ptr, err := cfg.prepareKVCacheOffload(4096)
			if err != nil {
				t.Fatal(err)
			}
			if got := unix.BytePtrToString(ptr); got != tt.want {
				t.Errorf("directory: got %q, want %q", got, tt.want)
			}
			if _, err := cfg.prepareKVCacheOffload(math.MaxInt64); err == nil || !strings.Contains(err.Error(), "insufficient disk space") {
				t.Errorf("oversized cache: got %v, want disk capacity error", err)
			}
			if entries, err := os.ReadDir(tt.want); err != nil || len(entries) != 0 {
				t.Errorf("directory after checks: got %v, %v, want empty directory", entries, err)
			}
		})
	}

	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := NewConfig(WithKVCacheOffload(KVCacheOffload{Enabled: true, Directory: file}))
	if _, err := cfg.prepareKVCacheOffload(4096); err == nil {
		t.Error("accepted a regular file as the offload directory")
	}
}
