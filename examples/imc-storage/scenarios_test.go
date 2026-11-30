package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/imc"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/storage/disk"
)

// TestResidentStorage advances an input checkpoint from live state, then proves
// that a fresh model/store can restore it. History, revisions and payload shape
// are checked through the public Store contract, independently of cached usage.
func TestResidentStorage(t *testing.T) {
	for _, tc := range []struct {
		name, modelEnv, drafterEnv string
		independentDraft           bool
	}{
		{"text", "KRONK_IMC_TEST_MODEL", "", false},
		{"dspark", "KRONK_IMC_TEST_DSPARK_MODEL", "KRONK_IMC_TEST_DSPARK_DRAFTER", true},
		{"mtp-own", "KRONK_IMC_TEST_MTP_OWN_MODEL", "KRONK_IMC_TEST_MTP_OWN_DRAFTER", true},
		{"mtp-shared", "KRONK_IMC_TEST_MTP_SHARED_MODEL", "KRONK_IMC_TEST_MTP_SHARED_DRAFTER", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modelPath := os.Getenv(tc.modelEnv)
			if modelPath == "" {
				t.Skipf("set %s to run this native scenario", tc.modelEnv)
			}
			if err := kronk.Init(kronk.WithLibPath(os.Getenv("KRONK_IMC_TEST_LIB_PATH"))); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
			defer cancel()
			directory := t.TempDir()
			scenario := "text"
			if tc.name != "text" {
				scenario = "mtp-own" // All speculative fixtures repeat the code.
			}
			request, err := initialRequest(scenario)
			if err != nil {
				t.Fatal(err)
			}
			// Inkling can reason even with enable_thinking=false. Allow the
			// reasoning and answer to finish rather than testing truncation.
			request["max_tokens"] = 512
			var previous imc.Summary
			var observed evidence
			for _, phase := range []string{"resident", "reopen"} {
				func() {
					store, err := disk.New(directory)
					if err != nil {
						t.Fatal(err)
					}
					defer func() {
						if err := store.Close(); err != nil {
							t.Error(err)
						}
					}()
					krn, err := kronk.NewWithContext(ctx, model.WithModelFiles([]string{modelPath}),
						model.WithDrafterFile(os.Getenv(tc.drafterEnv)), model.WithContextWindow(2048), model.WithNSeqMax(1),
						model.WithIncrementalCache(true), model.WithCacheMinTokens(1), model.WithLog(observed.log),
						model.WithStorage(model.StorageConfig{Store: store}))
					if err != nil {
						t.Fatal(err)
					}
					defer func() {
						if err := krn.Unload(context.Background()); err != nil {
							t.Error(err)
						}
					}()
					verifyReadOnly := func(cold bool) {
						// Read the public record and complete target/draft payloads,
						// so a changed checkpoint cannot hide behind an unchanged ref.
						checkpoint := func() [3][sha256.Size]byte {
							page, err := store.List(ctx, imc.ListQuery{Limit: 2})
							if err != nil || len(page.Sessions) != 1 {
								t.Fatalf("read-only history: %+v, err %v", page, err)
							}
							handle, err := store.Open(ctx, page.Sessions[0].Ref)
							if err != nil {
								t.Fatal(err)
							}
							targetSize, draftSize, media := handle.Sizes()
							if len(media) != 0 {
								t.Fatal("unexpected media in text checkpoint")
							}
							target, draft := make([]byte, targetSize), make([]byte, draftSize)
							metadata, encodeErr := json.Marshal([]any{page, handle.Record()})
							readErr := handle.Read(ctx, target, draft, nil)
							if err := errors.Join(encodeErr, readErr, handle.Close()); err != nil {
								t.Fatal(err)
							}
							return [3][sha256.Size]byte{sha256.Sum256(metadata), sha256.Sum256(target), sha256.Sum256(draft)}
						}
						before, saved := krn.IMCSessions(), checkpoint()
						if cold {
							for _, session := range before {
								if !session.State.Equal(model.IMCSessionStateEmpty) {
									t.Fatalf("cold model already has a populated RAM session: %+v", session)
								}
							}
						}
						cases := []string{"ignore", "ignore-readonly", "hit", "miss", "cancel"}
						if cold {
							cases = []string{"ignore", "disk-only-miss"}
						}
						for _, name := range cases {
							reader := maps.Clone(request)
							model.AddParams(model.Params{IMCReadOnly: true}, reader)
							switch name {
							case "ignore":
								delete(reader, "imc_readonly")
								model.AddParams(model.Params{IMCIgnore: true}, reader)
							case "ignore-readonly":
								model.AddParams(model.Params{IMCIgnore: true}, reader)
							case "miss":
								reader["messages"] = model.Messages(model.TextMessage(model.RoleUser,
									"Reply with only the number 829."))
							case "cancel":
								messages := slices.Clone(request["messages"].([]model.D))
								messages[len(messages)-1] = model.TextMessage(model.RoleUser,
									"Write a long detailed explanation of vegetable gardening. Include many examples and continue for at least 1000 words.")
								reader["messages"] = messages
							}
							if name == "cancel" {
								cancelCtx, cancelReader := context.WithCancel(ctx)
								stream, err := krn.ChatStreaming(cancelCtx, reader)
								if err != nil {
									cancelReader()
									t.Fatal(err)
								}
								var text strings.Builder
								for response := range stream {
									for _, choice := range response.Choices {
										if choice.Delta != nil {
											text.WriteString(choice.Delta.Content)
										}
									}
									if len(strings.Fields(text.String())) >= 12 {
										break
									}
								}
								cancelReader()
								for range stream {
								}
								if len(strings.Fields(text.String())) < 12 {
									t.Fatal("read-only stream ended before cancellation during generation")
								}
							} else {
								response, err := krn.Chat(ctx, reader)
								if err != nil {
									t.Fatal(err)
								}
								want := "713"
								if tc.name != "text" {
									want = repeatedCode
								}
								if name == "miss" {
									want = "829"
								}
								if len(response.Choices) != 1 || response.Choices[0].Message == nil ||
									strings.Join(strings.Fields(response.Choices[0].Message.Content), " ") != want || response.Usage == nil {
									t.Fatalf("read-only %s response: %+v, want %q", name, response, want)
								}
								if cached := response.Usage.PromptTokensDetails.CachedTokens; (cached > 0) != (name == "hit") {
									t.Fatalf("read-only %s cached tokens: got %d", name, cached)
								}
								if tc.name != "text" && (response.Usage.DraftAcceptedTokens == 0 || response.Usage.DraftDisableReason != "") {
									t.Fatalf("read-only %s speculation inactive: %+v", name, response.Usage)
								}
							}
							if after := krn.IMCSessions(); !reflect.DeepEqual(before, after) {
								t.Fatalf("read-only %s changed RAM sessions: before=%+v after=%+v", name, before, after)
							}
							if checkpoint() != saved {
								t.Fatalf("read-only %s changed persisted metadata or checkpoint bytes", name)
							}
							t.Logf("read-only %s: RAM sessions, persisted history/revision and target/draft payloads unchanged", name)
						}
					}
					if phase == "reopen" {
						verifyReadOnly(true)
					}
					turns := 1
					if phase == "resident" {
						turns = 3
					}
					for turn := range turns {
						if turn == 2 {
							// The next writer must recover the same RAM checkpoint
							// after readers replaced/cancelled its live slot state.
							verifyReadOnly(false)
						}
						resp, err := krn.Chat(ctx, request)
						if err != nil {
							t.Fatal(err)
						}
						if len(resp.Choices) != 1 || resp.Choices[0].Message == nil || resp.Usage == nil {
							t.Fatalf("incomplete response: %+v", resp)
						}
						answer := resp.Choices[0].Message
						want := "713"
						if tc.name != "text" {
							want = repeatedCode
							if resp.Usage.DraftAcceptedTokens == 0 || resp.Usage.DraftDisableReason != "" {
								t.Fatalf("speculation inactive: %+v", resp.Usage)
							}
						}
						if got := strings.Join(strings.Fields(answer.Content), " "); got != want {
							t.Fatalf("answer: got %q, want %q", got, want)
						}
						page, err := store.List(ctx, imc.ListQuery{Limit: 2})
						if err != nil || len(page.Sessions) != 1 {
							t.Fatalf("history: got %+v, err %v, want one conversation", page, err)
						}
						current := page.Sessions[0]
						if previous.Ref.Revision > 0 && (current.Ref.Key != previous.Ref.Key || current.Ref.Revision <= previous.Ref.Revision || current.Prefix.Length <= previous.Prefix.Length) {
							t.Fatalf("checkpoint did not advance: previous=%+v current=%+v", previous, current)
						}
						shape := "text"
						if tc.independentDraft {
							shape = "mtp-own"
						}
						record, err := inspectSnapshot(ctx, store, current.Ref, shape, false)
						if err != nil || record.AssistantText != answer.Content {
							t.Fatalf("persisted response: %q, err %v", record.AssistantText, err)
						}
						t.Logf("%s: revision %d, checkpoint %d tokens", phase, current.Ref.Revision, current.Prefix.Length)
						previous = current
						assistant := model.TextMessage(model.RoleAssistant, answer.Content)
						assistant["reasoning_content"] = answer.Reasoning
						request["messages"] = append(request["messages"].([]model.D), assistant,
							model.TextMessage(model.RoleUser, followUp(scenario)))
					}
				}()
			}
			observed.mu.Lock()
			gotHits, restored := observed.resident, observed.target
			observed.mu.Unlock()
			if gotHits != 1 || !restored {
				t.Fatalf("execution evidence: resident hits=%d restored=%t, want 1 and true", gotHits, restored)
			}
		})
	}
}

