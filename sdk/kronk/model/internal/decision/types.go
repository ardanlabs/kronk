package decision

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

// ErrDecisionRequest indicates that a decision request is invalid.
var ErrDecisionRequest = errors.New("invalid decision request")

// ErrDecisionBudget indicates that a rendered decision input exceeds its
// token budget. Laya/Julia trims question and option text before this check.
var ErrDecisionBudget = errors.New("decision input exceeds token budget")

// DecisionStateField is one ordered field in a DecisionStateValue.
type DecisionStateField struct {
	Name  string
	Value any
}

// DecisionStateValue represents a JSON object whose field order must be retained.
// Use this for structured state, instructions, or criteria when prompt byte
// compatibility matters. Plain Go maps are accepted but have sorted keys.
type DecisionStateValue []DecisionStateField

// DecisionStateData constructs one ordered field for decision state.
func DecisionStateData(name string, value any) DecisionStateField {
	return DecisionStateField{Name: name, Value: value}
}

// DecisionState constructs an ordered decision state value.
func DecisionState(fields ...DecisionStateField) DecisionStateValue {
	return DecisionStateValue(fields)
}

// DecisionOption is one ordered choice option.
type DecisionOption struct {
	Name        string
	Description any
}

// DecisionQuestionOpt constructs one choice option.
func DecisionQuestionOpt(name string, description any) DecisionOption {
	return DecisionOption{Name: name, Description: description}
}

// DecisionNoulCriteria optionally describes the false and true boundaries of
// a Noul question.
type DecisionNoulCriteria struct {
	False any
	True  any
}

// DecisionQuestion is one named, typed question. Construct values with
// DecisionQuestionChoice, DecisionQuestionScore, and DecisionQuestionNoul so
// criteria remain ordered.
type DecisionQuestion struct {
	ID           string
	Type         DecisionQuestionType
	Instructions any
	Options      []DecisionOption
	Levels       []any
	NoulCriteria *DecisionNoulCriteria
}

// DecisionQuestionChoice constructs a question that selects one ordered option.
func DecisionQuestionChoice(id string, instructions any, options ...DecisionOption) DecisionQuestion {
	return DecisionQuestion{
		ID:           id,
		Type:         DecisionQuestionTypeChoice,
		Instructions: instructions,
		Options:      options,
	}
}

// DecisionQuestionScore constructs a question that rates state against ordered levels.
func DecisionQuestionScore(id string, instructions any, levels ...any) DecisionQuestion {
	return DecisionQuestion{
		ID:           id,
		Type:         DecisionQuestionTypeScore,
		Instructions: instructions,
		Levels:       levels,
	}
}

// DecisionQuestionNoul constructs a calibrated yes/no question. Criteria may be nil
// when the default true and false descriptions are sufficient.
func DecisionQuestionNoul(id string, instructions any, criteria *DecisionNoulCriteria) DecisionQuestion {
	return DecisionQuestion{
		ID:           id,
		Type:         DecisionQuestionTypeNoul,
		Instructions: instructions,
		NoulCriteria: criteria,
	}
}

// DecisionAudioInstructions supplies encoded audio in place of a question's
// text instructions. It requires an audio-capable decision protocol and projector.
type DecisionAudioInstructions struct {
	Data []byte
}

// DecisionRequest evaluates ordered questions independently against one
// shared state.
type DecisionRequest struct {
	State     any
	Questions []DecisionQuestion
	// Images contains encoded JPEG, PNG, GIF, or WebP files, in prompt order.
	// Images precede State and require a vision-capable decision protocol and
	// compatible projector. Image-shaped values in State remain ordinary data.
	Images [][]byte
	// Files contains encoded images or audio clips accompanying State. Files
	// follow Images in prompt order and require compatible protocol/projector support.
	// Clef-omni groups all images before audio, preserving order within each kind.
	Files [][]byte
}

// DecisionAnswer contains the typed answer to one decision question.
// Choice is populated for Choice, Score and Legend for Score, Noul for Noul,
// and Probabilities and Confidence for Choice and Score.
type DecisionAnswer struct {
	Type          DecisionQuestionType `json:"type"`
	Choice        string               `json:"choice,omitempty"`
	Score         float64              `json:"score,omitempty"`
	Noul          float64              `json:"noul,omitempty"`
	Probabilities map[string]float64   `json:"probabilities,omitempty"`
	Legend        map[string]any       `json:"legend,omitempty"`
	Confidence    float64              `json:"confidence,omitempty"`
}

