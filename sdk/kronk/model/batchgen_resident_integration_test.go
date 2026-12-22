package model_test

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestNemoChonkResidentRecovery(t *testing.T) {
	if testing.Short() || runtime.GOOS != "darwin" {
		t.Skip("requires Metal inference")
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
	for _, mode := range []model.SpeculationMode{model.SpeculationDisabled, model.SpeculationMTP} {
		t.Run(mode.String(), func(t *testing.T) {
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithDrafterFile(path.DraftFile),
				model.WithSpeculationMode(mode), model.WithContextWindow(4096), model.WithNSeqMax(2),
				model.WithIncrementalCache(true), model.WithCacheMinTokens(1))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Error(err)
				}
			})
			messages := model.Messages(model.TextMessage(model.RoleUser, "Find the last ten digits of 137 to the power 117 by repeated squaring. Show the full arithmetic for each step. Do not use tools."))
			tools := []model.D{{"type": "function", "function": model.D{
				"name": "lookup", "description": "Look up the weather",
				"parameters": model.D{"type": "object", "properties": model.D{}},
			}}}
			request := model.D{"messages": messages, "tools": tools, "seed": 77, "temperature": 0, "max_reasoning_tokens": 300, "max_tokens": 340}
			first, err := krn.Chat(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			if len(first.Choices) != 1 || first.Choices[0].Message == nil || first.Choices[0].FinishReason() != model.FinishReasonLength || first.Usage == nil {
				t.Fatalf("expected length stop, got %+v", first)
			}
			answer := first.Choices[0].Message

			// A client trims the reasoning tail and replaces the unfinished answer.
			assistant := model.TextMessage(model.RoleAssistant, "Replaced answer")
			assistant["reasoning_content"] = strings.TrimSpace(answer.Reasoning)
			request["messages"] = append(messages, assistant, model.TextMessage(model.RoleUser, "Ignore the calculation. Reply with exactly COPPER VIOLET and nothing else."))
			request["max_reasoning_tokens"] = 16
			second, err := krn.Chat(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			if len(second.Choices) != 1 || second.Choices[0].Message == nil || strings.TrimSpace(second.Choices[0].Message.Content) != "COPPER VIOLET" {
				t.Fatalf("unexpected continuation: %+v", second)
			}
			// Only the live slot's recovery point can extend beyond the original
			// prompt without also reusing the replaced answer.
			if second.Usage == nil || second.Usage.PromptTokensDetails.CachedTokens <= first.Usage.PromptTokens {
				t.Fatalf("no reasoning recovered: %+v", second.Usage)
			}
			if mode == model.SpeculationMTP && (second.Usage.DraftAcceptedTokens == 0 || second.Usage.DraftDisableReason != "") {
				t.Fatalf("MTP did not resume: %+v", second.Usage)
			}
			t.Logf("original prompt %d, recovered %d, accepted drafts %d", first.Usage.PromptTokens, second.Usage.PromptTokensDetails.CachedTokens, second.Usage.DraftAcceptedTokens)
		})
	}
}
