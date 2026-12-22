package model_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestMTPIMCRollbackForks(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{
		"unsloth/Qwen4-35B-A3B-UD-Q2_K_XL",
		"unsloth/Qwen3.8-Flash-Next-UD-Q2_K_XL",
		"unsloth/gemma-4-E4B-it-Q4_K_M",
		"unsloth/gemma-4-26B-A4B-it-UD-Q4_K_M",
		"unsloth/NVIDIA-Nemotron-3.5-Super-VL-120B-A12B-UD-Q4_K_XL",
	} {
		type variant struct {
			name             string
			swaFull, offload bool
		}
		cases := []variant{{name: "swa-full=false"}, {name: "swa-full=true", swaFull: true}}
		if runtime.GOOS == "darwin" && id == "unsloth/Qwen4-35B-A3B-UD-Q2_K_XL" {
			cases = append(cases, variant{name: "kv-cache-offload", offload: true})
		}
		for _, tc := range cases {
			t.Run(id+"/"+tc.name, func(t *testing.T) {
				if runtime.GOOS == "linux" && id == "unsloth/Qwen4-35B-A3B-UD-Q2_K_XL" {
					t.Skip("Qwen4 rollback test disabled on Linux due to CI host memory exhaustion")
				}
				path, err := mdls.FullPath(id)
				if err != nil || len(path.ModelFiles) == 0 {
					t.Skip("target model not downloaded")
				}
				if err := kronk.Init(); err != nil {
					t.Fatal(err)
				}
				var mu sync.Mutex
				var restored int
				var seedLog []string
				log := func(_ context.Context, msg string, args ...any) {
					if msg == "kv-cache-offload" {
						t.Logf("offload: %v", args)
					}
					if msg == "request-lifecycle" {
						var seed, source any
						for i := 0; i+1 < len(args); i += 2 {
							switch args[i] {
							case "seed":
								seed = args[i+1]
							case "seed_source":
								source = args[i+1]
							}
						}
						if source != nil {
							mu.Lock()
							seedLog = append(seedLog, fmt.Sprintf("%v:%v", source, seed))
							mu.Unlock()
						}
					}
					if msg != "imc" {
						return
					}
					for i := 0; i+1 < len(args); i += 2 {
						if args[i] == "status" && args[i+1] == "rollback-checkpoint" {
							t.Logf("checkpoint: %v", args)
						}
						if args[i] == "status" && args[i+1] == "rollback-restored" {
							mu.Lock()
							restored++
							mu.Unlock()
						}
					}
				}
				var offload model.KVCacheOffload
				if tc.offload {
					offload.Enabled = true
					offload.Directory = filepath.Join(t.TempDir(), "sparse kv")
				}
				krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithDrafterFile(path.DraftFile),
					model.WithSpeculationMode(model.SpeculationMTP), model.WithSWAFull(tc.swaFull),
					model.WithKVCacheOffload(offload),
					model.WithFlashAttention(model.FlashAttentionEnabled),
					model.WithContextWindow(8192), model.WithNSeqMax(2), model.WithPrefillBatchSize(512),
					model.WithIncrementalCache(true), model.WithCacheMinTokens(64), model.WithLog(log))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := krn.Unload(context.Background()); err != nil {
						t.Error(err)
					}
					if offload.Enabled {
						if files, err := os.ReadDir(offload.Directory); err != nil || len(files) != 0 {
							t.Errorf("offload directory after unload: got %v, %v, want empty directory", files, err)
						}
					}
				})
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
				defer cancel()
				document := strings.Repeat("Archive record: the orchard has seven rows of trees and three irrigation channels.\n", 160) +
					"North code: COBALT-294\nSouth code: MAGENTA-731\n"
				request := func(direction string) model.D {
					return model.D{"messages": model.Messages(model.TextMessage(model.RoleUser,
						document+"\nWhat is the "+direction+" code? Reply with only its value.")),
						"temperature": 0, "top_k": 1, "seed": 73, "enable_thinking": false, "max_tokens": 64}
				}
				run := func(name string, d model.D, want string, cached bool) {
					t.Helper()
					response, err := krn.Chat(ctx, d)
					if err != nil {
						t.Errorf("%s: %v", name, err)
						return
					}
					if len(response.Choices) != 1 || response.Choices[0].Message == nil || strings.TrimSpace(response.Choices[0].Message.Content) != want {
						t.Errorf("%s: got %+v, want %s", name, response, want)
					}
					u := response.Usage
					if u == nil || u.DraftTokens == 0 || u.DraftAcceptedTokens == 0 || u.DraftDisableReason != "" {
						t.Errorf("%s: MTP did not stay active: %+v", name, u)
						return
					}
					if (u.PromptTokensDetails.CachedTokens > 0) != cached {
						t.Errorf("%s: got cached tokens %d, want cache reuse %t", name, u.PromptTokensDetails.CachedTokens, cached)
					}
					t.Logf("%s: cached=%d drafted=%d accepted=%d", name, u.PromptTokensDetails.CachedTokens, u.DraftTokens, u.DraftAcceptedTokens)
				}
				run("parent", request("north"), "COBALT-294", false)
				parent := krn.IMCSessions()
				for _, readonly := range []bool{false, true} {
					d := request("south")
					delete(d, "seed")
					d["imc_readonly"] = readonly
					run(fmt.Sprintf("fork-readonly=%t", readonly), d, "MAGENTA-731", true)
				}
				override := request("south")
				override["imc_readonly"] = true
				override["seed"] = 0
				run("fork-override", override, "MAGENTA-731", true)
				full := request("north")
				delete(full, "seed")
				full["imc_readonly"] = true
				run("full-after-override", full, "COBALT-294", true)
				mu.Lock()
				wantSeeds := []string{"provided:73", "session:73", "session:73", "provided:0", "session:73"}
				if !reflect.DeepEqual(seedLog, wantSeeds) {
					t.Errorf("got seeds %v, want %v", seedLog, wantSeeds)
				}
				mu.Unlock()
				cold := request("south")
				cold["imc_ignore"] = true
				run("cold-control", cold, "MAGENTA-731", false)
				miss := request("south")
				miss["messages"] = model.Messages(model.TextMessage(model.RoleUser,
					"An unrelated opening.\n"+document+"\nWhat is the south code? Reply with only its value."))
				miss["imc_readonly"] = true
				run("readonly-miss", miss, "MAGENTA-731", false)
				var wg sync.WaitGroup
				for _, readonly := range []bool{false, true} {
					wg.Go(func() {
						d := request("south")
						d["imc_readonly"] = readonly
						run(fmt.Sprintf("concurrent-readonly=%t", readonly), d, "MAGENTA-731", true)
					})
				}
				wg.Wait()
				if !reflect.DeepEqual(parent, krn.IMCSessions()) {
					t.Error("forks changed the parent IMC session")
				}
				mu.Lock()
				count := restored
				mu.Unlock()
				if count != 5 {
					t.Errorf("got %d rollback restores, want 5", count)
				}
				run("parent-after-forks", request("north"), "COBALT-294", true)
				appendRequest := request("north")
				appendRequest["messages"] = model.Messages(appendRequest["messages"],
					model.TextMessage(model.RoleAssistant, "COBALT-294"),
					model.TextMessage(model.RoleUser, "Again, what is the north code? Reply with only its value."))
				run("parent-append", appendRequest, "COBALT-294", true)
				parent = krn.IMCSessions()
				run("fork-after-append", request("south"), "MAGENTA-731", true)
				if !reflect.DeepEqual(parent, krn.IMCSessions()) {
					t.Error("fork after append changed the parent IMC session")
				}
				// A longer append moves the checkpoint past the original prompt.
				// Fork the new question to exercise its newly paired MTP state.
				for _, direction := range []string{"north", "south"} {
					d := request("north")
					d["messages"] = model.Messages(appendRequest["messages"], model.TextMessage(model.RoleAssistant, "COBALT-294"),
						model.TextMessage(model.RoleUser, strings.Repeat("Additional archive entry: the river flows through the valley.\n", 96)+
							"What is the "+direction+" code? Reply with only its value."))
					want := "COBALT-294"
					if direction == "south" {
						parent = krn.IMCSessions()
						want = "MAGENTA-731"
					}
					run("advanced-"+direction, d, want, true)
				}
				if !reflect.DeepEqual(parent, krn.IMCSessions()) {
					t.Error("fork at the advanced checkpoint changed the parent IMC session")
				}
			})
		}
	}
}

