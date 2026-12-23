package nemochonk

import (
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/mistral"
)

func TestSiblingFraming(t *testing.T) {
	for _, p := range []parsers.Parser{Parser{}, mistral.Parser{}} {
		for _, valid := range []bool{false, true} {
			pieces := []string{"[TOOL_CALLS]", "first"}
			if valid {
				pieces = append(pieces, "[ARGS]", `{"text":"[TOOL_CALLS]"}`)
			}
			pieces = append(pieces, "[TOOL_CALLS]", "second", "[ARGS]", "{}")
			input := strings.Join(pieces, "")
			check := func(sm parsers.StateMachine) {
				t.Helper()
				flush := sm.(parsers.StateMachineFlusher)
				got := flush.Flush()
				if got.Channel != parsers.ChannelTool || got.Content != input || flush.Flush() != (parsers.Result{}) {
					t.Fatalf("%s: got %+v, want one buffered tool result", p.Name(), got)
				}
				calls := p.ToolCall(t.Context(), nil, got.Content)
				if valid {
					if len(calls) != 2 || calls[0].Function.Name != "first" || calls[0].Function.Arguments["text"] != "[TOOL_CALLS]" || calls[1].Function.Name != "second" {
						t.Fatalf("%s: got %+v, want first and second", p.Name(), calls)
					}
					return
				}
				if len(calls) != 1 || calls[0].Status != 2 || calls[0].Raw != input || calls[0].Function.Name != "" {
					t.Fatalf("%s: got %+v, want atomic failure", p.Name(), calls)
				}
			}

			for split := range len(input) + 1 {
				sm := p.NewStateMachine()
				sm.Classify(input[:split])
				sm.Classify(input[split:])
				check(sm)
			}

			sm := p.NewStateMachine()
			sm.(parsers.TokenVocabularyStateMachine).SetTokenVocabulary(func(string) bool { return true })
			for _, piece := range pieces {
				sm.(parsers.TokenStateMachine).ClassifyToken(piece, piece == "[TOOL_CALLS]" || piece == "[ARGS]")
			}
			check(sm)
		}
	}
}

func TestStreamingReasoningAndToolCall(t *testing.T) {
	p := Parser{}
	sm := p.NewStateMachine()
	var reasoning string
	for _, chunk := range []string{"[TH", "INK]", "Check weather", "[/TH", "INK]", "[TOOL_", "CALLS]get_weather[AR", `GS]{"city":"Paris"}`} {
		got, eog := sm.Classify(chunk)
		if eog || (got.Channel != parsers.ChannelNone && got.Channel != parsers.ChannelReasoning) {
			t.Fatalf("Classify(%q): got %+v, eog %t, want only reasoning before flush", chunk, got, eog)
		}
		if got.Channel == parsers.ChannelReasoning {
			reasoning += got.Content
		}
	}
	if reasoning != "Check weather" {
		t.Errorf("reasoning: got %q, want Check weather", reasoning)
	}

	result := sm.(parsers.StateMachineFlusher).Flush()
	if result.Channel != parsers.ChannelTool {
		t.Fatalf("Flush: got %+v, want tool call", result)
	}
	calls := p.ToolCall(t.Context(), applog.DiscardLogger, result.Content)
	if len(calls) != 1 || calls[0].Function.Name != "get_weather" || calls[0].Function.Arguments["city"] != "Paris" {
		t.Fatalf("ToolCall: got %+v, want get_weather for Paris", calls)
	}

	sm.Reset()
	if got, _ := sm.Classify("Hello"); got.Channel != parsers.ChannelAnswer || got.Content != "Hello" {
		t.Errorf("after reset: got %+v, want answer Hello", got)
	}
}
