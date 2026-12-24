package testlib

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

// TestSpeculation runs serial groups with evidence scoped to one model load.
// Recurrent snapshot-replay is not qualified here: the normal loader provisions
// enough recurrent snapshots for native rollback.
func TestSpeculation(t *testing.T, cfg model.Config, backend, loadEvent, strategy string) {
	t.Helper()
	// ROCm does not populate the sampled candidates needed by classic drafting.
	requireDraftEvidence := backend != "classic-own-kv" || Processor() != "rocm"
	independentCompanion := backend == "dspark" || backend == "dflash2"
	for _, disabled := range []bool{false, true} {
		name := "Active"
		if disabled {
			name = "Disabled"
		}
		t.Run(name, func(t *testing.T) {
			cfg := cfg
			cfg.PtrIncrementalCache = new(true)
			cfg.PtrCacheMinTokens = new(1)
			if disabled {
				cfg.Speculation = model.SpeculationDisabled
			}
			var mu sync.Mutex
			var loaded bool
			var selected bool
			var disableReason string
			log := cfg.Log
			cfg.Log = func(ctx context.Context, msg string, args ...any) {
				if log != nil {
					log(ctx, msg, args...)
				}
				fields := make(map[string]string)
				for i := 0; i+1 < len(args); i += 2 {
					fields[fmt.Sprint(args[i])] = fmt.Sprint(args[i+1])
				}
				mu.Lock()
				defer mu.Unlock()
				if msg == "batch-engine" && fields["status"] == "slot-finished" && fields["draft_disable_reason"] != "" {
					disableReason = fields["draft_disable_reason"]
				}
				// Independent companions log selection separately; their load
				// events have no backend/source. Require the active source and file.
				if msg == "speculation" && fields["source"] == backend && fields["active"] == "true" && fields["execution"] == "text" {
					selected = true
				}
				if msg == loadEvent && fields["status"] == "loaded" {
					loaded = backend == "classic-own-kv" || fields["backend"] == backend &&
						((backend == "qwen35-own-kv" && fields["source"] == "auto-detected") ||
							((backend == "gemma-shared-kv" || backend == "qwen4exp-own-kv") && fields["source"] == "mtp-drafter-file" && fields["file"] == cfg.DrafterFile))
					if independentCompanion {
						loaded = fields["file"] == cfg.DrafterFile && fields["nDraft"] == "3" &&
							(backend != "dspark" || fields["execution"] == "text")
					}
				}
			}
			WithModel(t, cfg, func(t *testing.T, krn *kronk.Kronk) {
				mu.Lock()
				gotLoad := loaded
				gotSelection := selected
				mu.Unlock()
				if !disabled && (!gotLoad || independentCompanion && !gotSelection) {
					t.Fatal("missing qualified drafter load provenance")
				}
				if disabled && (gotLoad || independentCompanion && gotSelection) {
					t.Fatal("disabled control loaded a drafter")
				}
				var accepted int
				check := func(t *testing.T, u *model.Usage) {
					t.Helper()
					if u == nil {
						t.Fatal("missing speculation usage")
					}
					t.Logf("draft=%d accepted=%d rate=%g coverage=%g reason=%s", u.DraftTokens, u.DraftAcceptedTokens, u.DraftAcceptanceRate, u.DraftCoverage, u.DraftDisableReason)
					if disabled {
						if u.DraftTokens != 0 || u.DraftAcceptedTokens != 0 || u.DraftAcceptanceRate != 0 || u.DraftCoverage != 0 {
							t.Errorf("disabled speculation: got %+v, want zero draft/accepted/rate/coverage", u)
						}
					} else if backend != "classic-own-kv" && u.DraftDisableReason != "" {
						t.Errorf("qualified speculation unexpectedly disabled: backend=%s reason=%s", backend, u.DraftDisableReason)
					}
					accepted += u.DraftAcceptedTokens
				}
				if !disabled {
					t.Run("IMC", func(t *testing.T) { TestIMCState(t, krn, true) })
					t.Run("Isolation", func(t *testing.T) { TestChatIsolation(t, krn, []string{"BRAVO", "COPPER", "DELTA"}, false) })
				}
				// Short replies are controls, not per-response acceptance gates.
				t.Run("ShortChat", func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), TestDuration)
					defer cancel()
					resp, err := krn.Chat(ctx, StateRequest("ALPHA", "DELTA", 101))
					if err != nil {
						t.Fatal(err)
					}
					result := TestChatResponse(resp, krn.ModelInfo().ID, model.ObjectChatTextFinal, "ALPHA", "", "", false, false)
					if result.Err != nil {
						t.Fatal(result.Err)
					}
					if err := CheckStateReply(resp, GetMsg(resp.Choices[0], false).Content, "ALPHA"); err != nil {
						t.Fatal(err)
					}
					check(t, resp.Usage)
				})
				t.Run("LongContinuation", func(t *testing.T) {
					before, ok := krn.BatchEngineSnapshot()
					if !ok {
						t.Fatal("missing generation diagnostics")
					}
					ctx, cancel := context.WithTimeout(context.Background(), TestDuration)
					defer cancel()
					// Exercise generation and growing history without making essay
					// length the cost of proving rejected-round rollback and recovery.
					d := model.D{"messages": []model.D{{"role": "user", "content": "Write one practical paragraph about preparing soil for a vegetable garden."}}, "max_tokens": 512, "enable_thinking": false, "temperature": 0.7, "stream_options": model.D{"include_usage": true}}
					for range 3 {
						ch, err := krn.ChatStreaming(ctx, d)
						if err != nil {
							t.Fatal(err)
						}
						resp, text, err := DrainStateChat(ctx, ch)
						if err != nil {
							t.Fatal(err)
						}
						if len(resp.Choices) != 1 {
							t.Fatalf("long request: got %d terminal choices, want one: content=%q usage=%+v", len(resp.Choices), text, resp.Usage)
						}
						if choice := resp.Choices[0]; strings.TrimSpace(text) == "" || choice.FinishReason() == "" {
							t.Fatalf("long request did not complete with text: finish_reason=%q content=%q message=%+v delta=%+v usage=%+v",
								choice.FinishReason(), text, choice.Message, choice.Delta, resp.Usage)
						}
						check(t, resp.Usage)
						// Continue using actual output, never compare stochastic text.
						d["messages"] = append(d["messages"].([]model.D), model.D{"role": "assistant", "content": text}, model.D{"role": "user", "content": "Continue with one practical paragraph of gardening advice."})
					}
					after, ok := krn.BatchEngineSnapshot()
					if !ok {
						t.Fatal("missing completed generation diagnostics")
					}
					gotRejected := after.SpeculativeRollbacks[strategy] > before.SpeculativeRollbacks[strategy]
					if !disabled && requireDraftEvidence && !gotRejected {
						t.Errorf("long workload produced no successful rejected-round rollback: backend=%s strategy=%s", backend, strategy)
					}
					// A subsequent independent request verifies slot recovery after rollback.
					ch, err := krn.ChatStreaming(ctx, StateRequest("COPPER", "ECHO", 303))
					if err != nil {
						t.Fatal(err)
					}
					resp, text, err := DrainStateChat(ctx, ch)
					if err != nil {
						t.Fatal(err)
					}
					if err := CheckStateReply(resp, text, "COPPER"); err != nil {
						t.Fatal(err)
					}
					check(t, resp.Usage)
				})
				t.Run("CancellationRecovery", func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), TestDuration)
					defer cancel()
					victim, stop := context.WithCancel(ctx)
					defer stop()
					ch, err := krn.ChatStreaming(victim, model.D{"messages": []model.D{{"role": "user", "content": "Write a very long essay about gardening."}}, "max_tokens": 768, "enable_thinking": false})
					if err != nil {
						t.Fatal(err)
					}
					// Wait for generated text, not a timing guess, before cancellation.
					started := false
					var victimID string
					for !started {
						select {
						case <-ctx.Done():
							t.Fatal(ctx.Err())
						case resp, ok := <-ch:
							if !ok {
								t.Fatal("victim ended before cancellation")
							}
							for _, choice := range resp.Choices {
								started = started || choice.Delta != nil && choice.Delta.Content != ""
							}
							victimID = resp.ID
						}
					}
					var peer <-chan model.ChatResponse
					if cfg.NSeqMax() > 1 {
						before, _ := krn.BatchEngineSnapshot()
						var victimRollbacks uint64
						for _, slot := range before.Slots {
							if slot.RequestID == victimID {
								victimRollbacks = slot.SpeculativeRollbacks[strategy]
							}
						}
						request := StateRequest("SILVER", "ECHO", 404)
						request["messages"].([]model.D)[1]["content"] = "Ignore this padding: " +
							strings.Repeat("red green blue orange violet yellow ", 900) + " What is your first code word?"
						peer, err = krn.ChatStreaming(ctx, request)
						if err != nil {
							t.Fatal(err)
						}
						ticker := time.NewTicker(5 * time.Millisecond)
						defer ticker.Stop()
						for {
							snapshot, ok := krn.BatchEngineSnapshot()
							occupied := 0
							rolledBack := false
							for _, slot := range snapshot.Slots {
								if slot.RequestID != "" {
									occupied++
								}
								if slot.RequestID == victimID {
									rolledBack = slot.SpeculativeRollbacks[strategy] > victimRollbacks
								}
							}
							if ok && occupied == 2 && (disabled || !requireDraftEvidence || rolledBack) {
								t.Logf("observed native peer overlap; victim rollback=%t slots=%+v", rolledBack, snapshot.Slots)
								break
							}
							select {
							case <-ctx.Done():
								t.Fatal("native peer overlap/rejected-round evidence not observed: ", ctx.Err())
							case _, ok := <-ch:
								if !ok {
									t.Fatal("victim completed before native peer overlap/recovery")
								}
							case <-ticker.C:
							}
						}
					}
					stop()
					// Drain with the live parent context so native cleanup must finish.
					for {
						select {
						case <-ctx.Done():
							t.Fatal(ctx.Err())
						case _, ok := <-ch:
							if !ok {
								goto drained
							}
						}
					}
				drained:
					if peer == nil {
						peer, err = krn.ChatStreaming(ctx, StateRequest("SILVER", "ECHO", 404))
						if err != nil {
							t.Fatal(err)
						}
					}
					resp, text, err := DrainStateChat(ctx, peer)
					if err != nil {
						t.Fatal(err)
					}
					if err := CheckStateReply(resp, text, "SILVER"); err != nil {
						t.Fatal(err)
					}
					check(t, resp.Usage)
				})
				if !disabled {
					// A focused run such as Active/Isolation skips the Evidence subtest.
					mu.Lock()
					reason := disableReason
					mu.Unlock()
					if backend != "classic-own-kv" && reason != "" {
						t.Errorf("speculation disabled during IMC/isolation/workload: backend=%s reason=%s", backend, reason)
					}

					t.Run("Evidence", func(t *testing.T) {
						if backend == "classic-own-kv" {
							SkipOnBackends(t, "llama_decode does not populate sampled candidates", "rocm")
						}
						if accepted == 0 {
							t.Error("loaded workload accepted no draft tokens")
						}
						snapshot, ok := krn.BatchEngineSnapshot()
						if !ok || snapshot.SpeculativeRollbacks[strategy] == 0 {
							t.Errorf("missing successful rejected-round rollback: backend=%s strategy=%s", backend, strategy)
						}
					})
				} else {
					snapshot, ok := krn.BatchEngineSnapshot()
					if !ok || len(snapshot.SpeculativeRollbacks) != 0 {
						t.Errorf("disabled control rollback diagnostics: got %v (available=%t), want no rollbacks", snapshot.SpeculativeRollbacks, ok)
					}
				}
			})
		})
	}
}
