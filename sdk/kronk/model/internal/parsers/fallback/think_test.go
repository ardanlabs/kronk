package fallback_test

import (
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/deepseek"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/fallback"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/glm"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/lfm"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/llama"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/nemotron"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/qwen"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/toolcall"
)

func TestThinkTokenBoundaries(t *testing.T) {
	for _, p := range []parsers.Parser{fallback.Parser{}, llama.Parser{}, deepseek.Parser{}} {
		t.Run(p.Name(), func(t *testing.T) {
			sm := p.NewStateMachine()
			flush := sm.(parsers.StateMachineFlusher).Flush
			classify := sm.(parsers.TokenStateMachine).ClassifyToken

			for _, tc := range []struct {
				name, text, reasoning, answer string
				dedicated, native             bool
			}{
				{"text", "<think>plan</think>answer", "plan", "answer", false, false},
				{"partial open", "<thi", "", "<thi", false, false},
				{"partial close", "<think>plan</thi", "plan</thi", "", false, false},
				{"literal open", "<think>plan</think>", "", "<think>plan</think>", true, false},
				{"literal close", "</think>", "</think>", "answer", true, true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					sm.(parsers.TokenVocabularyStateMachine).SetTokenVocabulary(func(string) bool { return tc.dedicated })
					for split := range len(tc.text) + 1 {
						sm.Reset()
						got := map[parsers.Channel]string{}
						feed := func(piece string, special bool) {
							r, _ := classify(piece, special)
							got[r.Channel] += r.Content
						}
						if tc.native {
							feed("<think>", true)
						}
						feed(tc.text[:split], false)
						feed(tc.text[split:], false)
						if tc.native {
							feed("</think>", true)
							feed("answer", false)
						}
						for r := flush(); r != (parsers.Result{}); r = flush() {
							got[r.Channel] += r.Content
						}
						if got[parsers.ChannelReasoning] != tc.reasoning || got[parsers.ChannelAnswer] != tc.answer {
							t.Fatalf("split %d: got %q, want reasoning %q answer %q", split, got, tc.reasoning, tc.answer)
						}
					}
				})
			}
		})
	}
}

// TestThinkConvention checks the fallback convention across parsers that
// share its reasoning tags but may transition directly into native tools.
func TestThinkConvention(t *testing.T) {
	for _, tc := range []struct {
		parser parsers.Parser
		tool   []string
	}{
		{fallback.Parser{}, nil},
		{llama.Parser{}, nil},
		{deepseek.Parser{}, []string{"<｜DSML｜", "tool_calls>", "</｜DSML｜tool_calls>", "trailing"}},
		{glm.Parser{}, []string{"<tool_", "call>", "</tool_call>"}},
		{lfm.Parser{}, []string{"<|tool_call_start|>", "<|tool_call_end|>"}},
		{nemotron.Parser{}, []string{"<tool_call>"}},
		{qwen.Parser{}, []string{"<tool_call>"}},
		{toolcall.Parser{}, []string{"<tool_call>"}},
	} {
		t.Run(tc.parser.Name(), func(t *testing.T) {
			sm := tc.parser.NewStateMachine()
			ender := sm.(parsers.ReasoningEnder)
			if got := ender.ReasoningPrefixes(); !slices.Equal(got, []string{"<think>"}) {
				t.Errorf("prefixes: got %q, want [<think>]", got)
			}
			check := func(want string) {
				t.Helper()
				if got := ender.ReasoningEndMarker(); got != want {
					t.Errorf("closer: got %q, want %q", got, want)
				}
			}
			check("")
			sm.Classify("<think>")
			check("</think>")
			sm.Classify("</think>")
			check("")
			sm.Reset()
			sm.Classify("<think>")
			check("</think>")
			sm.Reset()
			check("")
			sm.Classify("<think>")
			for _, piece := range tc.tool {
				sm.Classify(piece)
				check("")
			}
		})
	}
}
