package kronk

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// The tests in this file reproduce admission and unload defects that the
// TLA+ model in .tla/admission predicts. Each asserts the correct behavior,
// so each fails against the current code and is skipped unless
// KRONK_KNOWN_ISSUES=1.
//
// They load a real model, because Model.Unload only fails once a batch
// engine is running. The model must already be in the local model store;
// nothing is downloaded.
//
//	KRONK_KNOWN_ISSUES=1 go test ./sdk/kronk/ -run TestKnownIssue -count=1

// knownIssueModel is the smallest generation model the test fixtures use.
const knownIssueModel = "unsloth/Qwen3-0.6B-Q8_0"

// skipKnownIssue skips a reproduction of a known defect unless the developer
// opted in with KRONK_KNOWN_ISSUES=1.
func skipKnownIssue(t *testing.T, issue, invariant string) {
	t.Helper()

	if os.Getenv("KRONK_KNOWN_ISSUES") == "1" {
		return
	}

	t.Skipf("known issue: %s; see .tla/admission/AdmissionKnown.cfg (%s)", issue, invariant)
}

// unloadLog records the "unload" and "batch-engine" log lines of a model so
// a test can tell how far Model.Unload got.
type unloadLog struct {
	mu    sync.Mutex
	lines []string
}

func (ul *unloadLog) log(_ context.Context, msg string, args ...any) {
	if msg != "unload" && msg != "batch-engine" {
		return
	}

	ul.mu.Lock()
	defer ul.mu.Unlock()

	ul.lines = append(ul.lines, strings.TrimSpace(msg+" "+fmt.Sprintln(args...)))
}

// take returns the lines recorded since the last call.
func (ul *unloadLog) take() []string {
	ul.mu.Lock()
	defer ul.mu.Unlock()

	lines := ul.lines
	ul.lines = nil

	return lines
}

// TestKnownIssueFailedUnloadLeavesDeadHandle: Unload on an idle handle with a
// context that is already done sets shutdownFlag, then fails in
// batchEngine.stop. The flag is never reset, so the handle refuses every
// request and every later Unload, and the native model is never freed.
//
// Tracked in https://github.com/ardanlabs/kronk/issues/1302
func TestKnownIssueFailedUnloadLeavesDeadHandle(t *testing.T) {
	skipKnownIssue(t, "a failed Unload leaves a handle that refuses requests and can never be freed", "MarkedMeansFreed")

	mdls, err := models.New()
	if err != nil {
		t.Skipf("model store not available: %v", err)
	}

	path, err := mdls.FullPath(knownIssueModel)
	if err != nil || len(path.ModelFiles) == 0 {
		t.Skipf("model %s not downloaded", knownIssueModel)
	}

	if err := Init(); err != nil {
		t.Skipf("llama.cpp libraries not available: %v", err)
	}

	var ul unloadLog

	krn, err := New(
		model.WithModelFiles(path.ModelFiles),
		model.WithContextWindow(512),
		model.WithNSeqMax(1),
		model.WithLog(ul.log),
	)
	if err != nil {
		t.Fatalf("load %s: %v", knownIssueModel, err)
	}

	// The public API cannot free a handle in this state: Kronk.Unload answers
	// "already unloaded" forever. Whatever the outcome, go around it and call
	// Model.Unload, which is a no-op when the model was freed properly.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		ul.take()

		if err := krn.model.Unload(ctx); err != nil {
			t.Errorf("cleanup: Model.Unload: %v", err)
			return
		}

		if lines := ul.take(); len(lines) > 0 {
			t.Logf("cleanup: Model.Unload had to free the native model itself:\n\t%s", strings.Join(lines, "\n\t"))
		}
	})

	tokenize := model.D{"input": "hello world"}

	if _, err := krn.Tokenize(t.Context(), tokenize); err != nil {
		t.Fatalf("tokenize before unload: %v", err)
	}

	ul.take()

	// -------------------------------------------------------------------------
	// Unload an idle handle with a context that is already done.

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	firstErr := krn.Unload(ctx)
	firstLines := ul.take()

	t.Logf("first Unload (cancelled context): err=%v", firstErr)
	t.Logf("first Unload log lines: %q", firstLines)

	if firstErr == nil {
		t.Log("first Unload succeeded; the failing path was not taken")
		return
	}

	// -------------------------------------------------------------------------
	// Record what the handle does now.

	_, tokErr := krn.Tokenize(t.Context(), tokenize)
	t.Logf("tokenize after failed Unload: err=%v", tokErr)

	chatCtx, chatCancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer chatCancel()

	_, chatErr := krn.Chat(chatCtx, model.D{
		"messages":   model.Messages(model.TextMessage(model.RoleUser, "Say hi.")),
		"max_tokens": 4,
	})
	t.Logf("chat after failed Unload: err=%v", chatErr)

	krn.shutdown.Lock()
	flag := krn.shutdownFlag
	krn.shutdown.Unlock()
	t.Logf("shutdownFlag after failed Unload: %t", flag)

	// -------------------------------------------------------------------------
	// A failed Unload freed nothing, so a healthy Unload must still work.

	healthy, healthyCancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer healthyCancel()

	secondErr := krn.Unload(healthy)
	secondLines := ul.take()

	t.Logf("second Unload (healthy context): err=%v", secondErr)
	t.Logf("second Unload log lines: %q", secondLines)

	freed := slices.ContainsFunc(slices.Concat(firstLines, secondLines), func(line string) bool {
		return strings.Contains(line, "streams-drained")
	})

	if secondErr != nil {
		t.Errorf("second Unload: got error %q after the first Unload failed with %q; the handle refuses requests (tokenize: %v) and can no longer be unloaded", secondErr, firstErr, tokErr)
	}

	if !freed {
		t.Errorf("native model: Model.Unload never got past the wait for streams in either Unload call, so the llama context and model were not freed")
	}
}
