package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestBlockedPeerEvidence(t *testing.T) {
	reader := slotDiagnostic{ID: 1, RequestID: "reader", Phase: "delivery", GeneratedTokens: 120}
	for _, tc := range []struct {
		name      string
		iteration uint64
		after     slotDiagnostic
		want      string
	}{
		{"parked", 12, reader, "exercised"},
		{"stale snapshot", 11, reader, "not exercised"},
		{"released", 12, slotDiagnostic{ID: 1, Phase: "idle"}, "not exercised"},
		{"reassigned", 12, slotDiagnostic{ID: 1, RequestID: "other", Phase: "delivery", GeneratedTokens: 120}, "not exercised"},
		{"resumed", 12, slotDiagnostic{ID: 1, RequestID: "reader", Phase: "delivery", GeneratedTokens: 121}, "not exercised"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var peer atomic.Bool
			server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					peer.Store(true)
					fmt.Fprint(w, `{"choices":[{"message":{"content":"PEER-ABC"},"finish_reason":"stop"}],"usage":{"prompt_tokens":11,"completion_tokens":4}}`)
					return
				}
				engine := engineDiagnostic{ModelID: "model", Iteration: 11, Slots: []slotDiagnostic{{Phase: "idle"}, reader}}
				if peer.Load() {
					engine.Iteration, engine.Slots[1] = tc.iteration, tc.after
				}
				if err := json.NewEncoder(w).Encode([]engineDiagnostic{engine}); err != nil {
					t.Error(err)
				}
			}))
			art, err := newArtifacts(filepath.Join(t.TempDir(), "out"), "")
			if err != nil {
				t.Fatal(err)
			}
			defer art.close()
			client := newAPIClient("http://example.com", "", time.Second, art.traces)
			client.client = server.Client()
			rc := runContext{Context: t.Context(), client: client, cfg: config{BatchModel: "model", BatchSlots: 2, Timeout: time.Second, MTP: "off"}}
			result := scenarioResult{Details: map[string]any{}}
			coverage := pathCoverage{Status: "not exercised"}
			err = probeBlockedPeer(rc, "reader", "ABC", &result, &coverage)
			if !errors.Is(err, errStopStream) || coverage.Status != tc.want {
				t.Fatalf("got %s, %v; want %s and disconnect", coverage.Status, err, tc.want)
			}
		})
	}
}
