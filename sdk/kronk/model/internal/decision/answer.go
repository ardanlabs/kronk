package decision

import (
	"math"
	"slices"
)

func answerDistribution(question DecisionQuestion, probabilities []float64, nameAt func(int) string) DecisionAnswer {
	if question.Type == DecisionQuestionTypeNoul {
		for i := range probabilities {
			if nameAt(i) == "true" {
				return DecisionAnswer{Type: DecisionQuestionTypeNoul, Noul: roundFour(probabilities[i])}
			}
		}
		panic("validated noul question has no true option")
	}

	answer := DecisionAnswer{Type: question.Type, Probabilities: make(map[string]float64, len(probabilities))}
	switch question.Type {
	case DecisionQuestionTypeChoice:
		answer.Choice = nameAt(slicesMaxIndex(probabilities))
	case DecisionQuestionTypeScore:
		answer.Legend = make(map[string]any, len(probabilities))
	default:
		panic("validated decision question has unknown type")
	}
	for i, probability := range probabilities {
		name := nameAt(i)
		answer.Probabilities[name] = roundFour(probability)
		if question.Type == DecisionQuestionTypeScore {
			answer.Legend[name] = question.Levels[i]
		}
	}
	return answer
}

func meanScore(probabilities []float64) float64 {
	var score float64
	for i, probability := range probabilities {
		score += float64(i) * probability
	}
	return roundFour(score)
}

func answerRelativeConfidence(question DecisionQuestion, probabilities []float64, nameAt func(int) string) DecisionAnswer {
	answer := answerDistribution(question, probabilities, nameAt)
	switch question.Type {
	case DecisionQuestionTypeChoice:
		answer.Confidence = roundFour(choiceConfidenceAboveUniform(probabilities))
	case DecisionQuestionTypeScore:
		answer.Score = meanScore(probabilities)
		answer.Confidence = roundFour(scoreConfidenceAroundMode(probabilities))
	}
	return answer
}

func answerSystemOneQuestion(question DecisionQuestion, options []systemOneOption, probabilities []float64) DecisionAnswer {
	return answerRelativeConfidence(question, probabilities, func(i int) string { return options[i].name })
}

// answerEntropyQuestion is shared by D3 and Decision2, which report normalized
// entropy concentration rather than maximum answer probability.
func answerEntropyQuestion(question DecisionQuestion, options []systemOneOption, probabilities []float64) DecisionAnswer {
	answer := answerDistribution(question, probabilities, func(i int) string { return options[i].name })
	if question.Type == DecisionQuestionTypeScore {
		answer.Score = meanScore(probabilities)
	}
	if question.Type != DecisionQuestionTypeNoul {
		confidence := 1.0
		if len(probabilities) > 1 {
			for _, probability := range probabilities {
				if probability > 0 {
					confidence += probability * math.Log(probability) / math.Log(float64(len(probabilities)))
				}
			}
		}
		answer.Confidence = roundFour(max(0, min(1, confidence)))
	}
	return answer
}

func choiceConfidenceAboveUniform(probabilities []float64) float64 {
	if len(probabilities) == 1 {
		return 1
	}
	uniform := 1 / float64(len(probabilities))
	return max(0, (slices.Max(probabilities)-uniform)/(1-uniform))
}

func scoreConfidenceAroundMode(probabilities []float64) float64 {
	if len(probabilities) == 1 {
		return 1
	}
	mode := slicesMaxIndex(probabilities)
	var distance float64
	for i, probability := range probabilities {
		distance += probability * math.Abs(float64(i-mode))
	}
	center := float64(len(probabilities)-1) / 2
	var uniformMeanAbsoluteDeviation float64
	for i := range probabilities {
		uniformMeanAbsoluteDeviation += math.Abs(float64(i) - center)
	}
	uniformMeanAbsoluteDeviation /= float64(len(probabilities))
	return max(0, 1-distance/uniformMeanAbsoluteDeviation)
}

func slicesMaxIndex(values []float64) int {
	winner := 0
	for i := 1; i < len(values); i++ {
		if values[i] > values[winner] {
			winner = i
		}
	}
	return winner
}

func roundFour(value float64) float64 {
	return math.Round(value*1e4) / 1e4
}
