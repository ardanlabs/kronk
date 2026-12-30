package model_test

import (
	"context"
	"fmt"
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

type imcBenchmark struct {
	krn      *kronk.Kronk
	capture  time.Duration
	deferred bool
}

func newIMCBenchmark(b testing.TB, measureSnapshot bool, overrides ...model.Option) *imcBenchmark {
	b.Helper()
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
	var bench imcBenchmark
	var started time.Time
	log := func(_ context.Context, msg string, args ...any) {
		if msg != "start-slot" || len(args) < 2 || args[0] != "status" {
			return
		}
		switch args[1] {
		case "imc-snapshot-start":
			started = time.Now()
		case "imc-snapshot-done":
			bench.capture += time.Since(started)
		case "imc-snapshot-deferred":
			bench.deferred = true
		}
	}
	opts := []model.Option{model.WithModelFiles(path.ModelFiles), model.WithContextWindow(8192),
		model.WithNSeqMax(1), model.WithQueueDepth(1), model.WithIMCSessionCapacity(1),
		model.WithIncrementalCache(true), model.WithCacheMinTokens(1), model.WithPrefillBatchSize(512),
		model.WithSpeculationMode(model.MustParseSpeculationMode("disabled"))}
	if measureSnapshot {
		opts = append(opts, model.WithLog(log))
	}
	krn, err := kronk.New(append(opts, overrides...)...)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			b.Errorf("unload: %v", err)
		}
	})
	bench.krn = krn
	return &bench
}

func (bench *imcBenchmark) chat(b testing.TB, request model.D) *model.Usage {
	bench.capture = 0
	bench.deferred = false
	resp, err := bench.krn.Chat(b.Context(), request)
	if err != nil {
		b.Fatal(err)
	}
	if resp.Usage == nil || resp.Usage.CompletionTokens != 1 {
		b.Fatalf("expected one generated token, got usage %+v", resp.Usage)
	}
	return resp.Usage
}

func benchmarkIMCChat(b *testing.B, measureSnapshot bool) {
	bench := newIMCBenchmark(b, measureSnapshot)

	user := model.TextMessage(model.RoleUser, strings.Repeat("The warehouse has five crates.\n", 512)+"How many crates?")
	base := model.D{"messages": model.Messages(user), "max_tokens": 1, "temperature": 0.0, "seed": uint32(42), "enable_thinking": false}
	for _, scenario := range []string{"ignore", "rebuild", "exact", "read-only", "append"} {
		b.Run(scenario, func(b *testing.B) {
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
				setup = func() { bench.chat(b, other); bench.chat(b, ignore) }
			case "read-only":
				request["imc_readonly"] = true
			case "append":
				request["messages"] = model.Messages(user, model.TextMessage(model.RoleAssistant, "Five."),
					model.TextMessage(model.RoleUser, "How many remain after removing one?"))
				setup = func() { bench.chat(b, base) }
			}
			bench.chat(b, base)
			prefix := bench.krn.IMCSessions()[0].Context
			if prefix == 0 {
				b.Fatal("warmup did not publish a checkpoint")
			}
			if setup != nil {
				setup()
			}
			bench.chat(b, request)

			var prompt, reused, deferred int
			var ttft float64
			var snapshots time.Duration
			b.ReportAllocs()
			for b.Loop() {
				if setup != nil {
					b.StopTimer()
					setup()
					b.StartTimer()
				}
				usage := bench.chat(b, request)
				snapshots += bench.capture
				if bench.deferred {
					deferred++
				}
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
				if (scenario == "rebuild" || scenario == "append" && deferred != b.N) && snapshots == 0 {
					b.Fatal("no target snapshot observed")
				}
				b.ReportMetric(float64(deferred)/float64(b.N), "deferred/op")
				b.ReportMetric(snapshots.Seconds()*1000/float64(b.N), "snapshot-ms/op")
			}
			b.ReportMetric(ttft/float64(b.N), "ttft-ms/op")
		})
	}
}

// BenchmarkIMCReplay compares the same append after displacing the live slot
// with either the latest checkpoint or its predecessor. Both paths publish
// the final prefix. The intermediate capture is the cost of keeping it current.
func BenchmarkIMCReplay(b *testing.B) {
	bench := newIMCBenchmark(b, true)
	displace := model.D{"messages": model.Messages(model.TextMessage(model.RoleUser, "Hello")), "max_tokens": 1, "imc_ignore": true, "enable_thinking": false}
	for _, repeats := range []int{64, 512, 1024} {
		user := model.TextMessage(model.RoleUser, strings.Repeat("The warehouse has five crates.\n", repeats)+"How many crates?")
		base := model.D{"messages": model.Messages(user), "max_tokens": 1, "temperature": 0.0, "seed": uint32(42), "enable_thinking": false}
		for _, tc := range []struct{ gap, suffix int }{
			{0, 0}, {16, 0}, {48, 0}, {112, 0}, {240, 0}, {496, 0},
			{0, 64}, {16, 64}, {48, 64}, {112, 64}, {240, 64}, {496, 64},
		} {
			b.Run(fmt.Sprintf("lines=%d/gapExtra=%d/suffixExtra=%d", repeats, tc.gap, tc.suffix), func(b *testing.B) {
				middle := base.Clone()
				messages := model.Messages(user, model.TextMessage(model.RoleAssistant, "Five."+strings.Repeat(" red", tc.gap)), model.TextMessage(model.RoleUser, "How many?"))
				middle["messages"] = messages
				next := base.Clone()
				next["messages"] = model.Messages(messages, model.TextMessage(model.RoleAssistant, "Five."+strings.Repeat(" blue", tc.suffix)), model.TextMessage(model.RoleUser, "How many remain?"))

				bench.chat(b, base)
				old := bench.krn.IMCSessions()[0].Context
				// Force publication even when resident appends can defer it.
				bench.chat(b, displace)
				bench.chat(b, middle)
				latest := bench.krn.IMCSessions()[0].Context
				bench.chat(b, displace)
				bench.chat(b, next)
				final := bench.krn.IMCSessions()[0].Context
				if old == 0 || latest <= old || final <= latest {
					b.Fatal("expected three increasing checkpoints")
				}

				var current, replay, saved float64
				order := [2]int{latest, old}
				for b.Loop() {
					for _, prefix := range order {
						bench.chat(b, base)
						if prefix == latest {
							bench.chat(b, displace)
							bench.chat(b, middle)
							if bench.capture == 0 {
								b.Fatal("missing intermediate capture")
							}
							saved += bench.capture.Seconds() * 1000
						}
						bench.chat(b, displace)
						usage := bench.chat(b, next)
						if got := usage.PromptTokensDetails.CachedTokens; got != prefix || bench.capture == 0 {
							b.Fatalf("restored %d tokens, want %d with a fresh final checkpoint (capture %v)", got, prefix, bench.capture)
						}
						if prefix == latest {
							current += usage.TimeToFirstTokenMS
						} else {
							replay += usage.TimeToFirstTokenMS
						}
					}
					order[0], order[1] = order[1], order[0]
				}
				b.ReportMetric(float64(old), "prefix-tokens")
				b.ReportMetric(float64(final-latest), "suffix-tokens")
				b.ReportMetric(float64(latest-old), "replay-tokens")
				b.ReportMetric(saved/float64(b.N), "snapshot-ms/op")
				b.ReportMetric((replay-current)/float64(b.N), "extra-ttft-ms/op")
			})
		}
	}
}
