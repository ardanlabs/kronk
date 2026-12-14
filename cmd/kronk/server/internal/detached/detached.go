// Package detached coordinates shutdown between a detached server and the CLI.
package detached

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"uuid"
)

// Env passes the launch ID to the child independently of the PID file.
const Env = "KRONK_DETACHED_ID"

// Use the data directory for local IPC. The child derives its own address;
// even if a PID is recycled during stop, we never signal a process by number.
func requestPath(base string, pid int, id uuid.UUID) string {
	return filepath.Join(base, fmt.Sprintf("kronk.stop-%d-%s", pid, id))
}

// Watch cancels the server context only for this launch's stop request.
func Watch(ctx context.Context, base string, id uuid.UUID, cancel context.CancelFunc) {
	path := requestPath(base, os.Getpid(), id)
	tick := time.Tick(250 * time.Millisecond)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			if info, err := os.Lstat(path); err == nil && info.IsDir() {
				if err := os.Rename(path, path+".ack"); err == nil {
					cancel()
					return
				}
			}
		}
	}
}

// Stop waits for the matching server to claim the request. A timeout withdraws
// the request unless the server already claimed it.
func Stop(ctx context.Context, base string, pid int, id uuid.UUID) error {
	path := requestPath(base, pid, id)
	if err := os.Mkdir(path, 0o700); err != nil {
		return fmt.Errorf("request shutdown: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tick := time.Tick(50 * time.Millisecond)
	for {
		select {
		case <-ctx.Done():
			if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
				return errors.Join(fmt.Errorf("detached server identity mismatch or no response for PID %d: %w", pid, ctx.Err()), err)
			}
		case <-tick:
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				continue
			}
		}

		if err := os.Remove(path + ".ack"); err != nil {
			return fmt.Errorf("verify shutdown acknowledgment for PID %d: %w", pid, err)
		}
		return nil
	}
}
