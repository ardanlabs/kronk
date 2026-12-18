package model

import (
	"errors"
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/kimi"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/qwen"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestReasoningBudget(t *testing.T) {
	for _, tc := range []struct {
		name  string
		stops []string
	}{
		{"immediate", nil},
		{"buffered natural close", []string{"</think>END"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := builtinParser{parser: qwen.Parser{}}
			var s slot
			s.stateMachine = p.NewStateMachine()
			s.stopGate = newStopGate(tc.stops)
			s.job = &chatJob{params: Params{MaxReasoningTokens: 2}, prompt: renderedPrompt{text: "assistant\n<think>\n"}}
			s.primeReasoning(&p)
			if err := s.startReasoningBudget(&p, map[string][]llama.Token{"</think>": {7}}); err != nil {
				t.Fatal(err)
			}
			state := s.stateMachine
			if s.stopGate != nil {
				state = s.reasoning.lookahead
			}
			for _, step := range []struct {
				piece          string
				charged, force bool
			}{
				{"one", true, false},
				{"</think>", false, false},
				{"answer", false, false},
				{"<think>", false, false},
				{"two", true, true},
				{"</think>", false, false},
				{"<think>", false, true},
			} {
				var token llama.Token
				if step.piece == "</think>" {
					token = 7
				}
				classifyPiece(state, step.piece, token == 7 || step.piece == "<think>")
				if err := s.reasoning.advance(token, true); err != nil {
					t.Fatal(err)
				}
				if s.reasoningToken() != step.charged || s.forcingReasoningEnd() != step.force {
					t.Fatalf("after %q: got charged=%t force=%t, want %t %t", step.piece, s.reasoningToken(), s.forcingReasoningEnd(), step.charged, step.force)
				}
			}
			s.reset()
			if s.reasoning != nil {
				t.Error("slot retained budget after reset")
			}
		})
	}
}

func TestReasoningBudgetSplitMarker(t *testing.T) {
	p := builtinParser{parser: kimi.Parser{}}
	var s slot
	s.stateMachine = p.NewStateMachine()
	s.job = &chatJob{params: Params{MaxReasoningTokens: 1}}
	if err := s.startReasoningBudget(&p, map[string][]llama.Token{"<|close|>think<|sep|>": {1, 2, 3}}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		piece string
		token llama.Token
		want  []llama.Token
	}{
		{"<|open|>think<|sep|>", 0, nil},
		{"<|close|>", 1, []llama.Token{2, 3}},
		{"think", 2, []llama.Token{3}},
		{"<|sep|>", 3, nil},
	} {
		s.stateMachine.Classify(step.piece)
		if err := s.reasoning.advance(step.token, true); err != nil {
			t.Fatal(err)
		}
		if got := s.reasoning.forced; !slices.Equal(got, step.want) {
			t.Fatalf("after %q: got %v, want %v", step.piece, got, step.want)
		}
	}
}

func TestReasoningBudgetUTF8(t *testing.T) {
	p := builtinParser{parser: qwen.Parser{}}
	var s slot
	s.stateMachine = p.NewStateMachine()
	s.stateMachine.Classify("<think>")
	s.job = &chatJob{params: Params{MaxReasoningTokens: 1}}
	if err := s.startReasoningBudget(&p, map[string][]llama.Token{"</think>": {7}}); err != nil {
		t.Fatal(err)
	}
	if err := s.reasoning.advance(1, false); err != nil || s.forcingReasoningEnd() {
		t.Fatalf("incomplete character: forced=%t err=%v", s.forcingReasoningEnd(), err)
	}
	s.stateMachine.Classify("é")
	if err := s.reasoning.advance(2, true); err != nil || !s.forcingReasoningEnd() {
		t.Fatalf("complete character: forced=%t err=%v", s.forcingReasoningEnd(), err)
	}
	if err := s.startReasoningBudget(&p, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.reasoning.advance(1, true); !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("missing closer: got %v, want ErrInvalidRequest", err)
	}
}
