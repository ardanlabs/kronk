package gemma

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"

	"uuid"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/jsonrepair"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

const (
	gemmaQuote      = `<|"|>`
	tokenQuote      = "\x00q"
	tokenToolPrefix = "\x00gemma:"
)

func decodeTokenText(content string) string {
	return strings.ReplaceAll(strings.ReplaceAll(content, tokenQuote, gemmaQuote), "\x000", "\x00")
}

// tokenQuotedJSON converts only genuine quote delimiters to JSON strings.
// Literal NUL bytes are escaped by the state machine, so payload cannot forge
// these private delimiters, even when it spans several decoded pieces.
func tokenQuotedJSON(content string) (string, error) {
	var result strings.Builder
	for content != "" {
		before, after, found := strings.Cut(content, tokenQuote)
		result.WriteString(strings.ReplaceAll(before, "\x000", "\x00"))
		if !found {
			break
		}
		value, rest, closed := strings.Cut(after, tokenQuote)
		if !closed {
			return "", errors.New("parse gemma: native quote is not closed")
		}
		quoted, err := json.Marshal(strings.ReplaceAll(value, "\x000", "\x00"))
		if err != nil {
			return "", fmt.Errorf("parse gemma: encoding native string: %w", err)
		}
		result.Write(quoted)
		content = rest
	}
	return result.String(), nil
}

// parseGemma parses Gemma4-style tool calls.
// Format: call:get_weather{location:<|"|>New York City, NY<|"|>}
// Multiple calls may appear separated by newlines or back-to-back.
func parseGemma(ctx context.Context, log applog.Logger, content string) []parsers.ResponseToolCall {
	body, encoded := strings.CutPrefix(content, tokenToolPrefix)
	raw := strings.ReplaceAll(body, tokenToolPrefix, "")
	quote := gemmaQuote
	if encoded {
		raw = decodeTokenText(raw)
		quote = ""
	}

	var toolCalls []parsers.ResponseToolCall
	for frame := range strings.SplitSeq(body, tokenToolPrefix) {
		if encoded {
			// Convert native quotes only. Literal marker spellings in the
			// payload must not become delimiters during final parsing.
			var err error
			frame, err = tokenQuotedJSON(frame)
			if err != nil {
				return []parsers.ResponseToolCall{failedGemmaToolCall(raw, err)}
			}
		}
		calls := parseGemmaFrame(ctx, log, frame, raw, quote)
		if calls[0].Status != 0 {
			return calls
		}
		toolCalls = append(toolCalls, calls...)
	}
	return toolCalls
}

func parseGemmaFrame(ctx context.Context, log applog.Logger, content, raw, quote string) []parsers.ResponseToolCall {
	var toolCalls []parsers.ResponseToolCall
	remaining := strings.TrimSpace(content)
	if remaining == "" {
		return []parsers.ResponseToolCall{failedGemmaToolCall(raw, errors.New("parse gemma: tool call is empty"))}
	}

	for remaining != "" {
		if !strings.HasPrefix(remaining, "call:") {
			return []parsers.ResponseToolCall{failedGemmaToolCall(raw,
				errors.New("parse gemma: unexpected content outside call"))}
		}

		remaining = remaining[len("call:"):]

		braceIdx := strings.Index(remaining, "{")
		if braceIdx == -1 {
			return []parsers.ResponseToolCall{failedGemmaToolCall(raw,
				errors.New("parse gemma: call argument block is missing"))}
		}

		name := strings.TrimSpace(remaining[:braceIdx])
		if name == "" {
			return []parsers.ResponseToolCall{failedGemmaToolCall(raw,
				errors.New("parse gemma: call name is empty"))}
		}
		remaining = remaining[braceIdx:]

		braceEnd := findGemmaBraceEnd(remaining, quote)
		if braceEnd == -1 {
			return []parsers.ResponseToolCall{failedGemmaToolCall(raw,
				fmt.Errorf("parse gemma: call %q argument block is not closed", name))}
		}
		argsRaw := remaining[1:braceEnd]
		remaining = remaining[braceEnd+1:]

		trimmed := strings.TrimSpace(argsRaw)
		jsonCandidate := trimmed
		if len(jsonCandidate) > 0 && jsonCandidate[0] != '{' {
			jsonCandidate = "{" + jsonCandidate + "}"
		}

		args, err := decodeRepairedGemmaObject(jsonCandidate, quote)
		if err != nil {
			if errors.Is(err, errDuplicateGemmaKey) {
				return []parsers.ResponseToolCall{failedGemmaToolCall(raw,
					fmt.Errorf("parse gemma: call %q arguments: %w", name, err))}
			}
			if log != nil {
				log(ctx, "jsonrepair", "status", "unmarshal-failed",
					"format", "gemma", "error", err, "json", jsonCandidate)
			}

			args, err = parseGemmaArgs(trimmed, quote)
			if err != nil {
				return []parsers.ResponseToolCall{failedGemmaToolCall(raw,
					fmt.Errorf("parse gemma: call %q arguments: %w", name, err))}
			}
		}

		toolCalls = append(toolCalls, parsers.ResponseToolCall{
			ID:   newToolCallID(),
			Type: "function",
			Function: parsers.ResponseToolCallFunction{
				Name:      name,
				Arguments: args,
			},
		})

		remaining = strings.TrimSpace(remaining)
	}

	return toolCalls
}

