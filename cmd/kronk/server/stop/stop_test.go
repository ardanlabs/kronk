package stop

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/ardanlabs/kronk/cmd/kronk/server/internal/detached"
	"github.com/spf13/cobra"
)

func TestDetachedStop(t *testing.T) {
	// A disposable copy of the same binary serves as the detached process.
	// Only an accepted request lets it exit successfully.
	if base := os.Getenv("KRONK_TEST_STOP_DIR"); base != "" {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		detached.Watch(ctx, base, uuid.MustParse(os.Getenv(detached.Env)), cancel)
		return
	}

	base := t.TempDir()
	path := pidFilePath(base)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	launch := func(id string) *exec.Cmd {
		child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDetachedStop$")
		child.Env = append(os.Environ(), "KRONK_TEST_STOP_DIR="+base, detached.Env+"="+id)
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if child.ProcessState == nil {
				if err := child.Wait(); err != nil {
					t.Logf("cleanup: %v", err)
				}
			}
		})
		return child
	}

	cmd := &cobra.Command{}
	cmd.Flags().String("base-path", base, "")
	id, otherID := uuid.NewV4().String(), uuid.NewV4().String()
	child, other := launch(id), launch(otherID)
	pid := strconv.Itoa(child.Process.Pid)
	otherPID := strconv.Itoa(other.Process.Pid)
	for _, tt := range []struct {
		name   string
		record string
	}{
		{"legacy", pid},
		{"malformed", pid + " bogus"},
		{"different launch", pid + " " + uuid.NewV4().String()},
		{"wrong PID", otherPID + " " + id},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tt.record), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			cmd.SetContext(ctx)
			if err := runLocal(cmd); err == nil || !strings.Contains(err.Error(), "identity mismatch") {
				t.Fatalf("stop: got %v, want identity mismatch", err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != tt.record {
				t.Fatalf("pid file: got %q, %v, want unchanged", data, err)
			}
		})
	}

	// Both children must survive the mismatches and accept their own requests.
	cmd.SetContext(ctx)
	for record, proc := range map[string]*exec.Cmd{pid + " " + id: child, otherPID + " " + otherID: other} {
		if err := os.WriteFile(path, []byte(record), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := runLocal(cmd); err != nil {
			t.Fatalf("stop matching launch: %v", err)
		}
		if err := proc.Wait(); err != nil {
			t.Fatalf("child exit: %v", err)
		}
	}
	if files, err := os.ReadDir(base); err != nil || len(files) != 0 {
		t.Fatalf("after stop: got %v, %v, want empty directory", files, err)
	}
}
