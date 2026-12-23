package decision

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/ardanlabs/jinja"
	"github.com/hybridgroup/yzma/pkg/llama"
)

type systemOneTemplate struct {
	tmpl *jinja.Template
}

type systemOneOption struct {
	name        string
	description string
	label       string
}

func newSystemOneTemplate(m *Runtime) (systemOneTemplate, error) {
	source := llama.ModelChatTemplate(m.Model, "systemone")
	if source == "" {
		return systemOneTemplate{}, fmt.Errorf("decision model has no %q template", "systemone")
	}

	tmpl, err := jinja.Compile(source)
	if err != nil {
		return systemOneTemplate{}, fmt.Errorf("compile systemone template: %w", err)
	}

	return systemOneTemplate{tmpl: tmpl}, nil
}

func (t systemOneTemplate) render(question DecisionQuestion, state, instructions string, options []systemOneOption) (string, error) {
	values := make([]D, len(options))
	for i, option := range options {
		values[i] = D{
			"key":         option.name,
			"description": option.description,
			"label":       option.label,
		}
	}

	rendered, err := t.tmpl.Render(D{
		"id":           question.ID,
		"type":         question.Type.String(),
		"instructions": instructions,
		"state":        state,
		"options":      values,
		"images":       []string{},
	})
	if err != nil {
		return "", fmt.Errorf("render systemone template: %w", err)
	}

	return rendered, nil
}

func (t systemOneTemplate) renderValues(values D) (string, error) {
	input := make(map[string]jinja.Value, len(values))
	for key, value := range values {
		native, ok := value.(jinja.Value)
		if !ok {
			native = jinja.FromGoValue(value)
		}
		input[key] = native
	}
	rendered, err := t.tmpl.RenderValues(input)
	if err != nil {
		return "", fmt.Errorf("render systemone template: %w", err)
	}
	return rendered, nil
}

// decisionJinjaValue retains JSON object order and scalar types for templates
// that serialize structured inputs themselves instead of receiving text.
func decisionJinjaValue(value any) (jinja.Value, error) {
	data, err := marshalDecisionJSON(value)
	if err != nil {
		return jinja.Undefined(), fmt.Errorf("%w: encode template value: %w", ErrDecisionRequest, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var decode func() (jinja.Value, error)
	decode = func() (jinja.Value, error) {
		token, err := decoder.Token()
		if err != nil {
			return jinja.Undefined(), err
		}
		delim, container := token.(json.Delim)
		if !container {
			return jinja.FromGoValue(token), nil
		}
		object := jinja.NewDict()
		var items []jinja.Value
		for decoder.More() {
			key := ""
			if delim == '{' {
				name, err := decoder.Token()
				if err != nil {
					return jinja.Undefined(), err
				}
				key = name.(string)
			}
			item, err := decode()
			if err != nil {
				return jinja.Undefined(), err
			}
			if delim == '{' {
				object.AsDict().Set(key, item)
				continue
			}
			items = append(items, item)
		}
		if _, err := decoder.Token(); err != nil {
			return jinja.Undefined(), err
		}
		if delim == '{' {
			return object, nil
		}
		return jinja.NewList(items), nil
	}
	return decode()
}

// Escape decoded strings and keys without losing object order or scalar types.
func escapeDecisionValue(value jinja.Value, clean func(string) string) jinja.Value {
	switch {
	case value.IsString():
		return jinja.NewString(clean(value.AsString()))
	case value.IsList():
		for i, item := range value.AsList().Items {
			value.AsList().Items[i] = escapeDecisionValue(item, clean)
		}
	case value.IsDict():
		out := jinja.NewDict()
		for _, key := range value.AsDict().OrderedKeys() {
			item, _ := value.AsDict().Get(key)
			out.AsDict().Set(clean(key), escapeDecisionValue(item, clean))
		}
		return out
	}
	return value
}

func decisionTemplateValue(value any) (any, error) {
	data, err := marshalDecisionJSON(value)
	if err != nil {
		return nil, err
	}
	var decoded any
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

func decisionSystemOneText(value any) (string, error) {
	if text, ok := value.(string); ok {
		return text, nil
	}
	return decisionJSON(value)
}

func decisionSystemOneOptions(question DecisionQuestion) ([]systemOneOption, error) {
	switch question.Type {
	case DecisionQuestionTypeChoice:
		options := make([]systemOneOption, len(question.Options))
		for i, option := range question.Options {
			description, err := decisionDescription(option.Description)
			if err != nil {
				return nil, err
			}
			options[i] = systemOneOption{name: option.Name, description: description}
		}
		return options, nil

	case DecisionQuestionTypeScore:
		options := make([]systemOneOption, len(question.Levels))
		for i, level := range question.Levels {
			description, err := decisionDescription(level)
			if err != nil {
				return nil, err
			}
			options[i] = systemOneOption{name: strconv.Itoa(i), description: description}
		}
		return options, nil

	case DecisionQuestionTypeNoul:
		falseDescription := ""
		trueDescription := ""
		if question.NoulCriteria != nil {
			var err error
			falseDescription, err = decisionDescription(question.NoulCriteria.False)
			if err != nil {
				return nil, err
			}
			trueDescription, err = decisionDescription(question.NoulCriteria.True)
			if err != nil {
				return nil, err
			}
		}
		return []systemOneOption{
			{name: "false", description: falseDescription},
			{name: "true", description: trueDescription},
		}, nil

	default:
		return nil, fmt.Errorf("unknown question type %q", question.Type)
	}
}

func decisionSortedText(value any) (string, error) {
	if text, ok := value.(string); ok {
		return text, nil
	}

	data, err := marshalDecisionJSON(value)
	if err != nil {
		return "", err
	}
	var decoded any
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return "", err
	}
	return decisionJSON(decoded)
}

type decisionRawOption struct {
	name        string
	description any
	label       string
}

func decisionTemplateQuestion(question DecisionQuestion, instructions any, options []decisionRawOption) D {
	values := make([]D, len(options))
	for i, option := range options {
		values[i] = D{"key": option.name, "description": option.description, "label": option.label}
	}
	return D{
		"id":           question.ID,
		"type":         question.Type.String(),
		"instructions": instructions,
		"options":      values,
	}
}

func decisionRawSystemOneOptions(question DecisionQuestion, trueFirst bool) []decisionRawOption {
	options := make([]decisionRawOption, 0, decisionOptionCount(question))
	switch question.Type {
	case DecisionQuestionTypeChoice:
		for _, option := range question.Options {
			options = append(options, decisionRawOption{name: option.Name, description: option.Description})
		}
	case DecisionQuestionTypeScore:
		for i, level := range question.Levels {
			options = append(options, decisionRawOption{name: fmt.Sprint(i), description: level})
		}
	case DecisionQuestionTypeNoul:
		var falseValue, trueValue any
		if question.NoulCriteria != nil {
			falseValue = question.NoulCriteria.False
			trueValue = question.NoulCriteria.True
		}
		options = append(options,
			decisionRawOption{name: "false", description: falseValue},
			decisionRawOption{name: "true", description: trueValue},
		)
		if trueFirst {
			options[0], options[1] = options[1], options[0]
		}
	}
	return options
}