func TestClassicDraftSamplingTransitions(t *testing.T) {
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	target, err := mdls.FullPath("unsloth/Qwen3-1.7B-Q4_K_M")
	if err != nil || len(target.ModelFiles) == 0 {
		t.Skip("Qwen3-1.7B model not downloaded")
	}
	draft, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(draft.ModelFiles) == 0 {
		t.Skip("Qwen3-0.6B draft model not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	var summaryMu sync.Mutex
	var summary map[string]uint64
	var summaries int
	log := func(_ context.Context, msg string, args ...any) {
		fields := make(map[string]any)
		for i := 0; i+1 < len(args); i += 2 {
			if key, ok := args[i].(string); ok {
				fields[key] = args[i+1]
			}
		}
		if msg == "speculative" && fields["status"] == "target-rollback" {
			t.Error("unexpected per-round rollback log")
		}
		if msg == "batch-engine" && fields["status"] == "slot-finished" {
			summaryMu.Lock()
			summary, _ = fields["draft_target_rollbacks"].(map[string]uint64)
			summaries++
			summaryMu.Unlock()
		}
	}
	krn, err := kronk.New(model.WithModelFiles(target.ModelFiles),
		model.WithDraftModel(&model.DraftModelConfig{ModelFiles: draft.ModelFiles, NDraft: 4}),
		model.WithSpeculationMode(model.SpeculationClassic), model.WithNSeqMax(1),
		model.WithContextWindow(8192), model.WithPrefillBatchSize(512),
		model.WithCacheTypeK(model.GGMLTypeQ8_0), model.WithCacheTypeV(model.GGMLTypeQ8_0), model.WithLog(log))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})

	// All requests share the same model and slot. Repeated greedy requests
	// exercise the steady state; stochastic requests replace its sampler.
	for _, tc := range []struct {
		name        string
		temperature float64
		word        string
		cancel      bool
	}{
		{"greedy", 0, "ALPHA", false},
		{"greedy-reuse", 0, "BRAVO", false},
		{"stochastic", .7, "", false},
		{"greedy-after-stochastic", 0, "COPPER", false},
		{"cancel-stochastic", .7, "", true},
		{"greedy-after-cancellation", 0, "DELTA", false},
	} {
		before, ok := krn.BatchEngineSnapshot()
		if !ok {
			t.Fatal("missing generation diagnostics")
		}
		summaryMu.Lock()
		summary = nil
		summaries = 0
		summaryMu.Unlock()
		if !t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			prompt := "Explain how vegetable gardens recover from drought. Give concrete examples."
			if tc.word != "" {
				prompt = "Reply with only the uppercase word " + tc.word + ", without punctuation or explanation."
			}
			stream, err := krn.ChatStreaming(ctx, model.D{
				"messages":    model.Messages(model.TextMessage(model.RoleUser, prompt)),
				"temperature": tc.temperature, "seed": 42, "enable_thinking": false,
				"max_tokens": 128, "stream_options": model.D{"include_usage": true},
			})
			if err != nil {
				t.Fatal(err)
			}
			var text strings.Builder
			var usage *model.Usage
			var finished, cancelled bool
			deadline := time.NewTimer(time.Minute)
			defer deadline.Stop()
			for {
				select {
				case <-deadline.C:
					t.Fatal("stream did not terminate")
				case resp, ok := <-stream:
					if !ok {
						if tc.cancel {
							if !cancelled {
								t.Fatal("stream ended before cancellation during generation")
							}
							return
						}
						if !finished || usage == nil || usage.DraftTokens == 0 || strings.TrimSpace(text.String()) == "" {
							t.Fatalf("incomplete classic response: finished=%t usage=%+v text=%q", finished, usage, text.String())
						}
						if tc.word != "" && strings.TrimSpace(text.String()) != tc.word {
							t.Errorf("answer: got %q, want %q", text.String(), tc.word)
						}
						return
					}
					for _, choice := range resp.Choices {
						if choice.Delta != nil {
							text.WriteString(choice.Delta.Content)
						}
						if reason := choice.FinishReason(); reason != "" {
							if reason == model.FinishReasonError && !cancelled {
								t.Fatalf("generation error: %+v", choice)
							}
							finished = true
						}
					}
					if resp.Usage != nil {
						usage = resp.Usage
					}
					if tc.cancel && !cancelled && len(strings.Fields(text.String())) >= 12 {
						cancelled = true
						cancel()
					}
				}
			}
		}) {
			t.FailNow()
		}

		// Cancellation can close the public stream before the batch engine
		// finishes the slot. Wait for both its log and completed diagnostics.
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		ticker := time.NewTicker(time.Millisecond)
		var after model.BatchEngineSnapshot
		var gotSummary map[string]uint64
		var gotSummaries int
		for {
			summaryMu.Lock()
			gotSummary, gotSummaries = summary, summaries
			summaryMu.Unlock()
			after, ok = krn.BatchEngineSnapshot()
			if ok && gotSummaries > 0 && after.Iteration > before.Iteration && after.Slots[0].Phase == "idle" {
				break
			}
			select {
			case <-ctx.Done():
				ticker.Stop()
				cancel()
				t.Fatalf("%s: slot did not finish after stream ended", tc.name)
			case <-ticker.C:
			}
		}
		ticker.Stop()
		cancel()
		want := make(map[string]uint64)
		for strategy, total := range after.SpeculativeRollbacks {
			if count := total - before.SpeculativeRollbacks[strategy]; count > 0 {
				want[strategy] = count
			}
		}
		if gotSummaries != 1 || !maps.Equal(gotSummary, want) {
			t.Fatalf("%s: got %d summaries with counts %v, want one with %v", tc.name, gotSummaries, gotSummary, want)
		}
		if tc.name == "stochastic" && want["attention-suffix"] == 0 {
			t.Fatal("stochastic request did not exercise successful target rollback")
		}
		if len(after.Slots[0].SpeculativeRollbacks) != 0 {
			t.Fatalf("completed request retained per-slot rollback counts: %v", after.Slots[0].SpeculativeRollbacks)
		}
	}
}

