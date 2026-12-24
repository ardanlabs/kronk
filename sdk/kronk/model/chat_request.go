package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/ardanlabs/kronk/sdk/kronk/internal/param"
)

// ErrFileInputsUnsupported indicates file content parts are not supported.
var ErrFileInputsUnsupported = errors.New("file inputs are not currently supported")

// ErrMessagesMissing indicates that a chat request has no messages field.
var ErrMessagesMissing = errors.New("validate-document: no messages found in request")

// ErrMessagesInvalid indicates that a chat request's messages field has an invalid type.
var ErrMessagesInvalid = errors.New("validate-document: messages is not a slice of documents")

// ErrInvalidRequest indicates that a model request contains an invalid or
// unsupported field value.
var ErrInvalidRequest = errors.New("validate-document: invalid request")

// validateOwnedDocument normalizes and validates the request snapshot owned by
// the chat pipeline. Downstream functions use copy-on-write when they need to
// modify individual message maps.
func (m *Model) validateOwnedDocument(ctx context.Context, d D) (Params, D, error) {
	return m.prepareOwnedDocument(ctx, d, false)
}

func (m *Model) prepareOwnedDocument(ctx context.Context, d D, validated bool) (Params, D, error) {
	params, err := m.chatDocumentParams(ctx, d, validated)
	if err != nil {
		return Params{}, nil, err
	}

	kwargs, _ := d["chat_template_kwargs"].(D)
	finalParams := params.String() + fmt.Sprintf("chat_template_kwargs[%s]\n", chatTemplateKwargsSummary(kwargs))
	m.log(ctx, "chat-streaming", "FINAL-PARAMS", finalParams)

	return params, d, nil
}

func (m *Model) prepareChatDocument(ctx context.Context, d D) (Params, error) {
	return m.chatDocumentParams(ctx, d, false)
}

// chatDocumentParams applies the same template and parameter defaults to
// owned documents for generation and token counting. Normalization checks the
// merged kwargs and only promotes enable_thinking, which parseParams validates.
func (m *Model) chatDocumentParams(ctx context.Context, d D, validated bool) (Params, error) {
	if err := normalizeChatTemplateKwargs(d, m.cfg.ChatTemplateKwargs); err != nil {
		return Params{}, err
	}

	if validated {
		return m.resolveChatParams(ctx, d)
	}
	return m.validateDocument(ctx, d)
}

// normalizeChatTemplateKwargs merges model defaults with vLLM/SGLang-style
// request template arguments and promotes enable_thinking because Kronk uses
// it for both parameter resolution and Jinja rendering. Request arguments
// override model defaults. Other arguments are unpacked only when the template
// renders so names that overlap sampler fields remain template-only.
func normalizeChatTemplateKwargs(d D, defaults D) error {
	requestKwargs, exists, err := requestChatTemplateKwargs(d)
	if err != nil {
		return err
	}
	if !exists && len(defaults) == 0 {
		return nil
	}

	kwargs := D{}
	maps.Copy(kwargs, defaults)
	if exists {
		maps.Copy(kwargs, requestKwargs)
	}

	if _, exists := kwargs["chat_template_kwargs"]; exists {
		return fmt.Errorf("%w: chat_template_kwargs cannot contain itself", ErrInvalidRequest)
	}
	if enableThinking, exists := kwargs["enable_thinking"]; exists {
		if _, topLevel := d["enable_thinking"]; !topLevel {
			d["enable_thinking"] = enableThinking
		}
	}

	d["chat_template_kwargs"] = kwargs

	return nil
}

func requestChatTemplateKwargs(d D) (D, bool, error) {
	value, exists := d["chat_template_kwargs"]
	if !exists {
		return nil, false, nil
	}

	var kwargs D
	switch value := value.(type) {
	case D:
		kwargs = value
	case map[string]any:
		kwargs = value
	default:
		return nil, true, fmt.Errorf("%w: chat_template_kwargs must be an object", ErrInvalidRequest)
	}

	if _, exists := kwargs["chat_template_kwargs"]; exists {
		return nil, true, fmt.Errorf("%w: chat_template_kwargs cannot contain itself", ErrInvalidRequest)
	}

	return kwargs, true, nil
}

func (m *Model) validateDocument(ctx context.Context, d D) (Params, error) {
	if err := ValidateChatRequest(d); err != nil {
		return Params{}, err
	}
	return m.resolveChatParams(ctx, d)
}

func (m *Model) resolveChatParams(ctx context.Context, d D) (Params, error) {
	applyToolChoice(d)

	p, err := m.parseParams(ctx, d)
	if err != nil {
		if errors.Is(err, ErrInvalidRequest) {
			return Params{}, err
		}

		return Params{}, fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}

	return p, nil
}

// ValidateChatRequest validates the fields in a chat request document.
func ValidateChatRequest(d D) error {
	if err := ValidateMessages(d); err != nil {
		return err
	}
	if _, _, err := requestChatTemplateKwargs(d); err != nil {
		return err
	}
	if err := validateChoiceCount(d); err != nil {
		return err
	}
	if val, exists := d["stop"]; exists {
		if _, err := parseStop(val); err != nil {
			return err
		}
	}
	if err := validateToolChoice(d); err != nil {
		return err
	}

	return nil
}

func validateChoiceCount(d D) error {
	val, exists := d["n"]
	if !exists || val == nil {
		return nil
	}

	var supported bool
	switch value := val.(type) {
	case json.Number:
		n, ok := param.WholeNumber(value)
		supported = ok && n == 1
	case float32:
		supported = value == 1
	case float64:
		supported = value == 1
	case int:
		supported = value == 1
	case int32:
		supported = value == 1
	case int64:
		supported = value == 1
	}

	if !supported {
		return fmt.Errorf("%w: n values other than 1 are not supported", ErrInvalidRequest)
	}

	return nil
}

