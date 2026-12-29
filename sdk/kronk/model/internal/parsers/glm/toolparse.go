package glm

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"uuid"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

// tokenToolPrefix marks internal buffers whose literal '<' and NUL bytes are
// escaped. Framing stays readable until parsing; only decoded fields are
// unescaped, so payload cannot become an argument delimiter in a second pass.
const tokenToolPrefix = "\x00glm:"

func decodeTokenText(content string) string {
	return strings.ReplaceAll(strings.ReplaceAll(content, "\x00l", "<"), "\x000", "\x00")
}

// A bare name must consume the whole frame. In particular, a partial tag or
// the closing marker retained by Flush for a truncated call is not a name.
var sparkBareName = regexp.MustCompile(`^[a-zA-Z0-9_.:-]+$`)

// parseGLM parses GLM-style tool calls with <arg_key>/<arg_value> tags.
// Format: get_weather<arg_key>location</arg_key><arg_value>NYC</arg_value>
func (p Parser) parseGLM(content string) []parsers.ResponseToolCall {
	body, encoded := strings.CutPrefix(strings.TrimSpace(content), tokenToolPrefix)
	var toolCalls []parsers.ResponseToolCall
	// No name, key or value may borrow a delimiter from a sibling.
	for frame := range strings.SplitSeq(body, tokenToolPrefix) {
		if name := strings.TrimSpace(frame); p.spark && sparkBareName.MatchString(name) {
			toolCalls = append(toolCalls, newGLMToolCall(name, parsers.ToolCallArguments{}))
			continue
		}
		calls := parseGLMFrame(frame, content, encoded)
		if calls[0].Status != 0 {
			return calls
		}
		toolCalls = append(toolCalls, calls...)
	}
	return toolCalls
}

func parseGLMFrame(remaining, raw string, encoded bool) []parsers.ResponseToolCall {
	var toolCalls []parsers.ResponseToolCall
	for remaining != "" {
		argKeyIdx := strings.Index(remaining, "<arg_key>")
		if argKeyIdx == -1 {
			return []parsers.ResponseToolCall{failedGLMToolCall(raw,
				errors.New("parse glm: call has no argument key"))}
		}

		name := strings.TrimSpace(remaining[:argKeyIdx])
		if encoded {
			name = decodeTokenText(name)
		}
		if name == "" {
			return []parsers.ResponseToolCall{failedGLMToolCall(raw,
				errors.New("parse glm: function name is empty"))}
		}
		args := make(map[string]any)

		remaining = remaining[argKeyIdx:]
		for {
			if !strings.HasPrefix(remaining, "<arg_key>") {
				return []parsers.ResponseToolCall{failedGLMToolCall(raw,
					fmt.Errorf("parse glm: unexpected content in function %q", name))}
			}

			keyEnd := strings.Index(remaining[len("<arg_key>"):], "</arg_key>")
			if keyEnd == -1 {
				return []parsers.ResponseToolCall{failedGLMToolCall(raw,
					fmt.Errorf("parse glm: argument key in function %q is not closed", name))}
			}
			keyEnd += len("<arg_key>")

			key := remaining[len("<arg_key>"):keyEnd]
			if encoded {
				key = decodeTokenText(key)
			}
			if key == "" {
				return []parsers.ResponseToolCall{failedGLMToolCall(raw,
					fmt.Errorf("parse glm: argument key in function %q is empty", name))}
			}
			if _, exists := args[key]; exists {
				return []parsers.ResponseToolCall{failedGLMToolCall(raw,
					fmt.Errorf("parse glm: argument %q in function %q is duplicated", key, name))}
			}
			remaining = remaining[keyEnd+len("</arg_key>"):]
			remaining = strings.TrimLeft(remaining, " \t\r\n")

			if !strings.HasPrefix(remaining, "<arg_value>") {
				return []parsers.ResponseToolCall{failedGLMToolCall(raw,
					fmt.Errorf("parse glm: argument %q in function %q has no value", key, name))}
			}
			remaining = remaining[len("<arg_value>"):]

			valEnd := strings.Index(remaining, "</arg_value>")
			if valEnd == -1 {
				return []parsers.ResponseToolCall{failedGLMToolCall(raw,
					fmt.Errorf("parse glm: argument %q in function %q value is not closed", key, name))}
			}

			value := remaining[:valEnd]
			if encoded {
				value = decodeTokenText(value)
			}
			args[key] = value

			remaining = remaining[valEnd+12:]
			remaining = strings.TrimLeft(remaining, " \t\r\n")
			if !strings.HasPrefix(remaining, "<arg_key>") {
				break
			}
		}

		if encoded && remaining != "" {
			return []parsers.ResponseToolCall{failedGLMToolCall(raw,
				errors.New("parse glm: tool call has no native framing"))}
		}
		toolCalls = append(toolCalls, newGLMToolCall(name, args))
	}

	if len(toolCalls) == 0 {
		return []parsers.ResponseToolCall{failedGLMToolCall(raw,
			errors.New("parse glm: no tool calls"))}
	}

	return toolCalls
}

