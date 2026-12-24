package chatapi_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"uuid"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/apitest"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/security"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/security/auth"
	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/tests/testlib"
)

var grammarJSONObject = `root ::= object
value ::= object | array | string | number | "true" | "false" | "null"
object ::= "{" ws ( string ":" ws value ("," ws string ":" ws value)* )? ws "}"
array ::= "[" ws ( value ("," ws value)* )? ws "]"
string ::= "\"" ([^"\\] | "\\" ["\\bfnrt/] | "\\u" [0-9a-fA-F]{4})* "\""
number ::= "-"? ("0" | [1-9][0-9]*) ("." [0-9]+)? ([eE] [+-]? [0-9]+)?
ws ::= [ \t\n\r]*`

var (
	gw        = os.Getenv("GITHUB_WORKSPACE")
	imageFile = filepath.Join(gw, "examples/samples/giraffe.jpg")
	audioFile = filepath.Join(gw, "examples/samples/jfk.wav")
)

const (
	qwen3ModelID  = "unsloth/Qwen3-1.7B-Q4_K_M"
	visionModelID = "unsloth/Qwen3.5-0.8B-Q8_0"
)

func Test_API(t *testing.T) {
	test := apitest.NewWithModelConfig(t, "Test_API", "testdata/model_config.yaml")

	tokens := createTokens(t, test.Sec)

	// =========================================================================
	// Tests are organized by model to minimize model loading/unloading.
	// Each model group runs all its tests before moving to the next model.

	// -------------------------------------------------------------------------
	// Model: Qwen3-1.7B-Q4_K_M (text chat and responses)

	test.Run(t, chatNonStreamQwen3(t, tokens), "chat-nonstream-qwen3")
	test.RunStreaming(t, chatStreamQwen3(t, tokens), "chat-stream-qwen3")
	test.Run(t, chatContextOverflowQwen3(tokens), "chat-context-overflow-qwen3")
	test.Run(t, chatArrayFormatQwen3(t, tokens), "chat-array-format-qwen3")
	test.RunStreaming(t, chatArrayFormatStreamQwen3(t, tokens), "chat-array-format-stream-qwen3")
	test.RunStreaming(t, chatStreamOptionsQwen3(tokens), "chat-stream-options-qwen3")
	t.Run("generation-outcomes-qwen3", func(t *testing.T) {
		generationOutcomes(t, test, tokens)
	})
	t.Run("chat-stream-imc-qwen3", func(t *testing.T) {
		chatStreamState(t, test, tokens["chat-completions"], qwen3ModelID, true)
	})
	test.Run(t, chatGrammarQwen3(t, tokens), "chat-grammar-qwen3")
	test.RunStreaming(t, chatGrammarStreamQwen3(t, tokens), "chat-grammar-stream-qwen3")
	test.Run(t, chatToolCallQwen3(t, tokens), "chat-toolcall-qwen3")
	test.RunStreaming(t, chatToolCallStreamQwen3(t, tokens), "chat-toolcall-stream-qwen3")
	test.Run(t, respNonStreamQwen3(t, tokens), "resp-nonstream-qwen3")
	test.RunStreaming(t, respStreamQwen3(t, tokens), "resp-stream-qwen3")
	test.RunStreaming(t, respStreamContractsQwen3(t, tokens), "resp-stream-contracts-qwen3")
	test.Run(t, msgsNonStreamQwen3(t, tokens), "msgs-nonstream-qwen3")
	test.RunStreaming(t, msgsStreamQwen3(t, tokens), "msgs-stream-qwen3")
	t.Run("msgs-tool-roundtrip-qwen3", func(t *testing.T) {
		msgsToolRoundTrip(t, test, tokens["messages"])
	})
	test.Run(t, tokenize200(tokens), "tokenize-200")
	t.Run("tokenize-errors", func(t *testing.T) {
		tokenizeErrors(t, test, tokens["tokenize"])
	})
	t.Run("chat-transport-qwen3", func(t *testing.T) {
		chatTransport(t, test, tokens["chat-completions"], qwen3ModelID, 1)
	})
	t.Run("chat-stream-imc-off-qwen3", func(t *testing.T) {
		chatStreamState(t, test, tokens["chat-completions"], qwen3ModelID+"/IMCOff", false)
	})
	t.Run("chat-transport-peer-qwen3", func(t *testing.T) {
		chatTransport(t, test, tokens["chat-completions"], qwen3ModelID+"/Transport2", 2,
			streamEndpoint{"/v1/responses", tokens["responses"]},
			streamEndpoint{"/v1/messages", tokens["messages"]})
	})

	// -------------------------------------------------------------------------
	// Model: Qwen3.5-0.8B-Q8_0 (vision)

	t.Run("chat-stream-imc-qwen35", func(t *testing.T) {
		chatStreamState(t, test, tokens["chat-completions"], visionModelID, true)
	})
	test.Run(t, chatImageQwen35(t, tokens), "chat-image-qwen35")
	test.Run(t, respImageQwen35(t, tokens), "resp-image-qwen35")
	test.Run(t, msgsImageQwen35(t, tokens), "msgs-image-qwen35")
	t.Run("chat-media-state-qwen35", func(t *testing.T) {
		chatMediaState(t, test, tokens["chat-completions"], visionModelID)
	})
	t.Run("chat-transport-qwen35", func(t *testing.T) {
		chatTransport(t, test, tokens["chat-completions"], visionModelID, 1)
	})
	t.Run("chat-transport-peer-qwen35", func(t *testing.T) {
		chatTransport(t, test, tokens["chat-completions"], visionModelID+"/Transport2", 2)
	})

	// -------------------------------------------------------------------------
	// Model: Qwen2.5-Omni-3B-Q4_K_M (audio)

	test.Run(t, chatAudioQwen25Omni(t, tokens), "chat-audio-qwen25omni")
	test.Run(t, respAudioQwen25Omni(t, tokens), "resp-audio-qwen25omni")

	// -------------------------------------------------------------------------
	// Model: nomic-embed-text-v1.5.Q8_0

	test.Run(t, chatEmbed200(tokens), "embedding-200")
	t.Run("embedding-integrity", func(t *testing.T) {
		operationIntegrity(t, test, tokens["embeddings"], embeddingModelID, "/v1/embeddings")
	})

	// -------------------------------------------------------------------------
	// Model: bge-reranker-v2-m3-Q8_0

	test.Run(t, rerank200(tokens), "rerank-200")
	t.Run("rerank-integrity", func(t *testing.T) {
		operationIntegrity(t, test, tokens["rerank"], "gpustack/bge-reranker-v2-m3-Q8_0", "/v1/rerank")
	})

	// -------------------------------------------------------------------------
	// Model: Jev-Style-0.8B-Decision-v3-Q8_0

	test.Run(t, decision200(tokens), "decision-200")
	test.Run(t, decisionNegative(tokens), "decision-negative")

	// -------------------------------------------------------------------------
	// Model: ggml-tiny.bin (whisper / bucky)

	test.Run(t, audioTranscriptions200(t, tokens), "audio-transcriptions-200")
	test.Run(t, audioTranslations200(t, tokens), "audio-translations-200")

	// -------------------------------------------------------------------------
	// Auth tests (don't require model loading, use tokens without the required grant)

	test.Run(t, chatEndpoint403(tokens), "chatEndpoint-403")
	test.Run(t, respEndpoint403(tokens), "respEndpoint-403")
	test.Run(t, msgsEndpoint403(tokens), "msgsEndpoint-403")
	test.Run(t, embed403(tokens), "embedding-403")
	test.Run(t, rerank403(tokens), "rerank-403")
	test.Run(t, decision403(tokens), "decision-403")
	test.Run(t, tokenize403(tokens), "tokenize-403")
	test.Run(t, audioTranscriptions403(t, tokens), "audio-transcriptions-403")
	test.Run(t, audioTranslations403(t, tokens), "audio-translations-403")
}