var errDuplicateGemmaKey = errors.New("duplicate JSON key")

func failedGemmaToolCall(raw string, err error) parsers.ResponseToolCall {
	return parsers.ResponseToolCall{
		ID:     newToolCallID(),
		Type:   "function",
		Status: 2,
		Raw:    raw,
		Error:  err.Error(),
	}
}

// findGemmaBraceEnd finds the closing brace that matches the opening brace
// at position 0, accounting for nested braces and Gemma's two quoting modes.
func findGemmaBraceEnd(s, quote string) int {
	end := findGemmaDelimitedEnd(s, quote)
	if end == -1 || s[0] != '{' {
		return -1
	}

	return end - 1
}

func findClosingStandardQuote(s string) int {
	escaped := false
	for i := range len(s) {
		if escaped {
			escaped = false
			continue
		}
		if s[i] == '\\' {
			escaped = true
			continue
		}
		if s[i] == '"' {
			return i
		}
	}

	return -1
}

func findGemmaDelimitedEnd(s, quote string) int {
	if len(s) == 0 || (s[0] != '{' && s[0] != '[') {
		return -1
	}

	var scan delimiterScan
	if scan.advance(s, quote) {
		return scan.pos
	}
	return -1
}

// delimiterScan follows one object or array in the growing frame. The marker
// classifier appends Gemma quotes atomically; JSON escapes can span pieces.
type delimiterScan struct {
	pos      int
	stack    []byte
	gemma    bool
	standard bool
	escaped  bool
	invalid  bool
}

func (d *delimiterScan) advance(s, quote string) bool {
	for !d.invalid && d.pos < len(s) {
		c := s[d.pos]
		switch {
		case d.escaped:
			d.escaped = false
		case d.standard:
			d.escaped = c == '\\'
			d.standard = c != '"'
		case quote != "" && strings.HasPrefix(s[d.pos:], quote):
			d.gemma = !d.gemma
			d.pos += len(quote)
			continue
		case d.gemma:
			// All other bytes inside a Gemma string are literal.
		case c == '"':
			d.standard = true
		case c == '{':
			d.stack = append(d.stack, '}')
		case c == '[':
			d.stack = append(d.stack, ']')
		case c == '}' || c == ']':
			if c != d.stack[len(d.stack)-1] {
				d.invalid = true
				return false
			}
			d.stack = d.stack[:len(d.stack)-1]
			if len(d.stack) == 0 {
				d.pos++
				return true
			}
		}
		d.pos++
	}
	return false
}