func TestClassicDraftGeneratedSeedReplay(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	target, err := mdls.FullPath("unsloth/Qwen3-1.7B-Q4_K_M")
	if err != nil || len(target.ModelFiles) == 0 {
		t.Skip("Qwen3-1.7B model not downloaded")
	}
	draft, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(draft.ModelFiles) == 0 {
		t.Skip("Qwen3-0.6B draft model not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	var seedMu sync.Mutex
	var seed uint32
	var captured bool
	log := func(_ context.Context, msg string, args ...any) {
		if msg != "request-lifecycle" {
			return
		}
		fields := make(map[string]any)
		for i := 0; i+1 < len(args); i += 2 {
			if key, ok := args[i].(string); ok {
				fields[key] = args[i+1]
			}
		}
		if fields["seed_source"] == "generated" {
			seedMu.Lock()
			seed, captured = fields["seed"].(uint32)
			seedMu.Unlock()
		}
	}
	krn, err := kronk.New(model.WithModelFiles(target.ModelFiles),
		model.WithDraftModel(&model.DraftModelConfig{ModelFiles: draft.ModelFiles, NDraft: 4}),
		model.WithSpeculationMode(model.SpeculationClassic), model.WithNSeqMax(1),
		model.WithContextWindow(4096), model.WithPrefillBatchSize(256),
		model.WithIncrementalCache(false), model.WithLog(log),
		model.WithCacheTypeK(model.GGMLTypeQ8_0), model.WithCacheTypeV(model.GGMLTypeQ8_0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	request := model.D{
		"messages": model.Messages(model.TextMessage(model.RoleUser,
			"Explain how vegetable gardens recover from drought. Give concrete examples.")),
		"temperature": .7, "top_k": 40, "top_p": .9, "min_p": .05,
		"max_tokens": 96, "enable_thinking": false,
	}
	var original string
	for attempt := range 2 {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		resp, err := krn.Chat(ctx, request)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.Choices) != 1 || resp.Choices[0].Message == nil || resp.Choices[0].FinishReason() == model.FinishReasonError {
			t.Fatalf("incomplete response: %+v", resp)
		}
		if resp.Usage == nil || resp.Usage.DraftTokens <= 4 {
			t.Fatalf("expected multiple speculative rounds: usage=%+v", resp.Usage)
		}
		content := resp.Choices[0].Message.Content
		if attempt == 0 {
			original = content
			seedMu.Lock()
			replaySeed, ok := seed, captured
			seedMu.Unlock()
			if !ok {
				t.Fatal("generated master seed not captured")
			}
			request["seed"] = replaySeed
			continue
		}
		if content != original {
			t.Errorf("seed %v replay: got %q, want %q", request["seed"], content, original)
		}
	}
}

// TestMTPCompletionBoundaries exercises accepted EOG, explicit stop strings, and
// token limits on a reused slot. Finalizing a speculative stop must not emit a
// bonus token or leave state that contaminates the next request.
func TestMTPCompletionBoundaries(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"unsloth/Qwen3.8-Flash-Next-UD-Q2_K_XL", "unsloth/gemma-4-E4B-it-Q4_K_M"} {
		t.Run(id, func(t *testing.T) {
			path, err := mdls.FullPath(id)
			if err != nil || len(path.ModelFiles) == 0 || path.DraftFile == "" {
				t.Skip("matching target and MTP companion not downloaded")
			}
			if err := kronk.Init(); err != nil {
				t.Fatal(err)
			}
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithDrafterFile(path.DraftFile),
				model.WithContextWindow(2048), model.WithNSeqMax(1), model.WithPrefillBatchSize(128),
				model.WithIncrementalCache(true), model.WithCacheMinTokens(1))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Error(err)
				}
			})
			for _, tc := range []struct {
				name, stop, want string
				limit            int
			}{
				{"EOG", "", "COPPER VIOLET", 256},
				{"stop-string", " VIOLET", "COPPER", 256},
				{"one-token", "", "", 1},
				{"EOG-after-limits", "", "COPPER VIOLET", 256},
			} {
				t.Run(tc.name, func(t *testing.T) {
					ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
					defer cancel()
					doc := model.D{
						"messages": model.Messages(model.TextMessage(model.RoleSystem, "Follow the final instruction exactly."),
							model.TextMessage(model.RoleUser, "Reply with exactly these words and nothing else: COPPER VIOLET")),
						"temperature": 0, "seed": 77, "max_tokens": tc.limit, "enable_thinking": false,
					}
					if tc.stop != "" {
						doc["stop"] = []string{tc.stop}
					}
					resp, err := krn.Chat(ctx, doc)
					if err != nil {
						t.Fatal(err)
					}
					if len(resp.Choices) != 1 || resp.Choices[0].Message == nil || resp.Usage == nil {
						t.Fatalf("incomplete response: %+v", resp)
					}
					if tc.limit == 1 {
						if resp.Usage.CompletionTokens != 1 || resp.Choices[0].FinishReason() != model.FinishReasonLength {
							t.Fatalf("token limit not respected: %+v", resp)
						}
						return
					}
					if got := strings.TrimSpace(resp.Choices[0].Message.Content); got != tc.want {
						t.Errorf("content: got %q, want %q", got, tc.want)
					}
					if tc.stop == "" && (resp.Usage.DraftTokens == 0 || resp.Usage.DraftAcceptedTokens == 0 || resp.Usage.DraftDisableReason != "") {
						t.Fatalf("MTP not active: %+v", resp.Usage)
					}
				})
			}
		})
	}
}

