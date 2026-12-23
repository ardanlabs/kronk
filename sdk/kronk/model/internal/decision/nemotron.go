package decision

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

type nemotronProtocol struct {
	finalTokenRunner
	labels          []string
	candidates      []llama.Token
	mask, separator llama.Token
	limit           int
	control         map[llama.Token]string
	state, question nemotronPart
}

type nemotronPart struct {
	before, after []llama.Token
}

func newNemotronProtocol(m *Runtime) (Protocol, error) {
	runner, err := newFinalTokenRunner(m)
	if err != nil {
		return nil, err
	}
	contract := modelprofile.DecisionContractFor(m.Protocol)
	tokens, labels, err := readDecisionLabels(contract.MaxChoiceOptions, func(i uint32) (string, error) {
		return llama.ModelDecisionLabel(m.Model, i)
	}, func(text string) []llama.Token { return runner.encode(text, false) })
	if err != nil {
		return nil, fmt.Errorf("init-nemotron: %w", err)
	}
	mask := llama.VocabMASK(m.Vocab)
	if mask == llama.TokenNull || len(labels) < 2 {
		return nil, fmt.Errorf("init-nemotron: expected a mask token and at least two decision labels")
	}
	p := nemotronProtocol{
		finalTokenRunner: runner, labels: labels, candidates: tokens,
		mask: mask, separator: llama.TokenNull, control: make(map[llama.Token]string),
		limit: min(m.ContextWindow, int(llama.ModelNCtxTrain(m.Model))),
	}
	// Only the template can introduce control tokens. Re-encode their literal
	// spellings in user content without merging across either token boundary.
	vocabSize := llama.VocabNTokens(m.Vocab)
	for id := range vocabSize {
		token := llama.Token(id)
		if llama.VocabGetAttr(m.Vocab, token)&(llama.TokenAttrControl|llama.TokenAttrUnknown) != 0 {
			p.control[token] = llama.VocabGetText(m.Vocab, token)
		}
	}
	id, separated, err := m.Calibration.StateEndToken()
	if err != nil {
		return nil, fmt.Errorf("init-nemotron: %w", err)
	}
	part := "full"
	if separated {
		if id >= vocabSize || llama.Token(id) == mask {
			return nil, fmt.Errorf("init-nemotron: invalid state-end token %d", id)
		}
		p.separator = llama.Token(id)
		p.state, err = p.templatePart("state")
		if err != nil {
			return nil, err
		}
		part = "question"
	}
	p.question, err = p.templatePart(part)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// The systemone template wraps one decision_content field. Split it before
// inserting user input, so even a literal placeholder cannot change the layout.
func (p *nemotronProtocol) templatePart(name string) (nemotronPart, error) {
	const placeholder = "\U000f0000decision_content\U000f0001"
	text, err := p.template.renderValues(D{"decision_part": name, "decision_content": placeholder})
	if err != nil {
		return nemotronPart{}, fmt.Errorf("init-nemotron: render %s: %w", name, err)
	}
	before, after, ok := strings.Cut(text, placeholder)
	if !ok || strings.Contains(after, placeholder) {
		return nemotronPart{}, fmt.Errorf("init-nemotron: expected one decision_content field in %s", name)
	}
	return nemotronPart{before: p.encode(before, true), after: p.encode(after, true)}, nil
}

func (p *nemotronProtocol) partTokens(part nemotronPart, content string) []llama.Token {
	content = strings.ReplaceAll(content, "\U000f0000", "")
	content = strings.ReplaceAll(content, "\U000f0001", "")
	input := p.encode(content, true)
	tokens := make([]llama.Token, 0, len(part.before)+len(input)+len(part.after))
	tokens = append(tokens, part.before...)
	for _, token := range input {
		if text, ok := p.control[token]; ok {
			tokens = append(tokens, p.encode(text, false)...)
			continue
		}
		tokens = append(tokens, token)
	}
	return append(tokens, part.after...)
}

func (p *nemotronProtocol) Decide(ctx context.Context, req DecisionRequest) (DecisionResponse, error) {
	state, err := decisionJSON(req.State)
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("%w: serialize state: %w", ErrDecisionRequest, err)
	}
	// The state ends inside the outer JSON object, immediately before the comma.
	state = `{"state": ` + state
	var prefix []llama.Token
	if p.separator != llama.TokenNull {
		prefix = append(p.partTokens(p.state, state), p.separator)
		state = ""
	}
	questions := make([]finalTokenQuestion, len(req.Questions))
	work := make([]Work, len(req.Questions))
	for i, q := range req.Questions {
		if err := ctx.Err(); err != nil {
			return DecisionResponse{}, err
		}
		questions[i], work[i], err = p.prepare(q, state, prefix)
		if err != nil {
			return DecisionResponse{}, fmt.Errorf("decision: question %q: %w", q.ID, err)
		}
	}
	return p.runWork(ctx, req, questions, work, answerSystemOneQuestion)
}

