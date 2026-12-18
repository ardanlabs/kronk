package model

import (
	"context"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

// =============================================================================
// Parser Plugin Contract
//
// A parser plugin teaches the model server how a particular model lineage
// (Qwen, GPT-OSS, Mistral, Gemma, GLM, …) emits two kinds of structured
// content during streaming generation:
//
//  1. Reasoning vs answer vs tool-call content (per-token classification),
//     surfaced through the StateMachine interface.
//
//  2. Final tool-call payloads (parsed once at end-of-stream from the
//     accumulated tool-call buffer), surfaced through ToolCall.
//
// A single Parser implementation is selected at Model.Load() based on
// the chat template, architecture, and model name. The selected plugin
// lives on *Model for the lifetime of the model and is safe for concurrent
// use across slots — except for NewStateMachine, which returns a fresh,
// slot-owned state machine on every call.
//
// Built-in implementations live under model/internal/parsers/<name>/ and
// are selected by the model package. Applications may register custom parsers
// through RegisterParser before loading models; custom parsers take precedence.
// =============================================================================

func channelName(channel Channel) string {
	return channel.String()
}

// Prime the parser for reasoning opened by the template, without counting
// prompt markers as output. A grammar constrains the first generated token.
func (s *slot) primeReasoning(parser Parser) {
	if s.job.params.Grammar != "" {
		return
	}

	if s.primeReasoningState(parser, s.stateMachine) {
		s.reasonFlag = 1
	}
}

// Some templates supply a complete opening frame after a tool result.
// Only the current assistant prefix belongs to this generation.
func (s *slot) primeReasoningState(parser Parser, state StateMachine) bool {
	prompt := strings.TrimRight(s.job.prompt.text, " \t\r\n")
	if s.job.params.MaxReasoningTokens > 0 {
		ender, ok := state.(parsers.ReasoningEnder)
		if !ok {
			return false
		}
		for _, prefix := range ender.ReasoningPrefixes() {
			if strings.HasSuffix(prompt, prefix) {
				primeReasoningPrefix(state, prefix)
				return true
			}
		}
		return false
	}

	// Preserve the original priming behavior without a budget.
	switch {
	case strings.HasSuffix(prompt, "<think>"):
		state.Classify("<think>")
	case strings.HasSuffix(prompt, "<|open|>think<|sep|>"):
		state.Classify("<|open|>think<|sep|>")
	case strings.HasSuffix(prompt, "<|channel>thought") && parser.Name() == "gemma":
		primeReasoningPrefix(state, "<|channel>thought")
	default:
		return false
	}
	return true
}

func primeReasoningPrefix(state StateMachine, prefix string) {
	if prefix == "<|channel>thought" {
		// Gemma consumes the channel name separately from the opener.
		state.Classify("<|channel>")
		state.Classify("thought")
		return
	}
	state.Classify(strings.TrimPrefix(prefix, "assistant"))
}

func slotChannel(s *slot) Channel {
	switch {
	case s.reasonFlag > 0:
		return ChannelReasoning
	case s.toolFlag > 0:
		return ChannelTool
	case s.completionFlag > 0:
		return ChannelAnswer
	default:
		return ChannelNone
	}
}

// Result is the per-token outcome returned by StateMachine.Classify.
//
// Content may be empty when the token is a structural marker that has been
// fully consumed by the state machine (e.g. <think>, <tool_call>). When
// Content is non-empty, it is routed to the appropriate accumulator based on
// Channel.
type Result struct {
	Channel Channel
	Content string
}

// StateMachine is the per-request, per-slot streaming state machine. One
// instance is created per slot via Parser.NewStateMachine and reused
// across requests on that slot via Reset.
//
// Implementations may consume protocol framing. Once content has been
// recognized as answer, reasoning, or tool payload, unexpected non-whitespace
// continuations must be returned on an appropriate channel so final parsing can
// reject malformed output atomically.
//
// Behavior is undefined if Classify is called after a previous call returned
// eog=true. Callers must invoke Reset before reusing the state machine.
type StateMachine interface {
	// Classify classifies a single decoded token's content and returns the
	// Result plus whether the model has signaled end-of-generation.
	Classify(content string) (r Result, eog bool)

	// Reset returns the state machine to its initial state for reuse.
	Reset()
}

// TokenStateMachine optionally classifies decoded output with native token
// provenance. The engine calls ClassifyToken instead of Classify when supported.
// special is true only when content is one complete vocabulary token marked
// CONTROL or USER_DEFINED. Ordinary text, UTF-8 assembly, and truncated tokens
// are not special, even when their text spells a protocol marker.
// Implementations decide which special tokens have protocol meaning.
type TokenStateMachine interface {
	ClassifyToken(content string, special bool) (r Result, eog bool)
}

// VocabEOGConsumer is optionally implemented by state machines whose native
// framing uses a token that the vocabulary also classifies as end-of-generation.
type VocabEOGConsumer interface {
	// ConsumeVocabEOG consumes the textual representation of the sampled EOG
	// token before the state machine is flushed.
	ConsumeVocabEOG(content string)
}

// ToolAwareStateMachine is optionally implemented by state machines that
// need the request's declared tools to distinguish an unmarked tool call from
// ordinary answer content.
type ToolAwareStateMachine interface {
	SetTools(tools []D)
}

// StateMachineFlusher is implemented by state machines that may retain model
// output not yet returned by Classify.
//
// Flush drains that output at successful end-of-generation. It must not return
// content previously returned by Classify. Callers invoke Flush until it returns
// a zero Result so state machines can preserve multiple channel transitions
// retained from one decoded piece.
type StateMachineFlusher interface {
	Flush() Result
}

// ToolCallDeltaStreamer is implemented by state machines that can translate
// model-native tool-call starts into OpenAI-compatible activity deltas.
// ToolCallDeltas drains deltas produced by the most recent Classify call.
type ToolCallDeltaStreamer interface {
	ToolCallDeltas() []ResponseToolCallDelta

	// StartedToolCalls returns the tool-call identities emitted during the
	// current request. Callers must not modify the returned slice.
	StartedToolCalls() []ResponseToolCallDelta
}

// Parser is the plugin interface implemented by each model lineage.
// Built-in implementations are model-internal. Applications implement this
// interface to add custom parsers through RegisterParser.
type Parser interface {
	// Name returns the parser identifier (e.g. "fallback", "gpt-oss").
	// Used for logging and as the override key in model configs.
	Name() string

	// NewStateMachine returns a fresh per-slot state machine. Callers must
	// not share StateMachine instances across slots.
	NewStateMachine() StateMachine

	// ToolCall parses the accumulated tool-call buffer into structured
	// tool calls. Called once when generation finishes, never on the hot
	// per-token path. The logger is used for repair/parse failures; tests
	// may pass a no-op logger.
	ToolCall(ctx context.Context, log applog.Logger, buf string) []ResponseToolCall
}

// ToolCallSchemaParser is optionally implemented by parsers whose native tool
// call format does not encode argument types. The request's tool declarations
// are supplied so the parser can convert raw values according to their schema.
type ToolCallSchemaParser interface {
	ToolCallWithSchema(ctx context.Context, log applog.Logger, buf string, tools []D) []ResponseToolCall
}

// ParamsAdjuster is an optional interface a Parser may implement to coerce
// request Params into values its model lineage's chat template will accept.
// It is invoked at the end of Model.adjustParams, after global defaults have
// been applied. Use cases include clamping reasoning_effort to the subset of
// values a strict template (e.g. Mistral Medium 3.5) will validate.
type ParamsAdjuster interface {
	AdjustParams(p Params) Params
}

// Fingerprint carries the model metadata that parser selection logic
// inspects at Model.Load time.
type Fingerprint struct {
	ChatTemplate string // raw jinja chat template
	Architecture string // gguf "general.architecture" (e.g. "llama", "qwen2")
	ModelName    string // gguf "general.name" (e.g. "Qwen3-Coder-30B-A3B")
}
