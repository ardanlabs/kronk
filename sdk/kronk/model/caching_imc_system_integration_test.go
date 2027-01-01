package model_test

import (
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

func TestIMCSlotOnly(t *testing.T) {
	bench := newIMCBenchmark(t, false, model.WithIMCRAMCopy(false))
	req := model.D{"max_tokens": 1, "temperature": 0.0, "enable_thinking": false}
	req["messages"] = model.Messages(model.TextMessage(model.RoleSystem, "Answer each question in one word."),
		model.TextMessage(model.RoleUser, "Name a fruit."))
	first := bench.chat(t, req)
	repeat := bench.chat(t, req)
	if repeat.PromptTokensDetails.CachedTokens == 0 || repeat.PromptTokens != first.PromptTokens {
		t.Fatalf("expected live prefix reuse with the full prompt counted, got %+v", repeat)
	}
	if len(bench.krn.IMCSessions()) != 0 || len(bench.krn.IMCSystemCaches()) != 0 {
		t.Fatal("slot-only IMC created portable cache entries")
	}

	bench.chat(t, model.D{"messages": model.Messages(model.TextMessage(model.RoleUser, "Hello")), "max_tokens": 1, "imc_ignore": true})
	if got := bench.chat(t, req).PromptTokensDetails.CachedTokens; got != 0 {
		t.Errorf("after displacement reused %d tokens, want 0", got)
	}
}

func TestIMCSlotOnlyAlternatingConversations(t *testing.T) {
	bench := newIMCBenchmark(t, false, model.WithIMCRAMCopy(false), model.WithNSeqMax(2), model.WithIMCSessionCapacity(2))
	system := model.TextMessage(model.RoleSystem, "Answer in one word.")
	a := model.Messages(system, model.TextMessage(model.RoleUser, strings.Repeat(" river", 256)))
	b := model.Messages(system, model.TextMessage(model.RoleUser, strings.Repeat(" stone", 256)))
	req := model.D{"max_tokens": 1, "temperature": 0.0, "enable_thinking": false, "messages": a}
	bench.chat(t, req)
	if got := bench.chat(t, req).PromptTokensDetails.CachedTokens; got < 256 {
		t.Fatalf("repeat with an empty slot reused %d tokens, want the original input", got)
	}
	req["messages"] = b
	bench.chat(t, req)
	for _, history := range [][]model.D{a, b} {
		req["messages"] = model.Messages(history, model.TextMessage(model.RoleAssistant, "OK"), model.TextMessage(model.RoleUser, "Again?"))
		if got := bench.chat(t, req).PromptTokensDetails.CachedTokens; got < 256 {
			t.Errorf("follow-up reused %d tokens, want the original input", got)
		}
	}
}

func TestIMCSystemCacheResidentRestart(t *testing.T) {
	bench := newIMCBenchmark(t, true)
	system := model.TextMessage(model.RoleSystem, "Answer each question in one word.")
	req := model.D{"max_tokens": 1, "temperature": 0.0, "enable_thinking": false}
	req["messages"] = model.Messages(system, model.TextMessage(model.RoleUser, "Name a fruit."))
	bench.chat(t, req)
	before := bench.krn.IMCSystemCaches()[0]
	if before.Tokens == 0 {
		t.Fatal("missing System checkpoint")
	}

	// The working prefix no longer matches. The live slot can reuse more than
	// the System fallback, but the new conversation still needs a checkpoint.
	req["messages"] = model.Messages(system, model.TextMessage(model.RoleUser, "Name a color in the rainbow."))
	usage := bench.chat(t, req)
	if got := usage.PromptTokensDetails.CachedTokens; got <= before.Tokens {
		t.Fatalf("reused %d tokens, want a resident prefix longer than %d", got, before.Tokens)
	}
	if got := bench.krn.IMCSystemCaches()[0]; got != before {
		t.Errorf("resident reuse changed the System cache: got %+v, want %+v", got, before)
	}
	working := bench.krn.IMCSessions()[0].Context
	if bench.deferred || bench.capture == 0 || working <= usage.PromptTokensDetails.CachedTokens {
		t.Fatalf("working checkpoint: got %d tokens, deferred=%t, want a new checkpoint", working, bench.deferred)
	}

	// Displace the live sequence and verify the new working checkpoint wins.
	bench.chat(t, model.D{"messages": model.Messages(model.TextMessage(model.RoleUser, "Hello")), "max_tokens": 1, "imc_ignore": true})
	if got := bench.chat(t, req).PromptTokensDetails.CachedTokens; got != working {
		t.Errorf("after displacement reused %d tokens, want %d", got, working)
	}
}
