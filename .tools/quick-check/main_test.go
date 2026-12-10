package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// Controlled SSE and execution evidence exercise the command, not inference.
// Serial workloads cover continuation, image reuse, cancellation, and partial reports;
// configuration permutations are checked without replaying this fixture.
func TestQuickCheckCommand(t *testing.T) {
	releaseTestRepo(t)
	for _, defect := range []string{"", "benchmark-identity", "arbitrary-output", "foreign-session", "empty-output", "incomplete-response", "inactive-mtp", "server-error", "missing-draft-cleanup", "interrupt", "images", "images-no-publication", "images-rebuild", "dspark", "dflash2", "dflash2-wrong-backend", "dflash2-dspark-backend", "dflash2-missing-selection", "dflash2-wrong-file", "dflash2-wrong-depth", "dflash2-missing-restore", "dflash2-inactive", "resident", "dflash2-resident", "resident-missing-owner", "resident-bad-position", "resident-missing-hidden", "resident-cancel-retained", "resident-bad-reuse", "resident-restored", "qwen4", "qwen4-wrong-architecture", "qwen4-wrong-backend", "rollback", "rollback-missing-restore", "rollback-missing-draft", "rollback-published", "rollback-bad-reuse", "rollback-wrong-parent", "rollback-missing-source", "rollback-writable", "cancel-reset", "cancel-pipe", "cancel-write-error", "uncancelled-reset"} {
		t.Run(defect, func(t *testing.T) {
			identity := ""
			if defect == "benchmark-identity" {
				identity = "linux-vulkan"
			}
			t.Setenv("QUICK_CHECK_BENCHMARK_ID", identity)
			images := strings.HasPrefix(defect, "images")
			inkling := strings.HasPrefix(defect, "dflash2") || defect == "dspark"
			qwen4 := strings.HasPrefix(defect, "qwen4")
			resident := strings.Contains(defect, "resident")
			rollback := !images && !inkling
			wantPass := defect == "" || defect == "images" || defect == "benchmark-identity" || defect == "arbitrary-output" || defect == "foreign-session" || defect == "dflash2" || defect == "dspark" || defect == "resident" || defect == "dflash2-resident"
			wantPass = wantPass || defect == "qwen4" || defect == "rollback"
			wantPass = wantPass || defect == "cancel-reset" || defect == "cancel-pipe"
			responseFailure := defect == "empty-output" || defect == "incomplete-response" || defect == "inactive-mtp" || defect == "dflash2-inactive"
			repetitions := 1
			if defect == "arbitrary-output" {
				repetitions = 2
			}
			root := t.TempDir()
			logPath := filepath.Join(root, "server.log")
			log, err := os.Create(logPath)
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			var mu sync.Mutex
			loaded, calls, cellCalls := false, 0, 0
			model := modelID
			cancelled := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if req.URL.Path != "/v1/chat/completions" {
					// Wait outside the mutex: the cancelled handler writes cleanup.
					mu.Lock()
					waitForCancel := calls >= 6
					mu.Unlock()
					if req.URL.Path == "/v1/kronk/models/slots" && waitForCancel {
						<-cancelled
					}
					mu.Lock()
					defer mu.Unlock()
					switch req.URL.Path {
					case "/v1/liveness":
						fmt.Fprint(w, `{"host":"actual-container","os":"linux","vcs_revision":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","vcs_time":"2026-10-26T00:00:00Z"}`)
					case "/v1/kronk/libs":
						fmt.Fprint(w, `{}`)
					case "/v1/devices":
						fmt.Fprint(w, `{"system_ram_bytes":34359738368,"gpu_total_bytes":17179869184,"unified_memory":false}`)
					case "/v1/tokenize":
						var body struct{ Input string }
						if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
							t.Error(err)
							return
						}
						last, absent := "Procedure 072", "Procedure 073"
						if inkling || qwen4 {
							last, absent = "Procedure 012", "Procedure 013"
						}
						if !strings.Contains(body.Input, last) || strings.Contains(body.Input, absent) {
							t.Errorf("incorrect fixed handbook for inkling=%t", inkling)
						}
						fmt.Fprint(w, `{"tokens":10000}`)
					case "/v1/kronk/models/ps":
						if loaded {
							json.NewEncoder(w).Encode([]map[string]string{{"id": model}})
						} else {
							fmt.Fprint(w, `[]`)
						}
					case "/v1/kronk/models/slots":
						json.NewEncoder(w).Encode([]map[string]any{{"model_id": model, "mtp": !inkling, "ndraft": 3, "slots": []map[string]any{{"id": 0, "phase": "idle"}}}})
					case "/v1/kronk/models/unload":
						loaded = false
						json.NewEncoder(w).Encode(map[string]string{"id": model, "status": "unloaded"})
					default:
						architecture := "qwen35moe"
						if qwen4 && defect != "qwen4-wrong-architecture" {
							architecture = "qwen4exp"
						}
						if inkling {
							architecture = "inkling2_loop"
						}
						json.NewEncoder(w).Encode(map[string]any{"has_projection": true, "metadata": map[string]string{"general.architecture": architecture, architecture + ".expert_count": "256"}, "model_config": map[string]bool{"incremental-cache": true}})
					}
					return
				}
				var body struct {
					Model     string
					Messages  []message
					MaxTokens int `json:"max_tokens"`
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				wantBudget := 384
				if body.Messages[0].Content == "Reply OK." {
					wantBudget = 8
				}
				if inkling {
					wantBudget = 2048
				}
				if body.MaxTokens != wantBudget {
					t.Errorf("request max_tokens: got %d, want %d", body.MaxTokens, wantBudget)
				}
				if len(body.Messages) > 1 {
					for _, msg := range body.Messages {
						if msg.Role == "assistant" {
							continue
						}
						text, _ := json.Marshal(msg.Content)
						for _, constraint := range []string{"60–80 words", "180 words", "four short paragraphs", "length and paragraph count"} {
							if inkling && bytes.Contains(text, []byte(constraint)) {
								t.Errorf("Inkling request retained counting constraint %q", constraint)
							}
						}
					}
					if !inkling && !strings.Contains(body.Messages[0].Content.(string), "Follow the requested length and paragraph count.") {
						t.Error("MTP system writing constraints changed")
					}
				}
				mu.Lock()
				model, loaded = body.Model, true
				phase := "warmup"
				if body.Messages[0].Content == "Reply OK." {
					cellCalls = 0
				} else {
					phase = []string{"cold", "replay", "append", "fresh-session", "cancel", "recovery"}[cellCalls%6]
					if phase == "cold" {
						cancelled = make(chan struct{})
					}
					cellCalls++
				}
				calls++
				mu.Unlock()
				if defect == "interrupt" && phase == "warmup" && calls > 7 {
					process, err := os.FindProcess(os.Getpid())
					if err != nil {
						t.Error(err)
						return
					}
					if err := process.Signal(os.Interrupt); err != nil {
						t.Error(err)
						return
					}
					<-req.Context().Done()
					return
				}
				trace := strings.Split(req.Header.Get("Traceparent"), "-")[1]
				emit := func(msg, status string, fields map[string]any) {
					if fields == nil {
						fields = map[string]any{}
					}
					fields["msg"], fields["status"], fields["trace_id"], fields["time"] = msg, status, trace, time.Now().UTC().Format(time.RFC3339Nano)
					mu.Lock()
					defer mu.Unlock()
					if err := json.NewEncoder(log).Encode(fields); err != nil {
						t.Error(err)
					}
				}
				stable, reused, kind, reason := 10500, 10193, "append", "complete-prefix-append"
				switch phase {
				case "warmup", "cold":
					stable, reused, kind, reason = 10193, 0, "rebuild", "no-complete-prefix"
				case "replay":
					stable, kind, reason = 10193, "exact", "complete-prefix-equal"
				case "fresh-session", "recovery":
					stable, reused, reason = 10223, 10120, "system-cache-prefix"
				case "cancel":
					reused = 10223
				}
				fork := rollback && (phase == "fresh-session" || phase == "cancel" || phase == "recovery")
				if defect == "rollback-writable" && phase == "fresh-session" {
					fork = false
				}
				if fork {
					reused, kind, reason = 9681, "read-only-hit", ""
				}
				if images {
					switch phase {
					case "replay":
						reason = "logical-plan-equal"
					case "append", "cancel":
						kind, reason = "anchor", "media-prefix-text-replay"
					}
					if defect == "images-rebuild" && (phase == "fresh-session" || phase == "recovery") {
						reused, kind, reason = 0, "rebuild", "no-match"
					}
				}
				for _, stage := range []int{1, 2, 3} {
					emit("request-lifecycle", "complete", map[string]any{"stage": stage, "elapsed": "1ms", "queue_wait": "0s"})
				}
				emit("request-lifecycle", "started", map[string]any{"stage": 4, "slot": 0})
				if phase == "warmup" {
					switch {
					case qwen4 && defect != "qwen4-wrong-backend":
						emit("draft-model-mtp-separate", "loaded", map[string]any{"backend": "qwen4exp-own-kv"})
					case defect == "dflash2-dspark-backend":
						emit("draft-model-dspark", "loaded", map[string]any{"file": "dspark-Inkling-2-Mini-UD-Q8_K_XL.gguf", "execution": "text", "nDraft": 3, "nCtx": 8192})
					case defect == "dspark":
						emit("draft-model-dspark", "loaded", map[string]any{"file": "dspark-Inkling-2-Mini-UD-Q8_K_XL.gguf", "execution": "text", "nDraft": 3, "nCtx": 8192})
						emit("speculation", "", map[string]any{"source": "dspark", "active": true, "execution": "text"})
					case inkling && defect != "dflash2-wrong-backend":
						file, depth := "dflash2-Inkling-2-Mini-UD-Q8_K_XL.gguf", 3
						if defect == "dflash2-wrong-file" {
							file = "dspark-Inkling-2-Mini-UD-Q8_K_XL.gguf"
						}
						if defect == "dflash2-wrong-depth" {
							depth = 7
						}
						emit("draft-model-dflash2", "loaded", map[string]any{"file": file, "nDraft": depth, "nCtx": 8192})
						if defect != "dflash2-missing-selection" {
							emit("speculation", "", map[string]any{"source": "dflash2", "active": true, "execution": "text"})
						}
					default:
						emit("draft-model-mtp", "loaded", map[string]any{"backend": "qwen35-own-kv"})
					}
				}
				boundary := 0
				if phase == "cold" || phase == "warmup" {
					boundary = 10120
				}
				if images && phase != "warmup" {
					anchor := 0
					if kind == "anchor" || kind == "exact" {
						anchor = reused + 256
					}
					emit("imc-media-cache", "plan-ready", map[string]any{"match_kind": kind, "match_reason": reason, "media_count": 1, "reusable_logical_position": reused, "replay_text_tokens": 7, "anchor_physical_kv": anchor})
					emit("start-slot", "imc-cache-ready", map[string]any{"media": true, "next_logical_position": stable})
					if anchor == 0 {
						emit("imc-media-cache", "encoded-media-chunk", map[string]any{"tokens": 256})
						emit("imc-media-cache", "decoded-media-chunk", map[string]any{"decoded_tokens": 256})
					}
				} else if fork {
					if phase != "fresh-session" || defect != "rollback-missing-restore" {
						entry := 0
						if phase == "fresh-session" && defect == "rollback-wrong-parent" {
							entry = 7
						}
						emit("imc", "rollback-restored", map[string]any{"read_only": true, "position": 9681, "imc_cache_entry": entry})
					}
					emit("imc", "plan-ready", map[string]any{"match_kind": kind, "read_only": true, "reusable_tokens": reused})
					emit("start-slot", "tokenized", map[string]any{"suffix_tokens": stable + 7 - reused})
				} else {
					emit("imc", "plan-ready", map[string]any{"match_kind": kind, "match_reason": reason, "stable_tokens": stable, "tail_tokens": 7, "reusable_tokens": reused, "extension_tokens": stable - reused, "system_boundary_tokens": boundary})
				}
				if rollback && phase == "cold" && defect != "rollback-missing-source" {
					emit("imc", "rollback-checkpoint", map[string]any{"position": 9681, "imc_cache_entry": 0})
				}
				if phase == "cold" && defect != "images-no-publication" {
					emit("imc", "system-cache-published", map[string]any{"tokens": 10120})
				}
				actualReused := reused
				if phase == "fresh-session" && defect == "rollback-bad-reuse" {
					actualReused++
				}
				if resident && phase == "append" {
					actualReused = 10280 // Continue replay's entire retained prefix, beyond the checkpoint's 10193.
					decode := stable + 7 - actualReused
					if defect == "resident-bad-reuse" {
						decode++
					}
					emit("start-slot", "imc-resident-hit", map[string]any{"slot": 0, "execution_source": "resident", "reused_input_tokens": actualReused, "input_tokens_to_decode": decode, "fallback_position": reused, "stable_position": stable, "target_restore_calls": 0, "draft_restore_calls": 0})
				}
				if reused > 0 && (!resident || phase != "append" || defect == "resident-restored") {
					if !fork {
						emit("start-slot", "imc-restore-done", nil)
					}
					if (defect != "dflash2-missing-restore" || phase != "append") && (defect != "rollback-missing-draft" || phase != "fresh-session") {
						emit("start-slot", "imc-draft-restore-done", nil)
					}
				}
				if phase != "replay" && (!fork || phase == "fresh-session" && defect == "rollback-published") {
					emit("start-slot", "imc-snapshot-done", nil)
					emit("start-slot", "imc-draft-snapshot-done", nil)
				}
				emit("batch-engine", "prefill-done", map[string]any{"ttft": "123ms"})
				answer := "River Alice Apple"
				if phase == "append" {
					answer = "River Alice Orange"
				}
				if phase == "fresh-session" {
					answer = "Mountain Bob Lemon"
					if defect == "foreign-session" {
						answer += " Alice"
					}
				}
				if images {
					animal := "giraffe"
					if phase == "fresh-session" || phase == "cancel" {
						animal = "deer"
					}
					answer += " " + animal
				}
				if defect == "arbitrary-output" && phase != "warmup" {
					answer = "This response deliberately omits the requested facts and describes a tiger."
				}
				if defect == "empty-output" && phase == "append" {
					answer = ""
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", answer)
				terminal, output := "complete", 90
				if phase == "cancel" {
					w.(http.Flusher).Flush()
					<-req.Context().Done()
					terminal, output = "cancel", 2
					code, message := "canceled", "context canceled"
					switch defect {
					case "cancel-reset":
						code, message = "internal", "chat-streaming-http: response already committed: write event: write tcp 127.0.0.1:11435->127.0.0.1:54106: write: connection reset by peer"
					case "cancel-pipe":
						code, message = "internal", "chat-streaming-http: response already committed: write event: write tcp 127.0.0.1:11435->127.0.0.1:54106: write: broken pipe"
					case "cancel-write-error":
						code, message = "internal", "chat-streaming-http: response already committed: write event: write tcp 127.0.0.1:11435->127.0.0.1:54106: write: i/o timeout"
					}
					emit("handled error during request", "", map[string]any{"level": "ERROR", "err": map[string]any{"error": map[string]string{"code": code, "message": message}}})
				}
				resume := "restored-draft-kv"
				if reused == 0 {
					resume = "fresh-prefill"
				}
				if resident && phase == "append" {
					resume = "resident-sequence"
				}
				if fork {
					resume = "rollback-checkpoint"
				}
				emit("batch-engine", "slot-finished", map[string]any{"total_prompt": stable + 7, "imc_actual_reused_tokens": actualReused, "output_tokens": output, "draft_tokens": 40, "draft_resume_source": resume, "elapsed": "2.345s"})
				retain := resident && phase != "warmup" && phase != "cancel" && !fork
				if defect == "resident-missing-owner" && phase == "replay" {
					retain = false
				}
				if defect == "resident-cancel-retained" && phase == "cancel" {
					retain = true
				}
				if retain {
					position, hidden := stable+87, 2048
					if inkling || (defect == "resident-missing-hidden" && phase == "append") {
						hidden = 0
					}
					if defect == "resident-bad-position" && phase == "append" {
						position--
					}
					emit("finish-slot", "seq-retained", map[string]any{"slot": 0, "resident_tokens": stable + 87, "next_position": position, "draft_position": stable + 87, "hidden_values": hidden})
				} else {
					emit("finish-slot", "seq-cleared", nil)
					if defect != "missing-draft-cleanup" || phase != "append" {
						emit("speculative", "draft-kv-cleared", nil)
					}
				}
				if defect == "server-error" && phase == "append" {
					emit("unexpected engine error", "", map[string]any{"level": "ERROR", "err": "test engine failure"})
				}
				if defect == "uncancelled-reset" && phase == "append" {
					emit("handled error during request", "", map[string]any{"level": "ERROR", "err": map[string]any{"error": map[string]string{"code": "internal", "message": "chat-streaming-http: response already committed: write event: write tcp 127.0.0.1:11435->127.0.0.1:54106: write: connection reset by peer"}}})
				}
				emit("request-lifecycle", terminal, map[string]any{"stage": 4, "slot": 0, "elapsed": "2.5s"})
				if phase == "cancel" {
					close(cancelled)
					return
				}
				finish, drafts := "stop", 40
				if defect == "incomplete-response" && phase == "append" {
					finish = "length"
				}
				if (defect == "inactive-mtp" || defect == "dflash2-inactive") && phase == "append" {
					drafts = 0
				}
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":%q}],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":90,\"draft_tokens\":%d,\"draft_coverage\":0.5,\"prompt_tokens_details\":{\"cached_tokens\":%d}}}\n\ndata: [DONE]\n\n", finish, stable+7, drafts, actualReused)
			}))
			defer server.Close()
			selection := []string{matrixCells[0].id}
			cellIndex := 0
			if qwen4 {
				cellIndex = 44
				selection = []string{matrixCells[cellIndex].id}
			}
			if images {
				cellIndex = 1
				selection = []string{matrixCells[cellIndex].id}
			}
			if inkling {
				cellIndex = 32
				if defect == "dspark" {
					cellIndex = 33
				}
				selection = []string{matrixCells[cellIndex].id}
			}
			if defect == "interrupt" {
				selection = append(selection, matrixCells[2].id)
			}
			out := filepath.Join(root, "output")
			err = run(options{host: server.URL, out: out, serverLog: logPath, timeout: time.Second, repetitions: repetitions, cells: selection})
			if (err == nil) != wantPass {
				t.Fatalf("unexpected command result: %v", err)
			}
			paths, _ := filepath.Glob(filepath.Join(out, "*", "summary.json"))
			if len(paths) != 1 {
				t.Fatal("expected one finalized report", paths)
			}
			data, err := os.ReadFile(paths[0])
			if err != nil {
				t.Fatal(err)
			}
			var summary matrixSummary
			if err := json.Unmarshal(data, &summary); err != nil {
				t.Fatal(err)
			}
			cell := summary.Cells[cellIndex]
			if qwen4 && wantPass {
				if cell.Model != qwen4ModelID+"/QUICK-CHECK" || cell.MTPBackend != "qwen4exp-own-kv" || cell.ReferenceTokens != (normalizationReference{}) || cell.Workload != "operations-qwen4-v1" {
					t.Fatalf("incorrect Qwen4 fixture identity: %+v", cell)
				}
				if _, ok := cell.Measurements["workload"]["reference_seconds"]; ok {
					t.Fatal("uncalibrated Qwen4 cell borrowed normalized timings")
				}
			}
			if inkling && wantPass {
				model, backend := inklingModelID+"/QUICK-CHECK", "dflash2"
				if defect == "dspark" {
					model, backend = model+"-DSPARK", "dspark"
				}
				if cell.Model != model || cell.MTPBackend != backend || cell.ReferenceTokens != (normalizationReference{}) || cell.Workload != "operations-inkling-ud-v1" {
					t.Fatalf("incorrect Inkling fixture identity: %+v", cell)
				}
				if _, ok := cell.Measurements["workload"]["reference_seconds"]; ok {
					t.Fatal("uncalibrated Inkling cell borrowed normalized timings")
				}
			}
			if summary.BenchmarkIdentity != identity || cell.BenchmarkIdentity != identity || summary.Machine["host"] != "actual-container" {
				t.Fatalf("lost benchmark identity or actual hostname: %s", data)
			}
			if defect == "interrupt" {
				if summary.Status != "INTERRUPTED" || cell.Status != "PASS" || cell.Measurements == nil || summary.Cells[2].Status != "FAIL" || summary.Cells[2].Measurements != nil || summary.Cells[3].Status != "NOT_RUN" {
					t.Fatalf("lost completed/partial cells: %s", data)
				}
			} else {
				if (cell.Status == "PASS") != wantPass || len(cell.Repetitions) != repetitions {
					t.Fatalf("unexpected verdict: %s", data)
				}
				results := cell.Repetitions[0].Results
				if defect == "qwen4-wrong-architecture" {
					if len(results) != 0 {
						t.Fatalf("wrong architecture reached inference workload: %s", data)
					}
				} else if responseFailure {
					if len(results) != 3 || cell.Measurements != nil || len(cell.Repetitions[0].FindingsByCategory["INFRASTRUCTURE"]) == 0 {
						t.Fatalf("invalid response accepted as a completed workload: %s", data)
					}
				} else if len(results) != 6 || ((!images || wantPass) && defect != "resident-cancel-retained" && defect != "rollback-missing-source" && defect != "cancel-write-error" && (results[4]["status"] != "PASS" || results[5]["status"] != "PASS")) {
					t.Fatalf("cancel/recovery probes lost: %s", data)
				}
				if defect == "arbitrary-output" && (cell.Measurements["workload"]["elapsed_seconds"].Samples != 2 || cell.Measurements["workload"]["reference_seconds"].Samples != 2 || len(cell.Findings) != 0 || results[2]["status"] != "PASS") {
					t.Fatalf("answer wording affected engine verdict or timing samples: %s", data)
				}
				if !wantPass && (cell.Measurements != nil || len(cell.Repetitions[0].FindingsByCategory["INFRASTRUCTURE"]) == 0) {
					t.Fatalf("invalid engine execution accepted: %s", data)
				}
				wantFinding := map[string]string{
					"rollback-writable":        "rollback checkpoint must serve the divergent conversation read-only",
					"rollback-missing-restore": "read-only rollback restore and prompt accounting not attested",
					"rollback-missing-draft":   "paired draft rollback continuation not attested",
					"rollback-published":       "rollback fork published or retained mutable cache state",
					"rollback-bad-reuse":       "read-only rollback restore and prompt accounting not attested",
					"rollback-wrong-parent":    "rollback source must match a previously published parent checkpoint",
					"rollback-missing-source":  "rollback source must match a previously published parent checkpoint",
					"qwen4-wrong-architecture": "fixture metadata must attest the selected Qwen4 MoE architecture",
					"qwen4-wrong-backend":      "MTP backend activation not attested",
					"cancel-write-error":       "cancel: unexpected server ERROR",
					"uncancelled-reset":        "append: unexpected server ERROR",
					"server-error":             "unexpected server ERROR", "missing-draft-cleanup": "draft cleanup not attested",
					"dflash2-wrong-backend": "DFlash2 backend activation not attested", "dflash2-missing-restore": "target restore and any required DFlash2 continuation not attested",
					"dflash2-dspark-backend": "DFlash2 backend activation not attested", "dflash2-missing-selection": "DFlash2 backend activation not attested",
					"dflash2-wrong-file": "DFlash2 backend activation not attested", "dflash2-wrong-depth": "DFlash2 backend activation not attested",
					"resident-missing-owner": "preceding same-slot owner not attested", "resident-bad-position": "successful resident target retention not attested",
					"resident-missing-hidden": "paired resident draft continuation not attested", "resident-cancel-retained": "successful resident target retention not attested",
					"resident-bad-reuse": "resident reuse accounting", "resident-restored": "restore-free continuation not attested",
				}[defect]
				if wantFinding != "" && !strings.Contains(strings.Join(cell.Findings, "\n"), wantFinding) {
					t.Fatalf("missing execution finding %q: %s", wantFinding, data)
				}
				if defect == "images-no-publication" && !strings.Contains(strings.Join(cell.Findings, "\n"), "cold: uncached image build and large System-prefix publication not attested") {
					t.Fatalf("cold image System publication not checked: %s", data)
				}
			}
			input, err := readComparison(filepath.Dir(paths[0]))
			if err != nil {
				t.Fatal("unreadable artifacts", err)
			}
			if defect == "arbitrary-output" {
				history := filepath.Join(root, "history.log")
				if err := recordReleaseStart(history, "v0.1.0", input); err != nil {
					t.Fatal(err)
				}
				var text bytes.Buffer
				if err := historyCommand([]string{"-out", out, "-history", history, "-release", "v0.2.0"}, &text); err != nil {
					t.Fatal("response wording blocked release timings", err)
				}
				if strings.Contains(text.String(), "Content warning:") {
					t.Fatal("comparison evaluated answer wording", text.String())
				}
				data, err := os.ReadFile(filepath.Join(out, "comparison.json"))
				if err != nil {
					t.Fatal(err)
				}
				var comparison matrixComparison
				if err := json.Unmarshal(data, &comparison); err != nil {
					t.Fatal(err)
				}
				for _, compared := range comparison.Cells {
					if compared.Cell != selection[0] {
						continue
					}
					for _, metric := range compared.Metrics {
						if metric.Candidate == nil || metric.Candidate.Samples != 2 || metric.Candidate.Median <= 0 {
							t.Fatalf("comparison discarded completed timings: %s", data)
						}
					}
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if loaded {
				t.Fatal("model left loaded")
			}
		})
	}
}

