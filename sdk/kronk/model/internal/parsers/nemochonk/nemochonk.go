// Package nemochonk implements the parser for NemoChonk models. They use
// Mistral's [THINK] and [TOOL_CALLS] framing with their own reasoning levels.
package nemochonk

import (
	"context"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/mistral"
)

const name = "nemochonk"

// Parser implements parsers.Parser for NemoChonk models.
type Parser struct{}

// New matches the GGUF architecture before the generic Mistral marker match.
func New(fp parsers.Fingerprint) (parsers.Parser, bool) {
	return Parser{}, strings.EqualFold(fp.Architecture, name)
}

// Name returns the parser identifier.
func (Parser) Name() string { return name }

// NewStateMachine returns a fresh Mistral-compatible streaming state machine.
func (Parser) NewStateMachine() parsers.StateMachine {
	return mistral.Parser{}.NewStateMachine()
}

// ToolCall parses [TOOL_CALLS]name[ARGS] followed by JSON arguments.
func (Parser) ToolCall(ctx context.Context, log applog.Logger, buf string) []parsers.ResponseToolCall {
	return mistral.Parser{}.ToolCall(ctx, log, buf)
}

// AdjustParams maps explicit efforts to low, high or max. NemoChonk cannot
// disable thinking. An omitted effort leaves the template default in control.
func (Parser) AdjustParams(params parsers.Params) parsers.Params {
	switch params.ReasoningEffort {
	case "", "low", parsers.ReasoningEffortHigh, "max":
		return params
	case parsers.ReasoningEffortNone, parsers.ReasoningEffortMinimal:
		params.ReasoningEffort = "low"
	case "xhigh":
		params.ReasoningEffort = "max"
	default:
		params.ReasoningEffort = parsers.ReasoningEffortHigh
	}

	return params
}
