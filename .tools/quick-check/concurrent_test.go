package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Exercise the real command/report/comparison with controlled SSE and server
// evidence. This validates the harness, not model quality or Kronk inference.
func TestQuickCheckTwoSlots(t *testing.T) {
	releaseTestRepo(t)
	for _, defect := range []string{"", "serialized", "wrong-recovery-slot", "no-survivor-progress", "missing-cancel-ack", "foreign-session", "arbitrary-output", "arbitrary-output-bad-evidence", "dspark", "dflash2", "resident", "dflash2-resident", "resident-wrong-owner", "rollback-system-peer", "rollback-system-cancel", "rollback-bad-system"} {
		t.Run(defect, func(t *testing.T) { checkTwoSlotFixture(t, defect) })
	}
}

func checkTwoSlotFixture(t *testing.T, defect string) {
	t.Helper()
	selector := "MoE/2s/IMC+/MTP+/img+"
	inkling := strings.HasPrefix(defect, "dflash2") || defect == "dspark"
	backend, alias := "dflash2", "QUICK-CHECK-2S"
	if defect == "dspark" {
		backend, alias = "dspark", "QUICK-CHECK-DSPARK-2S"
	}
	resident := strings.Contains(defect, "resident")
	rollback := !inkling && (resident || strings.HasPrefix(defect, "rollback"))
	if resident || rollback {
		selector = "MoE/2s/IMC+/MTP+/img-"
	}
	if inkling {
		selector = "Inkling-UD/2s/IMC+/DFlash2+/img-"
		if defect == "dspark" {
			selector = "Inkling-UD/2s/IMC+/DSpark+/img-"
		}
	}
	passing := defect == "" || defect == "arbitrary-output" || defect == "foreign-session" || inkling || defect == "resident"
	passing = passing || defect == "rollback-system-peer" || defect == "rollback-system-cancel"
	root := t.TempDir()
	logPath := filepath.Join(root, "server.log")
	serverLog, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer serverLog.Close()
	var mu sync.Mutex
	loaded, model, aCalls := false, "", 0
	active := map[int]bool{}
	var arrivals, prefills sync.WaitGroup
	arrivals.Add(2)
	prefills.Add(2)
	recoveryStarted := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if req.URL.Path != "/v1/chat/completions" {
			mu.Lock()
			defer mu.Unlock()
			switch req.URL.Path {
			case "/v1/liveness":
				fmt.Fprint(w, `{"vcs_revision":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","vcs_time":"2026-10-26T00:00:00Z","host":"fixture"}`)
			case "/v1/kronk/libs":
				fmt.Fprint(w, `{"current":"fixture"}`)
			case "/v1/devices":
				fmt.Fprint(w, `{"system_ram_bytes":64000,"gpu_total_bytes":64000,"unified_memory":true}`)
			case "/v1/tokenize":
				fmt.Fprint(w, `{"tokens":10000}`)
			case "/v1/kronk/models/ps":
				if loaded {
					json.NewEncoder(w).Encode([]map[string]any{{"id": model}})
				} else {
					fmt.Fprint(w, `[]`)
				}
			case "/v1/kronk/models/unload":
				loaded = false
				json.NewEncoder(w).Encode(map[string]string{"id": model, "status": "unloaded"})
			case "/v1/kronk/models/slots":
				var slots []map[string]any
				for _, id := range []int{7, 19} { // Do not assume slot IDs are 0/1.
					phase := "idle"
					if active[id] {
						phase = "generation"
					}
					slots = append(slots, map[string]any{"id": id, "phase": phase})
				}
				json.NewEncoder(w).Encode([]map[string]any{{"model_id": model, "mtp": !inkling, "ndraft": 3, "slots": slots}})
			default:
				metadata := map[string]string{"general.architecture": "qwen35moe", "qwen35moe.expert_count": "256"}
				if inkling {
					metadata = map[string]string{"general.architecture": "inkling2_loop", "inkling2_loop.expert_count": "256"}
				}
				json.NewEncoder(w).Encode(map[string]any{"has_projection": true, "model_config": map[string]any{"incremental-cache": true, "nseq-max": 2}, "metadata": metadata})
			}
			return
		}
		var body struct {
			Model     string    `json:"model"`
			Messages  []message `json:"messages"`
			MaxTokens int       `json:"max_tokens"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		wantBudget := 768
		if len(body.Messages) == 1 {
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
				for _, constraint := range []string{"60–80 words", "180 words", "four short paragraphs", "four paragraphs", "length and paragraph count"} {
					if inkling && bytes.Contains(text, []byte(constraint)) {
						t.Errorf("Inkling request retained counting constraint %q", constraint)
					}
				}
			}
			if !inkling && !strings.Contains(body.Messages[0].Content.(string), "Follow the requested length and paragraph count.") {
				t.Error("MTP system writing constraints changed")
			}
		}
		// Route by the initial conversation, never by arbitrary assistant output.
		text, _ := json.Marshal(body.Messages[:min(2, len(body.Messages))])
		isA := bytes.Contains(text, []byte("River"))
		phase, slot := "warmup", 7
		mu.Lock()
		model, loaded = body.Model, true
		if len(body.Messages) == 2 {
			phase, slot = "fresh-session", 19
			if isA {
				aCalls++
				phase, slot = []string{"cold", "replay", "recovery"}[aCalls-1], 7
				if phase == "recovery" && defect != "wrong-recovery-slot" {
					slot = 19
				}
			}
		} else if len(body.Messages) == 4 {
			phase = "append"
			if !isA {
				phase, slot = "peer-append", 19
			}
		} else if len(body.Messages) == 6 {
			phase = "survivor"
			if !isA {
				phase, slot = "cancel", 19
			}
		}
		active[slot] = true
		mu.Unlock()
		trace := strings.Split(req.Header.Get("Traceparent"), "-")[1]
		emit := func(msg, status string, fields map[string]any) {
			if fields == nil {
				fields = make(map[string]any)
			}
			fields["msg"], fields["status"], fields["trace_id"], fields["slot"] = msg, status, trace, slot
			if _, ok := fields["time"]; !ok {
				fields["time"] = time.Now().UTC().Format(time.RFC3339Nano)
			}
			mu.Lock()
			defer mu.Unlock()
			if err := json.NewEncoder(serverLog).Encode(fields); err != nil {
				t.Error(err)
			}
		}
		for _, stage := range []int{1, 2, 3} {
			emit("request-lifecycle", "complete", map[string]any{"stage": stage, "elapsed": "1ms", "queue_wait": "1ms"})
		}
		emit("request-lifecycle", "started", map[string]any{"stage": 4})
		stable := map[string]int{"cold": 10050, "replay": 10050, "fresh-session": 10070, "append": 10300, "peer-append": 10320, "survivor": 10600, "cancel": 10620, "recovery": 10050}[phase]
		reused := map[string]int{"replay": 10050, "fresh-session": 10000, "append": 10050, "peer-append": 10070, "survivor": 10300, "cancel": 10320, "recovery": 10000}[phase]
		media := !inkling && !resident && !rollback && phase != "warmup" && phase != "cold" && phase != "replay" && phase != "recovery"
		fork := rollback && (phase == "fresh-session" || phase == "recovery" || phase == "peer-append" && defect == "rollback-system-cancel")
		if fork {
			reused = 9538
		}
		if rollback && (phase == "peer-append" && !fork || phase == "cancel" && defect == "rollback-system-cancel") {
			reused = 10000
		}
		if phase == "peer-append" && defect == "rollback-bad-system" {
			reused = 10001
		}
		actualReused := reused
		residentHit := resident && (phase == "append" || phase == "peer-append" && !rollback)
		if residentHit {
			actualReused += 69 // Prior same-slot input (stable + 50) plus 19 decoded output tokens.
		}
		kind, reason := "append", "complete-prefix-append"
		switch phase {
		case "cold":
			kind, reason = "rebuild", "no-match"
		case "replay":
			kind, reason = "exact", "complete-prefix-equal"
		case "fresh-session", "recovery":
			reason = "system-cache-prefix"
		case "append":
			if media {
				kind, reason = "media-append", "text-prefix-media-append"
			}
		case "peer-append":
			if media {
				kind, reason = "media-append", "media-prefix-append"
			}
		case "survivor", "cancel":
			if media {
				kind, reason = "anchor", "media-prefix-text-replay"
			}
		}
		if fork {
			kind, reason = "read-only-hit", ""
		}
		if rollback && (phase == "peer-append" && !fork || phase == "cancel" && defect == "rollback-system-cancel") {
			reason = "system-cache-prefix"
		}
		if defect == "arbitrary-output-bad-evidence" && phase == "append" {
			kind, reason, reused = "append", "system-cache-prefix", 10000
		}
		if phase == "warmup" {
			if inkling {
				emit("speculation", "", map[string]any{"source": backend, "active": true, "execution": "text"})
				emit("draft-model-"+backend, "loaded", map[string]any{"file": backend + "-Inkling-2-Mini-UD-Q8_K_XL.gguf", "nDraft": 3, "nCtx": 16384})
			} else {
				emit("draft-model-mtp", "loaded", map[string]any{"backend": "qwen35-own-kv"})
			}
		}
		if phase != "warmup" {
			if phase == "cold" {
				emit("imc", "system-cache-published", map[string]any{"tokens": 10000})
				if rollback {
					emit("imc", "rollback-checkpoint", map[string]any{"position": 9538, "imc_cache_entry": 0})
				}
			}
			if media {
				count := 1
				if phase == "peer-append" || phase == "cancel" {
					count = 2
				}
				emit("imc-media-cache", "plan-ready", map[string]any{"match_kind": kind, "match_reason": reason, "media_count": count, "reusable_logical_position": reused, "replay_text_tokens": 50, "anchor_physical_kv": reused})
				emit("start-slot", "imc-cache-ready", map[string]any{"media": true, "next_logical_position": stable})
				if phase != "survivor" && phase != "cancel" {
					emit("imc-media-cache", "encoded-media-chunk", map[string]any{"tokens": 256})
					emit("imc-media-cache", "decoded-media-chunk", map[string]any{"decoded_tokens": 256})
				}
			} else if fork {
				emit("imc", "rollback-restored", map[string]any{"read_only": true, "position": 9538, "imc_cache_entry": 0})
				emit("imc", "plan-ready", map[string]any{"read_only": true, "match_kind": kind, "reusable_tokens": reused})
				emit("start-slot", "tokenized", map[string]any{"suffix_tokens": stable + 50 - reused})
			} else {
				emit("imc", "plan-ready", map[string]any{"match_kind": kind, "match_reason": reason, "stable_tokens": stable, "tail_tokens": 50, "reusable_tokens": reused, "extension_tokens": stable - reused})
			}
			for _, status := range []string{"imc-restore-done", "imc-snapshot-done", "imc-draft-restore-done", "imc-draft-snapshot-done"} {
				if fork && status != "imc-draft-restore-done" {
					continue
				}
				if residentHit && strings.Contains(status, "restore") {
					continue
				}
				emit("start-slot", status, nil)
			}
			if residentHit {
				emit("start-slot", "imc-resident-hit", map[string]any{"execution_source": "resident", "reused_input_tokens": actualReused, "input_tokens_to_decode": stable + 50 - actualReused, "fallback_position": reused, "stable_position": stable, "target_restore_calls": 0, "draft_restore_calls": 0})
			}
		}
		appendPair := phase == "append" || phase == "peer-append"
		if appendPair {
			arrivals.Done()
			arrivals.Wait()
		}
		fields := map[string]any{"ttft": "1ms"}
		if defect == "serialized" && phase == "peer-append" {
			fields["time"] = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
		}
		emit("batch-engine", "prefill-done", fields)
		if appendPair {
			prefills.Done()
			prefills.Wait()
		}
		answer := "River Alice Apple"
		if !isA && phase != "warmup" {
			answer = "Mountain Bob Lemon"
		}
		if phase == "append" || phase == "survivor" {
			answer = "River Alice Orange"
		}
		if phase == "peer-append" {
			answer = "Mountain Bob Cherry"
		}
		if media {
			animal := "giraffe"
			if phase == "peer-append" || phase == "cancel" {
				animal = "deer"
			}
			answer += " " + animal
		}
		if (defect == "arbitrary-output" || defect == "arbitrary-output-bad-evidence") && phase == "append" {
			answer = "This arbitrary answer omits the requested facts and describes a tiger."
		}
		if defect == "foreign-session" && phase == "peer-append" {
			answer += " River"
		}
		chunk := func(text string) {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", text)
			w.(http.Flusher).Flush()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if inkling && (phase == "survivor" || phase == "cancel") {
			// Inkling can reason until after its peer's answer has ended.
			// Cancellation must not wait for this request's answer content.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"Reviewing the current handover.\"}}]}\n\n")
			w.(http.Flusher).Flush()
		} else {
			chunk(answer)
		}
		if phase == "survivor" {
			select {
			case <-recoveryStarted:
				if defect != "no-survivor-progress" {
					if inkling {
						chunk(answer)
					}
					chunk(" Additional checks preserve this conversation.")
				}
			case <-req.Context().Done():
			}
		}
		if phase == "recovery" {
			close(recoveryStarted)
		}
		if phase == "cancel" {
			<-req.Context().Done()
		}
		drafts, accepted, coverage, resume := 10, 5, 0.5, "restored-draft-kv"
		if phase == "cold" || phase == "warmup" {
			resume = "fresh-prefill"
		}
		if residentHit {
			resume = "resident-sequence"
		}
		if fork {
			resume = "rollback-checkpoint"
		}
		emit("batch-engine", "slot-finished", map[string]any{"elapsed": "2ms", "imc_actual_reused_tokens": actualReused, "total_prompt": stable + 50, "output_tokens": 20, "draft_tokens": drafts, "draft_accepted_tokens": accepted, "draft_resume_source": resume})
		if resident && phase != "warmup" && phase != "cancel" && !fork && !(defect == "resident-wrong-owner" && phase == "replay") {
			hidden := 2048
			if inkling {
				hidden = 0
			}
			emit("finish-slot", "seq-retained", map[string]any{"resident_tokens": stable + 69, "next_position": stable + 69, "draft_position": stable + 69, "hidden_values": hidden})
		} else {
			emit("finish-slot", "seq-cleared", nil)
			emit("speculative", "draft-kv-cleared", nil)
		}
		terminal := "complete"
		if phase == "cancel" && defect != "missing-cancel-ack" {
			terminal = "cancel"
		}
		emit("request-lifecycle", terminal, map[string]any{"stage": 4, "elapsed": "3ms"})
		mu.Lock()
		active[slot] = false
		mu.Unlock()
		if phase != "cancel" {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":20,\"draft_tokens\":%d,\"draft_accepted_tokens\":%d,\"draft_coverage\":%g,\"prompt_tokens_details\":{\"cached_tokens\":%d}}}\n\ndata: [DONE]\n\n", stable+50, drafts, accepted, coverage, actualReused)
		}
	}))
	defer server.Close()
	out := filepath.Join(root, "output")
	err = run(options{host: server.URL, out: out, serverLog: logPath, timeout: 2 * time.Second, repetitions: 1, cells: []string{selector}})
	if (err == nil) != passing {
		t.Fatalf("selector=%s defect=%s: %v", selector, defect, err)
	}
	paths, _ := filepath.Glob(filepath.Join(out, "*", "summary.json"))
	if len(paths) != 1 {
		t.Fatal("expected one combined report", paths)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	var summary matrixSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatal(err)
	}
	wantFinding := map[string]string{
		"rollback-bad-system":  "unpublished fork continuation must reuse System prefix",
		"serialized":           "generation overlap on distinct slots",
		"wrong-recovery-slot":  "must start on cancelled slot",
		"no-survivor-progress": "continued content after peer cancellation",
		"missing-cancel-ack":   "server terminal status must be cancel",
		"resident-wrong-owner": "resident reuse from the preceding same-slot owner not attested",
	}[defect]
	executed := 0
	for _, cell := range summary.Cells {
		if cell.Status == "NOT_RUN" {
			continue
		}
		executed++
		if wantFinding != "" && !strings.Contains(strings.Join(cell.Findings, "\n"), wantFinding) {
			t.Fatalf("missing expected finding %q: %s", wantFinding, data)
		}
		if (cell.Status == "PASS") != passing || (passing && (len(cell.Repetitions) != 1 || len(cell.Repetitions[0].Results) != 8 || cell.Measurements["workload"]["elapsed_seconds"].Median <= 0)) {
			t.Fatalf("unexpected two-slot report: %s", data)
		}
		if passing && !inkling && cell.Measurements["workload"]["reference_seconds"].Median <= 0 {
			t.Fatal("calibrated two-slot cell must publish Normalized", string(data))
		}
		if inkling && (cell.Model != inklingModelID+"/"+alias || cell.MTPBackend != backend || cell.ReferenceTokens != (normalizationReference{}) || cell.Workload != "operations-inkling-ud-concurrent-v1") {
			t.Fatalf("incorrect two-slot Inkling fixture identity: %+v", cell)
		}
		if inkling {
			metrics := cell.Measurements["cancel"]
			if metrics["first_output_seconds"].Median <= 0 || metrics["first_content_seconds"].Samples != 0 {
				t.Fatalf("reasoning-only cancellation must aggregate output timing, not answer timing: %+v", metrics)
			}
			for _, phase := range cell.Repetitions[0].Results {
				if phase["phase"] != "cancel" {
					continue
				}
				first, _ := phase["first_output_seconds"].(float64)
				if first <= 0 || phase["first_content_seconds"] != nil {
					t.Fatalf("reasoning-only cancellation must report output timing, not answer timing: %+v", phase)
				}
			}
		}
		if strings.HasPrefix(defect, "arbitrary-output") {
			if len(cell.Repetitions) != 1 || len(cell.Repetitions[0].Results) != 8 || (cell.Measurements != nil) != passing {
				t.Fatalf("answer wording must not suppress timings; invalid execution evidence must: %s", data)
			}
			findings := cell.Repetitions[0].FindingsByCategory
			if len(findings["CONTENT"]) != 0 || len(findings["ISOLATION"]) != 0 || (len(findings["INFRASTRUCTURE"]) > 0) != (defect == "arbitrary-output-bad-evidence") {
				t.Fatalf("content and infrastructure findings must remain distinct: %+v", findings)
			}
			for _, phase := range cell.Repetitions[0].Results {
				if phase["phase"] == "cancel" || phase["phase"] == "recovery" {
					if phase["status"] != "PASS" {
						t.Fatalf("content finding interfered with cancellation/recovery: %+v", phase)
					}
				}
			}
		}
	}
	if executed != 1 || len(summary.Cells) != len(matrixCells) {
		t.Fatalf("expected one selected cell and remaining NOT_RUN entries: %s", data)
	}
	if passing {
		var comparison bytes.Buffer
		dir := filepath.Dir(paths[0])
		if err := compareCommand([]string{"-baseline", dir, "-candidate", dir, "-out", t.TempDir()}, &comparison); err != nil {
			t.Fatal("two-slot artifacts are not comparable", err, comparison.String())
		}
	}
}