func TestQuickCheckModelConfig(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(os.Getenv("GITHUB_WORKSPACE"), "zarf", "kms", "tools_model_config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Models map[string]struct {
			Slots       int    `yaml:"nseq-max"`
			Context     int    `yaml:"context-window"`
			IMC         bool   `yaml:"incremental-cache"`
			Speculation string `yaml:"speculation"`
			Draft       struct {
				NDraft int `yaml:"ndraft"`
			} `yaml:"draft-model"`
			Sampling struct {
				Thinking        *bool  `yaml:"enable_thinking"`
				ReasoningEffort string `yaml:"reasoning_effort"`
			} `yaml:"sampling-parameters"`
		} `yaml:"models"`
	}
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	selected, err := selectedCells(nil)
	if err != nil || len(selected) != 60 {
		t.Fatal("default selection must include all 60 cells", selected, err)
	}
	for _, cell := range matrixCells {
		model := "unsloth/mtp-Qwen3.6-35B-A3B-UD-Q2_K_XL"
		if strings.HasPrefix(cell.id, "Dense/") {
			model = "ornith-ai/Ornith-1.5-9B-Q8_0"
		}
		contextWindow, speculation, disabledSuffix := 32768, "mtp", "-NO-MTP"
		if (report{ID: cell.id}).isQwen4() {
			model, contextWindow = "unsloth/Qwen4-35B-A3B-UD-Q2_K_XL", 8192
		}
		inkling := (report{ID: cell.id}).isInkling()
		if inkling {
			model = "unsloth/Inkling-2-Mini-UD-Q8_K_XL"
			contextWindow, speculation, disabledSuffix = 8192, "dflash2", "-NO-DRAFT"
			if (report{ID: cell.id}).draftMethod() == "DSpark" {
				speculation = "dspark"
			}
			if cell.images {
				t.Fatalf("%s: Inkling quick-check must be text only", cell.id)
			}
		}
		model += "/QUICK-CHECK"
		if speculation == "dspark" {
			model += "-DSPARK"
		}
		if cell.noCache {
			model += "-NO-IMC"
		}
		if cell.targetOnly {
			model += disabledSuffix
			speculation = "disabled"
		}
		slots := 1
		if cell.twoSlots {
			model += "-2S"
			slots = 2
		}
		cfg, ok := config.Models[model]
		if !selected[cell.id] || !ok || cfg.Slots != slots || cfg.Context != contextWindow || cfg.IMC == cell.noCache || cfg.Speculation != speculation || inkling && cfg.Draft.NDraft != 3 {
			t.Fatalf("%s: incorrect alias %s: %+v", cell.id, model, cfg)
		}
		if inkling && (cfg.Sampling.ReasoningEffort != "none" || cfg.Sampling.Thinking == nil || *cfg.Sampling.Thinking) {
			t.Fatalf("%s: bounded Inkling workload must disable reasoning: %+v", cell.id, cfg.Sampling)
		}
		if (report{ID: cell.id}).isQwen4() && (cfg.Sampling.ReasoningEffort != "off" || cfg.Sampling.Thinking == nil || *cfg.Sampling.Thinking) {
			t.Fatalf("%s: Qwen4 requires reasoning_effort off: %+v", cell.id, cfg.Sampling)
		}
	}
	selected, err = selectedCells([]string{matrixCells[16].id})
	if err != nil || len(selected) != 1 || !selected[matrixCells[16].id] {
		t.Fatal("explicit Dense selection expanded", selected, err)
	}
}

