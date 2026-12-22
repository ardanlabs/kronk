//go:build linux || darwin

package model

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"golang.org/x/sys/unix"
)

// prepareKVCacheOffload checks the same create/unlink operations llama.cpp
// uses. Its sparse file can grow as pages are touched, so check free space
// for the full estimate rather than relying on ftruncate to reject a full disk.
func (cfg Config) prepareKVCacheOffload(required int64) (*byte, error) {
	dir := cfg.KVCacheOffload().Directory
	if dir == "" {
		dir = filepath.Join(defaults.BaseDir(cfg.BasePath), "kv-cache-offload")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create directory: %w", err)
	}

	f, err := os.CreateTemp(dir, "llama-kv-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary file: %w", err)
	}
	if err := errors.Join(os.Remove(f.Name()), f.Close()); err != nil {
		return nil, fmt.Errorf("clean up temporary file: %w", err)
	}

	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return nil, fmt.Errorf("check disk space in %q: %w", dir, err)
	}
	available := uint64(stat.Bavail) * uint64(stat.Bsize)
	if available < uint64(required) {
		return nil, fmt.Errorf("insufficient disk space in %q: need %d bytes, have %d", dir, required, available)
	}

	return unix.BytePtrFromString(dir)
}