func parseStop(val any) ([]string, error) {
	if val == nil {
		return nil, nil
	}

	var stops []string
	switch value := val.(type) {
	case string:
		stops = []string{value}
	case []string:
		stops = slices.Clone(value)
	case []any:
		stops = make([]string, len(value))
		for i, item := range value {
			stop, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%w: stop entries must be strings", ErrInvalidRequest)
			}
			stops[i] = stop
		}
	case []D:
		// MapToModelD represents empty JSON arrays as []D.
		if len(value) != 0 {
			return nil, fmt.Errorf("%w: stop entries must be strings", ErrInvalidRequest)
		}
	default:
		return nil, fmt.Errorf("%w: stop must be a string or an array of strings", ErrInvalidRequest)
	}

	if len(stops) > 4 {
		return nil, fmt.Errorf("%w: stop supports at most four sequences", ErrInvalidRequest)
	}
	if slices.Contains(stops, "") {
		return nil, fmt.Errorf("%w: stop sequences must not be empty", ErrInvalidRequest)
	}

	return stops, nil
}

func validateToolChoice(d D) error {
	toolChoice, exists := d["tool_choice"]
	if !exists {
		return nil
	}

	mode, name, err := parseToolChoice(toolChoice)
	if err != nil {
		return err
	}

	if mode == "none" || mode == "auto" {
		return nil
	}

	tools := functionTools(d)
	if mode == "required" {
		if len(tools) == 0 {
			return fmt.Errorf("%w: tool_choice %q requires at least one function tool", ErrInvalidRequest, mode)
		}
		return nil
	}

	for _, tool := range tools {
		function, _ := tool["function"].(D)
		if function["name"] == name {
			return nil
		}
	}

	return fmt.Errorf("%w: tool_choice function %q does not match a declared function tool", ErrInvalidRequest, name)
}

func parseToolChoice(toolChoice any) (string, string, error) {
	switch choice := toolChoice.(type) {
	case string:
		switch choice {
		case "none", "auto", "required":
			return choice, "", nil
		default:
			return "", "", fmt.Errorf("%w: unsupported tool_choice %q", ErrInvalidRequest, choice)
		}

	case map[string]any:
		return parseToolChoice(D(choice))

	case D:
		if choice["type"] != "function" {
			return "", "", fmt.Errorf("%w: tool_choice type must be %q", ErrInvalidRequest, "function")
		}

		// Chat Completions nests the selected function under "function".
		// Responses normalizes its flat wire representation before reaching
		// this shared validator.
		value, exists := choice["function"]
		if !exists {
			return "", "", fmt.Errorf("%w: tool_choice function object is required", ErrInvalidRequest)
		}

		var name string
		switch function := value.(type) {
		case D:
			name, _ = function["name"].(string)
		case map[string]any:
			name, _ = function["name"].(string)
		default:
			return "", "", fmt.Errorf("%w: tool_choice function must be an object", ErrInvalidRequest)
		}
		if name == "" {
			return "", "", fmt.Errorf("%w: tool_choice function name is required", ErrInvalidRequest)
		}

		return "function", name, nil

	default:
		return "", "", fmt.Errorf("%w: tool_choice must be a string or function object", ErrInvalidRequest)
	}
}

func functionTools(d D) []D {
	tools, _ := d["tools"].([]D)
	functions := make([]D, 0, len(tools))
	for _, tool := range tools {
		if tool["type"] != "function" {
			continue
		}
		function, ok := tool["function"].(D)
		if !ok {
			continue
		}
		name, _ := function["name"].(string)
		if name != "" {
			functions = append(functions, tool)
		}
	}
	return functions
}

// applyToolChoice updates the cloned inference document so tool selection is
// reflected by both prompt rendering and output parsing. Validation must run
// first.
func applyToolChoice(d D) {
	mode, name, _ := parseToolChoice(d["tool_choice"])
	switch mode {
	case "none":
		delete(d, "tools")

	case "function":
		for _, tool := range functionTools(d) {
			function, _ := tool["function"].(D)
			if function["name"] == name {
				d["tools"] = []D{tool}
				d["tool_choice"] = D{
					"type":     "function",
					"function": D{"name": name},
				}
				return
			}
		}
	}
}

// ValidateMessages validates the messages field of a chat document.
func ValidateMessages(d D) error {
	messages, exists := d["messages"]
	if !exists {
		return ErrMessagesMissing
	}

	docs, ok := messages.([]D)
	if !ok {
		return ErrMessagesInvalid
	}
	if len(docs) == 0 {
		return ErrMessagesMissing
	}

	return validateMessageContentParts(docs)
}

func validateMessageContentParts(messages []D) error {
	for i, msg := range messages {
		var err error
		switch parts := msg["content"].(type) {
		case []D:
			err = validateContentParts(i, parts)
		case []map[string]any:
			err = validateContentParts(i, parts)
		case []any:
			err = validateContentParts(i, parts)
		}
		if err != nil {
			return err
		}
	}

	return nil
}

func validateContentParts[T any](i int, parts []T) error {
	for j, part := range parts {
		partMap, ok := mapFromPart(part)
		if !ok {
			continue
		}
		switch partMap["type"] {
		case "file", "input_file":
			return fmt.Errorf("validate-document: messages[%d].content[%d]: %w", i, j, ErrFileInputsUnsupported)
		}
	}

	return nil
}
