package llama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"uuid"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

const parseErrorStatus = 2

func parseJSON(ctx context.Context, log applog.Logger, content string) []parsers.ResponseToolCall {
	toolCall := parsers.ResponseToolCall{ID: "call_" + uuid.New().String(), Type: "function"}
	if err := unmarshalFunction(content, &toolCall.Function); err != nil {
		if log != nil {
			log(ctx, "tool-call", "status", "unmarshal-failed", "format", "llama", "error", err, "json", content)
		}
		toolCall.Function = parsers.ResponseToolCallFunction{}
		toolCall.Status = parseErrorStatus
		toolCall.Error = err.Error()
		toolCall.Raw = content
	}

	return []parsers.ResponseToolCall{toolCall}
}

func unmarshalFunction(raw string, function *parsers.ResponseToolCallFunction) error {
	content := trimASCIIWhitespace(raw)
	if strings.HasPrefix(content, pythonTag) {
		content = trimASCIIWhitespace(content[len(pythonTag):])
		if content == "" {
			return errors.New("tool call after python tag is empty")
		}
	}
	if content == "" || content[0] != '{' {
		return errors.New("tool call must be one JSON object")
	}

	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.UseNumber()
	value, err := parsers.ReadUniqueJSON(decoder)
	if err != nil {
		return fmt.Errorf("decoding tool call: %w", err)
	}
	if token, err := decoder.Token(); !errors.Is(err, io.EOF) {
		if err != nil {
			return fmt.Errorf("reading tool call tail: %w", err)
		}
		return fmt.Errorf("unexpected JSON value after tool call: %v", token)
	}

	envelope, ok := value.(map[string]any)
	if !ok {
		return errors.New("tool call must be one JSON object")
	}
	name, ok := envelope["name"].(string)
	if !ok || name == "" {
		return errors.New("tool call name is empty")
	}
	parameters, ok := envelope["parameters"].(map[string]any)
	if !ok {
		return errors.New("tool call parameters must be an object")
	}

	function.Name = name
	function.Arguments = parsers.ToolCallArguments(parameters)
	return nil
}

func trimASCIIWhitespace(content string) string {
	return strings.Trim(content, " \t\r\n")
}
