package decision

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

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
	return readDecisionLabels(modelprofile.DecisionContractFor("").MaxChoiceOptions, labelAt, encode)
}

func readDecisionLabels(limit int, labelAt func(uint32) (string, error), encode func(string) []llama.Token) ([]llama.Token, []string, error) {
	var tokens []llama.Token
	var labels []string
	for i := range limit {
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
	maxChoiceOptions := modelprofile.DecisionContractFor("").MaxChoiceOptions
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
