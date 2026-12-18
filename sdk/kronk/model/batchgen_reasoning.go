package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Resolve once for the loaded model. A tokenizer can spell arbitrary text,
// so a text-only closer also needs evidence in the template.
func (m *Model) resolveReasoningClosers(state StateMachine) map[string][]llama.Token {
	ender, ok := state.(parsers.ReasoningEnder)
	if !ok {
		return nil
	}

	closers := make(map[string][]llama.Token)
	var buf [128]byte
	defer state.Reset()
	for _, prefix := range ender.ReasoningPrefixes() {
		state.Reset()
		primeReasoningPrefix(state, prefix)
		marker := ender.ReasoningEndMarker()
		if marker == "" {
			continue
		}
		tokens := llama.Tokenize(m.vocab, marker, false, true)
		var text strings.Builder
		var special bool
		for _, token := range tokens {
			if token < 0 || llama.VocabIsEOG(m.vocab, token) || isSuppressedToken(m.suppressTokens, token) {
				return nil
			}
			piece, err := tokenPiece(m.vocab, token, buf[:])
			if err != nil {
				return nil
			}
			text.Write(piece)
			control := llama.VocabGetAttr(m.vocab, token)&(llama.TokenAttrControl|llama.TokenAttrUserDef) != 0
			if _, eog := classifyPiece(state, string(piece), control); eog {
				return nil
			}
			special = special || control
		}
		if text.String() != marker || ender.ReasoningEndMarker() != "" {
			continue
		}
		if special || strings.Contains(m.template.Script, marker) {
			closers[marker] = tokens
		}
	}
	return closers
}

// The parser can consume a structural marker without emitting a channel
// change. Budget decisions follow that state, not the last streamed delta.
type reasoningBudget struct {
	ender     parsers.ReasoningEnder
	lookahead StateMachine
	closers   map[string][]llama.Token
	remaining int
	marker    string
	charged   bool
	matched   int
	forced    []llama.Token
}

func (s *slot) startReasoningBudget(parser Parser, closers map[string][]llama.Token) error {
	b := &reasoningBudget{remaining: s.job.params.MaxReasoningTokens, closers: closers}
	state := s.stateMachine
	if s.stopGate != nil {
		// A stop prefix delays the output parser. Observe the committed
		// pieces immediately so a buffered natural close is never repeated.
		state = parser.NewStateMachine()
		if aware, ok := state.(ToolAwareStateMachine); ok {
			tools, _ := s.job.d["tools"].([]D)
			aware.SetTools(tools)
		}
		if s.reasonFlag > 0 {
			s.primeReasoningState(parser, state)
		}
		b.lookahead = state
	}
	ender, ok := state.(parsers.ReasoningEnder)
	if !ok {
		return fmt.Errorf("%w: parser does not support max_reasoning_tokens", ErrInvalidRequest)
	}
	b.ender = ender
	b.marker = ender.ReasoningEndMarker()
	s.reasoning = b
	return nil
}

// Advance only on committed output, including accepted drafts and bonus
// tokens. The allowance is shared by every reasoning block in this response.
func (b *reasoningBudget) advance(token llama.Token, complete bool) error {
	marker := b.ender.ReasoningEndMarker()
	b.charged = marker != "" && marker == b.marker && len(b.forced) == 0
	if len(b.forced) > 0 {
		b.forced = b.forced[1:]
		if len(b.forced) == 0 && marker != "" {
			return errors.New("reasoning: forced marker did not close the reasoning block")
		}
	}
	if marker != b.marker {
		b.marker = marker
		b.matched = 0
	} else if b.charged && b.remaining > 0 {
		b.remaining--
	}
	if marker == "" || len(b.forced) > 0 {
		return nil
	}
	tokens := b.closers[marker]
	if len(tokens) == 0 {
		return fmt.Errorf("%w: unsupported reasoning closer %q", ErrInvalidRequest, marker)
	}
	// If exhaustion falls inside a natural multi-token closer, finish
	// the existing prefix rather than starting a second marker.
	if token == tokens[b.matched] {
		b.matched++
		if b.matched == len(tokens) {
			b.matched = 0
		}
	} else {
		b.matched = 0
	}
	if b.remaining == 0 && complete {
		b.forced = tokens[b.matched:]
	}
	return nil
}

func (s *slot) forcingReasoningEnd() bool {
	return s.reasoning != nil && len(s.reasoning.forced) > 0
}

// When a budget is active, token accounting follows the same structural
// transitions as enforcement. Closing tokens count only toward total output.
func (s *slot) reasoningToken() bool {
	if s.reasoning != nil {
		return s.reasoning.charged
	}
	return s.reasonFlag > 0
}
