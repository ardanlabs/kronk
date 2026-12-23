package decision

import (
	"github.com/hybridgroup/yzma/pkg/llama"
)

const (
	spanMarker       = "<<clef:"
	spanSeparator    = "<<clef:sep>>"
	spanQuestionMark = "<<clef:question>>"
	spanOptionMark   = "<<clef:option>>"
)

func questionSpanType(questionType DecisionQuestionType) llama.PoolSpanType {
	switch questionType {
	case DecisionQuestionTypeNoul:
		return llama.PoolSpanTypeDecisionQuestionNoul
	case DecisionQuestionTypeChoice:
		return llama.PoolSpanTypeDecisionQuestionChoice
	case DecisionQuestionTypeScore:
		return llama.PoolSpanTypeDecisionQuestionScore
	default:
		panic("validated decision question has unknown type")
	}
}

func tokenPositions(tokens []llama.Token, target llama.Token) []int {
	var positions []int
	for i, token := range tokens {
		if token == target {
			positions = append(positions, i)
		}
	}
	return positions
}

func questionTypeColumn(questionType DecisionQuestionType) int32 {
	switch questionType {
	case DecisionQuestionTypeChoice:
		return 0
	case DecisionQuestionTypeScore:
		return 1
	case DecisionQuestionTypeNoul:
		return 2
	default:
		panic("validated decision question has unknown type")
	}
}
