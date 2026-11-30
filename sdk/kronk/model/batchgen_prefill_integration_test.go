package model_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestRequestReuseBaselineDiagnostics(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 {
		t.Skip("Qwen3-0.6B model not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	for _, imc := range []bool{false, true} {
		t.Run(fmt.Sprintf("imc=%t", imc), func(t *testing.T) {
			events := make(chan map[string]any, 8)
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles),
				model.WithContextWindow(2048), model.WithNSeqMax(1), model.WithPrefillBatchSize(64),
				model.WithIncrementalCache(imc), model.WithCacheMinTokens(1),
				model.WithLog(func(_ context.Context, msg string, args ...any) {
					if msg != "resident-reuse" {
						return
					}
					fields := make(map[string]any)
					for i := range len(args) / 2 {
						fields[args[2*i].(string)] = args[2*i+1]
					}
					events <- fields
				}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Errorf("unload: %v", err)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			msgs := []model.D{{"role": "user", "content": strings.Repeat("A warehouse stores green crates. ", 40) + "Reply with the color of the crates."}}
			for turn := range 4 {
				readOnly := !imc || turn == 3
				resp, err := krn.Chat(ctx, model.D{"messages": msgs, "max_tokens": 12,
					"temperature": 0.0, "enable_thinking": false, "cache_read_only": readOnly})
				if err != nil {
					t.Fatal(err)
				}
				if resp.Usage == nil || len(resp.Choices) != 1 || resp.Choices[0].Message == nil {
					t.Fatalf("response missing usage/answer: %+v", resp)
				}
				var event map[string]any
				select {
				case event = <-events:
				case <-ctx.Done():
					t.Fatal("missing resident-reuse event:", ctx.Err())
				}
				wantOutcome, wantReason := "bypass", "read-only"
				if imc && !readOnly {
					wantOutcome, wantReason = "hit", "imc-boundary-match"
					if turn == 0 {
						wantOutcome, wantReason = "bypass", "imc-no-boundary"
					}
				}
				if event["id"] != resp.ID || event["outcome"] != wantOutcome || event["reason"] != wantReason ||
					event["imc_enabled"] != imc || event["input_counts_valid"] != true || event["request_status"] != "complete" ||
					event["cache_read_only"] != readOnly {
					t.Fatalf("unexpected baseline diagnostics: %v", event)
				}
				cached := resp.Usage.PromptTokensDetails.CachedTokens
				if event["reused_input_tokens"] != cached || event["decoded_input_tokens"] != resp.Usage.PromptTokens-cached {
					t.Errorf("input work: got %v, want reused %d, decoded %d", event, cached, resp.Usage.PromptTokens-cached)
				}
				if !imc {
					if event["restore_bytes"] != uint64(0) || event["snapshot_bytes"] != uint64(0) ||
						event["restore_ms"] != float64(0) || event["extraction_ms"] != float64(0) || event["checkpoint_ms"] != float64(0) {
						t.Errorf("IMC-off request reported cache transfers: %v", event)
					}
				}
				if imc && readOnly {
					if cached == 0 || event["restore_bytes"].(uint64) == 0 || event["restore_ms"].(float64) <= 0 {
						t.Errorf("read-only follow-up missing restore work: %v", event)
					}
				}
				if wantOutcome == "hit" {
					if cached == 0 || event["restore_bytes"] != uint64(0) || event["restore_ms"] != float64(0) {
						t.Errorf("resident follow-up performed restore work: %v", event)
					}
				}
				if imc && turn < 2 {
					if event["snapshot_bytes"].(uint64) == 0 || event["extraction_ms"].(float64) <= 0 || event["checkpoint_ms"].(float64) < event["extraction_ms"].(float64) {
						t.Errorf("build/append missing checkpoint work: %v", event)
					}
				}
				if imc && turn >= 2 && (event["snapshot_bytes"] != uint64(0) || event["extraction_ms"] != float64(0)) {
					t.Errorf("exact/read-only repeat retained prior request's extraction counts: %v", event)
				}
				if turn == 0 {
					msgs = append(msgs, model.D{"role": "assistant", "content": resp.Choices[0].Message.Content},
						model.D{"role": "user", "content": "Now name the container holding that color."})
				}
			}
		})
	}
}

func TestResidentIMCReuse(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 {
		t.Skip("Qwen3-0.6B model not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	for _, minimum := range []int{1, 10000} {
		t.Run(fmt.Sprintf("minimum=%d", minimum), func(t *testing.T) {
			events := make(chan map[string]any, 16)
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithContextWindow(4096),
				model.WithNSeqMax(1), model.WithPrefillBatchSize(64), model.WithIncrementalCache(true),
				model.WithCacheMinTokens(minimum), model.WithIMCSessionCapacity(4),
				model.WithLog(func(_ context.Context, msg string, args ...any) {
					if msg != "resident-reuse" {
						return
					}
					fields := make(map[string]any)
					for i := range len(args) / 2 {
						fields[args[2*i].(string)] = args[2*i+1]
					}
					events <- fields
				}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Errorf("unload: %v", err)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			system := strings.Repeat("The warehouse holds green crates and blue barrels.\n", 30) +
				"The secret code is VIOLET-739."
			messages := model.Messages(model.TextMessage(model.RoleSystem, system),
				model.TextMessage(model.RoleUser, "Reply with only the secret code."))
			chat := func(messages []model.D, readOnly bool, outcome, reason, match, answer string) (model.ChatResponse, map[string]any) {
				t.Helper()
				resp, err := krn.Chat(ctx, model.D{"messages": messages, "cache_read_only": readOnly,
					"max_tokens": 24, "temperature": 0.0, "top_k": 1, "seed": 42, "enable_thinking": false,
					"repeat_penalty": 1.1, "repeat_last_n": 2048})
				if err != nil {
					t.Fatal(err)
				}
				if resp.Usage == nil || len(resp.Choices) != 1 || resp.Choices[0].Message == nil ||
					strings.TrimSpace(resp.Choices[0].Message.Content) != answer {
					t.Fatalf("answer: got %+v, want %q", resp, answer)
				}
				var event map[string]any
				select {
				case event = <-events:
				case <-ctx.Done():
					t.Fatal("missing reuse summary:", ctx.Err())
				}
				if event["id"] != resp.ID || event["outcome"] != outcome || event["reason"] != reason ||
					event["match_kind"] != match || event["input_counts_valid"] != true ||
					event["reused_input_tokens"] != resp.Usage.PromptTokensDetails.CachedTokens ||
					event["decoded_input_tokens"] != resp.Usage.PromptTokens-resp.Usage.PromptTokensDetails.CachedTokens {
					t.Fatalf("unexpected reuse accounting: %v, usage %+v", event, resp.Usage)
				}
				if outcome == "hit" && (event["restore_bytes"] != uint64(0) || event["restore_ms"] != float64(0)) {
					t.Errorf("resident request restored checkpoint: %v", event)
				}
				t.Logf("%s/%s: %v", match, outcome, event)
				return resp, event
			}
			if minimum > 1 {
				chat(messages, false, "bypass", "imc-no-boundary", "", "VIOLET-739")
				repeat, event := chat(messages, false, "bypass", "imc-no-boundary", "", "VIOLET-739")
				if repeat.Usage.PromptTokensDetails.CachedTokens != 0 || event["restore_bytes"] != uint64(0) {
					t.Error("below-minimum plan reused resident state")
				}
				return
			}
			chat(messages, false, "bypass", "imc-no-boundary", "rebuild", "VIOLET-739")
			warm, event := chat(messages, false, "hit", "imc-boundary-match", "exact", "VIOLET-739")
			if event["snapshot_bytes"] != uint64(0) || warm.Usage.PromptTokensDetails.CachedTokens == 0 {
				t.Error("resident exact did not preserve snapshot-skip/cached usage")
			}
			chat(messages, true, "bypass", "read-only", "read-only-hit", "VIOLET-739")
			restored, event := chat(messages, false, "miss", "empty", "exact", "VIOLET-739")
			if event["restore_bytes"].(uint64) == 0 || event["snapshot_bytes"] != uint64(0) ||
				restored.Usage.PromptTokensDetails != warm.Usage.PromptTokensDetails ||
				restored.Usage.CompletionTokens != warm.Usage.CompletionTokens {
				t.Error("slot overwrite did not preserve ordinary IMC restore behavior")
			}
			messages = append(messages, model.TextMessage(model.RoleAssistant, "VIOLET-739"),
				model.TextMessage(model.RoleUser, "Again, reply with only the secret code."))
			_, event = chat(messages, false, "hit", "imc-boundary-match", "append", "VIOLET-739")
			if event["snapshot_bytes"].(uint64) == 0 || event["extraction_ms"].(float64) <= 0 {
				t.Error("resident append failed to publish the extended checkpoint")
			}
			// Diverge inside the working prefix, keeping only System compatible.
			messages = messages[:2:2]
			messages[1] = model.TextMessage(model.RoleUser, "Name the secret code and nothing else.")
			chat(messages, false, "hit", "imc-boundary-match", "append", "VIOLET-739")
			other := model.Messages(model.TextMessage(model.RoleUser,
				"The secret code is AMBER-482. Reply with only the secret code."))
			chat(other, true, "bypass", "read-only", "read-only-miss", "AMBER-482")
			messages[1] = model.TextMessage(model.RoleUser, "Output only the secret code, without explanation.")
			_, event = chat(messages, false, "miss", "empty", "append", "VIOLET-739")
			if event["restore_bytes"].(uint64) == 0 {
				t.Error("System fallback did not restore after read-only overwrite")
			}
		})
	}
}

func TestResidentTextReuse(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 {
		t.Skip("Qwen3-0.6B model not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	events := make(chan map[string]any, 8)
	krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithContextWindow(4096),
		model.WithNSeqMax(1), model.WithPrefillBatchSize(64), model.WithIncrementalCache(false),
		model.WithLog(func(_ context.Context, msg string, args ...any) {
			if msg == "resident-reuse" {
				fields := make(map[string]any)
				for i := range len(args) / 2 {
					fields[args[2*i].(string)] = args[2*i+1]
				}
				events <- fields
			}
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	background := strings.Repeat("This warehouse contains green crates and blue barrels.\n", 64)
	base := background + "The secret code is VIOLET-739. Reply with only the secret code."
	chat := func(t *testing.T, text string, params model.D, readOnly bool) (model.ChatResponse, map[string]any) {
		t.Helper()
		d := model.D{"messages": model.Messages(model.TextMessage(model.RoleUser, text)),
			"max_tokens": 24, "temperature": 0.0, "top_k": 1, "seed": 42,
			"enable_thinking": false, "cache_read_only": readOnly}
		maps.Copy(d, params)
		resp, err := krn.Chat(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		if resp.Usage == nil || len(resp.Choices) != 1 || resp.Choices[0].Message == nil {
			t.Fatalf("missing usage or answer: %+v", resp)
		}
		select {
		case event := <-events:
			cached := resp.Usage.PromptTokensDetails.CachedTokens
			if event["id"] != resp.ID || event["input_counts_valid"] != true ||
				event["reused_input_tokens"] != cached || event["decoded_input_tokens"] != resp.Usage.PromptTokens-cached ||
				event["restore_bytes"] != uint64(0) || event["snapshot_bytes"] != uint64(0) {
				t.Fatalf("resident accounting: got %v, usage %+v", event, resp.Usage)
			}
			return resp, event
		case <-ctx.Done():
			t.Fatal("missing resident summary:", ctx.Err())
			return model.ChatResponse{}, nil
		}
	}
	for _, tt := range []struct {
		name, text string
		params     model.D
		exact      bool
	}{
		{name: "exact", text: base, exact: true},
		{name: "extension", text: base + " Confirm it once more."},
		{name: "shorter", text: strings.Repeat("This warehouse contains green crates and blue barrels.\n", 20) + "Reply with the crate color."},
		{name: "divergence", text: background + "The secret code is AMBER-482. Reply with only the secret code."},
		{name: "penalties", text: base, exact: true, params: model.D{"repeat_penalty": 5.0, "repeat_last_n": 4096, "presence_penalty": 100.0, "dry_multiplier": 1.0, "grammar": "root ::= \" VIOLET\" | \" AMBER\""}},
		{name: "first token EOG", text: base, exact: true, params: model.D{"grammar": "root ::= \"\""}},
		{name: "one token", text: base, exact: true, params: model.D{"max_tokens": 1}},
		{name: "request stop", text: base, exact: true, params: model.D{"grammar": "root ::= \"VIOLET-739\"", "stop": []string{"VIOLET"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			chat(t, base, nil, false)
			warm, event := chat(t, tt.text, tt.params, false)
			cached := warm.Usage.PromptTokensDetails.CachedTokens
			if cached == 0 || event["outcome"] != "hit" || event["reason"] != "prefix-match" {
				t.Fatalf("follow-up: got %v, want resident hit", event)
			}
			if tt.exact && cached != warm.Usage.PromptTokens-1 {
				t.Errorf("exact repeat: got %d cached of %d, want all but one", cached, warm.Usage.PromptTokens)
			}
			again, _ := chat(t, tt.text, tt.params, false)
			if again.Usage.PromptTokensDetails.CachedTokens != again.Usage.PromptTokens-1 ||
				again.Choices[0].Message.Content != warm.Choices[0].Message.Content ||
				again.Choices[0].FinishReason() != warm.Choices[0].FinishReason() {
				t.Errorf("completed request did not retain reusable input: warm %+v, repeat %+v", warm, again)
			}
			cold, event := chat(t, tt.text, tt.params, true)
			if cold.Usage.PromptTokensDetails.CachedTokens != 0 || event["outcome"] != "bypass" || event["reason"] != "read-only" {
				t.Fatalf("cold control: got %v, want read-only bypass with no cached tokens", event)
			}
			if warm.Choices[0].Message.Content != cold.Choices[0].Message.Content ||
				warm.Choices[0].FinishReason() != cold.Choices[0].FinishReason() ||
				warm.Usage.PromptTokens != cold.Usage.PromptTokens || warm.Usage.CompletionTokens != cold.Usage.CompletionTokens {
				t.Errorf("resident/cold mismatch: warm %+v, cold %+v", warm, cold)
			}
			fresh, event := chat(t, tt.text, tt.params, false)
			if fresh.Usage.PromptTokensDetails.CachedTokens != 0 || event["outcome"] != "miss" || event["reason"] != "empty" {
				t.Errorf("read-only request left resident state: %v", event)
			}
		})
	}

	t.Run("generation cancellation", func(t *testing.T) {
		chat(t, base, nil, false)
		cancelCtx, cancelGeneration := context.WithCancel(ctx)
		defer cancelGeneration()
		stream, err := krn.ChatStreaming(cancelCtx, model.D{
			"messages":   model.Messages(model.TextMessage(model.RoleUser, base)),
			"max_tokens": 512, "temperature": 0.0, "enable_thinking": false,
			"grammar": "root ::= \"X\"+",
		})
		if err != nil {
			t.Fatal(err)
		}
		generated := false
		for resp := range stream {
			for _, choice := range resp.Choices {
				if choice.Delta != nil && choice.Delta.Content != "" && choice.FinishReason() != model.FinishReasonError {
					generated = true
					cancelGeneration()
				}
			}
		}
		if !generated {
			t.Fatal("request did not reach generation before cancellation")
		}
		select {
		case event := <-events:
			if event["outcome"] != "hit" || event["cancelled"] != true || event["input_counts_valid"] != false {
				t.Fatalf("cancelled resident request: got %v, want hit with uncertified input", event)
			}
		case <-ctx.Done():
			t.Fatal("missing cancelled request summary:", ctx.Err())
		}
		fresh, event := chat(t, base, nil, false)
		if fresh.Usage.PromptTokensDetails.CachedTokens != 0 || event["outcome"] != "miss" || event["reason"] != "empty" {
			t.Errorf("generation cancellation left resident state: %v", event)
		}
		cold, _ := chat(t, base, nil, true)
		if fresh.Choices[0].Message.Content != cold.Choices[0].Message.Content {
			t.Errorf("answer after cancellation: got %q, want %q", fresh.Choices[0].Message.Content, cold.Choices[0].Message.Content)
		}
	})
}

func TestResidentSlotSelection(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 {
		t.Skip("Qwen3-0.6B model not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ busyMatch, imc bool }{{false, false}, {true, false}, {false, true}} {
		t.Run(fmt.Sprintf("busy_match=%t/imc=%t", tt.busyMatch, tt.imc), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			events := make(chan map[string]any, 32)
			paused := make(chan struct{}, 1)
			release := make(chan struct{})
			var pauseNext atomic.Bool
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithContextWindow(2048),
				model.WithNSeqMax(2), model.WithPrefillBatchSize(64), model.WithIncrementalCache(tt.imc), model.WithCacheMinTokens(1),
				model.WithLog(func(_ context.Context, msg string, args ...any) {
					if msg != "request-lifecycle" && msg != "batch-engine" && msg != "resident-reuse" {
						return
					}
					fields := make(map[string]any)
					for i := range len(args) / 2 {
						fields[args[2*i].(string)] = args[2*i+1]
					}
					if msg == "request-lifecycle" && fields["stage_name"] == "schedule-job" &&
						fields["status"] == "complete" && pauseNext.Swap(false) {
						paused <- struct{}{}
						select {
						case <-release:
						case <-ctx.Done():
						}
					}
					if msg == "resident-reuse" || fields["status"] == "slot-started" || fields["status"] == "slot-finished" {
						fields["event"] = msg
						events <- fields
					}
				}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Errorf("unload: %v", err)
				}
			})
			userB := strings.Repeat("This warehouse holds green crates.\n", 40) +
				"The secret code is VIOLET-739. Reply with only the secret code."
			doc := func(user string) model.D {
				return model.D{"messages": model.Messages(
					model.TextMessage(model.RoleSystem, "Follow the user's instruction without commentary."),
					model.TextMessage(model.RoleUser, user)),
					"max_tokens": 24, "temperature": 0.0, "top_k": 1, "seed": 42, "enable_thinking": false,
					"stream_options": model.D{"include_usage": true}}
			}
			seed, err := krn.Chat(ctx, doc(userB))
			if err != nil {
				t.Fatal(err)
			}
			seedCached := 0
			for len(events) > 0 {
				event := <-events
				if event["id"] == seed.ID && event["status"] == "slot-finished" {
					seedCached = event["imc_stable_input_tokens"].(int)
				}
			}
			userA := "A pier holds amber boats. The secret code is AMBER-482. Reply with only the secret code."
			wantA, wantASlot, wantBSlot := "AMBER-482", 1, 0
			if tt.busyMatch {
				userA, wantA, wantASlot, wantBSlot = userB, "VIOLET-739", 0, 1
			}
			if tt.imc {
				// A can reuse System in slot 0. B must restore its intact
				// working checkpoint in slot 1, without waiting for A.
				wantASlot, wantBSlot = 0, 1
			}

			// Pause A after assignment but before native preparation. Enqueue B
			// before releasing A, so it can claim the other slot by the next
			// batch iteration, independently of client scheduling/model speed.
			pauseNext.Store(true)
			a, err := krn.ChatStreaming(ctx, doc(userA))
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-paused:
			case <-ctx.Done():
				t.Fatal("scheduler did not reach queue barrier:", ctx.Err())
			}
			b, err := krn.ChatStreaming(ctx, doc(userB))
			if err != nil {
				t.Fatal(err)
			}
			close(release)
			type result struct {
				id, answer string
				usage      *model.Usage
				err        error
			}
			read := func(stream <-chan model.ChatResponse) result {
				var r result
				for resp := range stream {
					r.id = resp.ID
					if resp.Usage != nil {
						r.usage = resp.Usage
					}
					for _, choice := range resp.Choices {
						if choice.FinishReason() == model.FinishReasonError {
							r.err = fmt.Errorf("stream error: %+v", choice)
						}
						if choice.Delta != nil {
							r.answer += choice.Delta.Content
						}
					}
				}
				return r
			}
			aDone := make(chan result, 1)
			go func() { aDone <- read(a) }()
			br, ar := read(b), <-aDone
			if ar.err != nil || br.err != nil || strings.TrimSpace(ar.answer) != wantA ||
				strings.TrimSpace(br.answer) != "VIOLET-739" || br.usage == nil || seed.Usage == nil {
				t.Fatalf("isolated answers: A %+v, B %+v, seed usage %+v", ar, br, seed.Usage)
			}
			wantCached := seed.Usage.PromptTokens - 1
			if tt.busyMatch {
				wantCached = 0
			}
			if tt.imc {
				wantCached = seedCached
			}
			if br.usage.PromptTokensDetails.CachedTokens != wantCached || br.usage.PromptTokens != seed.Usage.PromptTokens {
				t.Errorf("B usage: got %+v, want %d reused of %d", br.usage, wantCached, seed.Usage.PromptTokens)
			}
			aStarted, aFinished, bStarted, bSummary := false, false, false, false
			for len(events) > 0 {
				event := <-events
				if event["id"] == ar.id && event["status"] == "slot-finished" {
					aFinished = true
				}
				if event["id"] == ar.id && event["status"] == "slot-started" {
					aStarted = true
					if event["slot"] != wantASlot {
						t.Errorf("A slot: got %v, want %d", event, wantASlot)
					}
				}
				if event["id"] == br.id && event["status"] == "slot-started" {
					bStarted = true
					if !aStarted || aFinished || event["slot"] != wantBSlot {
						t.Errorf("B did not use available slot while A active: %v, A finished %t", event, aFinished)
					}
				}
				if event["id"] == br.id && event["event"] == "resident-reuse" {
					bSummary = true
					if event["input_counts_valid"] != true || event["reused_input_tokens"] != wantCached ||
						(event["restore_bytes"].(uint64) > 0) != tt.imc || event["snapshot_bytes"] != uint64(0) {
						t.Errorf("B resident accounting: %v", event)
					}
				}
			}
			if !bStarted || !bSummary {
				t.Error("missing B startup or summary event")
			}
			if tt.imc {
				// With both slots idle, B must select its resident slot 1,
				// not restore again into first-available slot 0.
				warm, err := krn.Chat(ctx, doc(userB))
				if err != nil {
					t.Fatal(err)
				}
				if warm.Usage == nil || warm.Usage.PromptTokensDetails.CachedTokens != seedCached ||
					len(warm.Choices) != 1 || warm.Choices[0].Message == nil ||
					strings.TrimSpace(warm.Choices[0].Message.Content) != "VIOLET-739" {
					t.Fatalf("B resident answer/usage: %+v", warm)
				}
				found := false
				for len(events) > 0 {
					event := <-events
					if event["id"] == warm.ID && event["event"] == "resident-reuse" {
						found = true
						if event["slot"] != 1 || event["outcome"] != "hit" || event["restore_bytes"] != uint64(0) {
							t.Errorf("B did not select resident slot: %v", event)
						}
					}
				}
				if !found {
					t.Error("missing warm B reuse summary")
				}
			}
			if !tt.busyMatch && !tt.imc {
				// A read-only request overwrites first-available slot 0. The
				// next B must prefer that now-empty slot over A's weak prefix.
				overwrite := doc(userA)
				overwrite["cache_read_only"] = true
				if _, err := krn.Chat(ctx, overwrite); err != nil {
					t.Fatal(err)
				}
				fresh, err := krn.Chat(ctx, doc(userB))
				if err != nil {
					t.Fatal(err)
				}
				if fresh.Usage == nil || fresh.Usage.PromptTokensDetails.CachedTokens != 0 ||
					len(fresh.Choices) != 1 || fresh.Choices[0].Message == nil ||
					strings.TrimSpace(fresh.Choices[0].Message.Content) != "VIOLET-739" {
					t.Errorf("B after overwrite did not safely prefill: %+v", fresh)
				}
			}
		})
	}
}

func TestGrammarLogprobsHTTP(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 {
		t.Skip("Qwen3-0.6B model not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	krn, err := kronk.New(model.WithModelFiles(path.ModelFiles),
		model.WithContextWindow(2048), model.WithPrefillBatchSize(256),
		model.WithNSeqMax(1), model.WithIncrementalCache(false))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			w := httptest.NewRecorder()
			_, err := krn.ChatStreamingHTTP(ctx, w, model.D{
				"messages": model.Messages(model.TextMessage(model.RoleUser, "Reply with the single letter a.")),
				"grammar":  `root ::= "a"`, "top_logprobs": 5,
				"temperature": 0, "seed": uint32(42), "max_tokens": 8,
				"enable_thinking": false, "stream": stream,
			})
			if err != nil {
				t.Fatal(err)
			}
			var logprobs []model.ContentLogprob
			for line := range strings.SplitSeq(w.Body.String(), "\n") {
				line = strings.TrimPrefix(line, "data: ")
				if line == "" || line == "[DONE]" {
					continue
				}
				var resp model.ChatResponse
				if err := json.Unmarshal([]byte(line), &resp); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				for _, choice := range resp.Choices {
					if choice.Logprobs != nil {
						logprobs = append(logprobs, choice.Logprobs.Content...)
					}
				}
			}
			if len(logprobs) != 1 || logprobs[0].Token != "a" || logprobs[0].Logprob != 0 {
				t.Fatalf("logprobs: got %+v, want one token a with logprob 0", logprobs)
			}
			alternatives := logprobs[0].TopLogprobs
			if len(alternatives) != 1 || alternatives[0].Token != "a" || alternatives[0].Logprob != 0 {
				t.Errorf("alternatives: got %+v, want only a with logprob 0", alternatives)
			}
		})
	}
}

func TestLFM3TopologyAndToolCalls(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	file := os.Getenv("KRONK_TEST_LFM3_MODEL")
	if file == "" {
		mdls, err := models.New()
		if err != nil {
			t.Fatal(err)
		}
		mp, err := mdls.FullPath("LiquidAI/LFM3-1.7B-Q4_K_M")
		if err != nil || len(mp.ModelFiles) == 0 {
			if os.Getenv("CI") == "true" {
				t.Fatalf("required LFM3 text model not installed: %v", err)
			}
			t.Skipf("LFM3 text model not installed: %v", err)
		}
		file = mp.ModelFiles[0]
	}
	if err := kronk.Init(kronk.WithLibPath(os.Getenv("KRONK_TEST_LIB_PATH"))); err != nil {
		t.Fatal(err)
	}
	krn, err := kronk.New(model.WithModelFiles([]string{file}),
		model.WithContextWindow(4096), model.WithNSeqMax(2),
		model.WithIncrementalCache(true), model.WithCacheMinTokens(1),
		model.WithSpeculationMode(model.MustParseSpeculationMode("disabled")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	if got := krn.ModelInfo().SequenceProcessing; got != "Hybrid" {
		t.Errorf("sequence processing: got %q, want Hybrid", got)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	for run := range 2 {
		resp, err := krn.Chat(ctx, model.D{
			"messages": model.Messages(model.TextMessage(model.RoleUser, "Use get_weather to find the weather in Paris. Do not answer without calling the tool.")),
			"tools": []model.D{{"type": "function", "function": model.D{
				"name": "get_weather", "description": "Look up current weather for a city.",
				"parameters": model.D{"type": "object", "properties": model.D{"city": model.D{"type": "string"}}, "required": []string{"city"}},
			}}},
			"temperature": 0.0, "top_k": 1, "max_tokens": 256, "enable_thinking": false,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.Choices) != 1 || resp.Choices[0].Message == nil || len(resp.Choices[0].Message.ToolCalls) != 1 {
			t.Fatalf("response: got %+v, want one tool call", resp)
		}
		call := resp.Choices[0].Message.ToolCalls[0]
		if call.Function.Name != "get_weather" || call.Function.Arguments["city"] != "Paris" {
			t.Errorf("tool call: got %+v, want get_weather(city=Paris)", call)
		}
		if run == 1 && (resp.Usage == nil || resp.Usage.PromptTokensDetails.CachedTokens == 0) {
			t.Error("repeated tool request did not reuse cached tokens")
		}
	}
}

func TestTextPrefillCancellationAndReuse(t *testing.T) {
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3-0.6B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 {
		t.Skip("Qwen3-0.6B model not downloaded")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}

	for _, imc := range []bool{false, true} {
		t.Run(fmt.Sprintf("IMC=%t", imc), func(t *testing.T) {
			cancelledSummary := make(chan map[string]any, 1)
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles),
				model.WithContextWindow(8192), model.WithNSeqMax(1),
				model.WithPrefillBatchSize(64), model.WithPhysicalBatchSize(32),
				model.WithIncrementalCache(imc), model.WithCacheMinTokens(1),
				model.WithSpeculationMode(model.MustParseSpeculationMode("disabled")),
				model.WithLog(func(ctx context.Context, msg string, args ...any) {
					if msg != "resident-reuse" || ctx.Err() == nil {
						return
					}
					fields := make(map[string]any)
					for i := range len(args) / 2 {
						fields[args[2*i].(string)] = args[2*i+1]
					}
					cancelledSummary <- fields
				}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Errorf("unload: %v", err)
				}
			})
			// Allow cancellation and both reuse requests on slower CI backends.
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			cancelCtx, cancelPrefill := context.WithCancel(ctx)
			defer cancelPrefill()
			background := strings.Repeat("This is background information about crates in a warehouse.\n", 300)
			stream, err := krn.ChatStreaming(cancelCtx, model.D{
				"messages": model.Messages(model.TextMessage(model.RoleUser, background+
					"The secret code is VIOLET-739. Reply with only the secret code.")),
				"max_tokens": 24, "temperature": 0.0, "top_k": 1, "enable_thinking": false,
			})
			if err != nil {
				t.Fatal(err)
			}
			drained := make(chan struct{})
			go func() {
				defer close(drained)
				for range stream {
				}
			}()
			ticker := time.NewTicker(time.Millisecond)
			defer ticker.Stop()
		waiting:
			for {
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-drained:
					t.Fatal("request finished before partial prefill was observed")
				case <-ticker.C:
					snapshot, ok := krn.BatchEngineSnapshot()
					if !ok {
						t.Fatal("generation scheduler unavailable")
					}
					for _, slot := range snapshot.Slots {
						if (slot.PrefilledTokens > 0 && slot.PrefillRemaining > 0) ||
							(slot.IMCPreparedTokens > 0 && slot.IMCPreparationRemaining > 0) {
							cancelPrefill()
							break waiting
						}
					}
				}
			}
			select {
			case <-drained:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case event := <-cancelledSummary:
				if event["cancelled"] != true || event["input_counts_valid"] != false ||
					event["decoded_input_tokens"] != -1 || event["reused_input_tokens"] != -1 {
					t.Errorf("cancelled request certified incomplete input: %v", event)
				}
			case <-ctx.Done():
				t.Fatal("missing cancelled request summary:", ctx.Err())
			}

			// Reuse the same slot with a different answer after partial prefill
			// cancellation, then exercise a published IMC snapshot on repetition.
			doc := model.D{
				"messages": model.Messages(model.TextMessage(model.RoleUser, background+
					"The secret code is AMBER-482. Reply with only the secret code.")),
				"max_tokens": 24, "temperature": 0.0, "top_k": 1, "seed": 42, "enable_thinking": false,
			}
			for run := range 2 {
				resp, err := krn.Chat(ctx, doc)
				if err != nil {
					t.Fatal(err)
				}
				if len(resp.Choices) != 1 || resp.Choices[0].Message == nil {
					t.Fatalf("response: got %+v, want one answer (context: %v)", resp, ctx.Err())
				}
				if got := strings.TrimSpace(resp.Choices[0].Message.Content); got != "AMBER-482" {
					t.Errorf("answer after cancellation: got %q, want AMBER-482", got)
				}
				if resp.Usage == nil || resp.Usage.PromptTokens <= 64 || resp.Usage.CompletionTokens == 0 {
					t.Fatalf("usage: got %+v, want multi-chunk prompt and completion", resp.Usage)
				}
				if run == 0 && resp.Usage.PromptTokensDetails.CachedTokens != 0 {
					t.Error("request reused state from cancelled prefill")
				}
				if run == 1 && resp.Usage.PromptTokensDetails.CachedTokens == 0 {
					t.Error("repeated request did not reuse its input prefix")
				}
			}
		})
	}
}
