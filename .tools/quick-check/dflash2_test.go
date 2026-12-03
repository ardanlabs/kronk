package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only structured log fixtures are consumed here; no server or native inference.
func TestInklingBackendEvidence(t *testing.T) {
	for _, method := range []string{"DSpark", "DFlash2"} {
		for _, name := range []string{"valid", "reversed", "missing-load", "missing-selection", "inactive", "greedy-only", "wrong-file", "old-fixture", "wrong-depth", "missing-context", "foreign-trace", "other-backend", "target-only"} {
			t.Run(method+"/"+name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "server.log")
				file, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				initial, err := file.Stat()
				if err != nil {
					t.Fatal(err)
				}
				backend, other := strings.ToLower(method), "dspark"
				if backend == "dspark" {
					other = "dflash2"
				}
				selection := map[string]any{"trace_id": "warmup", "msg": "speculation", "source": backend, "active": true, "execution": "text"}
				load := map[string]any{"trace_id": "warmup", "msg": "draft-model-" + backend, "status": "loaded", "file": "/models/" + backend + "-Inkling-2-Mini-UD-Q8_K_XL.gguf", "nDraft": 3, "nCtx": 8192}
				r := report{ID: "Inkling-UD/1s/IMC+/" + method + "+/img-"}
				want := ""
				switch name {
				case "valid", "reversed":
					want = backend
				case "inactive":
					selection["active"] = false
				case "greedy-only":
					selection["execution"] = "greedy-text"
				case "wrong-file":
					load["file"] = "/models/" + other + "-Inkling-2-Mini-UD-Q8_K_XL.gguf"
				case "old-fixture":
					load["file"] = "/models/" + backend + "-Inkling-2-Mini-Q8_0.gguf"
				case "wrong-depth":
					load["nDraft"] = 7
				case "missing-context":
					delete(load, "nCtx")
				case "foreign-trace":
					load["trace_id"] = "foreign"
				case "other-backend":
					load["msg"] = "draft-model-" + other
					load["file"] = "/models/" + other + "-Inkling-2-Mini-UD-Q8_K_XL.gguf"
					selection["source"], want = other, other
				case "target-only":
					r.TargetOnly, want = true, backend
				}
				events := []map[string]any{selection, load}
				if name == "reversed" {
					events = []map[string]any{load, selection}
				}
				for _, event := range events {
					if name == "missing-load" && event["msg"] == "draft-model-"+backend || name == "missing-selection" && event["msg"] == "speculation" {
						continue
					}
					if err := json.NewEncoder(file).Encode(event); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := file.Seek(0, 0); err != nil {
					t.Fatal(err)
				}
				var captured bytes.Buffer
				c := client{traces: map[string]string{"warmup": "warmup"}, events: json.NewEncoder(&captured)}
				if err := collectEvidence(file, initial, path, &c, &r); err != nil {
					t.Fatal(err)
				}
				if r.MTPBackend != want {
					t.Fatalf("backend: got %q, want %q", r.MTPBackend, want)
				}
				findings := strings.Join(r.Findings, "\n")
				attested := want == backend
				if strings.Contains(findings, "backend activation not attested") == attested {
					t.Fatalf("unexpected activation findings: %s", findings)
				}
				if r.TargetOnly && !strings.Contains(findings, "target-only model loaded") {
					t.Fatalf("target-only load not rejected: %s", findings)
				}
			})
		}
	}
}

func TestDFlash2HistoricalIdentity(t *testing.T) {
	for _, method := range []string{"DSpark", "DFlash2"} {
		for _, targetOnly := range []bool{false, true} {
			sign, currentMode := "+", method+"+"
			if targetOnly {
				sign, currentMode = "-", "Draft-"
			}
			legacy := report{ID: "Inkling/2s/IMC+/" + method + sign + "/img-", TargetOnly: targetOnly, TwoSlots: true}
			if legacy.draftMethod() != method || !strings.Contains(legacy.cell(), method) {
				t.Fatalf("historical %s label changed: %+v", method, legacy)
			}
			if _, err := selectedCells([]string{legacy.ID}); err == nil {
				t.Fatal("archived selector must not run the new Unsloth fixture")
			}
			current := report{ID: "Inkling-UD/2s/IMC+/" + currentMode + "/img-"}
			if _, err := selectedCells([]string{current.ID}); err != nil {
				t.Fatal(err)
			}
			baseline := matrixInput{summary: matrixSummary{Status: "PASS"}, cells: map[string]comparisonInput{legacy.ID: {summary: runSummary{Status: "PASS"}}}}
			candidate := matrixInput{summary: matrixSummary{Status: "PASS"}, cells: map[string]comparisonInput{current.ID: {summary: runSummary{Status: "PASS"}}}}
			compared := compareMatrices("baseline", "candidate", baseline, candidate)
			if compared.Status != "NOT_RUN" || len(compared.Cells) != 2 {
				t.Fatalf("ggml and Unsloth fixtures must not share timing baselines: %+v", compared)
			}
			for _, cell := range compared.Cells {
				if cell.Status != "NOT_RUN" || len(cell.Metrics) != 0 {
					t.Fatalf("invented cross-fixture timing comparison: %+v", cell)
				}
			}
		}
	}
}

func TestDFlash2ResidentKVOnly(t *testing.T) {
	for _, hidden := range []int{0, 2048} {
		r := report{ID: "Inkling/1s/IMC+/DFlash2+/img-"}
		res := result{Phase: "append", Execution: execution{
			SequenceRetained: true, TerminalStatus: "complete", InputTokens: 100,
			ResidentTokens: 120, ResidentPosition: 120, ResidentDraft: 120, ResidentHidden: hidden,
		}}
		validateResidentExecution(&r, res)
		if (len(r.Findings) == 0) != (hidden == 0) {
			t.Fatalf("hidden values %d: unexpected findings %v", hidden, r.Findings)
		}
	}
}
