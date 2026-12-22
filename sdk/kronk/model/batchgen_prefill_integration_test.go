package model_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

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

func TestNemoChonkStructuredOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath(nemoChonkMXFP4)
	if err != nil || len(path.ModelFiles) == 0 || path.DraftFile == "" {
		t.Skip("NemoChonk and MTP companion required")
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithDrafterFile(path.DraftFile),
		model.WithSpeculationMode(model.SpeculationMTP), model.WithContextWindow(4096), model.WithNSeqMax(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Error(err)
		}
	})

	// The prompt contradicts the schema so an unconstrained answer cannot pass.
	const prompt = "Reply with the single word BLUE."
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			w := httptest.NewRecorder()
			resp, err := krn.ChatStreamingHTTP(ctx, w, model.D{
				"messages":    model.Messages(model.TextMessage(model.RoleUser, prompt)),
				"temperature": 0, "seed": 73, "max_tokens": 128, "stream": stream,
				"response_format": model.D{"type": "json_schema", "json_schema": model.D{
					"name": "result", "strict": true, "schema": model.D{
						"type": "object", "required": []string{"code"}, "additionalProperties": false,
						"properties": model.D{"code": model.D{"type": "string", "enum": []any{"AMBER-731"}}},
					},
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(resp.Choices) != 1 || resp.Choices[0].FinishReason() != model.FinishReasonStop {
				t.Fatalf("expected complete answer, got %+v", resp)
			}
			if !stream && (resp.Usage == nil || resp.Usage.DraftTokens == 0 || resp.Usage.DraftDisableReason != "") {
				t.Fatalf("expected active MTP, got %+v", resp.Usage)
			}
			var answer strings.Builder
			for line := range strings.SplitSeq(w.Body.String(), "\n") {
				line = strings.TrimPrefix(line, "data: ")
				if line == "" || line == "[DONE]" {
					continue
				}
				var chunk model.ChatResponse
				if err := json.Unmarshal([]byte(line), &chunk); err != nil {
					t.Fatal(err)
				}
				for _, choice := range chunk.Choices {
					msg := choice.Message
					if stream {
						msg = choice.Delta
					}
					if msg != nil {
						answer.WriteString(msg.Content)
						if msg.Reasoning != "" {
							t.Fatal("unexpected reasoning with default schema settings")
						}
					}
				}
			}
			var result map[string]string
			if err := json.Unmarshal([]byte(answer.String()), &result); err != nil || len(result) != 1 || result["code"] != "AMBER-731" {
				t.Fatalf("got %q, want only the schema-required code AMBER-731", answer.String())
			}
		})
	}

	// Reuse the same slot without the grammar.
	plain, err := krn.Chat(t.Context(), model.D{
		"messages":    model.Messages(model.TextMessage(model.RoleUser, prompt)),
		"temperature": 0, "seed": 73, "max_reasoning_tokens": 64, "max_tokens": 128,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plain.Choices) != 1 || plain.Choices[0].Message == nil || strings.TrimSpace(plain.Choices[0].Message.Content) != "BLUE" {
		t.Fatalf("expected unconstrained BLUE after schema requests, got %+v", plain)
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
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		modelID string
		imc     bool
	}{
		{"unsloth/Qwen3-0.6B-Q8_0", false},
		{"unsloth/Qwen3-0.6B-Q8_0", true},
		{"unsloth/Qwen3.5-0.8B-Q8_0", false},
		{"unsloth/Qwen3.5-0.8B-Q8_0", true},
	} {
		t.Run(fmt.Sprintf("%s/IMC=%t", tc.modelID, tc.imc), func(t *testing.T) {
			path, err := mdls.FullPath(tc.modelID)
			if err != nil || len(path.ModelFiles) == 0 {
				t.Skipf("%s model not downloaded", tc.modelID)
			}
			if tc.modelID == "unsloth/Qwen3.5-0.8B-Q8_0" && path.ProjFile == "" {
				t.Skip("Qwen3.5-0.8B projector not downloaded")
			}
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithProjFile(path.ProjFile),
				model.WithContextWindow(8192), model.WithNSeqMax(1),
				model.WithPrefillBatchSize(64), model.WithPhysicalBatchSize(32),
				model.WithIncrementalCache(tc.imc), model.WithCacheMinTokens(1),
				model.WithSpeculationMode(model.MustParseSpeculationMode("disabled")))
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
				if tc.imc && run == 1 && resp.Usage.PromptTokensDetails.CachedTokens == 0 {
					t.Error("repeated request did not reuse the IMC snapshot")
				}
			}
		})
	}
}