// =============================================================================

func createTokens(t *testing.T, sec *security.Security) map[string]string {
	tokens := make(map[string]string)

	token, err := sec.GenerateToken(true, nil, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["admin"] = token

	// -------------------------------------------------------------------------

	token, err = sec.GenerateToken(true, nil, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["non-admin-no-endpoints"] = token

	// -------------------------------------------------------------------------

	endpoints := map[string]auth.RateLimit{
		"chat-completions": {
			Limit:  0,
			Window: auth.RateUnlimited,
		},
	}

	token, err = sec.GenerateToken(false, endpoints, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["chat-completions"] = token

	// -------------------------------------------------------------------------

	endpoints = map[string]auth.RateLimit{
		"decision": {
			Limit:  0,
			Window: auth.RateUnlimited,
		},
	}

	token, err = sec.GenerateToken(false, endpoints, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["decision"] = token

	// -------------------------------------------------------------------------

	endpoints = map[string]auth.RateLimit{
		"embeddings": {
			Limit:  0,
			Window: auth.RateUnlimited,
		},
	}

	token, err = sec.GenerateToken(false, endpoints, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["embeddings"] = token

	// -------------------------------------------------------------------------

	endpoints = map[string]auth.RateLimit{
		"responses": {
			Limit:  0,
			Window: auth.RateUnlimited,
		},
	}

	token, err = sec.GenerateToken(false, endpoints, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["responses"] = token

	// -------------------------------------------------------------------------

	endpoints = map[string]auth.RateLimit{
		"rerank": {
			Limit:  0,
			Window: auth.RateUnlimited,
		},
	}

	token, err = sec.GenerateToken(false, endpoints, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["rerank"] = token

	// -------------------------------------------------------------------------

	endpoints = map[string]auth.RateLimit{
		"messages": {
			Limit:  0,
			Window: auth.RateUnlimited,
		},
	}

	token, err = sec.GenerateToken(false, endpoints, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["messages"] = token

	// -------------------------------------------------------------------------

	endpoints = map[string]auth.RateLimit{
		"tokenize": {
			Limit:  0,
			Window: auth.RateUnlimited,
		},
	}

	token, err = sec.GenerateToken(false, endpoints, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["tokenize"] = token

	// -------------------------------------------------------------------------

	endpoints = map[string]auth.RateLimit{
		"transcriptions": {
			Limit:  0,
			Window: auth.RateUnlimited,
		},
	}

	token, err = sec.GenerateToken(false, endpoints, 60*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	tokens["transcriptions"] = token

	return tokens
}

func readFile(file string) ([]byte, error) {
	if _, err := os.Stat(file); err != nil {
		return nil, fmt.Errorf("error accessing file %q: %w", file, err)
	}

	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("error reading file %q: %w", file, err)
	}

	return data, nil
}

// =============================================================================

type responseValidator struct {
	resp      *model.ChatResponse
	streaming bool
	errors    []string
	warnings  []string
}

func validateResponse(got any, streaming bool) responseValidator {
	return responseValidator{resp: got.(*model.ChatResponse), streaming: streaming}
}

func (v responseValidator) getMsg() model.ResponseMessage {
	if v.streaming && v.resp.Choices[0].FinishReason() == "" && v.resp.Choices[0].Delta != nil {
		return *v.resp.Choices[0].Delta
	}
	if v.resp.Choices[0].Message != nil {
		return *v.resp.Choices[0].Message
	}
	return model.ResponseMessage{}
}

func (v responseValidator) hasValidUUID() responseValidator {
	id := v.resp.ID

	// Try parsing as-is first.
	if _, err := uuid.Parse(id); err == nil {
		return v
	}

	// Try extracting UUID from the last 36 characters (after prefix).
	if len(id) >= 36 {
		if _, err := uuid.Parse(id[len(id)-36:]); err == nil {
			return v
		}
	}

	v.errors = append(v.errors, "expected id to contain a valid UUID")

	return v
}

func (v responseValidator) hasCreated() responseValidator {
	if v.resp.Created <= 0 {
		v.errors = append(v.errors, "expected created to be greater than 0")
	}

	return v
}

func (v responseValidator) hasUsage(reasoning bool) responseValidator {
	u := v.resp.Usage
	if u == nil {
		v.errors = append(v.errors, "expected usage to be present")
		return v
	}

	if u.PromptTokens <= 0 {
		v.errors = append(v.errors, "expected prompt_tokens to be greater than 0")
	}

	if reasoning && u.CompletionTokensDetails.ReasoningTokens <= 0 {
		v.errors = append(v.errors, "expected reasoning_tokens to be greater than 0")
	}

	if u.CompletionTokens <= 0 {
		v.errors = append(v.errors, "expected completion_tokens to be greater than 0")
	}

	reasoningTokens := u.CompletionTokensDetails.ReasoningTokens
	if reasoningTokens < 0 || reasoningTokens > u.CompletionTokens {
		v.errors = append(v.errors, "expected reasoning_tokens to be a subset of completion_tokens")
	}

	if u.TotalTokens != u.PromptTokens+u.CompletionTokens {
		v.errors = append(v.errors, "expected total_tokens to equal prompt_tokens + completion_tokens")
	}

	if u.TotalTokens <= 0 {
		v.errors = append(v.errors, "expected total_tokens to be greater than 0")
	}

	if u.TokensPerSecond < 0 || (u.CompletionTokens > 1 && u.TokensPerSecond == 0) {
		v.errors = append(v.errors, "expected tokens_per_second to be nonnegative and positive for multiple tokens")
	}

	return v
}

func TestChatResponseUsage(t *testing.T) {
	for _, tt := range []struct {
		name             string
		completionTokens int
		tokensPerSecond  float64
		wantErr          bool
	}{
		{name: "one token zero throughput", completionTokens: 1},
		{name: "one token negative throughput", completionTokens: 1, tokensPerSecond: -1, wantErr: true},
		{name: "multiple tokens zero throughput", completionTokens: 2, wantErr: true},
		{name: "multiple tokens positive throughput", completionTokens: 2, tokensPerSecond: 30},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp := &model.ChatResponse{Usage: &model.Usage{
				PromptTokens:     20,
				CompletionTokens: tt.completionTokens,
				TotalTokens:      20 + tt.completionTokens,
				TokensPerSecond:  tt.tokensPerSecond,
			}}
			got := validateResponse(resp, false).hasUsage(false).result(t)
			if (got != "") != tt.wantErr {
				t.Errorf("usage validation: got %q, wantErr %t", got, tt.wantErr)
			}
		})
	}
}

func (v responseValidator) hasValidChoice() responseValidator {
	switch {
	case len(v.resp.Choices) == 0:
		v.errors = append(v.errors, "expected at least one choice")

	case v.resp.Choices[0].Index != 0:
		v.errors = append(v.errors, "expected index to be 0")
	}

	return v
}

func (v responseValidator) hasContent() responseValidator {
	if len(v.resp.Choices) == 0 {
		v.errors = append(v.errors, "expected at least one choice")
		return v
	}

	if v.getMsg().Content == "" {
		v.errors = append(v.errors, "expected content to be non-empty")
	}

	return v
}

func (v responseValidator) hasReasoning() responseValidator {
	if len(v.resp.Choices) == 0 {
		v.errors = append(v.errors, "expected at least one choice")
		return v
	}

	if v.getMsg().Reasoning == "" {
		v.errors = append(v.errors, "expected reasoning to be non-empty")
	}

	return v
}

func (v responseValidator) warnContainsInContent(find string) responseValidator {
	if len(v.resp.Choices) == 0 {
		return v
	}

	if !strings.Contains(strings.ToLower(v.getMsg().Content), find) {
		v.warnings = append(v.warnings, fmt.Sprintf("WARNING: expected to find %q in content, got: %s", find, v.getMsg().Content))
	}

	return v
}

func (v responseValidator) warnContainsInReasoning(find string) responseValidator {
	if len(v.resp.Choices) == 0 {
		return v
	}

	if !strings.Contains(strings.ToLower(v.getMsg().Reasoning), find) {
		v.warnings = append(v.warnings, fmt.Sprintf("WARNING: expected to find %q in reasoning, got: %s", find, v.getMsg().Reasoning))
	}

	return v
}

func (v responseValidator) hasNoLogprobs() responseValidator {
	if len(v.resp.Choices) == 0 {
		return v
	}

	if v.resp.Choices[0].Logprobs != nil {
		v.errors = append(v.errors, "expected logprobs to be nil in final streaming chunk")
	}

	return v
}

func (v responseValidator) hasLogprobs(topLogprobs int) responseValidator {
	if len(v.resp.Choices) == 0 {
		v.errors = append(v.errors, "expected at least one choice for logprobs check")
		return v
	}

	logprobs := v.resp.Choices[0].Logprobs
	if logprobs == nil {
		v.errors = append(v.errors, "expected logprobs to be non-nil")
		return v
	}

	if len(logprobs.Content) == 0 {
		v.errors = append(v.errors, "expected logprobs.content to have at least one entry")
		return v
	}

	for i, lp := range logprobs.Content {
		if lp.Token == "" {
			v.errors = append(v.errors, fmt.Sprintf("expected logprobs.content[%d].token to be non-empty", i))
		}

		if lp.Logprob > 0 {
			v.errors = append(v.errors, fmt.Sprintf("expected logprobs.content[%d].logprob to be <= 0, got %f", i, lp.Logprob))
		}

		if len(lp.Bytes) == 0 {
			v.errors = append(v.errors, fmt.Sprintf("expected logprobs.content[%d].bytes to be non-empty", i))
		}

		if topLogprobs > 0 {
			if len(lp.TopLogprobs) == 0 {
				v.errors = append(v.errors, fmt.Sprintf("expected logprobs.content[%d].top_logprobs to have entries", i))
			} else if len(lp.TopLogprobs) > topLogprobs {
				v.errors = append(v.errors, fmt.Sprintf("expected logprobs.content[%d].top_logprobs to have at most %d entries, got %d", i, topLogprobs, len(lp.TopLogprobs)))
			}
		}
	}

	return v
}

func (v responseValidator) hasGrammarJSON() responseValidator {
	if len(v.resp.Choices) == 0 {
		v.errors = append(v.errors, "expected at least one choice")
		return v
	}

	content := strings.TrimSpace(v.getMsg().Content)
	if content == "" {
		v.errors = append(v.errors, "expected content to be non-empty for JSON validation")
		return v
	}

	if result := testlib.TestGrammarStreamingContent(content, v.resp.Model); result.Err != nil {
		v.errors = append(v.errors, result.Err.Error())
	}

	return v
}

func (v responseValidator) hasToolCalls(funcName string, argName string, find string) responseValidator {
	result := testlib.TestChatResponse(*v.resp, v.resp.Model, v.resp.Object, find, funcName, argName, v.streaming, false)
	if result.Err != nil {
		v.errors = append(v.errors, result.Err.Error())
	}

	return v
}

func validateChatUsageStream(events []json.RawMessage) string {
	return validateChatUsageStreamReasoning(events, true)
}

func validateChatUsageStreamReasoning(events []json.RawMessage, reasoning bool) string {
	if len(events) < 2 {
		return fmt.Sprintf("expected terminal choice and usage events, got %d events", len(events))
	}
	if diff := validateChatChoices(events[:len(events)-1]); diff != "" {
		return diff
	}

	for i, data := range events[:len(events)-1] {
		var event map[string]json.RawMessage
		if err := json.Unmarshal(data, &event); err != nil {
			return fmt.Sprintf("stream event %d: unmarshal: %v", i, err)
		}

		usage, exists := event["usage"]
		if !exists || string(usage) != "null" {
			return fmt.Sprintf("stream event %d: usage: got %s, want null", i, usage)
		}
	}

	var terminal model.ChatResponse
	if err := json.Unmarshal(events[len(events)-2], &terminal); err != nil {
		return fmt.Sprintf("terminal choice event: unmarshal: %v", err)
	}
	if len(terminal.Choices) != 1 {
		return fmt.Sprintf("terminal choice event: got %d choices, want 1", len(terminal.Choices))
	}
	switch terminal.Choices[0].FinishReason() {
	case model.FinishReasonStop, model.FinishReasonLength, model.FinishReasonTool:
	default:
		return fmt.Sprintf("terminal choice event: invalid finish_reason %q", terminal.Choices[0].FinishReason())
	}

	var trailer model.ChatResponse
	if err := json.Unmarshal(events[len(events)-1], &trailer); err != nil {
		return fmt.Sprintf("usage event: unmarshal: %v", err)
	}
	if trailer.Choices == nil || len(trailer.Choices) != 0 {
		return fmt.Sprintf("usage event choices: got %v, want []", trailer.Choices)
	}
	if trailer.Usage == nil {
		return "usage event: expected usage"
	}
	if trailer.Usage.PromptTokens <= 0 {
		return fmt.Sprintf("usage event prompt_tokens: got %d, want greater than 0", trailer.Usage.PromptTokens)
	}
	if trailer.Usage.CompletionTokens <= 0 {
		return fmt.Sprintf("usage event completion_tokens: got %d, want greater than 0", trailer.Usage.CompletionTokens)
	}
	if reasoning && trailer.Usage.CompletionTokensDetails.ReasoningTokens <= 0 {
		return fmt.Sprintf("usage event reasoning_tokens: got %d, want greater than 0", trailer.Usage.CompletionTokensDetails.ReasoningTokens)
	}
	if reasoningTokens := trailer.Usage.CompletionTokensDetails.ReasoningTokens; reasoningTokens < 0 || reasoningTokens > trailer.Usage.CompletionTokens {
		return fmt.Sprintf("usage event reasoning_tokens: got %d, want a subset of completion_tokens", reasoningTokens)
	}
	if trailer.Usage.TotalTokens != trailer.Usage.PromptTokens+trailer.Usage.CompletionTokens {
		return fmt.Sprintf("usage event total_tokens: got %d, want prompt_tokens + completion_tokens", trailer.Usage.TotalTokens)
	}
	// Decode throughput excludes the first token (which arrives with prefill).
	// A one-token, length-limited completion therefore legitimately reports zero.
	if trailer.Usage.TokensPerSecond < 0 || (trailer.Usage.CompletionTokens > 1 && trailer.Usage.TokensPerSecond == 0) {
		return fmt.Sprintf("usage event tokens_per_second: got %f, want nonnegative and positive for multiple tokens", trailer.Usage.TokensPerSecond)
	}
	if trailer.ID != terminal.ID ||
		trailer.Object != terminal.Object ||
		trailer.Created != terminal.Created ||
		trailer.Model != terminal.Model ||
		trailer.SystemFingerprint != terminal.SystemFingerprint {
		return "usage event metadata does not match the terminal choice event"
	}

	return ""
}

func validateToolCallStream(events []json.RawMessage, funcName string, argName string, find ...string) string {
	type functionDelta struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	type toolCallDelta struct {
		ID       string        `json:"id"`
		Index    *int          `json:"index"`
		Type     string        `json:"type"`
		Function functionDelta `json:"function"`
	}
	type streamEvent struct {
		ID      string `json:"id"`
		Choices []struct {
			Delta struct {
				ToolCalls []toolCallDelta `json:"tool_calls"`
			} `json:"delta"`
			FinishReason *string `json:"finish_reason"`
		} `json:"choices"`
	}

	if len(events) == 0 {
		return "expected at least one streaming event"
	}

	var completionID string
	calls := make([]struct {
		id        string
		arguments strings.Builder
		named     bool
	}, len(find))
	ids := make(map[string]int)

	for i, data := range events {
		var event streamEvent
		if err := json.Unmarshal(data, &event); err != nil {
			return fmt.Sprintf("stream event %d: unmarshal: %v", i, err)
		}
		if event.ID == "" {
			return fmt.Sprintf("stream event %d: expected completion id", i)
		}
		if completionID == "" {
			completionID = event.ID
		} else if event.ID != completionID {
			return fmt.Sprintf("stream event %d: completion id changed from %q to %q", i, completionID, event.ID)
		}
		if len(event.Choices) != 1 {
			return fmt.Sprintf("stream event %d: expected one choice", i)
		}

		choice := event.Choices[0]
		if (choice.FinishReason != nil) != (i == len(events)-1) || (choice.FinishReason != nil && *choice.FinishReason != model.FinishReasonTool) {
			return "expected tool_calls finish only on final choice"
		}
		for _, toolCall := range choice.Delta.ToolCalls {
			if toolCall.Index == nil || *toolCall.Index < 0 || *toolCall.Index >= len(calls) {
				return fmt.Sprintf("stream event %d: missing or invalid tool call index", i)
			}
			idx := *toolCall.Index
			call := &calls[idx]
			if toolCall.ID != "" {
				if prev, ok := ids[toolCall.ID]; ok && prev != idx || call.id != "" && call.id != toolCall.ID {
					return fmt.Sprintf("stream event %d: tool call identity changed", i)
				}
				call.id, ids[toolCall.ID] = toolCall.ID, idx
			}
			if toolCall.Type != "" && toolCall.Type != "function" {
				return fmt.Sprintf("stream event %d: tool call type: got %q, want %q", i, toolCall.Type, "function")
			}
			if toolCall.Function.Name != "" {
				if toolCall.Function.Name != funcName {
					return fmt.Sprintf("stream event %d: function name: got %q, want %q", i, toolCall.Function.Name, funcName)
				}
				call.named = true
			}
			call.arguments.WriteString(toolCall.Function.Arguments)
		}
	}

	for i, want := range find {
		call := &calls[i]
		if call.id == "" || !call.named {
			return fmt.Sprintf("tool call %d: missing id or function name", i)
		}
		var args map[string]any
		if err := json.Unmarshal([]byte(call.arguments.String()), &args); err != nil {
			return fmt.Sprintf("tool call %d: invalid arguments: %v", i, err)
		}
		value, ok := args[argName].(string)
		if !ok || !containsIgnoreCase(value, want) {
			return fmt.Sprintf("tool call %d: expected %q containing %q, got %v", i, argName, want, args)
		}
	}

	return ""
}

func (v responseValidator) result(t *testing.T) string {
	for _, w := range v.warnings {
		t.Log(w)
	}

	if len(v.errors) == 0 {
		return ""
	}

	return strings.Join(v.errors, "; ")
}

// =============================================================================

type respResponseValidator struct {
	resp     *kronk.ResponseResponse
	errors   []string
	warnings []string
}

func validateRespResponse(got any) respResponseValidator {
	return respResponseValidator{resp: got.(*kronk.ResponseResponse)}
}

func (v respResponseValidator) hasValidID() respResponseValidator {
	if v.resp.ID == "" || len(v.resp.ID) < 5 {
		v.errors = append(v.errors, "expected id to be a valid response ID")
	}

	return v
}

func (v respResponseValidator) hasCreatedAt() respResponseValidator {
	if v.resp.CreatedAt <= 0 {
		v.errors = append(v.errors, "expected created_at to be greater than 0")
	}

	return v
}

func (v respResponseValidator) hasStatus(expected string) respResponseValidator {
	if v.resp.Status != expected {
		v.errors = append(v.errors, "expected status to be "+expected)
	}

	return v
}

func (v respResponseValidator) hasOutput() respResponseValidator {
	if len(v.resp.Output) == 0 {
		v.errors = append(v.errors, "expected at least one output item")
	}

	return v
}

func (v respResponseValidator) hasOutputText() respResponseValidator {
	if len(v.resp.Output) == 0 {
		return v
	}

	for _, item := range v.resp.Output {
		if item.Type == "message" && len(item.Content) > 0 {
			for _, content := range item.Content {
				if content.Type == "output_text" && content.Text != "" {
					return v
				}
			}
		}
	}

	v.errors = append(v.errors, "expected output to contain text content")
	return v
}

func (v respResponseValidator) warnContainsInContent(find string) respResponseValidator {
	if len(v.resp.Output) == 0 {
		return v
	}

	for _, item := range v.resp.Output {
		if item.Type == "message" && len(item.Content) > 0 {
			for _, content := range item.Content {
				if content.Type == "output_text" {
					if containsIgnoreCase(content.Text, find) {
						return v
					}
				}
			}
		}
	}

	v.warnings = append(v.warnings, "WARNING: expected to find \""+find+"\" in content, got: "+v.extractContent())
	return v
}

func (v respResponseValidator) result(t *testing.T) string {
	for _, w := range v.warnings {
		t.Log(w)
	}

	if len(v.errors) == 0 {
		return ""
	}

	return strings.Join(v.errors, "; ")
}

func containsIgnoreCase(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

func (v respResponseValidator) extractContent() string {
	var texts []string
	for _, item := range v.resp.Output {
		if item.Type == "message" {
			for _, content := range item.Content {
				if content.Type == "output_text" && content.Text != "" {
					texts = append(texts, content.Text)
				}
			}
		}
	}
	return strings.Join(texts, " | ")
}
