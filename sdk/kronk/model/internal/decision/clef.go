package decision

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

const (
	clefMarker       = "<<clef:"
	clefSeparator    = "<<clef:sep>>"
	clefQuestionMark = "<<clef:question>>"
	clefOptionMark   = "<<clef:option>>"
)

type clefProtocol struct {
	runtime  *Runtime
	template systemOneTemplate
	encode   func(string) []llama.Token
}

func (p *clefProtocol) SupportsImages() bool {
	return true
}

func (p *clefProtocol) SupportsAudio() bool {
	return p.runtime.Protocol == "cloudflare-clef-omni"
}

func newClefProtocol(m *Runtime) (*clefProtocol, error) {
	tmpl, err := newSystemOneTemplate(m)
	if err != nil {
		return nil, fmt.Errorf("init-clef: %w", err)
	}
	if width := llama.ModelNEmbdOut(m.Model); width != 1 {
		return nil, fmt.Errorf("init-clef: invalid output embedding width %d", width)
	}
	return &clefProtocol{runtime: m, template: tmpl, encode: func(text string) []llama.Token {
		return llama.Tokenize(m.Vocab, text, false, true)
	}}, nil
}

func (p *clefProtocol) Decide(ctx context.Context, req DecisionRequest) (DecisionResponse, error) {
	req.Images = slices.Concat(req.Images, req.Files)
	// Sanitize only user values, before introducing the template's own markers.
	sanitize := func(value any) any {
		value = replaceDecisionTemplateText(value, clefMarker, "<<clef ")
		if len(req.Images) > 0 {
			value = replaceDecisionTemplateText(value, mtmd.DefaultMarker(), " ")
		}
		return value
	}
	state, err := decisionTemplateValue(req.State)
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("decision: serialize state: %w", err)
	}
	state = sanitize(state)

	questions := make([]D, len(req.Questions))
	optionsByQuestion := make([][]systemOneOption, len(req.Questions))
	totalOptions := 0
	for i, question := range req.Questions {
		if _, spoken := question.Instructions.(DecisionAudioInstructions); spoken {
			return DecisionResponse{}, fmt.Errorf("%w: Clef requires text or structured instructions; audio is supported only in state files", ErrDecisionRequest)
		}
		options := decisionRawSystemOneOptions(question, true)
		if question.Type == DecisionQuestionTypeChoice {
			sort.Slice(options, func(i, j int) bool { return options[i].name < options[j].name })
		}
		instructions, err := decisionTemplateValue(question.Instructions)
		if err != nil {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: %w", question.ID, err)
		}
		instructions = sanitize(instructions)
		optionsByQuestion[i] = make([]systemOneOption, len(options))
		for j := range options {
			description, err := decisionTemplateValue(options[j].description)
			if err != nil {
				return DecisionResponse{}, fmt.Errorf("decision: question %q: %w", question.ID, err)
			}
			optionsByQuestion[i][j] = systemOneOption{name: options[j].name}
			options[j].name = sanitize(options[j].name).(string)
			options[j].description = sanitize(description)
		}
		questions[i] = decisionTemplateQuestion(question, instructions, options)
		questions[i]["id"] = sanitize(question.ID)
		totalOptions += len(options)
	}
	if totalOptions > MaxJointScores {
		return DecisionResponse{}, fmt.Errorf("%w: clef needs %d option scores across all questions, limit is %d", ErrDecisionRequest, totalOptions, MaxJointScores)
	}

	images := make([]string, len(req.Images))
	for i := range images {
		images[i] = mtmd.DefaultMarker()
	}
	prompt, err := p.template.renderValues(D{
		"state":         state,
		"questions":     questions,
		"images":        images,
		"sep":           clefSeparator,
		"mark_question": clefQuestionMark,
		"mark_option":   clefOptionMark,
	})
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("decision: %w", err)
	}

	var tokens []llama.Token
	var spans []int32
	var spanTypes []llama.PoolSpanType
	var prefixRows []PrefixRow
	var position int
	pieces := strings.Split(prompt, clefSeparator)
	if len(req.Images) > 0 {
		var head strings.Builder
		for len(pieces) > 0 && !strings.Contains(head.String(), mtmd.DefaultMarker()) {
			head.WriteString(pieces[0])
			pieces = pieces[1:]
		}
		if strings.Count(head.String(), mtmd.DefaultMarker()) != len(req.Images) || strings.Contains(head.String(), clefMarker) {
			return DecisionResponse{}, fmt.Errorf("%w: systemone template must place all images before decision spans", ErrDecisionRequest)
		}
		prefixRows, position, err = p.runtime.PrepareMedia(ctx, head.String(), req.Images)
		if err != nil {
			return DecisionResponse{}, err
		}
	}
	questionIndex := 0
	optionCount := 0
	for _, piece := range pieces {
		if len(req.Images) > 0 && strings.Contains(piece, mtmd.DefaultMarker()) {
			return DecisionResponse{}, fmt.Errorf("%w: image marker outside the decision media prefix", ErrDecisionRequest)
		}
		typ := llama.PoolSpanTypeDefault
		switch {
		case strings.HasPrefix(piece, clefQuestionMark):
			piece = strings.TrimPrefix(piece, clefQuestionMark)
			if questionIndex >= len(req.Questions) {
				return DecisionResponse{}, fmt.Errorf("decision: unexpected layout of the decision prompt")
			}
			typ = clefQuestionSpanType(req.Questions[questionIndex].Type)
			questionIndex++
		case strings.HasPrefix(piece, clefOptionMark):
			piece = strings.TrimPrefix(piece, clefOptionMark)
			typ = llama.PoolSpanTypeDecisionOption
			optionCount++
		}

		pieceTokens := p.encode(piece)
		if typ != llama.PoolSpanTypeDefault && len(pieceTokens) == 0 {
			return DecisionResponse{}, fmt.Errorf("decision: instructions and options must not be empty")
		}
		var span int32
		if typ != llama.PoolSpanTypeDefault {
			spanTypes = append(spanTypes, typ)
			span = int32(len(spanTypes))
		}
		tokens = append(tokens, pieceTokens...)
		for range pieceTokens {
			spans = append(spans, span)
		}
	}
	if questionIndex != len(req.Questions) || optionCount != totalOptions {
		return DecisionResponse{}, fmt.Errorf("decision: unexpected layout of the decision prompt")
	}
	if len(tokens) == 0 {
		return DecisionResponse{}, fmt.Errorf("decision: tokenize prompt: no tokens")
	}
	if len(tokens) > p.runtime.ContextWindow {
		return DecisionResponse{}, fmt.Errorf("decision: %w: input needs %d tokens, limit is %d", ErrDecisionBudget, len(tokens), p.runtime.ContextWindow)
	}

	work := []Work{{Tokens: tokens, PrefixRows: prefixRows, Position: position, PoolSpans: spans, PoolSpanTypes: spanTypes, JointScores: totalOptions}}
	readouts, err := p.runtime.Run(ctx, work)
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("decision: clef readout: %w", err)
	}
	if len(readouts) != 1 || len(readouts[0]) != 1 || len(readouts[0][0]) != totalOptions {
		return DecisionResponse{}, fmt.Errorf("decision: clef returned an unexpected score layout")
	}

	answers := make(map[string]DecisionAnswer, len(req.Questions))
	offset := 0
	for i, question := range req.Questions {
		n := len(optionsByQuestion[i])
		temperature, err := decisionTemperature(p.runtime, question)
		if err != nil {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: %w", question.ID, err)
		}
		probabilities, err := decisionSoftmax(readouts[0][0][offset:offset+n], temperature)
		if err != nil {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: %w", question.ID, err)
		}
		answers[question.ID] = answerSystemOneQuestion(question, optionsByQuestion[i], probabilities)
		offset += n
	}

	return DecisionResponse{
		Model:   p.runtime.ModelID,
		Answers: answers,
		Usage:   DecisionUsage{InputTokens: work[0].rowCount()},
	}, nil
}

func clefQuestionSpanType(questionType DecisionQuestionType) llama.PoolSpanType {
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

func replaceDecisionTemplateText(value any, old, replacement string) any {
	switch value := value.(type) {
	case string:
		return strings.ReplaceAll(value, old, replacement)
	case []any:
		for i := range value {
			value[i] = replaceDecisionTemplateText(value[i], old, replacement)
		}
	case map[string]any:
		for key := range value {
			value[key] = replaceDecisionTemplateText(value[key], old, replacement)
		}
	}
	return value
}
