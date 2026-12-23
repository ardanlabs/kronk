package parsers_test

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/beam"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/gemma"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/glm"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/gpt"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/inkling"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/kimi"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/lfm"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/mistral"
)

func BenchmarkPlainPiece(b *testing.B) {
	for _, tc := range []struct {
		p      parsers.Parser
		prefix string
	}{
		{beam.Parser{}, "<|channel|>final<|message|>"},
		{gpt.Parser{}, "<|channel|>final<|message|>"},
		{inkling.Parser{}, "<|content_text|>"},
		{gemma.Parser{}, ""},
		{glm.Parser{}, ""},
		{kimi.Parser{}, ""},
		{lfm.Parser{}, ""},
		{mistral.Parser{}, ""},
	} {
		b.Run(tc.p.Name(), func(b *testing.B) {
			sm := tc.p.NewStateMachine()
			sm.Reset()
			if tc.prefix != "" {
				sm.Classify(tc.prefix)
			}
			classify := sm.Classify
			if token, ok := sm.(parsers.TokenStateMachine); ok {
				classify = func(piece string) (parsers.Result, bool) { return token.ClassifyToken(piece, false) }
			}
			for b.Loop() {
				r, _ := classify("word")
				if r.Content != "word" {
					b.Fatalf("unexpected result: %+v", r)
				}
			}
		})
	}
}
