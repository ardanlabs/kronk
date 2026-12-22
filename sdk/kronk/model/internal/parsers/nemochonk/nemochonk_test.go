package nemochonk

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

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
