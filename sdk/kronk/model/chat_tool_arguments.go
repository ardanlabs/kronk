package model

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// ToolCallArguments represents tool call arguments that marshal to a JSON
// string per OpenAI API spec, but can unmarshal from either a string or object.
type ToolCallArguments map[string]any

func (a ToolCallArguments) MarshalJSON() ([]byte, error) {
	if a == nil {
		a = ToolCallArguments{}
	}

	inner, err := json.Marshal(map[string]any(a))
	if err != nil {
		return nil, err
	}

	return json.Marshal(string(inner))
}

func (a *ToolCallArguments) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*a = nil
		return nil
	}

	// Try string first (OpenAI compliant format).
	if data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}

		if s == "" {
			*a = nil
			return nil
		}

		var m map[string]any
		if err := decodeJSONWithNumber(s, &m); err != nil {
			return err
		}

		*a = m
		return nil
	}

	// Fall back to object (non-compliant but some clients send this).
	var m map[string]any
	if err := decodeJSONWithNumber(string(data), &m); err != nil {
		return err
	}

	*a = m
	return nil
}

func decodeJSONWithNumber(data string, value any) error {
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()

	if err := dec.Decode(value); err != nil {
		return err
	}

	if err := dec.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return errors.New("unexpected data after JSON value")
		}
		return err
	}

	return nil
}

// deserializeToolCallArguments converts JSON-string arguments in assistant
// tool_calls to maps so Jinja templates can iterate them with |items.
func deserializeToolCallArguments(d D) D {
	messages, ok := d["messages"].([]D)
	if !ok {
		return d
	}

	var copied bool
	for i, msg := range messages {
		role, _ := msg["role"].(string)
		if role != "assistant" {
			continue
		}

		toolCalls, ok := msg["tool_calls"].([]D)
		if !ok {
			continue
		}

		for j, tc := range toolCalls {
			fn, ok := tc["function"].(D)
			if !ok {
				continue
			}

			argsStr, ok := fn["arguments"].(string)
			if !ok {
				continue
			}

			var args any
			if err := decodeJSONWithNumber(argsStr, &args); err != nil {
				continue
			}

			// ToolCallArguments implements MarshalJSON by returning a JSON
			// string, so callers that marshal it before storing it in message
			// history can produce a string containing JSON object text. Decode
			// that second layer before passing the arguments to Jinja.
			if encoded, ok := args.(string); ok {
				if err := decodeJSONWithNumber(encoded, &args); err != nil {
					continue
				}
			}

			argsMap, ok := args.(map[string]any)
			if !ok && args != nil {
				continue
			}

			if !copied {
				newMsgs := make([]D, len(messages))
				copy(newMsgs, messages)
				messages = newMsgs
				d["messages"] = messages
				copied = true
			}

			newFn := fn.ShallowClone()
			newFn["arguments"] = argsMap

			newTC := tc.ShallowClone()
			newTC["function"] = newFn

			newTCs := make([]D, len(toolCalls))
			copy(newTCs, toolCalls)
			newTCs[j] = newTC

			newMsg := msg.ShallowClone()
			newMsg["tool_calls"] = newTCs

			messages[i] = newMsg
			msg = newMsg
			toolCalls = newTCs
		}
	}

	return d
}
