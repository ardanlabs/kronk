package diagnose

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestCaptureHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	cmd := capture(ctx, commandSpec{name: os.Args[0], args: []string{"-test.run=^$"}})
	if !strings.Contains(cmd.Err, context.Canceled.Error()) {
		t.Fatalf("capture error: got %q, want context cancellation", cmd.Err)
	}
}

func TestCollectHonorsBasePath(t *testing.T) {
	// Isolate from any ambient configuration so only WithBasePath decides.
	t.Setenv("KRONK_LIB_PATH", "")
	t.Setenv("KRONK_BASE_PATH", "")

	base := t.TempDir()

	r, err := Collect(t.Context(), func(context.Context, string, ...any) {},
		WithBasePath(base),
		WithSkipBench(true),
	)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if !strings.HasPrefix(r.Llama.Root, base) {
		t.Fatalf("Llama.Root = %q, want it under base path %q", r.Llama.Root, base)
	}
}
