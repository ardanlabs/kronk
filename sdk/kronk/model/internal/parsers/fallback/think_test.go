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