// parseGemmaArgs parses the key-value pairs inside a Gemma4 tool-call
// argument block. Values are delimited by <|"|> tokens (acting as quotes).
func parseGemmaArgs(raw, quote string) (map[string]any, error) {
	args := make(map[string]any)

	remaining := strings.TrimSpace(raw)
	for len(remaining) > 0 {
		colonIdx := strings.Index(remaining, ":")
		if colonIdx == -1 {
			return nil, errors.New("argument is missing a colon")
		}

		key := strings.Trim(strings.TrimSpace(remaining[:colonIdx]), "\"")
		if key == "" {
			return nil, errors.New("argument name is empty")
		}
		if _, exists := args[key]; exists {
			return nil, fmt.Errorf("argument %q is duplicated", key)
		}
		remaining = strings.TrimLeft(remaining[colonIdx+1:], " \t\n\r")

		var value any
		var rest string

		if quote != "" && strings.HasPrefix(remaining, quote) {
			remaining = remaining[len(quote):]

			endQuote := strings.Index(remaining, quote)
			if endQuote == -1 {
				return nil, fmt.Errorf("argument %q has an unterminated gemma quote", key)
			}

			value = remaining[:endQuote]
			rest = remaining[endQuote+len(quote):]
		} else if strings.HasPrefix(remaining, "\"") {
			remaining = remaining[1:]

			endQuote := findClosingStandardQuote(remaining)
			if endQuote == -1 {
				return nil, fmt.Errorf("argument %q has an unterminated quote", key)
			}

			value = remaining[:endQuote]
			rest = remaining[endQuote+1:]
		} else if len(remaining) > 0 && (remaining[0] == '[' || remaining[0] == '{') {
			endIdx := findGemmaDelimitedEnd(remaining, quote)
			if endIdx == -1 {
				return nil, fmt.Errorf("argument %q has an unterminated composite value", key)
			}

			parsed, err := decodeRepairedGemmaJSON(remaining[:endIdx], quote)
			if err != nil {
				return nil, fmt.Errorf("argument %q has an invalid composite value: %w", key, err)
			}
			value = parsed

			rest = remaining[endIdx:]
		} else {
			endIdx := strings.IndexAny(remaining, ",}")
			var rawValue string
			if endIdx == -1 {
				rawValue = strings.TrimSpace(remaining)
				rest = ""
			} else {
				rawValue = strings.TrimSpace(remaining[:endIdx])
				rest = remaining[endIdx:]
			}
			if rawValue == "" {
				return nil, fmt.Errorf("argument %q has an empty value", key)
			}
			value = parseGemmaBareValue(rawValue)
		}

		args[key] = value

		remaining = strings.TrimSpace(rest)
		if remaining == "" {
			break
		}
		if remaining[0] != ',' {
			return nil, fmt.Errorf("unexpected content after argument %q", key)
		}
		remaining = strings.TrimSpace(remaining[1:])
		if remaining == "" {
			return nil, errors.New("argument list has a trailing comma")
		}
	}

	return args, nil
}

// parseGemmaBareValue converts a bare (unquoted) value string to its native
// JSON type. Numbers use json.Number so their original value and precision are
// retained. Everything else is returned as a string.
func parseGemmaBareValue(s string) any {
	switch s {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}

	var value any
	if err := decodeGemmaJSONValue(s, &value); err == nil {
		if number, ok := value.(json.Number); ok {
			return number
		}
	}

	return s
}

func decodeRepairedGemmaObject(raw, quote string) (map[string]any, error) {
	value, err := decodeRepairedGemmaJSON(raw, quote)
	if err != nil {
		return nil, err
	}

	object, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("gemma arguments must be an object")
	}

	return object, nil
}

func decodeRepairedGemmaJSON(raw, quote string) (any, error) {
	// Bare keys and native strings are valid Gemma syntax, not broken JSON.
	// Normalize them without guessing at string boundaries or array structure.
	if normalized, err := normalizeGemmaJSON(raw, quote); err == nil {
		value, err := decodeUniqueGemmaJSON(normalized)
		if err == nil || errors.Is(err, errDuplicateGemmaKey) {
			return value, err
		}
		raw = normalized
	}

	// Preserve recovery for genuinely malformed input after native decoding.
	repaired, err := jsonrepair.Repair(raw)
	if err != nil {
		return nil, err
	}

	value, err := decodeUniqueGemmaJSON(repaired)
	if err != nil {
		return nil, err
	}

	return value, nil
}

// normalizeGemmaJSON quotes bare object keys at every nesting level and encodes
// native strings. Standard JSON strings remain opaque, including marker text.
// The JSON decoder validates the resulting structure and rejects duplicate keys.
func normalizeGemmaJSON(raw, quote string) (string, error) {
	var result strings.Builder
	var stack []byte
	key := false
	for raw != "" {
		switch {
		case quote != "" && strings.HasPrefix(raw, quote):
			value, rest, found := strings.Cut(raw[len(quote):], quote)
			if !found {
				return "", errors.New("native string is not closed")
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				return "", err
			}
			result.Write(encoded)
			raw = rest
			key = false
			continue

		case raw[0] == '"':
			end := findClosingStandardQuote(raw[1:])
			if end == -1 {
				return "", errors.New("JSON string is not closed")
			}
			result.WriteString(raw[:end+2])
			raw = raw[end+2:]
			key = false
			continue

		case raw[0] == '{' || raw[0] == '[':
			stack = append(stack, raw[0])
			key = raw[0] == '{'

		case raw[0] == '}' || raw[0] == ']':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			key = false

		case raw[0] == ',':
			key = len(stack) > 0 && stack[len(stack)-1] == '{'

		case raw[0] == ':':
			key = false

		case raw[0] == ' ' || raw[0] == '\t' || raw[0] == '\n' || raw[0] == '\r':
			// Whitespace does not change whether an object key is expected.

		case key:
			end := strings.IndexAny(raw, " \t\r\n:{}[],\"'")
			if end == -1 {
				end = len(raw)
			}
			if end == 0 {
				return "", errors.New("invalid native object key")
			}
			encoded, err := json.Marshal(raw[:end])
			if err != nil {
				return "", err
			}
			result.Write(encoded)
			raw = raw[end:]
			key = false
			continue
		}
		result.WriteByte(raw[0])
		raw = raw[1:]
	}
	return result.String(), nil
}

