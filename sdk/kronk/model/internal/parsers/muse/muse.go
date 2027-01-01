// Package muse parses Muse Glimmer recipient messages and ATEM tool calls.
package muse

import (
	"context"
	"strings"
	"uuid"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

const invalidRecipientChars = " \t\r\n<>\""

type parser struct{}

// New recognizes Muse Glimmer by architecture or its recipient and tool protocol.
func New(fp parsers.Fingerprint) (parsers.Parser, bool) {
	return parser{}, strings.EqualFold(fp.Architecture, "muse-glimmer") ||
		strings.Contains(fp.ChatTemplate, "assistant to=self<|message|>") &&
			strings.Contains(fp.ChatTemplate, "<atem:function_calls>")
}

func (parser) Name() string { return "muse-glimmer" }

func (parser) NewStateMachine() parsers.StateMachine { return &stateMachine{} }

func (p parser) ToolCall(ctx context.Context, log applog.Logger, buf string) []parsers.ResponseToolCall {
	return p.ToolCallWithSchema(ctx, log, buf, nil)
}

// Muse can repeat a bare function as its own namespace (glob.glob). Only
// resolve it to glob when the request rules out a distinct dotted tool.
func repeatedNamespace(name string, tools []parsers.D) bool {
	if strings.Contains(name, ".") {
		return false
	}
	dotted := name + "." + name
	var declared bool
	for _, tool := range tools {
		fn, _ := tool["function"].(parsers.D)
		switch fn["name"] {
		case dotted:
			return false
		case name:
			declared = true
		}
	}
	return declared
}

// ATEM uses raw text, not XML escaping. Consume each parameter before looking
// for the next frame so literal markup in a string stays part of that string.
func (parser) ToolCallWithSchema(_ context.Context, _ applog.Logger, buf string, tools []parsers.D) []parsers.ResponseToolCall {
	fail := func(reason string) []parsers.ResponseToolCall {
		return []parsers.ResponseToolCall{{ID: "call_" + uuid.New().String(), Type: "function", Status: 2, Raw: buf, Error: reason}}
	}
	var calls []parsers.ResponseToolCall
	rest := strings.TrimSpace(buf)
	for {
		header, body, ok := strings.Cut(rest, message)
		name, valid := strings.CutPrefix(header, start+"assistant to=")
		if !ok || !valid || name == "" || strings.ContainsAny(name, invalidRecipientChars) {
			return fail("muse: invalid tool recipient")
		}
		rest = body
		take := func(tag string) bool {
			var found bool
			rest, found = strings.CutPrefix(strings.TrimSpace(rest), tag)
			return found
		}
		if !take("<atem:function_calls>") {
			return fail("muse: expected function calls")
		}
		// Muse sometimes repeats the message separator instead of closing
		// the invoke tag. Both spellings must match the full recipient.
		invoke := `<atem:invoke name="` + name
		matched := take(invoke+`">`) || take(invoke+message) ||
			take(invoke+"."+name+`">`) && repeatedNamespace(name, tools)
		if !matched {
			return fail("muse: expected invocation matching recipient")
		}
		args := make(parsers.ToolCallArguments)
		for take(`<atem:parameter name="`) {
			key, value, ok := strings.Cut(rest, `">`)
			if !ok || key == "" || strings.ContainsAny(key, "\"\r\n<>") {
				return fail("muse: invalid parameter name")
			}
			if _, exists := args[key]; exists {
				return fail("muse: duplicate parameter")
			}
			value, rest, ok = strings.Cut(value, "</atem:parameter>")
			if !ok {
				return fail("muse: unterminated parameter")
			}
			v, err := parsers.ParameterValue("muse", value, tools, name, key)
			if err != nil {
				return fail(err.Error())
			}
			args[key] = v
		}
		if !take("</atem:invoke>") || !take("</atem:function_calls>") {
			return fail("muse: incomplete tool call")
		}
		calls = append(calls, parsers.ResponseToolCall{
			ID: "call_" + uuid.New().String(), Type: "function",
			Function: parsers.ResponseToolCallFunction{Name: name, Arguments: args},
		})
		if take(eot) {
			if rest != "" {
				return fail("muse: content after end of turn")
			}
			return calls
		}
		if !take(eom) {
			return fail("muse: invalid tool frame ending")
		}
	}
}