func newGLMToolCall(name string, args parsers.ToolCallArguments) parsers.ResponseToolCall {
	return parsers.ResponseToolCall{
		ID:   newToolCallID(),
		Type: "function",
		Function: parsers.ResponseToolCallFunction{
			Name:      name,
			Arguments: args,
		},
	}
}

func failedGLMToolCall(raw string, err error) parsers.ResponseToolCall {
	encoded := strings.HasPrefix(strings.TrimSpace(raw), tokenToolPrefix)
	raw = strings.ReplaceAll(raw, tokenToolPrefix, "")
	if encoded {
		raw = decodeTokenText(raw)
	}
	return parsers.ResponseToolCall{
		ID:     newToolCallID(),
		Type:   "function",
		Status: 2,
		Raw:    raw,
		Error:  err.Error(),
	}
}

func normalizeGLMArguments(toolCalls []parsers.ResponseToolCall, tools []parsers.D) {
	for i := range toolCalls {
		properties := glmToolProperties(tools, toolCalls[i].Function.Name)
		if properties == nil {
			continue
		}

		for name, value := range toolCalls[i].Function.Arguments {
			raw, ok := value.(string)
			if !ok {
				continue
			}

			property, ok := properties[name].(parsers.D)
			if !ok {
				continue
			}
			schemaType, ok := glmSchemaType(property["type"])
			if !ok || schemaType == "string" {
				continue
			}

			if schemaType == "boolean" {
				switch strings.ToLower(strings.TrimSpace(raw)) {
				case "true":
					toolCalls[i].Function.Arguments[name] = true
				case "false":
					toolCalls[i].Function.Arguments[name] = false
				}
				continue
			}

			parsed, ok := decodeGLMJSONValue(raw)
			if !ok {
				continue
			}

			switch schemaType {
			case "object":
				if _, ok := parsed.(map[string]any); ok {
					toolCalls[i].Function.Arguments[name] = parsed
				}

			case "array":
				if _, ok := parsed.([]any); ok {
					toolCalls[i].Function.Arguments[name] = parsed
				}

			case "number":
				if _, ok := parsed.(json.Number); ok {
					toolCalls[i].Function.Arguments[name] = parsed
				}

			case "integer":
				if number, ok := parsed.(json.Number); ok && glmJSONInteger(number) {
					toolCalls[i].Function.Arguments[name] = parsed
				}

			case "null":
				if parsed == nil {
					toolCalls[i].Function.Arguments[name] = nil
				}
			}
		}
	}
}

func glmToolProperties(tools []parsers.D, name string) parsers.D {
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

func glmSchemaType(value any) (string, bool) {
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

func decodeGLMJSONValue(raw string) (any, bool) {
	if !json.Valid([]byte(raw)) {
		return nil, false
	}

	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}

	return value, true
}

func glmJSONInteger(number json.Number) bool {
	value, ok := new(big.Rat).SetString(number.String())
	return ok && value.IsInt()
}

func newToolCallID() string {
	return "call_" + uuid.New().String()
}
