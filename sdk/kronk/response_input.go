package kronk

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/internal/param"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

type inputParams struct {
	Temperature       float64
	TopP              float64
	ToolChoice        any
	Truncation        string
	MaxOutputTokens   *int
	ParallelToolCalls bool
	Store             bool
	Instructions      *string
	Text              ResponseTextFormat
	Reasoning         ResponseReasoning
	User              *string
	Metadata          map[string]any
}

func extractInputParams(d model.D) inputParams {
	params := inputParams{
		Temperature:       1.0,
		TopP:              1.0,
		ToolChoice:        "auto",
		Truncation:        "disabled",
		ParallelToolCalls: true,
		Store:             true,
		Text:              responseTextFormat(d),
		Metadata:          map[string]any{},
	}

	if v, ok := responseNumber(d["temperature"]); ok {
		params.Temperature = v
	}

	if v, ok := responseNumber(d["top_p"]); ok {
		params.TopP = v
	}

	if value, ok := d["tool_choice"]; ok {
		params.ToolChoice = responsesToolChoice(value)
	}

	if v, ok := d["truncation"].(string); ok {
		params.Truncation = v
	}

	maxTokens := d["max_output_tokens"]
	if maxTokens == nil {
		maxTokens = d["max_completion_tokens"]
	}
	if maxTokens == nil {
		maxTokens = d["max_tokens"]
	}
	if v, ok := param.WholeNumber(maxTokens); ok && v >= math.MinInt && v <= math.MaxInt {
		params.MaxOutputTokens = new(int(v))
	}

	if v, ok := d["parallel_tool_calls"].(bool); ok {
		params.ParallelToolCalls = v
	}

	if v, ok := d["store"].(bool); ok {
		params.Store = v
	}

	if v, ok := d["instructions"].(string); ok {
		params.Instructions = &v
	}
	if v, ok := d["user"].(string); ok {
		params.User = &v
	}
	if metadata, ok := responseObject(d["metadata"]); ok {
		params.Metadata = metadata.Clone()
	}
	reasoning, _ := responseObject(d["reasoning"])
	effort := reasoning["effort"]
	if legacy, exists := d["reasoning_effort"]; exists {
		effort = legacy
	}
	if v, ok := effort.(string); ok {
		params.Reasoning.Effort = &v
	}
	if v, ok := reasoning["summary"].(string); ok {
		params.Reasoning.Summary = &v
	}

	return params
}