// TestStorageScenarios preserves the text, vision, and MTP controls without
// making them part of the public example. Every phase uses a fresh model and
// reopens storage, but runs in the test process rather than a new process.
func TestStorageScenarios(t *testing.T) {
	for _, tc := range []struct {
		name, modelEnv, projEnv, drafterEnv string
	}{
		{"text", "KRONK_IMC_TEST_MODEL", "", ""},
		{"vision", "KRONK_IMC_TEST_VISION_MODEL", "KRONK_IMC_TEST_VISION_PROJ", ""},
		{"mtp-own", "KRONK_IMC_TEST_MTP_OWN_MODEL", "", "KRONK_IMC_TEST_MTP_OWN_DRAFTER"},
		{"mtp-shared", "KRONK_IMC_TEST_MTP_SHARED_MODEL", "", "KRONK_IMC_TEST_MTP_SHARED_DRAFTER"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modelPath := os.Getenv(tc.modelEnv)
			if modelPath == "" {
				t.Skipf("set %s to run this native scenario", tc.modelEnv)
			}
			if (tc.projEnv != "" && os.Getenv(tc.projEnv) == "") || (tc.name == "mtp-shared" && os.Getenv(tc.drafterEnv) == "") {
				t.Fatal("provide the matching projector or shared-KV MTP drafter")
			}
			directory := t.TempDir()
			for _, phase := range []string{"save", "cold", "restore"} {
				if err := verifyScenario(tc.name, phase, modelPath, os.Getenv(tc.projEnv), os.Getenv(tc.drafterEnv), directory); err != nil {
					t.Fatalf("%s: %v", phase, err)
				}
			}
			if tc.name == "vision" {
				control := t.TempDir()
				for _, phase := range []string{"save", "changed-image"} {
					if err := verifyScenario(tc.name, phase, modelPath, os.Getenv(tc.projEnv), "", control); err != nil {
						t.Fatalf("%s: %v", phase, err)
					}
				}
			}
		})
	}
}

