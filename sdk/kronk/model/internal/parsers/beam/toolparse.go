package beam

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"uuid"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

func parseHeader(header string) (string, parsers.Channel, error) {
	role, channel, ok := strings.Cut(header, "<|channel|>")
	if !ok {
		return "", parsers.ChannelAnswer, errors.New("beam: missing channel")
	}
	if name, ok := strings.CutPrefix(role, "assistant to="); ok {
		if name == "" || strings.ContainsAny(name, " \t\r\n<>\"") || strings.TrimSpace(channel) != "analysis <|constrain|>xml" {
			return "", parsers.ChannelTool, errors.New("beam: invalid tool header")
		}
		return name, parsers.ChannelTool, nil
	}
	if role != "assistant" {
		return "", parsers.ChannelNone, errors.New("beam: expected assistant")
	}
	channel, constraint, constrained := strings.Cut(channel, "<|constrain|>")
	switch strings.TrimSpace(channel) {
	case "analysis":
		if !constrained {
			return "", parsers.ChannelReasoning, nil
		}
	case "final", "final json":
		if !constrained || strings.TrimSpace(constraint) == "json" {
			return "", parsers.ChannelAnswer, nil
		}
	}
	return "", parsers.ChannelNone, errors.New("beam: invalid channel")
}

func parseToolCalls(raw string, tools []parsers.D) []parsers.ResponseToolCall {
	fail := func(err error) []parsers.ResponseToolCall {
		return []parsers.ResponseToolCall{{ID: "call_" + uuid.New().String(), Type: "function", Status: 2, Raw: raw, Error: err.Error()}}
	}
	remaining := strings.TrimSpace(raw)
	var calls []parsers.ResponseToolCall
	for remaining != "" {
		if !strings.HasPrefix(remaining, startMarker) {
			return fail(errors.New("beam: expected assistant tool frame"))
		}
		header, body, ok := strings.Cut(remaining[len(startMarker):], messageMarker)
		if !ok {
			return fail(errors.New("beam: missing tool body"))
		}
		name, channel, err := parseHeader(header)
		if err != nil || channel != parsers.ChannelTool {
			return fail(errors.New("beam: invalid tool header"))
		}
		var scanner toolScanner
		end, marker := scanner.boundary(body)
		if end < 0 {
			return fail(errors.New("beam: unterminated tool call"))
		}
		args := make(parsers.ToolCallArguments)
		// Retain the boundary while reading parameters so a missing final
		// parameter closer can terminate at its newline-delimited frame end.
		parameters := strings.TrimLeft(body[:end]+marker, " \t\r\n")
		for parameters != marker {
			key, value, tail, err := splitParameter(parameters)
			if err != nil {
				return fail(err)
			}
			if _, exists := args[key]; exists {
				return fail(fmt.Errorf("beam: duplicate parameter %q", key))
			}
			args[key], err = parameterValue(value, tools, name, key)
			if err != nil {
				return fail(err)
			}
			parameters = strings.TrimLeft(tail, " \t\r\n")
		}
		calls = append(calls, parsers.ResponseToolCall{
			ID: "call_" + uuid.New().String(), Type: "function",
			Function: parsers.ResponseToolCallFunction{Name: name, Arguments: args},
		})
		remaining = body[end:]
		if marker != startMarker {
			remaining = remaining[len(marker):]
		}
		remaining = strings.TrimSpace(remaining)
		if marker != startMarker && marker != "<|end|>" && remaining != "" {
			return fail(errors.New("beam: content after end of generation"))
		}
	}
	if len(calls) == 0 {
		return fail(errors.New("beam: no tool calls"))
	}
	return calls
}

// splitParameter removes only the wire-format newlines, not value whitespace.
// This is not general XML: bodies are raw strings, including '<' and '&'.
func splitParameter(s string) (string, string, string, error) {
	if !strings.HasPrefix(s, parameterOpen) {
		return "", "", "", errors.New("beam: expected parameter")
	}
	key, value, ok := strings.Cut(s[len(parameterOpen):], "\">\n")
	if !ok || key == "" || strings.ContainsAny(key, "\"\n<>") {
		return "", "", "", errors.New("beam: invalid parameter opener")
	}
	end, width := parameterDelimiter(value)
	if width == 0 {
		return "", "", "", errors.New("beam: unterminated parameter")
	}
	return key, value[:end], value[end+width:], nil
}

// parameterDelimiter accepts a missing closer only before a newline-delimited
// parameter or frame. A zero width leaves any partial delimiter for the next piece.
func parameterDelimiter(value string) (int, int) {
	for pos := 0; pos < len(value); {
		at := strings.IndexByte(value[pos:], '\n')
		if at < 0 {
			break
		}
		pos += at
		tail := value[pos+1:]
		switch {
		case strings.HasPrefix(value[pos:], parameterEnd):
			return pos, len(parameterEnd)
		case strings.HasPrefix(tail, parameterOpen):
			return pos, 1
		case strings.HasPrefix(parameterEnd, value[pos:]), strings.HasPrefix(parameterOpen, tail):
			return pos, 0
		}
		for _, marker := range frameMarkers {
			switch {
			case strings.HasPrefix(tail, marker):
				return pos, 1
			case strings.HasPrefix(marker, tail):
				return pos, 0
			}
		}
		pos++
	}
	return len(value), 0
}

// parameterValue preserves strings verbatim. Nonstring schemas use JSON, and
// unions try a matching JSON value before falling back to a declared string.
func parameterValue(raw string, tools []parsers.D, name, key string) (any, error) {
	var schema parsers.D
	for _, tool := range tools {
		function, _ := tool["function"].(parsers.D)
		if function["name"] == name {
			parameters, _ := function["parameters"].(parsers.D)
			properties, _ := parameters["properties"].(parsers.D)
			schema, _ = properties[key].(parsers.D)
			break
		}
	}
	types := parameterTypes(schema)
	if len(types) == 0 || len(types) == 1 && types[0] == "string" {
		return raw, nil
	}
	var value any
	if json.Valid([]byte(raw)) {
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("beam: decode parameter %q: %w", key, err)
		}
		for _, ty := range types {
			switch v := value.(type) {
			case map[string]any:
				if ty == "object" {
					return value, nil
				}
			case []any:
				if ty == "array" {
					return value, nil
				}
			case json.Number:
				if ty == "number" {
					return value, nil
				}
				if n, ok := new(big.Rat).SetString(v.String()); ty == "integer" && ok && n.IsInt() {
					return value, nil
				}
			case bool:
				if ty == "boolean" {
					return value, nil
				}
			case nil:
				if ty == "null" {
					return nil, nil
				}
			}
		}
	}
	if slices.Contains(types, "string") {
		return raw, nil
	}
	return nil, fmt.Errorf("beam: parameter %q does not match its declared type", key)
}

func parameterTypes(schema parsers.D) []string {
	var types []string
	switch value := schema["type"].(type) {
	case string:
		types = append(types, value)
	case []string:
		types = append(types, value...)
	case []any:
		for _, item := range value {
			if ty, ok := item.(string); ok {
				types = append(types, ty)
			}
		}
	}
	for _, key := range []string{"oneOf", "anyOf"} {
		switch variants := schema[key].(type) {
		case []parsers.D:
			for _, property := range variants {
				types = append(types, parameterTypes(property)...)
			}
		case []any:
			for _, variant := range variants {
				if property, ok := variant.(parsers.D); ok {
					types = append(types, parameterTypes(property)...)
				}
			}
		}
	}
	return types
}