func decodeUniqueGemmaJSON(raw string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()

	value, err := decodeUniqueGemmaJSONValue(decoder)
	if err != nil {
		return nil, err
	}

	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("unexpected data after JSON value")
		}
		return nil, err
	}

	return value, nil
}

func decodeUniqueGemmaJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}

	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}

	switch delim {
	case '{':
		object := make(map[string]any)
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("JSON object key is not a string")
			}
			if _, exists := object[key]; exists {
				return nil, fmt.Errorf("%w %q", errDuplicateGemmaKey, key)
			}

			value, err := decodeUniqueGemmaJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
			return nil, errors.New("JSON object is not closed")
		}
		return object, nil

	case '[':
		array := []any{}
		for decoder.More() {
			value, err := decodeUniqueGemmaJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		if token, err := decoder.Token(); err != nil || token != json.Delim(']') {
			return nil, errors.New("JSON array is not closed")
		}
		return array, nil
	}

	return nil, fmt.Errorf("unexpected JSON delimiter %q", delim)
}

func decodeGemmaJSONValue(raw string, value any) error {
	if !json.Valid([]byte(raw)) {
		return errors.New("invalid JSON value")
	}

	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()

	return decoder.Decode(value)
}

func normalizeGemmaArguments(toolCalls []parsers.ResponseToolCall, tools []parsers.D) {
	for i := range toolCalls {
		properties := gemmaToolProperties(tools, toolCalls[i].Function.Name)
		if properties == nil {
			continue
		}

		for name, value := range toolCalls[i].Function.Arguments {
			property, ok := properties[name].(parsers.D)
			if !ok {
				continue
			}

			schemaType, ok := gemmaSchemaType(property["type"])
			if !ok {
				continue
			}

			if schemaType == "string" {
				switch value.(type) {
				case bool, json.Number, nil:
					if encoded, err := json.Marshal(value); err == nil {
						toolCalls[i].Function.Arguments[name] = string(encoded)
					}
				}
				continue
			}

			if _, ok := value.(string); ok {
				continue
			}

			switch schemaType {
			case "object":
				if _, ok := value.(map[string]any); ok {
					toolCalls[i].Function.Arguments[name] = value
				}

			case "array":
				if _, ok := value.([]any); ok {
					toolCalls[i].Function.Arguments[name] = value
				}

			case "number":
				if _, ok := value.(json.Number); ok {
					toolCalls[i].Function.Arguments[name] = value
				}

			case "integer":
				if number, ok := value.(json.Number); ok && gemmaJSONInteger(number) {
					toolCalls[i].Function.Arguments[name] = value
				}

			case "boolean":
				if _, ok := value.(bool); ok {
					toolCalls[i].Function.Arguments[name] = value
				}

			case "null":
				if value == nil {
					toolCalls[i].Function.Arguments[name] = nil
				}
			}
		}
	}
}

func gemmaToolProperties(tools []parsers.D, name string) parsers.D {
	var properties parsers.D

	for _, tool := range tools {
		if tool["type"] != "function" {
			continue
		}

		function, ok := tool["function"].(parsers.D)
		if !ok || function["name"] != name {
			continue
		}

		if properties != nil {
			return nil
		}

		parameters, ok := function["parameters"].(parsers.D)
		if !ok {
			return nil
		}

		properties, ok = parameters["properties"].(parsers.D)
		if !ok {
			return nil
		}
	}

	return properties
}

func gemmaSchemaType(value any) (string, bool) {
	switch value := value.(type) {
	case string:
		return value, true

	case []any:
		if len(value) == 1 {
			schemaType, ok := value[0].(string)
			return schemaType, ok
		}

	case []string:
		if len(value) == 1 {
			return value[0], true
		}
	}

	return "", false
}

func gemmaJSONInteger(number json.Number) bool {
	value, ok := new(big.Rat).SetString(number.String())
	return ok && value.IsInt()
}

func newToolCallID() string {
	return "call_" + uuid.New().String()
}