// TestResidentConversation uses public conversation messages, not manufactured
// token history. Continuation must avoid target/draft restoration and still
// produce the correct answer with speculation active.
func TestResidentConversation(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"unsloth/Qwen3-0.6B-Q8_0", "ggml-org/Inkling-2-Mini-Q8_0",
		"unsloth/Qwen3.8-Flash-Next-UD-Q2_K_XL", "unsloth/gemma-4-E4B-it-Q4_K_M"} {
		t.Run(id, func(t *testing.T) {
			path, err := mdls.FullPath(id)
			if err != nil || len(path.ModelFiles) == 0 {
				t.Skip("target model not downloaded")
			}
			if id != "unsloth/Qwen3-0.6B-Q8_0" && path.DraftFile == "" {
				t.Skip("matching speculative companion not downloaded")
			}
			speculation := model.SpeculationAuto
			if id == "ggml-org/Inkling-2-Mini-Q8_0" {
				speculation = model.SpeculationDFlash2
			}
			if err := kronk.Init(); err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var hits, restores int
			var systemPrefix bool
			var started, finished map[string]any
			var scheduled, prefilled map[string]any
			log := func(_ context.Context, msg string, args ...any) {
				if msg != "start-slot" && msg != "batch-engine" && msg != "request-lifecycle" && msg != "imc" {
					return
				}
				fields := make(map[string]any)
				for i := 0; i+1 < len(args); i += 2 {
					key, _ := args[i].(string)
					fields[key] = args[i+1]
				}
				mu.Lock()
				defer mu.Unlock()
				switch fields["status"] {
				case "plan-ready":
					systemPrefix = fields["match_reason"] == "system-cache-prefix"
				case "complete":
					if fields["stage_name"] == "schedule-job" {
						scheduled = fields
					}
				case "prefill-done":
					prefilled = fields
				case "slot-started":
					started = fields
				case "slot-finished":
					finished = fields
				case "imc-resident-hit":
					hits++
					t.Logf("resident: %v", fields)
				case "imc-restore-start", "imc-draft-restore-done":
					restores++
				case "imc-resident-miss":
					t.Logf("fallback: %v", fields)
				}
			}
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithDrafterFile(path.DraftFile),
				model.WithSpeculationMode(speculation),
				model.WithContextWindow(2048), model.WithNSeqMax(2), model.WithPrefillBatchSize(128),
				model.WithIncrementalCache(true), model.WithCacheMinTokens(1), model.WithLog(log))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Error(err)
				}
			})
			messages := model.Messages(model.TextMessage(model.RoleSystem, "Follow the final instruction exactly."),
				model.TextMessage(model.RoleUser, "Reply with exactly these words and nothing else: COPPER VIOLET"))
			for _, phase := range []string{"fresh", "other", "append", "repeat", "shorter", "divergent"} {
				requestMessages, want := messages, "COPPER VIOLET"
				if phase == "other" {
					// A speculative backend cannot rewind the first conversation
					// into this unrelated prompt. Preserve it in the other slot,
					// then select it again for append instead of first-available.
					if path.DraftFile == "" {
						continue
					}
					requestMessages = model.Messages(model.TextMessage(model.RoleUser,
						"Reply with exactly these words and nothing else: SILVER GOLD"))
					want = "SILVER GOLD"
				}
				mu.Lock()
				hits, restores = 0, 0
				systemPrefix = false
				started, finished = nil, nil
				scheduled, prefilled = nil, nil
				mu.Unlock()
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
				resp, err := krn.Chat(ctx, model.D{"messages": requestMessages, "enable_thinking": false,
					"temperature": 0, "seed": 77, "max_tokens": 256})
				cancel()
				if err != nil {
					t.Fatal(err)
				}
				if len(resp.Choices) != 1 || resp.Choices[0].Message == nil || strings.TrimSpace(resp.Choices[0].Message.Content) != want {
					t.Fatalf("%s response: got %+v, want %s", phase, resp, want)
				}
				if path.DraftFile != "" && (resp.Usage == nil || resp.Usage.DraftAcceptedTokens == 0 || resp.Usage.DraftDisableReason != "") {
					t.Fatalf("%s speculation inactive: %+v", phase, resp.Usage)
				}
				mu.Lock()
				gotHits, gotRestores := hits, restores
				plannedSystemPrefix := systemPrefix
				logs := []map[string]any{started, finished}
				queue, prefill := scheduled, prefilled
				mu.Unlock()
				duration := func(event map[string]any, key string) time.Duration {
					v, _ := event[key].(string)
					d, err := time.ParseDuration(v)
					if err != nil || d < 0 {
						t.Fatalf("%s: invalid %s: %q", phase, key, v)
					}
					return d
				}
				wait := duration(queue, "queue_wait")
				if duration(queue, "engine_pickup_wait")+duration(queue, "pending_slot_wait") != wait || queue["available_slots_at_pickup"] != 2 {
					t.Errorf("%s: inconsistent scheduling for two idle slots: %v", phase, queue)
				}
				ttft := duration(prefill, "ttft")
				if duration(prefill, "prepared_ttft") < wait+ttft || duration(prefill, "prefill_owner_wait") > ttft {
					t.Errorf("%s: inconsistent prefill timing: %v, %v", phase, queue, prefill)
				}
				cached := resp.Usage.PromptTokensDetails.CachedTokens
				source := "none"
				switch {
				case gotHits > 0:
					source = "resident"
				case gotRestores > 0 && plannedSystemPrefix:
					source = "system"
				case gotRestores > 0 || logs[1]["imc_match_kind"] == "read-only-hit":
					source = "checkpoint"
				}
				for _, fields := range logs {
					if fields["imc_cache_hit"] != (source != "none") || fields["imc_reuse_source"] != source || fields["imc_actual_reused_tokens"] != cached {
						t.Errorf("%s: want %s reuse of %d tokens, got %v", phase, source, cached, fields)
					}
				}
				if phase == "append" && (gotHits != 1 || gotRestores != 0) {
					t.Errorf("append execution: got %d resident hits and %d restores, want 1 and 0", gotHits, gotRestores)
				}
				switch phase {
				case "fresh":
					answer := resp.Choices[0].Message
					assistant := model.TextMessage(model.RoleAssistant, answer.Content)
					assistant["reasoning_content"] = answer.Reasoning
					messages = append(messages, assistant, model.TextMessage(model.RoleUser,
						"Again, reply with exactly these words and nothing else: COPPER VIOLET"))
				case "repeat":
					messages = messages[:2]
				case "shorter":
					messages = model.Messages(model.TextMessage(model.RoleUser,
						"The earlier request is unrelated. Reply with exactly these words and nothing else: COPPER VIOLET"))
				}
			}

			// Keep two streams active, cancel one, and verify that replacing
			// its sequence does not corrupt the other conversation's state.
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			cancelCtx, cancelStream := context.WithCancel(ctx)
			defer cancelStream()
			stream, err := krn.ChatStreaming(cancelCtx, model.D{
				"messages": model.Messages(model.TextMessage(model.RoleUser,
					"Write a long detailed explanation about growing vegetable gardens. Include many examples and continue for at least 1000 words.")),
				"temperature": 0, "seed": 77, "max_tokens": 1024, "enable_thinking": false,
				"reasoning_effort": model.ReasoningEffortNone,
				"stream_options":   model.D{"include_usage": true},
			})
			if err != nil {
				t.Fatal(err)
			}
			// Observe actual generated content before cancellation; reasoning
			// alone must not accidentally turn this into a prefill-only test.
			var generated strings.Builder
			var cancelID string
			var reasoningBytes int
			var lastResponse model.ChatResponse
			for response := range stream {
				lastResponse = response
				cancelID = response.ID
				for _, choice := range response.Choices {
					if choice.Delta != nil {
						generated.WriteString(choice.Delta.Content)
						reasoningBytes += len(choice.Delta.Reasoning)
					}
				}
				if len(strings.Fields(generated.String())) >= 12 {
					break
				}
			}
			if cancelID == "" || len(strings.Fields(generated.String())) < 12 {
				t.Fatalf("stream ended before cancellation during generation: content=%q reasoning_bytes=%d last_response=%+v usage=%+v", generated.String(), reasoningBytes, lastResponse, lastResponse.Usage)
			}
			other, err := krn.ChatStreaming(ctx, model.D{
				"messages": model.Messages(model.TextMessage(model.RoleUser,
					strings.Repeat("SILVER GOLD is this request's unique code. ", 80)+
						"Reply with exactly these words and nothing else: SILVER GOLD")),
				"temperature": 0, "seed": 77, "max_tokens": 256, "enable_thinking": false,
				"stream_options": model.D{"include_usage": true},
			})
			if err != nil {
				t.Fatal(err)
			}
			ticker := time.NewTicker(time.Millisecond)
			defer ticker.Stop()
			for {
				snapshot, ok := krn.BatchEngineSnapshot()
				active := 0
				var otherDecoded bool
				for _, slot := range snapshot.Slots {
					if slot.Phase != "idle" {
						active++
						if slot.RequestID != cancelID && (slot.PrefilledTokens > 0 || slot.IMCPreparedTokens > 0) {
							otherDecoded = true
						}
					}
				}
				if ok && active == 2 && otherDecoded {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("two execution slots with decoded state were not active before cancellation")
				case <-ticker.C:
				}
			}
			cancelStream()
			for range stream {
			}
			var otherText strings.Builder
			var otherUsage *model.Usage
			for response := range other {
				for _, choice := range response.Choices {
					if choice.Delta != nil {
						otherText.WriteString(choice.Delta.Content)
					}
					if choice.FinishReason() == model.FinishReasonError {
						t.Fatalf("other conversation failed after cancellation: %+v", choice)
					}
				}
				if response.Usage != nil {
					otherUsage = response.Usage
				}
			}
			if got := strings.TrimSpace(otherText.String()); got != "SILVER GOLD" {
				t.Fatalf("other conversation after cancellation: got %q, want SILVER GOLD", got)
			}
			if otherUsage == nil || (path.DraftFile != "" && (otherUsage.DraftAcceptedTokens == 0 || otherUsage.DraftDisableReason != "")) {
				t.Fatalf("other conversation usage: %+v", otherUsage)
			}
			resp, err := krn.Chat(ctx, model.D{
				"messages": model.Messages(model.TextMessage(model.RoleUser,
					"Reply with exactly these words and nothing else: COPPER VIOLET")),
				"temperature": 0, "seed": 77, "max_tokens": 256, "enable_thinking": false,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(resp.Choices) != 1 || resp.Choices[0].Message == nil || strings.TrimSpace(resp.Choices[0].Message.Content) != "COPPER VIOLET" {
				t.Fatalf("replacement after cancellation: got %+v, want COPPER VIOLET", resp)
			}
			if snapshot, ok := krn.BatchEngineSnapshot(); ok {
				t.Logf("successful speculative recovery counts: %v", snapshot.SpeculativeRollbacks)
			}
		})
	}
}

