package decisionapp

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

type decisionRequest struct {
	Model     string            `json:"model"`
	State     any               `json:"state"`
	Questions decisionQuestions `json:"questions"`
	Images    [][]byte          `json:"-"`
	Files     [][]byte          `json:"-"`
}

type decisionQuestions []decisionQuestion

type decisionQuestion struct {
	ID           string                     `json:"-"`
	Type         model.DecisionQuestionType `json:"type"`
	Instructions any                        `json:"instructions"`
	Criteria     any                        `json:"criteria,omitempty"`
}

type orderedField struct {
	Name  string
	Value any
}

type orderedObject []orderedField

// Count the root object and every nested object or array. Decoder.Token
// doesn't enforce the nesting limit used by the full JSON scanner.
const maxDecisionDepth = 128

func decodeDecisionRequest(r io.Reader) (decisionRequest, error) {
	dec := json.NewDecoder(r)
	dec.UseNumber()

	root, err := dec.Token()
	if err != nil {
		return decisionRequest{}, fmt.Errorf("decode decision request: %w", err)
	}
	if root != json.Delim('{') {
		return decisionRequest{}, fmt.Errorf("decision request must be a JSON object")
	}

	object, err := decodeOrderedObject(dec, 1)
	if err != nil {
		return decisionRequest{}, fmt.Errorf("decode decision request: %w", err)
	}

	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return decisionRequest{}, fmt.Errorf("decode decision request: multiple JSON values")
		}
		return decisionRequest{}, fmt.Errorf("decode decision request: %w", err)
	}

	modelValue, exists := objectField(object, "model")
	if !exists {
		return decisionRequest{}, fmt.Errorf("missing model field")
	}

	modelID, ok := modelValue.(string)
	if !ok || strings.TrimSpace(modelID) == "" {
		return decisionRequest{}, fmt.Errorf("model must be a non-empty string")
	}

	state, exists := objectField(object, "state")
	if !exists {
		return decisionRequest{}, fmt.Errorf("missing state field")
	}

	if videos, exists := objectField(object, "videos"); exists && videos != nil {
		return decisionRequest{}, fmt.Errorf("videos are not supported by decisions")
	}
	var images [][]byte
	if value, exists := objectField(object, "images"); exists && value != nil {
		values, ok := value.([]any)
		if !ok {
			return decisionRequest{}, fmt.Errorf("images must be an array of base64 strings or data URLs")
		}
		for i, value := range values {
			image, err := decodeDecisionMedia(value, "image/")
			if err != nil {
				return decisionRequest{}, fmt.Errorf("images[%d]: %w", i, err)
			}
			images = append(images, image)
		}
	}

	var files [][]byte
	if value, exists := objectField(object, "files"); exists && value != nil {
		values, ok := value.([]any)
		if !ok {
			return decisionRequest{}, fmt.Errorf("files must be an array of base64 strings or image/audio data URLs")
		}
		for i, value := range values {
			data, err := decodeDecisionMedia(value, "image/", "audio/")
			if err != nil {
				return decisionRequest{}, fmt.Errorf("files[%d]: %w", i, err)
			}
			files = append(files, data)
		}
	}

	questionsValue, exists := objectField(object, "questions")
	if !exists {
		return decisionRequest{}, fmt.Errorf("missing questions field")
	}

	questionsObject, ok := questionsValue.(orderedObject)
	if !ok {
		return decisionRequest{}, fmt.Errorf("questions must be a JSON object")
	}

	if len(questionsObject) == 0 {
		return decisionRequest{}, fmt.Errorf("questions must not be empty")
	}

	questions := make(decisionQuestions, len(questionsObject))
	for i, field := range questionsObject {
		question, err := decodeQuestion(field.Name, field.Value)
		if err != nil {
			return decisionRequest{}, fmt.Errorf("question %q: %w", field.Name, err)
		}
		questions[i] = question
	}

	return decisionRequest{
		Model:     modelID,
		State:     state,
		Questions: questions,
		Images:    images,
		Files:     files,
	}, nil
}

func decodeDecisionMedia(value any, mediaTypes ...string) ([]byte, error) {
	encoded, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("must be a base64 string or data URL")
	}
	if strings.HasPrefix(encoded, "data:") {
		header, data, found := strings.Cut(encoded, ";base64,")
		var supported bool
		for _, mediaType := range mediaTypes {
			if strings.HasPrefix(header, "data:"+mediaType) && len(header) > len("data:"+mediaType) {
				supported = true
			}
		}
		if !found || !supported {
			return nil, fmt.Errorf("must be a base64 data URL with media type %s", strings.Join(mediaTypes, " or "))
		}
		encoded = data
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return nil, fmt.Errorf("must contain nonempty base64 data")
	}
	return data, nil
}

