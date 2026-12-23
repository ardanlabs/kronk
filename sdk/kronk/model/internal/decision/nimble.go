package decision

import (
	"context"
	"fmt"

	"github.com/ardanlabs/jinja"
	"github.com/hybridgroup/yzma/pkg/llama"
)

type nimbleProtocol struct {
	runtime      *Runtime
	template     systemOneTemplate
	encode       func(string) []llama.Token
	labelTokens  []llama.Token
	labelStrings []string
}

func newNimbleProtocol(m *Runtime) (*nimbleProtocol, error) {
	tmpl, err := newSystemOneTemplate(m)
	if err != nil {
		return nil, fmt.Errorf("init-nimble: %w", err)
	}
	labelTokens, labelStrings, err := m.decisionLabelTokens()
	if err != nil {
		return nil, fmt.Errorf("init-nimble: %w", err)
	}
	if len(labelTokens) < 2 {
		return nil, fmt.Errorf("init-nimble: tokenizer provides %d single-token labels, need at least 2", len(labelTokens))
	}
	return &nimbleProtocol{
		runtime: m, template: tmpl, labelTokens: labelTokens, labelStrings: labelStrings,
		encode: func(text string) []llama.Token { return llama.Tokenize(m.Vocab, text, false, true) },
	}, nil
}

func (p *nimbleProtocol) Decide(ctx context.Context, req DecisionRequest) (DecisionResponse, error) {
	state, err := decisionJinjaValue(req.State)
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("decision: serialize state: %w", err)
	}

	questions := make([]jinja.Value, len(req.Questions))
	optionsByQuestion := make([][]systemOneOption, len(req.Questions))
	for i, question := range req.Questions {
		if err := ctx.Err(); err != nil {
			return DecisionResponse{}, err
		}
		options := decisionRawSystemOneOptions(question, false)
		if len(options) > len(p.labelTokens) {
			return DecisionResponse{}, fmt.Errorf("%w: question %q has %d options, nimble supports at most %d", ErrDecisionRequest, question.ID, len(options), len(p.labelTokens))
		}
		for j := range options {
			options[j].label = p.labelStrings[j]
		}
		questions[i], err = decisionJinjaValue(decisionTemplateQuestion(question, question.Instructions, options))
		if err != nil {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: %w", question.ID, err)
		}
		optionsByQuestion[i] = make([]systemOneOption, len(options))
		for j, option := range options {
			optionsByQuestion[i][j] = systemOneOption{name: option.name, label: option.label}
		}
	}

	work := make([]Work, len(req.Questions))
	all := jinja.NewList(questions)
	for i, question := range req.Questions {
		if err := ctx.Err(); err != nil {
			return DecisionResponse{}, err
		}
		instructions, _ := questions[i].AsDict().Get("instructions")
		options, _ := questions[i].AsDict().Get("options")
		prompt, err := p.template.renderValues(D{
			"id":           question.ID,
			"type":         question.Type.String(),
			"instructions": instructions,
			"state":        state,
			"options":      options,
			"questions":    all,
			"images":       []string{},
		})
		if err != nil {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: %w", question.ID, err)
		}
		tokens := p.encode(prompt)
		if len(tokens) == 0 {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: tokenize prompt: no tokens", question.ID)
		}
		if len(tokens) > p.runtime.ContextWindow {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: %w: input needs %d tokens, limit is %d", question.ID, ErrDecisionBudget, len(tokens), p.runtime.ContextWindow)
		}
		work[i] = Work{
			Tokens:    tokens,
			PrefixLen: len(tokens) - 1,
			Readouts: []Readout{{
				Position:   len(tokens) - 1,
				Candidates: append([]llama.Token(nil), p.labelTokens[:len(optionsByQuestion[i])]...),
			}},
		}
	}

	readouts, err := p.runtime.Run(ctx, work)
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("decision: nimble readout: %w", err)
	}

	answers := make(map[string]DecisionAnswer, len(req.Questions))
	for i, question := range req.Questions {
		temperature, err := decisionTemperature(p.runtime, question)
		if err != nil {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: %w", question.ID, err)
		}
		probabilities, err := decisionSoftmax(readouts[i][0], temperature)
		if err != nil {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: %w", question.ID, err)
		}
		answers[question.ID] = answerSystemOneQuestion(question, optionsByQuestion[i], probabilities)
	}

	return DecisionResponse{
		Model:   p.runtime.ModelID,
		Answers: answers,
		Usage:   DecisionUsage{InputTokens: decisionInputTokens(work)},
	}, nil
}
