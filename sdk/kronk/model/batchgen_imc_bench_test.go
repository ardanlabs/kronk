package model_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// BenchmarkIMCChat measures a complete SDK request through the first generated
// token. Model loading, warmup and restoring the starting conversation are untimed.
func BenchmarkIMCChat(b *testing.B) {
	benchmarkIMCChat(b, false)
}

// BenchmarkIMCSnapshot times target capture separately because enabling the
// logger changes the allocation counts in BenchmarkIMCChat.
func BenchmarkIMCSnapshot(b *testing.B) {
	benchmarkIMCChat(b, true)
}

func benchmarkIMCChat(b *testing.B, measureSnapshot bool) {
	if testing.Short() {
		b.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		b.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 {
		b.Skip("Qwen3-0.6B-Q8_0 not downloaded")
	}
	if err := kronk.Init(); err != nil {
		b.Fatal(err)
	}

	// This single-slot benchmark waits for each Chat to complete. The log
	// interval includes synchronization, buffer preparation and target capture.
	var started time.Time
	var capture time.Duration
	log := func(_ context.Context, msg string, args ...any) {
		if msg != "start-slot" || len(args) < 2 || args[0] != "status" {
			return
		}
		switch args[1] {
		case "imc-snapshot-start":
			started = time.Now()
		case "imc-snapshot-done":
			capture += time.Since(started)
		}
	}
	opts := []model.Option{model.WithModelFiles(path.ModelFiles), model.WithContextWindow(8192),
		model.WithNSeqMax(1), model.WithQueueDepth(1), model.WithIMCSessionCapacity(1),
		model.WithIncrementalCache(true), model.WithCacheMinTokens(1), model.WithPrefillBatchSize(512),
		model.WithSpeculationMode(model.MustParseSpeculationMode("disabled"))}
	if measureSnapshot {
		opts = append(opts, model.WithLog(log))
	}
	krn, err := kronk.New(opts...)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			b.Errorf("unload: %v", err)
		}
	})

	user := model.TextMessage(model.RoleUser, strings.Repeat("The warehouse has five crates.\n", 512)+"How many crates?")
	base := model.D{"messages": model.Messages(user), "max_tokens": 1, "temperature": 0.0, "seed": uint32(42), "enable_thinking": false}
	for _, scenario := range []string{"ignore", "rebuild", "exact", "read-only", "append"} {
		b.Run(scenario, func(b *testing.B) {
			ctx := b.Context()
			chat := func(request model.D) *model.Usage {
				resp, err := krn.Chat(ctx, request)
				if err != nil {
					b.Fatal(err)
				}
				if resp.Usage == nil || resp.Usage.CompletionTokens != 1 {
					b.Fatalf("expected one generated token, got usage %+v", resp.Usage)
				}
				return resp.Usage
			}
			request := base.Clone()
			var setup func()
			switch scenario {
			case "ignore":
				request["imc_ignore"] = true
			case "rebuild":
				// Replace the only checkpoint, then displace the slot's live
				// sequence so even a common template prefix cannot be reused.
				other := base.Clone()
				other["messages"] = model.Messages(model.TextMessage(model.RoleUser, "What is the capital of France?"))
				ignore := other.Clone()
				ignore["imc_ignore"] = true
				setup = func() { chat(other); chat(ignore) }
			case "read-only":
				request["imc_readonly"] = true
			case "append":
				request["messages"] = model.Messages(user, model.TextMessage(model.RoleAssistant, "Five."),
					model.TextMessage(model.RoleUser, "How many remain after removing one?"))
				setup = func() { chat(base) }
			}
			chat(base)
			prefix := krn.IMCSessions()[0].Context
			if prefix == 0 {
				b.Fatal("warmup did not publish a checkpoint")
			}
			if setup != nil {
				setup()
			}
			chat(request)

			var prompt, reused int
			var ttft float64
			var snapshots time.Duration
			b.ReportAllocs()
			for b.Loop() {
				if setup != nil {
					b.StopTimer()
					setup()
					b.StartTimer()
				}
				capture = 0
				usage := chat(request)
				snapshots += capture
				cached := usage.PromptTokensDetails.CachedTokens
				switch scenario {
				case "ignore", "rebuild":
					if cached != 0 {
						b.Fatalf("reused %d tokens, want 0", cached)
					}
				case "append":
					if cached < prefix || cached >= usage.PromptTokens {
						b.Fatalf("append reused %d tokens, want at least %d and a fresh suffix", cached, prefix)
					}
				default:
					if cached != prefix {
						b.Fatalf("reused %d tokens, want %d", cached, prefix)
					}
				}
				prompt += usage.PromptTokens
				reused += cached
				ttft += usage.TimeToFirstTokenMS
			}
			b.ReportMetric(float64(prompt)/float64(b.N), "prompt-tokens/op")
			b.ReportMetric(float64(reused)/float64(b.N), "cached-tokens/op")
			if measureSnapshot {
				if (scenario == "append" || scenario == "rebuild") && snapshots == 0 {
					b.Fatal("no target snapshot observed")
				}
				b.ReportMetric(snapshots.Seconds()*1000/float64(b.N), "snapshot-ms/op")
			}
			b.ReportMetric(ttft/float64(b.N), "ttft-ms/op")
		})
	}
}
