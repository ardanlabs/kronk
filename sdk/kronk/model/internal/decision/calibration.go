package decision

import (
	"fmt"
	"math"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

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

func decisionSoftmax[T float32 | float64](scores []T, temperature float64) ([]float64, error) {
	if len(scores) == 0 {
		return nil, fmt.Errorf("decision readout has no scores")
	}
	probabilities, ok := softmax(scores, temperature)
	if !ok {
		return nil, fmt.Errorf("decision readout contains a non-finite score")
	}
	return probabilities, nil
}

func softmax[T float32 | float64](scores []T, temperature float64) ([]float64, bool) {
	maxScore := math.Inf(-1)
	for _, score := range scores {
		scaled := float64(score) / temperature
		if math.IsNaN(scaled) || math.IsInf(scaled, 0) {
			return nil, false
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
	return probabilities, true
}

func calibratedDecisionProbabilities(m *Runtime, question DecisionQuestion, scores []float32) ([]float64, error) {
	values := make([]float64, len(scores))
	for i, score := range scores {
		values[i] = float64(score)
	}
	if question.Type == DecisionQuestionTypeScore {
		bias, err := m.Calibration.ScoreBias(len(values))
		if err != nil {
			return nil, err
		}
		for i := range values {
			values[i] += bias[i]
		}
	}
	temperature, err := decisionTemperature(m, question)
	if err != nil {
		return nil, err
	}
	return decisionSoftmax(values, temperature)
}