func verifyScenario(scenario, phase, modelPath, projPath, drafterPath, directory string) (retErr error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	store, err := disk.New(directory)
	if err != nil {
		return err
	}

	defer func() { retErr = errors.Join(retErr, store.Close()) }()

	page, err := store.List(ctx, imc.ListQuery{Limit: 1})
	if err != nil {
		return err
	}

	request, err := initialRequest(scenario)
	if err != nil {
		return err
	}

	var previous imc.Summary

	switch phase {
	case "save":
		if len(page.Sessions) != 0 {
			return errors.New("save phase needs a new directory; existing history is not overwritten by this example")
		}

	case "restore", "cold", "changed-image":
		if len(page.Sessions) == 0 {
			return errors.New("run the save phase first")
		}

		previous = page.Sessions[0]

		record, err := inspectSnapshot(ctx, store, previous.Ref, scenario, false)
		if err != nil {
			return err
		}

		if err := json.Unmarshal(record.Request, &request); err != nil {
			return err
		}

		var conversation struct {
			Messages []model.D `json:"messages"`
		}
		if err := json.Unmarshal(record.Request, &conversation); err != nil {
			return err
		}

		if record.AssistantText == "" {
			return errors.New("saved response has no final text to replay")
		}

		if phase == "changed-image" {
			if len(conversation.Messages) != 1 {
				return errors.New("changed-image needs the original save; use a separate directory before running restore")
			}

			image, err := colorImage(true)
			if err != nil {
				return err
			}

			// Keep the original input text unchanged; do not replay the saved
			// final answer, which would reveal the original image's color.
			conversation.Messages[0] = model.ImageMessage(visionQuestion, image, "png")[0]
			request["messages"] = conversation.Messages
		} else {
			request["messages"] = append(conversation.Messages,
				model.D{"role": "assistant", "content": record.AssistantText},
				model.D{"role": "user", "content": followUp(scenario)})
		}
	}

	if err := kronk.Init(kronk.WithLibPath(os.Getenv("KRONK_IMC_TEST_LIB_PATH"))); err != nil {
		return err
	}

	var observed evidence
	opts := []model.Option{
		model.WithModelFiles([]string{modelPath}),
		model.WithProjFile(projPath), model.WithDrafterFile(drafterPath),
		model.WithContextWindow(2048), model.WithNSeqMax(1),
		model.WithIncrementalCache(true), model.WithCacheMinTokens(1),
		model.WithLog(observed.log),
	}

	if phase != "cold" {
		opts = append(opts, model.WithStorage(model.StorageConfig{Store: store}))
	}

	speculation := model.SpeculationDisabled
	if strings.HasPrefix(scenario, "mtp-") {
		speculation = model.SpeculationMTP // Never silently select target-only.
	}

	opts = append(opts, model.WithSpeculationMode(speculation))
	krn, err := kronk.NewWithContext(ctx, opts...)
	if err != nil {
		return err
	}

	defer func() { retErr = errors.Join(retErr, krn.Unload(context.Background())) }()

	response, err := krn.Chat(ctx, request)
	if err != nil {
		return err
	}

	if len(response.Choices) == 0 || response.Choices[0].Message == nil || response.Choices[0].Message.Content == "" || response.Usage == nil {
		return errors.New("model returned no final text or usage")
	}

	fmt.Printf("Assistant: %s\nCached prompt tokens: %d\n", response.Choices[0].Message.Content, response.Usage.PromptTokensDetails.CachedTokens)
	if err := observed.check(scenario, phase, response); err != nil {
		return err
	}

	page, err = store.List(ctx, imc.ListQuery{Limit: 2})
	if err != nil {
		return err
	}

	if phase == "cold" {
		if len(page.Sessions) != 1 || page.Sessions[0] != previous {
			return errors.New("cold control changed saved history")
		}
		fmt.Printf("PASS: %s cold control; history unchanged\n", scenario)
		return nil
	}

	wantSessions := 1
	if phase == "changed-image" {
		wantSessions = 2
	}

	if len(page.Sessions) != wantSessions {
		return fmt.Errorf("expected %d saved conversations, got %d", wantSessions, len(page.Sessions))
	}

	current := page.Sessions[0]
	if phase == "restore" && (current.Ref.Key != previous.Ref.Key || current.Ref.Revision <= previous.Ref.Revision) {
		return errors.New("restored checkpoint did not advance under the same conversation ID")
	}

	if phase == "changed-image" && (current.Ref.Key == previous.Ref.Key || page.Sessions[1] != previous) {
		return errors.New("changed image reused or overwrote the original conversation")
	}

	record, err := inspectSnapshot(ctx, store, current.Ref, scenario, phase == "changed-image")
	if err != nil {
		return err
	}

	if record.AssistantText != response.Choices[0].Message.Content {
		return errors.New("stored assistant text differs from the delivered response")
	}

	fmt.Printf("Saved conversation: %s\nRevision: %d\n", current.Ref.Key.ID, current.Ref.Revision)
	fmt.Printf("PASS: %s %s phase\n", scenario, phase)

	return nil
}
