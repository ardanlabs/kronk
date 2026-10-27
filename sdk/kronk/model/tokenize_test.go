package model

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestTokenizeCanceledBeforeNativeCall(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var m Model
	if _, err := m.Tokenize(ctx, D{"input": "hello"}); !errors.Is(err, context.Canceled) {
		t.Errorf("Tokenize: got %v, want context.Canceled", err)
	}
}

func TestTokenizeIDsValidation(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, cancelDeadline := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancelDeadline()

	tests := []struct {
		name  string
		ctx   context.Context
		input string
		want  error
	}{
		{name: "empty", ctx: t.Context(), want: ErrInvalidRequest},
		{name: "canceled", ctx: canceled, input: "<bos>formatted text", want: context.Canceled},
		{name: "expired", ctx: expired, input: "text", want: context.DeadlineExceeded},
	}

	// A zero model ensures these public checks do not access native vocabulary.
	m := Model{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.TokenizeIDs(tt.ctx, tt.input)
			if !errors.Is(err, tt.want) {
				t.Errorf("TokenizeIDs: got error %v, want %v", err, tt.want)
			}
			if got != nil {
				t.Errorf("TokenizeIDs: got %v, want nil", got)
			}
		})
	}
}

func TestTokenizeInputValidation(t *testing.T) {
	tests := []struct {
		name  string
		input D
	}{
		{name: "missing", input: D{}},
		{name: "empty", input: D{"input": ""}},
		{name: "wrong type", input: D{"input": 42}},
		{name: "template string", input: D{"input": "hello", "apply_template": "true"}},
		{name: "template number", input: D{"input": "hello", "apply_template": 1}},
		{name: "template null", input: D{"input": "hello", "apply_template": nil}},
		{name: "prefix string", input: D{"input": "hello", "apply_template": true, "add_generation_prompt": "false"}},
		{name: "prefix number", input: D{"input": "hello", "apply_template": true, "add_generation_prompt": 0}},
		{name: "prefix null", input: D{"input": "hello", "apply_template": true, "add_generation_prompt": nil}},
	}

	m := Model{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := m.Tokenize(t.Context(), tt.input); !errors.Is(err, ErrInvalidRequest) {
				t.Errorf("Tokenize: got %v, want ErrInvalidRequest", err)
			}
		})
	}
}

func TestTokenizeTemplateDefaults(t *testing.T) {
	m := Model{
		log:   noopLog,
		vocab: grammarTestVocab(t),
		cfg: Config{
			ChatTemplateKwargs: D{"header": true, "add_generation_prompt": false},
			DefaultParams:      Params{Thinking: ThinkingEnabled, ReasoningEffort: ReasoningEffortHigh},
		},
		template: Template{Script: `{% if header %}System header. {% endif %}{% if enable_thinking %}Think carefully. {% endif %}Effort: {{ reasoning_effort }}. User: {{ messages[0].content }}{% if add_generation_prompt %} Assistant: {% endif %}`},
	}

	count := func(text string) int { return len(llama.Tokenize(m.vocab, text, m.addBOSToken, true)) }
	const prompt = "System header. Think carefully. Effort: high. User: hello"
	raw, plain, prefix := count("hello"), count(prompt), count(prompt+" Assistant: ")
	if !(raw < plain && plain < prefix) {
		t.Fatalf("expected distinct increasing reference counts, got %d, %d, %d", raw, plain, prefix)
	}

	for _, tt := range []struct {
		name string
		d    D
		want int
	}{
		{"raw", D{"input": "hello"}, raw},
		{"inactive prefix", D{"input": "hello", "apply_template": false, "add_generation_prompt": "false"}, raw},
		{"configured prefix", D{"input": "hello", "apply_template": true}, plain},
		{"prefix on", D{"input": "hello", "apply_template": true, "add_generation_prompt": true}, prefix},
		{"prefix off", D{"input": "hello", "apply_template": true, "add_generation_prompt": false}, plain},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := maps.Clone(tt.d)
			got, err := m.Tokenize(t.Context(), tt.d)
			if err != nil {
				t.Fatal(err)
			}
			if got.Tokens != tt.want {
				t.Errorf("tokens: got %d, want %d", got.Tokens, tt.want)
			}
			if !maps.Equal(tt.d, before) {
				t.Errorf("request mutated: got %v, want %v", tt.d, before)
			}
		})
	}

	delete(m.cfg.ChatTemplateKwargs, "add_generation_prompt")
	got, err := m.Tokenize(t.Context(), D{"input": "hello", "apply_template": true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Tokens != prefix {
		t.Errorf("default prefix: got %d tokens, want %d", got.Tokens, prefix)
	}
}
