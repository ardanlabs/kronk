package decision

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ardanlabs/jinja"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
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

func (m *Runtime) decisionLabelTokens() ([]llama.Token, []string, error) {
	return decisionLabelTokens(func(index uint32) (string, error) {
		return llama.ModelDecisionLabel(m.Model, index)
	}, func(text string) []llama.Token {
		return llama.Tokenize(m.Vocab, text, false, false)
	})
}

func decisionLabelTokens(labelAt func(uint32) (string, error), encode func(string) []llama.Token) ([]llama.Token, []string, error) {
	tokens, labels, err := decisionMetadataLabels(labelAt, encode)
	if err != nil && !errors.Is(err, llama.ErrModelNoDecisionLabel) {
		return nil, nil, err
	}
	if len(labels) > 0 {
		return tokens, labels, nil
	}

	// Older libraries and models without label metadata retain alphabet labels.
	tokens, labels = decisionAlphabetLabels(encode)
	return tokens, labels, nil
}

func decisionMetadataLabels(labelAt func(uint32) (string, error), encode func(string) []llama.Token) ([]llama.Token, []string, error) {
	var tokens []llama.Token
	var labels []string
	for i := range maxChoiceOptions {
		label, err := labelAt(uint32(i))
		if err != nil {
			return nil, nil, fmt.Errorf("read decision label %d: %w", i, err)
		}
		if label == "" {
			break
		}
		encoded := encode(label)
		if len(encoded) != 1 || slices.Contains(tokens, encoded[0]) {
			return nil, nil, fmt.Errorf("decision label %q is not a single distinct token", label)
		}
		tokens = append(tokens, encoded[0])
		labels = append(labels, label)
	}
	return tokens, labels, nil
}

func decisionAlphabetLabels(encode func(string) []llama.Token) ([]llama.Token, []string) {
	var tokens []llama.Token
	var labels []string
	appendLabel := func(label string) {
		encoded := encode(label)
		if len(encoded) == 1 && !slices.Contains(tokens, encoded[0]) {
			tokens = append(tokens, encoded[0])
			labels = append(labels, label)
		}
	}

	for first := 'A'; first <= 'Z' && len(tokens) < maxChoiceOptions; first++ {
		appendLabel(string(first))
	}
	for first := 'A'; first <= 'Z' && len(tokens) < maxChoiceOptions; first++ {
		for second := 'A'; second <= 'Z' && len(tokens) < maxChoiceOptions; second++ {
			appendLabel(string([]rune{first, second}))
		}
	}
	return tokens, labels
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

func decisionTemperature(m *Runtime, question DecisionQuestion) (float64, error) {
	n := decisionOptionCount(question)
	calibration := m.Calibration
	calibration.Type = m.Protocol
	bucket := modelprofile.DecisionContractFor(calibration.Type).TemperatureBucket(n)

	for _, suffix := range []string{question.Type.String() + "." + bucket, question.Type.String()} {
		temperature, exists, err := calibration.Temperature(suffix)
		if !exists {
			continue
		}
		if err != nil {
			return 0, err
		}
		return temperature, nil
	}

	return 1, nil
}

func decisionOptionCount(question DecisionQuestion) int {
	if question.Type == DecisionQuestionTypeScore {
		return len(question.Levels)
	}
	if question.Type == DecisionQuestionTypeNoul {
		return 2
	}
	return len(question.Options)
}

func decisionSoftmax(scores []float32, temperature float64) ([]float64, error) {
	values := make([]float64, len(scores))
	for i, score := range scores {
		values[i] = float64(score)
	}
	return decisionSoftmaxValues(values, temperature)
}

func decisionSoftmaxValues(scores []float64, temperature float64) ([]float64, error) {
	if len(scores) == 0 {
		return nil, fmt.Errorf("decision readout has no scores")
	}

	maxScore := math.Inf(-1)
	for _, score := range scores {
		scaled := float64(score) / temperature
		if math.IsNaN(scaled) || math.IsInf(scaled, 0) {
			return nil, fmt.Errorf("decision readout contains a non-finite score")
		}
		maxScore = max(maxScore, scaled)
	}

	probabilities := make([]float64, len(scores))
	var sum float64
	for i, score := range scores {
		probabilities[i] = math.Exp(float64(score)/temperature - maxScore)
		sum += probabilities[i]
	}
	for i := range probabilities {
		probabilities[i] /= sum
	}
	return probabilities, nil
}

func answerSystemOneQuestion(question DecisionQuestion, options []systemOneOption, probabilities []float64) DecisionAnswer {
	if question.Type == DecisionQuestionTypeNoul {
		for i, option := range options {
			if option.name == "true" {
				return DecisionAnswer{Type: DecisionQuestionTypeNoul, Noul: roundFour(probabilities[i])}
			}
		}
		panic("validated noul question has no true option")
	}

	names := make([]string, len(options))
	for i, option := range options {
		names[i] = option.name
	}
	return answerJevStyleQuestion(question, names, probabilities)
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