func TestDFlash2CachedConversation(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("ggml-org/Inkling-2-Mini-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 || path.DraftFile == "" {
		t.Skip("matching Inkling-2-Mini target and DFlash2 companion not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	var resumeMu sync.Mutex
	var resumes []string
	var batched, saved int
	var lastPrefill uint64
	var sharedPrefill bool
	appendCtx, cancelAppend := context.WithCancel(t.Context())
	defer cancelAppend()
	log := func(ctx context.Context, msg string, args ...any) {
		if msg == "start-slot" && ctx.Done() == appendCtx.Done() && len(args) >= 2 && args[0] == "status" && args[1] == "imc-snapshot-done" {
			cancelAppend()
		}
		if msg != "batch-engine" {
			return
		}
		var status, source string
		var iteration uint64
		var complete bool
		var rounds, drafted int
		var groups, rows, avoided int
		var stages int
		for i := 0; i+1 < len(args); i += 2 {
			switch args[i] {
			case "status":
				status, _ = args[i+1].(string)
			case "iteration":
				iteration, _ = args[i+1].(uint64)
			case "prefill_complete":
				complete, _ = args[i+1].(bool)
			case "draft_resume_source":
				source, _ = args[i+1].(string)
			case "draft_tokens":
				drafted, _ = args[i+1].(int)
			case "dflash2_rounds":
				rounds, _ = args[i+1].(int)
			case "dflash2_batched_injections":
				groups, _ = args[i+1].(int)
			case "dflash2_batched_injection_rows":
				rows, _ = args[i+1].(int)
			case "dflash2_injection_decodes_saved":
				avoided, _ = args[i+1].(int)
			case "dflash2_target_decode", "dflash2_proposal", "dflash2_selector", "dflash2_verify", "dflash2_injection", "dflash2_rollback":
				value, _ := args[i+1].(string)
				elapsed, err := time.ParseDuration(value)
				if err != nil || elapsed < 0 || elapsed == 0 && args[i] != "dflash2_rollback" {
					t.Errorf("%s: invalid timing %q", args[i], value)
				}
				stages++
			}
		}
		if status == "prefill-scheduled" && complete {
			resumeMu.Lock()
			sharedPrefill = iteration == lastPrefill
			lastPrefill = iteration
			resumeMu.Unlock()
		}
		if status == "slot-finished" {
			if drafted > 0 && (rounds <= 0 || rounds > drafted || stages != 6) || drafted == 0 && (rounds != 0 || stages != 0) {
				t.Errorf("DFlash2 timings: drafted=%d rounds=%d stages=%d", drafted, rounds, stages)
			}
			t.Logf("DFlash2 summary: %v", args)
			if groups > rounds || rows < groups || rows > 4*groups || avoided > groups {
				t.Errorf("invalid injection counts: rounds=%d groups=%d rows=%d saved=%d", rounds, groups, rows, avoided)
			}
			resumeMu.Lock()
			batched += groups
			saved += avoided
			resumes = append(resumes, source)
			resumeMu.Unlock()
		}
	}
	krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithDrafterFile(path.DraftFile),
		model.WithSpeculationMode(model.SpeculationDFlash2),
		model.WithContextWindow(2048), model.WithNSeqMax(2), model.WithPrefillBatchSize(128),
		model.WithPhysicalBatchSize(32), model.WithIncrementalCache(true), model.WithCacheMinTokens(1), model.WithLog(log))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	messages := model.Messages(
		model.TextMessage(model.RoleSystem, strings.Repeat("Background only. ", 70)+"Follow the final instruction exactly."),
		model.TextMessage(model.RoleUser, "Reply with exactly these words and nothing else: COPPER VIOLET"))
	for _, name := range []string{"fresh", "repeat", "append"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			response, err := krn.Chat(ctx, model.D{"messages": messages, "temperature": 0, "seed": 77, "max_tokens": 256})
			if err != nil {
				t.Fatal(err)
			}
			if len(response.Choices) != 1 || response.Choices[0].Message == nil || strings.TrimSpace(response.Choices[0].Message.Content) != "COPPER VIOLET" {
				t.Fatalf("incorrect response: %+v", response)
			}
			usage := response.Usage
			if usage == nil || usage.DraftTokens == 0 || usage.DraftAcceptedTokens == 0 || usage.DraftDisableReason != "" {
				t.Fatalf("DFlash2 did not stay active: %+v", usage)
			}
			if name != "fresh" && usage.PromptTokensDetails.CachedTokens == 0 {
				t.Error("request did not reuse the target prefix")
			}
			want := "fresh-prefill"
			if name != "fresh" {
				want = "restored-draft-kv"
			}
			resumeMu.Lock()
			defer resumeMu.Unlock()
			if len(resumes) != 1 || resumes[0] != want {
				t.Errorf("draft resume summaries: got %v, want [%s]", resumes, want)
			}
			resumes = resumes[:0]
		})
		if name == "repeat" {
			messages = append(messages, model.TextMessage(model.RoleAssistant, "COPPER VIOLET"),
				model.TextMessage(model.RoleUser, "Again, reply with exactly these words and nothing else: COPPER VIOLET"))
			// This turn never plans a proposal. The following eligible append
			// must still be able to restore the extended prompt's draft KV.
			t.Run("unsupported sampling", func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
				defer cancel()
				response, err := krn.Chat(ctx, model.D{"messages": messages, "temperature": 0, "seed": 77,
					"frequency_penalty": 0.5, "max_tokens": 1})
				if err != nil {
					t.Fatal(err)
				}
				if u := response.Usage; u == nil || u.DraftDisableReason != "unsupported-sampling" || u.DraftTokens != 0 {
					t.Fatalf("one-token request: got %+v, want unsupported-sampling without proposals", u)
				}
				resumeMu.Lock()
				resumes = resumes[:0]
				resumeMu.Unlock()
			})
		}
	}
	t.Run("retry after cancellation at target commit", func(t *testing.T) {
		turn := append(messages, model.TextMessage(model.RoleAssistant, "COPPER VIOLET"),
			model.TextMessage(model.RoleUser, "Repeat exactly: COPPER VIOLET COPPER VIOLET COPPER VIOLET"))
		d := model.D{"messages": turn, "temperature": 0, "seed": 77, "max_tokens": 16}
		if _, err := krn.Chat(appendCtx, d); !errors.Is(err, context.Canceled) {
			t.Fatalf("append: got %v, want context.Canceled", err)
		}
		response, err := krn.Chat(t.Context(), d)
		if err != nil {
			t.Fatal(err)
		}
		if u := response.Usage; u == nil || u.PromptTokensDetails.CachedTokens != u.PromptTokens-1 || u.DraftTokens == 0 || u.DraftDisableReason != "" {
			t.Fatalf("retry: got %+v, want exact cache hit with active drafting", u)
		}
	})
	t.Run("concurrent injection", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		var wg sync.WaitGroup
		for _, words := range []string{"COPPER VIOLET", "SILVER GREEN"} {
			wg.Go(func() {
				prompt := model.Messages(model.TextMessage(model.RoleUser, "Reply with exactly these words and nothing else: "+words))
				response, err := krn.Chat(ctx, model.D{"messages": prompt, "imc_ignore": true, "temperature": 0, "seed": 77, "max_tokens": 256})
				if err != nil {
					t.Error(err)
					return
				}
				if len(response.Choices) != 1 || response.Choices[0].Message == nil {
					t.Errorf("missing response for %s: %+v", words, response.Choices)
				} else if got := strings.TrimSpace(response.Choices[0].Message.Content); got != words {
					t.Errorf("response: got %q, want %q", got, words)
				}
				if u := response.Usage; u == nil || u.DraftTokens == 0 || u.DraftDisableReason != "" {
					t.Errorf("inactive DFlash2 for %s: %+v", words, u)
				}
			})
		}
		wg.Wait()
		resumeMu.Lock()
		defer resumeMu.Unlock()
		// Concurrent callers can run serially. Only a shared final prefill
		// guarantees both prompts are ready for the same generation round.
		if sharedPrefill && saved == 0 {
			t.Error("both prompts finished prefill together but never shared an injection")
		}
		if batched != 2*saved {
			t.Errorf("two-slot injection: got %d participations and %d saved decodes, want two participants per saved decode", batched, saved)
		}
	})
}
