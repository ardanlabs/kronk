package model_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// TestIMCRollbackCancelledAppendIsNotRestored runs the cancelled trace of
// TestIMCRollbackAbandonedAppendDropsPoint against a loaded model: the partial
// state a cancelled append captured must not be restored into a later request
// whose prompt never contained that append, while the point of a completed
// append still is. It needs unsloth/Qwen3.5-0.8B-Q8_0 in the local model
// store.
func TestIMCRollbackCancelledAppendIsNotRestored(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3.5-0.8B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 {
		t.Skip("Qwen3.5-0.8B model not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}

	// The log is the only view of rollback points from outside the package.
	// It also cancels the first append at the moment its rollback point has
	// been captured, which is before the append's remaining chunks.
	var mu sync.Mutex
	var cancelWriter context.CancelFunc
	var checkpoints, restores []int
	log := func(_ context.Context, msg string, args ...any) {
		if msg != "imc" {
			return
		}
		var status string
		position := -1
		for i := 0; i+1 < len(args); i += 2 {
			switch args[i] {
			case "status":
				status = fmt.Sprint(args[i+1])
			case "position":
				fmt.Sscan(fmt.Sprint(args[i+1]), &position)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		switch status {
		case "rollback-checkpoint":
			checkpoints = append(checkpoints, position)
			if cancelWriter != nil {
				cancelWriter()
				cancelWriter = nil
			}
		case "rollback-restored":
			restores = append(restores, position)
		}
	}
	events := func() (captured, restored []int) {
		mu.Lock()
		defer mu.Unlock()
		return append([]int(nil), checkpoints...), append([]int(nil), restores...)
	}

	krn, err := kronk.New(model.WithModelFiles(path.ModelFiles),
		model.WithContextWindow(8192), model.WithNSeqMax(2), model.WithPrefillBatchSize(64),
		model.WithIncrementalCache(true), model.WithCacheMinTokens(64), model.WithLog(log))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()

	chat := func(ctx context.Context, messages []model.D, ignoreCache bool) (string, int, error) {
		resp, err := krn.Chat(ctx, model.D{"messages": messages, "imc_ignore": ignoreCache,
			"temperature": 0, "top_k": 1, "seed": 73, "enable_thinking": false, "max_tokens": 48})
		if err != nil {
			return "", 0, err
		}
		if len(resp.Choices) != 1 || resp.Choices[0].Message == nil || resp.Usage == nil {
			return "", 0, fmt.Errorf("unexpected response: %+v", resp)
		}
		return strings.TrimSpace(resp.Choices[0].Message.Content), resp.Usage.PromptTokensDetails.CachedTokens, nil
	}

	// Step 1: publish the base conversation, about 1,000 tokens.
	base := strings.Repeat("Archive record: the orchard has seven rows of trees and three irrigation channels.\n", 60) + "Acknowledge with OK."
	reply, _, err := chat(ctx, model.Messages(model.TextMessage(model.RoleUser, base)), false)
	if err != nil {
		t.Fatalf("base request: %v", err)
	}
	history := model.Messages(model.TextMessage(model.RoleUser, base), model.TextMessage(model.RoleAssistant, reply))
	built, _ := events()

	// Steps 2 and 3: a long append reaches its rollback boundary, beyond the
	// published prefix, and is cancelled there.
	long := "The vault code is COBALT-294. Remember the vault code.\n" +
		strings.Repeat("Additional archive entry: the river flows through the valley.\n", 70) + "What is the vault code?"
	writerCtx, stop := context.WithCancel(ctx)
	defer stop()
	mu.Lock()
	cancelWriter = stop
	mu.Unlock()
	if _, _, err := chat(writerCtx, model.Messages(history, model.TextMessage(model.RoleUser, long)), false); !errors.Is(err, context.Canceled) {
		t.Fatalf("long append: got %v, want it cancelled at its rollback point", err)
	}
	captured, _ := events()
	if len(captured) != len(built)+1 {
		t.Fatalf("long append: got rollback points %v after %v, want one more", captured, built)
	}
	stale := captured[len(captured)-1]

	// Step 4: a shorter append with different content is published past that
	// boundary. It is too short to capture a rollback point of its own.
	shared := "The vault code is MAGENTA-731. Remember the vault code.\n" +
		strings.Repeat("Ledger note: the mill grinds wheat for the nearby village.\n", 31)
	if _, cached, err := chat(ctx, model.Messages(history, model.TextMessage(model.RoleUser, shared+"Reply with OK.")), false); err != nil || cached == 0 {
		t.Fatalf("short append: got cached=%d err=%v, want an append to the published session", cached, err)
	}
	checkpointsBefore, _ := events()
	if len(checkpointsBefore) != len(captured) {
		t.Fatalf("short append: got rollback points %v, want none captured after %v", checkpointsBefore, captured)
	}

	// Step 5: a request that keeps the short append up to the old boundary
	// and changes its ending must not restore the cancelled append's state.
	fork := model.Messages(history, model.TextMessage(model.RoleUser, shared+"Write one sentence about what you remember from this conversation so far."))
	got, cached, err := chat(ctx, fork, false)
	if err != nil {
		t.Fatalf("fork: %v", err)
	}
	want, _, err := chat(ctx, fork, true)
	if err != nil {
		t.Fatalf("cold control: %v", err)
	}
	t.Logf("fork (cached=%d): %q", cached, got)
	t.Logf("cold control:      %q", want)

	captured, restored := events()
	for _, position := range restored {
		if position == stale {
			t.Errorf("fork restored the rollback point at %d that the cancelled append captured; that content was never published", stale)
		}
	}

	// Step 6: with no rollback point to use, the fork rebuilt its prompt in
	// the other session and published a point of its own, inside the base
	// conversation. The long append shares that much with the fork, so
	// repeating it restores the published point.
	if len(captured) != len(checkpointsBefore)+1 {
		t.Fatalf("fork: got rollback points %v after %v, want its rebuild to capture one more", captured, checkpointsBefore)
	}
	paired := captured[len(captured)-1]
	if _, _, err := chat(ctx, model.Messages(history, model.TextMessage(model.RoleUser, long)), false); err != nil {
		t.Fatalf("repeated long append: %v", err)
	}
	if _, after := events(); len(after) != len(restored)+1 || after[len(after)-1] != paired {
		t.Errorf("repeated long append: got rollback restores %v after %v, want one more at the published point %d", after, restored, paired)
	}
}