func decodeQuestion(id string, value any) (decisionQuestion, error) {
	object, ok := value.(orderedObject)
	if !ok {
		return decisionQuestion{}, fmt.Errorf("must be a JSON object")
	}

	typeValue, exists := objectField(object, "type")
	if !exists {
		return decisionQuestion{}, fmt.Errorf("missing type field")
	}

	typeName, ok := typeValue.(string)
	if !ok {
		return decisionQuestion{}, fmt.Errorf("type must be a string")
	}
	questionType, err := model.ParseDecisionQuestionType(typeName)
	if err != nil {
		return decisionQuestion{}, fmt.Errorf("unknown type %q", typeName)
	}

	// Instruction requirements are protocol-specific (D3 supplies a default).
	// The SDK validates this after the model's protocol has been resolved.
	instructions, _ := objectField(object, "instructions")
	if object, ok := instructions.(orderedObject); ok {
		if instructionType, _ := objectField(object, "type"); instructionType == "input_audio" {
			inputAudio, _ := objectField(object, "input_audio")
			audio, ok := inputAudio.(orderedObject)
			if !ok {
				return decisionQuestion{}, fmt.Errorf("input_audio instructions must contain an input_audio object")
			}
			value, _ := objectField(audio, "data")
			data, err := decodeDecisionMedia(value, "audio/")
			if err != nil {
				return decisionQuestion{}, fmt.Errorf("input_audio instructions data: %w", err)
			}
			instructions = model.DecisionAudioInstructions{Data: data}
		}
	}

	criteria, hasCriteria := objectField(object, "criteria")

	switch questionType {
	case model.DecisionQuestionTypeChoice:
		criteriaObject, ok := criteria.(orderedObject)
		if !hasCriteria || !ok {
			return decisionQuestion{}, fmt.Errorf("choice criteria must be a JSON object")
		}

		return decisionQuestion{ID: id, Type: questionType, Instructions: instructions, Criteria: criteriaObject}, nil

	case model.DecisionQuestionTypeScore:
		levels, ok := criteria.([]any)
		if !hasCriteria || !ok {
			return decisionQuestion{}, fmt.Errorf("score criteria must be a JSON array")
		}
		return decisionQuestion{ID: id, Type: questionType, Instructions: instructions, Criteria: levels}, nil

	case model.DecisionQuestionTypeNoul:
		if !hasCriteria || criteria == nil {
			return decisionQuestion{ID: id, Type: questionType, Instructions: instructions}, nil
		}

		criteriaObject, ok := criteria.(orderedObject)
		if !ok {
			return decisionQuestion{}, fmt.Errorf("noul criteria must be a JSON object")
		}

		falseValue, _ := objectField(criteriaObject, "false")
		trueValue, _ := objectField(criteriaObject, "true")

		return decisionQuestion{ID: id, Type: questionType, Instructions: instructions, Criteria: orderedObject{
			{Name: "false", Value: falseValue},
			{Name: "true", Value: trueValue},
		}}, nil

	default:
		return decisionQuestion{}, fmt.Errorf("unknown type %q", questionType)
	}
}

func decodeOrderedObject(dec *json.Decoder, depth int) (orderedObject, error) {
	var object orderedObject
	for dec.More() {
		name, err := dec.Token()
		if err != nil {
			return nil, err
		}
		value, err := decodeOrderedValue(dec, depth)
		if err != nil {
			return nil, err
		}
		object = append(object, orderedField{Name: name.(string), Value: value})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return object, nil
}

func decodeOrderedValue(dec *json.Decoder, depth int) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}

	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	if depth >= maxDecisionDepth {
		return nil, fmt.Errorf("JSON nesting exceeds %d levels", maxDecisionDepth)
	}

	switch delim {
	case '{':
		return decodeOrderedObject(dec, depth+1)

	case '[':
		var array []any
		for dec.More() {
			value, err := decodeOrderedValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return array, nil
	}

	return nil, fmt.Errorf("unexpected JSON delimiter %q", delim)
}

func objectField(object orderedObject, name string) (any, bool) {
	for _, field := range object {
		if field.Name == name {
			return field.Value, true
		}
	}

	return nil, false
}

func (r decisionRequest) toSDK() model.DecisionRequest {
	questions := make([]model.DecisionQuestion, len(r.Questions))
	for i, question := range r.Questions {
		instructions := toDecisionValue(question.Instructions)

		switch question.Type {
		case model.DecisionQuestionTypeChoice:
			criteria := question.Criteria.(orderedObject)
			options := make([]model.DecisionOption, len(criteria))
			for j, option := range criteria {
				options[j] = model.DecisionQuestionOpt(option.Name, toDecisionValue(option.Value))
			}
			questions[i] = model.DecisionQuestionChoice(question.ID, instructions, options...)

		case model.DecisionQuestionTypeScore:
			criteria := question.Criteria.([]any)
			levels := make([]any, len(criteria))
			for j, level := range criteria {
				levels[j] = toDecisionValue(level)
			}
			questions[i] = model.DecisionQuestionScore(question.ID, instructions, levels...)

		case model.DecisionQuestionTypeNoul:
			var criteria *model.DecisionNoulCriteria
			if question.Criteria != nil {
				values := question.Criteria.(orderedObject)
				falseValue, _ := objectField(values, "false")
				trueValue, _ := objectField(values, "true")
				criteria = &model.DecisionNoulCriteria{
					False: toDecisionValue(falseValue),
					True:  toDecisionValue(trueValue),
				}
			}
			questions[i] = model.DecisionQuestionNoul(question.ID, instructions, criteria)
		}
	}

	return model.DecisionRequest{
		State:     toDecisionValue(r.State),
		Questions: questions,
		Images:    r.Images,
		Files:     r.Files,
	}
}

func toDecisionValue(value any) any {
	switch value := value.(type) {
	case orderedObject:
		object := make(model.DecisionStateValue, len(value))
		for i, field := range value {
			object[i] = model.DecisionStateData(field.Name, toDecisionValue(field.Value))
		}
		return object

	case []any:
		array := make([]any, len(value))
		for i, item := range value {
			array[i] = toDecisionValue(item)
		}
		return array
	}

	return value
}
