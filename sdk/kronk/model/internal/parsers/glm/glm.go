// Package glm implements the tagged tool-call protocol used by GLM and Spark.
//
// GLM uses <think>...</think> for reasoning and a <tool_call>NAME<arg_key>K</arg_key><arg_value>V</arg_value>...</tool_call>
// envelope for tool calls. The stateMachine is a slimmed standard envelope;
// the parser walks the <arg_key>/<arg_value> tag pairs to build the
// arguments map.
package glm

import (
	"context"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

// Parser implements parsers.Parser for GLM and Spark.
type Parser struct {
	spark bool
}

// New matches the architecture first, then the template and model name.
func New(fp parsers.Fingerprint) (parsers.Parser, bool) {
	// Spark-X2.6 uses the spark2_5 architecture and allows a tool name
	// without any argument tags inside a closed tool_call envelope.
	arch := strings.ToLower(fp.Architecture)
	if arch == "spark2_5" {
		return Parser{spark: true}, true
	}
	if strings.HasPrefix(arch, "glm") || strings.HasPrefix(arch, "chatglm") {
		return Parser{}, true
	}

	if containsGLMMarkers(fp.ChatTemplate) {
		return Parser{}, true
	}

	if strings.Contains(strings.ToLower(fp.ModelName), "glm") {
		return Parser{}, true
	}

	return Parser{}, false
}

// Name returns the parser identifier.
func (p Parser) Name() string {
	if p.spark {
		return "spark"
	}
	return "glm"
}

// NewStateMachine returns a fresh per-slot streaming state machine.
func (p Parser) NewStateMachine() parsers.StateMachine {
	return &stateMachine{status: parsers.ChannelAnswer, spark: p.spark}
}

// ToolCall parses GLM's accumulated tool-call buffer.
func (p Parser) ToolCall(_ context.Context, _ applog.Logger, buf string) []parsers.ResponseToolCall {
	return p.parseGLM(buf)
}

// ToolCallWithSchema parses GLM tool calls and uses the declared tool schema
// to recover argument types from the otherwise untyped argument tags.
func (p Parser) ToolCallWithSchema(_ context.Context, _ applog.Logger, buf string, tools []parsers.D) []parsers.ResponseToolCall {
	toolCalls := p.parseGLM(buf)
	normalizeGLMArguments(toolCalls, tools)

	return toolCalls
}

// containsGLMMarkers reports whether a template uses the GLM argument tags.
func containsGLMMarkers(template string) bool {
	for _, marker := range []string{
		"<arg_key>",
		"<arg_value>",
	} {
		if strings.Contains(template, marker) {
			return true
		}
	}
	return false
}