func responseNumber(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		n, err := v.Float64()
		return n, err == nil
	case string:
		n, err := strconv.ParseFloat(v, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func responseObject(value any) (model.D, bool) {
	switch v := value.(type) {
	case model.D:
		return v, v != nil
	case map[string]any:
		return model.D(v), v != nil
	default:
		return nil, false
	}
}

// responseEcho accounts for inherited grammar only in metadata. An explicit
// empty string clears the default, and json_schema still wins over either.
func (krn *Kronk) responseEcho(d model.D) model.D {
	grammar := krn.cfg.DefaultParams.Grammar
	if _, explicit := d["grammar"].(string); explicit || grammar == "" {
		return d
	}
	echo := maps.Clone(d)
	echo["grammar"] = grammar
	return echo
}

func responseTextFormat(d model.D) ResponseTextFormat {
	format := ResponseFormatType{Type: "text"}
	grammar, _ := d["grammar"].(string)
	var schema model.D
	var config model.D
	switch {
	case d["json_schema"] != nil:
		schema, _ = responseObject(d["json_schema"])
		config = model.D{"type": "json_schema"}
	case grammar != "":
		return ResponseTextFormat{Format: format}
	case d["response_format"] != nil:
		config, _ = responseObject(d["response_format"])
		if config["type"] == "json_schema" {
			wrapper, exists := config["json_schema"]
			if !exists {
				wrapper = model.D{"schema": config["schema"]}
			}
			config, _ = responseObject(wrapper)
			schema, _ = responseObject(config["schema"])
			if schema == nil {
				schema = config
			}
			config = config.ShallowClone()
			config["type"] = "json_schema"
		}
	default:
		text, _ := responseObject(d["text"])
		config, _ = responseObject(text["format"])
		schema, _ = responseObject(config["schema"])
	}
	if typ, ok := config["type"].(string); ok && typ != "" {
		format.Type = typ
	}
	if format.Type == "json_schema" {
		format.Name, _ = config["name"].(string)
		if format.Name == "" {
			format.Name = "response"
		}
		format.Description, _ = config["description"].(string)
		if schema != nil {
			schema = schema.Clone()
		}
		format.Schema = &schema
		if strict, ok := config["strict"].(bool); ok {
			format.Strict = &strict
		}
	}
	return ResponseTextFormat{Format: format}
}

func responsesToolChoice(value any) any {
	choice, ok := responseObject(value)
	if !ok {
		return value
	}
	function, ok := responseObject(choice["function"])
	name, _ := function["name"].(string)
	if ok && choice["type"] == "function" && name != "" {
		return model.D{"type": "function", "name": name}
	}
	return choice.Clone()
}

// Use the same declarations for prompt preparation and echoed metadata when
// SDK callers decode JSON directly into model.D.
func responseRequest(d model.D) model.D {
	items, ok := d["tools"].([]any)
	if !ok {
		return d
	}

	tools := make([]model.D, len(items))
	for i, item := range items {
		obj, ok := responseObject(item)
		if !ok {
			return d
		}
		tools[i] = model.MapToModelD(obj)
	}
	request := d.ShallowClone()
	request["tools"] = tools
	return request
}

func extractTools(d model.D) []any {
	tools, _ := d["tools"].([]model.D)
	result := make([]any, len(tools))
	for i, t := range tools {
		if function, ok := responseObject(t["function"]); ok && t["type"] == "function" {
			flat := function.Clone()
			flat["type"] = "function"
			result[i] = flat
			continue
		}
		result[i] = t.Clone()
	}

	return result
}

func prepareResponseRequest(d model.D, stream bool) (model.D, error) {
	d, err := convertInputToMessages(d.ShallowClone())
	if err != nil {
		return nil, err
	}

	if err := model.ValidateChatRequest(d); err != nil {
		return nil, err
	}

	// Responses always reports usage, but the model only emits a usage
	// chunk for streams that request it.
	if stream {
		d["stream_options"] = model.D{"include_usage": true}
	}

	return d, nil
}

func convertInputToMessages(d model.D) (model.D, error) {
	if containsUnsupportedFileInput(d["input"]) || containsUnsupportedFileInput(d["messages"]) {
		return nil, fmt.Errorf("convert-input-to-messages: %w", model.ErrFileInputsUnsupported)
	}
	if err := normalizeResponsesControls(d); err != nil {
		return nil, fmt.Errorf("convert-input-to-messages: %w", err)
	}

	if maxTokens, exists := d["max_output_tokens"]; exists {
		d["max_tokens"] = maxTokens
		delete(d, "max_completion_tokens")
	}

	if _, hasMessages := d["messages"]; !hasMessages {
		input, hasInput := d["input"]
		if !hasInput {
			return d, nil
		}

		messages, err := inputToMessages(input)
		if err != nil {
			return nil, fmt.Errorf("convert-input-to-messages: %w", err)
		}

		d["messages"] = messages
		delete(d, "input")
	}

	if err := normalizeResponsesItems(d); err != nil {
		return nil, fmt.Errorf("convert-input-to-messages: %w", err)
	}
	normalizeResponsesContent(d)
	normalizeTools(d)
	if err := normalizeResponsesToolChoice(d); err != nil {
		return nil, fmt.Errorf("convert-input-to-messages: %w", err)
	}
	injectInstructions(d)

	return d, nil
}

func normalizeResponsesControls(d model.D) error {
	if value, exists := d["text"]; exists {
		text, ok := responseObject(value)
		if !ok {
			return fmt.Errorf("%w: text must be an object", model.ErrInvalidRequest)
		}
		if value, exists := text["format"]; exists {
			format, ok := responseObject(value)
			if !ok {
				return fmt.Errorf("%w: text.format must be an object", model.ErrInvalidRequest)
			}
			typ, _ := format["type"].(string)
			switch typ {
			case "text", "json_object":
			case "json_schema":
				name, _ := format["name"].(string)
				if name == "" {
					return fmt.Errorf("%w: text.format.name is required", model.ErrInvalidRequest)
				}
				if description, exists := format["description"]; exists {
					if _, ok := description.(string); !ok {
						return fmt.Errorf("%w: text.format.description must be a string", model.ErrInvalidRequest)
					}
				}
				if _, ok := responseObject(format["schema"]); !ok {
					return fmt.Errorf("%w: text.format.schema must be an object", model.ErrInvalidRequest)
				}
				if strict, exists := format["strict"]; exists && strict != nil {
					if _, ok := strict.(bool); !ok {
						return fmt.Errorf("%w: text.format.strict must be a boolean", model.ErrInvalidRequest)
					}
				}
			default:
				return fmt.Errorf("%w: unsupported text.format.type %q", model.ErrInvalidRequest, typ)
			}
			if d["response_format"] == nil {
				rf := format.ShallowClone()
				if typ == "json_schema" {
					delete(rf, "type")
					rf = model.D{"type": typ, "json_schema": rf}
				}
				d["response_format"] = rf
			}
		}
	}
	if value, exists := d["reasoning"]; exists && value != nil {
		reasoning, ok := responseObject(value)
		if !ok {
			return fmt.Errorf("%w: reasoning must be an object", model.ErrInvalidRequest)
		}
		if effort, exists := reasoning["effort"]; exists && effort != nil {
			if _, ok := effort.(string); !ok {
				return fmt.Errorf("%w: reasoning.effort must be a string", model.ErrInvalidRequest)
			}
			if _, exists := d["reasoning_effort"]; !exists {
				d["reasoning_effort"] = effort
			}
		}
		if summary, exists := reasoning["summary"]; exists && summary != nil {
			switch summary {
			case "auto", "concise", "detailed":
			default:
				return fmt.Errorf("%w: unsupported reasoning.summary", model.ErrInvalidRequest)
			}
		}
	}
	return nil
}

func containsUnsupportedFileInput(v any) bool {
	switch value := v.(type) {
	case model.D:
		switch value["type"] {
		case "file", "input_file":
			return true
		}
		return containsUnsupportedFileInput(value["content"]) || containsUnsupportedFileInput(value["output"])

	case map[string]any:
		switch value["type"] {
		case "file", "input_file":
			return true
		}
		return containsUnsupportedFileInput(value["content"]) || containsUnsupportedFileInput(value["output"])

	case []model.D:
		for _, item := range value {
			if containsUnsupportedFileInput(item) {
				return true
			}
		}

	case []map[string]any:
		for _, item := range value {
			if containsUnsupportedFileInput(item) {
				return true
			}
		}

	case []any:
		if slices.ContainsFunc(value, containsUnsupportedFileInput) {
			return true
		}
	}

	return false
}

// normalizeResponsesItems converts Open Responses item types (function_call,
// function_call_output) in the messages array to Chat Completions messages.
// Consecutive function_call items are grouped into a single assistant message
// with multiple tool_calls.
func normalizeResponsesItems(d model.D) error {
	messages, ok := d["messages"].([]model.D)
	if !ok {
		return nil
	}

	var result []model.D

	for i := 0; i < len(messages); i++ {
		msg := messages[i]
		typ, _ := msg["type"].(string)

		// Ordinary histories keep the original slice. Copy the unchanged
		// prefix just once, at the first item that needs rewriting.
		if result == nil {
			switch typ {
			case "reasoning", "function_call", "function_call_output":
				result = make([]model.D, i, len(messages))
				copy(result, messages[:i])
			default:
				continue
			}
		}

		switch typ {
		case "reasoning":
			// Generated reasoning is output metadata, not a chat message.
			continue

		case "function_call":
			// Group consecutive function_call items into one assistant
			// message with multiple tool_calls.
			var toolCalls []model.D
			for i < len(messages) {
				fc := messages[i]
				ft, _ := fc["type"].(string)
				if ft != "function_call" {
					break
				}

				callID, _ := fc["call_id"].(string)
				name, _ := fc["name"].(string)
				args, _ := fc["arguments"].(string)
				switch {
				case strings.TrimSpace(callID) == "":
					return fmt.Errorf("%w: function_call[%d].call_id must be a nonempty string", model.ErrInvalidRequest, i)
				case strings.TrimSpace(name) == "":
					return fmt.Errorf("%w: function_call[%d].name must be a nonempty string", model.ErrInvalidRequest, i)
				case !strings.HasPrefix(strings.TrimSpace(args), "{") || !json.Valid([]byte(args)):
					return fmt.Errorf("%w: function_call[%d].arguments must be a string containing a JSON object", model.ErrInvalidRequest, i)
				}

				toolCalls = append(toolCalls, model.D{
					"id":   callID,
					"type": "function",
					"function": model.D{
						"name":      name,
						"arguments": args,
					},
				})
				i++
			}
			i-- // outer loop will increment

			result = append(result, model.D{
				"role":       "assistant",
				"tool_calls": toolCalls,
			})

		case "function_call_output":
			callID, _ := msg["call_id"].(string)
			if strings.TrimSpace(callID) == "" {
				return fmt.Errorf("%w: function_call_output[%d].call_id must be a nonempty string", model.ErrInvalidRequest, i)
			}
			output := msg["output"]
			if err := validateFunctionCallOutput(output); err != nil {
				return fmt.Errorf("function_call_output[%d]: %w", i, err)
			}

			result = append(result, model.D{
				"role":         "tool",
				"tool_call_id": callID,
				"content":      output,
			})

		default:
			result = append(result, msg)
		}
	}

	if result != nil {
		d["messages"] = result
	}

	return nil
}

func validateFunctionCallOutput(output any) error {
	switch v := output.(type) {
	case string, []model.D, []map[string]any:
		return nil
	case []any:
		for i, part := range v {
			if _, ok := responseObject(part); !ok {
				return fmt.Errorf("%w: output[%d] must be an object", model.ErrInvalidRequest, i)
			}
		}
		return nil
	default:
		return fmt.Errorf("%w: output must be a string or a list of content parts", model.ErrInvalidRequest)
	}
}

// responseContentParts borrows typed parts and owns converted slices. Leave
// normalized lists of strings and media bytes alone.
func responseContentParts(value any) (parts []model.D, owned bool) {
	switch v := value.(type) {
	case []model.D:
		return v, false
	case []map[string]any:
		parts = make([]model.D, len(v))
		for i, part := range v {
			parts[i] = part
		}
		return parts, true
	case []any:
		parts = make([]model.D, len(v))
		for i, part := range v {
			obj, ok := responseObject(part)
			if !ok {
				return nil, false
			}
			parts[i] = obj
		}
		return parts, true
	default:
		return nil, false
	}
}

// normalizeResponsesContent converts Responses API content types to Chat
// Completions format within existing messages. This handles clients that send
// "messages" with Responses API content parts (e.g. "input_text" instead of
// "text", or "output_text" from previous assistant turns).
func normalizeResponsesContent(d model.D) {
	messages, ok := d["messages"].([]model.D)
	if !ok {
		return
	}

	for i, msg := range messages {
		content, owned := responseContentParts(msg["content"])
		for j, part := range content {
			typ, _ := part["type"].(string)

			var replacement model.D
			switch typ {
			case "input_text", "output_text":
				replacement = model.D{
					"type": "text",
					"text": part["text"],
				}

			case "input_image":
				replacement = model.D{
					"type": "image_url",
					"image_url": model.D{
						"url": part["image_url"],
					},
				}
			default:
				continue
			}

			if !owned {
				content = slices.Clone(content)
				owned = true
			}
			content[j] = replacement
		}

		if owned {
			newMsg := msg.ShallowClone()
			newMsg["content"] = content
			messages[i] = newMsg
		}
	}
}

// normalizeTools converts Open Responses tool definitions to Chat Completions
// format. Open Responses uses a flat structure with name/description/parameters
// at the top level, while Chat Completions nests them under a "function" key.
func normalizeTools(d model.D) {
	tools, ok := d["tools"].([]model.D)
	if !ok {
		return
	}

	shared := true
	for i, tool := range tools {
		if tool["type"] != "function" {
			continue
		}

		// Already in Chat Completions format.
		if _, hasFunc := tool["function"]; hasFunc {
			continue
		}

		// Flat Open Responses format: wrap name/description/parameters
		// into a "function" sub-object.
		name, _ := tool["name"].(string)
		if name == "" {
			continue
		}

		if shared {
			tools = slices.Clone(tools)
			shared = false
		}

		fn := model.D{
			"name": name,
		}

		if desc, ok := tool["description"].(string); ok {
			fn["description"] = desc
		}

		if params, ok := tool["parameters"]; ok {
			fn["parameters"] = params
		}

		if strict, ok := tool["strict"]; ok {
			fn["strict"] = strict
		}

		tools[i] = model.D{
			"type":     "function",
			"function": fn,
		}
	}

	d["tools"] = tools
}

// normalizeResponsesToolChoice converts the Responses forced-function shape
// to the Chat Completions shape used internally by model validation and prompt
// rendering. String modes have the same representation on both APIs.
func normalizeResponsesToolChoice(d model.D) error {
	value, exists := d["tool_choice"]
	if !exists {
		return nil
	}

	if _, ok := value.(string); ok {
		return nil
	}

	var choice model.D
	switch value := value.(type) {
	case model.D:
		choice = value
	case map[string]any:
		choice = model.D(value)
	default:
		return fmt.Errorf("%w: tool_choice must be a string or function object", model.ErrInvalidRequest)
	}

	if choice["type"] != "function" {
		return fmt.Errorf("%w: tool_choice type must be %q", model.ErrInvalidRequest, "function")
	}
	name, _ := choice["name"].(string)
	if name == "" {
		return fmt.Errorf("%w: tool_choice function name is required", model.ErrInvalidRequest)
	}
	if _, exists := choice["function"]; exists {
		return fmt.Errorf("%w: Responses tool_choice must use a top-level function name", model.ErrInvalidRequest)
	}

	d["tool_choice"] = model.D{
		"type":     "function",
		"function": model.D{"name": name},
	}
	return nil
}

// injectInstructions converts the Responses API "instructions" field into a
// system message prepended to the messages slice.
func injectInstructions(d model.D) {
	instructions, ok := d["instructions"].(string)
	if !ok || instructions == "" {
		return
	}

	messages, ok := d["messages"].([]model.D)
	if !ok {
		return
	}

	systemMsg := model.D{
		"role":    "system",
		"content": instructions,
	}

	d["messages"] = append([]model.D{systemMsg}, messages...)
	delete(d, "instructions")
}

func inputToMessages(input any) ([]model.D, error) {
	var items []model.D
	switch v := input.(type) {
	case string:
		return []model.D{{"role": "user", "content": v}}, nil
	case []model.D:
		// Content normalization replaces entries in the working slice.
		items = slices.Clone(v)
	case []any:
		items = make([]model.D, len(v))
		for i, item := range v {
			obj, ok := responseObject(item)
			if !ok {
				return nil, fmt.Errorf("%w: input[%d] must be an object", model.ErrInvalidRequest, i)
			}
			items[i] = model.MapToModelD(obj)
		}
	default:
		return nil, model.ErrMessagesInvalid
	}

	var flat bool
	for i, item := range items {
		var part bool
		switch item["type"] {
		case "input_text", "input_image":
			part = true
		case "message", "reasoning", "function_call", "function_call_output":
		default:
			_, hasRole := item["role"]
			if !hasRole || item["type"] != nil {
				return nil, fmt.Errorf("%w: input[%d] has unsupported type", model.ErrInvalidRequest, i)
			}
		}
		if i > 0 && flat != part {
			return nil, fmt.Errorf("%w: input[%d] cannot mix content parts and history items", model.ErrInvalidRequest, i)
		}
		flat = part
	}

	if flat {
		// Let normalizeResponsesContent convert the parts in their original order.
		return []model.D{{"role": "user", "content": items}}, nil
	}
	return items, nil
}