// MarshalJSON emits the type-specific HTTP answer shape, including meaningful
// zero values and excluding fields owned by other question types.
func (a DecisionAnswer) MarshalJSON() ([]byte, error) {
	switch a.Type {
	case DecisionQuestionTypeChoice:
		return json.Marshal(struct {
			Type          DecisionQuestionType `json:"type"`
			Choice        string               `json:"choice"`
			Probabilities map[string]float64   `json:"probabilities"`
			Confidence    float64              `json:"confidence"`
		}{a.Type, a.Choice, a.Probabilities, a.Confidence})

	case DecisionQuestionTypeScore:
		return json.Marshal(struct {
			Type          DecisionQuestionType `json:"type"`
			Score         float64              `json:"score"`
			Legend        map[string]any       `json:"legend"`
			Probabilities map[string]float64   `json:"probabilities"`
			Confidence    float64              `json:"confidence"`
		}{a.Type, a.Score, a.Legend, a.Probabilities, a.Confidence})

	case DecisionQuestionTypeNoul:
		return json.Marshal(struct {
			Type DecisionQuestionType `json:"type"`
			Noul float64              `json:"noul"`
		}{a.Type, a.Noul})

	default:
		return nil, fmt.Errorf("marshal decision answer: unknown type %q", a.Type)
	}
}

// DecisionUsage contains model token usage. Decision readouts do not generate
// output tokens, so OutputTokens is zero.
type DecisionUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// DecisionResponse contains answers keyed by the caller's question IDs.
type DecisionResponse struct {
	Model   string                    `json:"model"`
	Answers map[string]DecisionAnswer `json:"answers"`
	Usage   DecisionUsage             `json:"usage"`
}

// ValidateRequest validates questions against the selected protocol's contract.
// Encoded image media validation belongs to the caller.
func ValidateRequest(req DecisionRequest, protocol string) error {
	contract := modelprofile.DecisionContractFor(protocol)
	if len(req.Questions) == 0 {
		return fmt.Errorf("%w: questions must not be empty", ErrDecisionRequest)
	}
	if contract.MaxQuestions > 0 && len(req.Questions) > contract.MaxQuestions {
		return fmt.Errorf("%w: at most %d questions allowed, got %d", ErrDecisionRequest, contract.MaxQuestions, len(req.Questions))
	}

	seen := make(map[string]bool, len(req.Questions))
	for i, question := range req.Questions {
		if strings.TrimSpace(question.ID) == "" {
			return fmt.Errorf("%w: question[%d] has no id", ErrDecisionRequest, i)
		}
		if seen[question.ID] {
			return fmt.Errorf("%w: duplicate question id %q", ErrDecisionRequest, question.ID)
		}
		seen[question.ID] = true

		if question.Instructions == nil && !contract.InstructionsOptional {
			return fmt.Errorf("%w: question %q has no instructions", ErrDecisionRequest, question.ID)
		}
		if text, ok := question.Instructions.(string); ok && strings.TrimSpace(text) == "" && !contract.InstructionsOptional {
			return fmt.Errorf("%w: question %q has empty instructions", ErrDecisionRequest, question.ID)
		}

		switch question.Type {
		case DecisionQuestionTypeChoice:
			if err := validateDecisionChoice(question, contract.MinChoiceOptions, contract.MaxChoiceOptions); err != nil {
				return err
			}

		case DecisionQuestionTypeScore:
			if len(question.Levels) < contract.MinScoreLevels || len(question.Levels) > contract.MaxScoreLevels {
				return fmt.Errorf("%w: score question %q needs %d to %d levels, got %d", ErrDecisionRequest, question.ID, contract.MinScoreLevels, contract.MaxScoreLevels, len(question.Levels))
			}

		case DecisionQuestionTypeNoul:

		default:
			return fmt.Errorf("%w: question %q has unknown type %q", ErrDecisionRequest, question.ID, question.Type)
		}
	}

	return nil
}

func validateDecisionChoice(question DecisionQuestion, minOptions, maxOptions int) error {
	if len(question.Options) < minOptions || len(question.Options) > maxOptions {
		return fmt.Errorf("%w: choice question %q needs %d to %d options, got %d", ErrDecisionRequest, question.ID, minOptions, maxOptions, len(question.Options))
	}

	seen := make(map[string]bool, len(question.Options))
	for i, option := range question.Options {
		if option.Name == "" {
			return fmt.Errorf("%w: choice question %q option[%d] has no name", ErrDecisionRequest, question.ID, i)
		}
		if seen[option.Name] {
			return fmt.Errorf("%w: choice question %q has duplicate option %q", ErrDecisionRequest, question.ID, option.Name)
		}
		seen[option.Name] = true
	}

	return nil
}