// A real local origin makes tag recognition deterministic without network mocks.
func releaseTestRepo(t *testing.T) func(...string) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	git := func(args ...string) string {
		t.Helper()
		data, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, data)
		}
		return strings.TrimSpace(string(data))
	}
	git("init", "--quiet")
	git("remote", "add", "origin", root)
	return git
}

func TestRunRetentionSafety(t *testing.T) {
	releaseTestRepo(t)
	out := t.TempDir()
	r := comparisonFixture([]float64{1, 4, 10})
	saved := filepath.Join(out, "new-aaaaaaa")
	if err := os.Rename(writeComparisonFixture(t, r), saved); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(saved, "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"saved_local_runs", "19990101T000000Z-1"} {
		if err := os.Mkdir(filepath.Join(out, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(saved, filepath.Join(out, "new-link")); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "server.log")
	if err := os.WriteFile(logPath, nil, 0644); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// Make finalization fail after output creation, before retention.
		paths, _ := filepath.Glob(filepath.Join(out, "20*", "tool.log"))
		for _, path := range paths {
			if err := os.Mkdir(filepath.Join(filepath.Dir(path), "summary.json"), 0755); err != nil && !os.IsExist(err) {
				t.Error(err)
			}
		}
		http.Error(w, "server unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	if err := run(options{host: server.URL, out: out, serverLog: logPath, timeout: time.Second, repetitions: 1, cells: []string{matrixCells[0].id}}); err == nil || !strings.Contains(err.Error(), "summary.json: is a directory") {
		t.Fatal("expected finalization failure")
	}
	after, err := os.ReadFile(filepath.Join(saved, "summary.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed finalization changed saved baseline", err)
	}
	for _, name := range []string{"saved_local_runs", "19990101T000000Z-1", "new-link"} {
		if _, err := os.Lstat(filepath.Join(out, name)); err != nil {
			t.Fatal("unmanaged output removed", name, err)
		}
	}
}

func TestReleaseHistory(t *testing.T) {
	paths := make([]string, 2)
	for i, tag := range []string{"v1.0.0", "v1.1.0"} {
		r := comparisonFixture([]float64{2, 6})
		r.ServerRevision = strings.Repeat([]string{"a", "b"}[i], 40)
		paths[i] = writeComparisonFixture(t, r)
		data, err := json.Marshal(releasePromotion{tag, r.ServerRevision})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(paths[i], "promotion.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "output")
	history := filepath.Join(filepath.Dir(out), "release-history-macos-metal.log")
	args := []string{"-baseline", paths[0], "-candidate", paths[1], "-out", out}
	for _, flag := range []string{"unknown", "no"} {
		var output bytes.Buffer
		if err := compareCommand(args, &output); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(history)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(data), "Release comparison:") != 1 || !bytes.Contains(data, []byte("v1.0.0 → v1.1.0")) || !bytes.Contains(data, []byte("References updated: "+flag+";")) || !bytes.Contains(data, []byte("Normalized (s)")) || bytes.Contains(data, []byte("WARNING")) {
			t.Fatalf("release history not updated in place: %s", data)
		}
		if !bytes.Contains(data, []byte("machine: test-machine; os: test-os;")) {
			t.Fatalf("release history missing recorded OS: %s", data)
		}
	}
	if err := os.WriteFile(history, []byte("broken"), 0644); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := compareCommand(args, &output); err == nil {
		t.Fatal("accepted corrupt history")
	}
	if data, err := os.ReadFile(history); err != nil || string(data) != "broken" {
		t.Fatal("overwrote corrupt history", err)
	}
	// A history write failure must not silently rotate the release baseline.
	baseline := filepath.Join(out, "release-v1.0.0")
	if err := os.Rename(paths[0], baseline); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(paths[1], filepath.Join(out, "new-bbbbbbb")); err != nil {
		t.Fatal(err)
	}
	if err := promoteCommand([]string{"-out", out, "-release", "v1.1.0", "-commit", strings.Repeat("b", 40)}, &bytes.Buffer{}); err == nil {
		t.Fatal("promotion ignored corrupt history")
	}
	if _, err := os.Stat(baseline); err != nil {
		t.Fatal("failed promotion removed previous release", err)
	}
	if _, err := os.Stat(filepath.Join(out, "release-v1.1.0")); !os.IsNotExist(err) {
		t.Fatal("failed promotion retained new release", err)
	}
}