func (p *nemotronProtocol) prepare(q DecisionQuestion, state string, prefix []llama.Token) (finalTokenQuestion, Work, error) {
	n := decisionOptionCount(q)
	if n > len(p.labels) {
		return finalTokenQuestion{}, Work{}, fmt.Errorf("%w: need %d labels, model provides %d", ErrDecisionRequest, n, len(p.labels))
	}
	options := nemotronOptions(q)
	type option struct {
		Code    string `json:"code"`
		Label   string `json:"label"`
		Meaning any    `json:"meaning"`
	}
	values := make([]option, n)
	question := finalTokenQuestion{options: make([]systemOneOption, n), groups: make([][]llama.Token, n)}
	for i, opt := range options {
		values[i] = option{p.labels[i], opt.Name, opt.Description}
		question.options[i].name = opt.Name
		question.groups[i] = p.candidates[i : i+1]
	}
	suffix, err := decisionJSON(DecisionState(DecisionStateData("question", q.Instructions), DecisionStateData("options", values)))
	if err != nil {
		return finalTokenQuestion{}, Work{}, fmt.Errorf("%w: serialize question: %w", ErrDecisionRequest, err)
	}
	tokens := p.partTokens(p.question, state+", "+suffix[1:])
	if p.separator != llama.TokenNull {
		tokens = slices.Concat(prefix, tokens)
		if len(tokenPositions(tokens, p.separator)) != 1 {
			return finalTokenQuestion{}, Work{}, fmt.Errorf("decision: expected one state-end token")
		}
	}
	if len(tokens) == 0 || tokens[len(tokens)-1] != p.mask || slices.Contains(tokens[:len(tokens)-1], p.mask) {
		return finalTokenQuestion{}, Work{}, fmt.Errorf("decision: expected one trailing mask token")
	}
	if len(tokens) > p.limit {
		return finalTokenQuestion{}, Work{}, fmt.Errorf("%w: input needs %d tokens, limit is %d", ErrDecisionBudget, len(tokens), p.limit)
	}
	work := Work{Tokens: tokens, Readouts: []Readout{{Position: len(tokens) - 1, Candidates: p.candidates[:n]}}}
	return question, work, nil
}

func nemotronOptions(q DecisionQuestion) []DecisionOption {
	switch q.Type {
	case DecisionQuestionTypeScore:
		options := make([]DecisionOption, len(q.Levels))
		for i, level := range q.Levels {
			options[i] = DecisionQuestionOpt(strconv.Itoa(i), level)
		}
		return options
	case DecisionQuestionTypeNoul:
		criteria := DecisionNoulCriteria{False: "No, the condition does not hold.", True: "Yes, the condition holds."}
		if q.NoulCriteria != nil {
			if q.NoulCriteria.False != nil {
				criteria.False = q.NoulCriteria.False
			}
			if q.NoulCriteria.True != nil {
				criteria.True = q.NoulCriteria.True
			}
		}
		return []DecisionOption{DecisionQuestionOpt("false", criteria.False), DecisionQuestionOpt("true", criteria.True)}
	default:
		return q.Options
	}
}
