//go:build imcdefer

package model_test

import (
	"context"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

func TestIMCDeferredCheckpoint(t *testing.T) {
	bench := newIMCBenchmark(t, true)
	user := model.TextMessage(model.RoleUser, "The warehouse has five crates. How many crates?")
	base := model.D{"messages": model.Messages(user), "max_tokens": 1, "temperature": 0.0, "enable_thinking": false}
	bench.chat(t, base)
	old := bench.krn.IMCSessions()[0].Context
	if old == 0 || bench.capture == 0 {
		t.Fatal("missing initial checkpoint")
	}

	// The Qwen template adds 15 tokens per exchange. Four exchanges with
	// one extra token each reach exactly the cumulative deferral limit.
	messages := model.Messages(user)
	req := base.Clone()
	for turn := range 4 {
		messages = model.Messages(messages, model.TextMessage(model.RoleAssistant, "Five. red"), model.TextMessage(model.RoleUser, "How many?"))
		req["messages"] = messages
		usage := bench.chat(t, req)
		if !bench.deferred || bench.capture != 0 || bench.krn.IMCSessions()[0].Context != old {
			t.Fatalf("turn %d replaced the checkpoint", turn+1)
		}
		if got := usage.PromptTokensDetails.CachedTokens; got < old+16*turn {
			t.Fatalf("turn %d reused %d tokens, want at least %d", turn+1, got, old+16*turn)
		}
	}
	if got := bench.chat(t, req).PromptTokensDetails.CachedTokens; got != old+64 {
		t.Fatalf("live repeat reused %d tokens, want %d", got, old+64)
	}
	read := req.Clone()
	read["imc_readonly"] = true
	if got := bench.chat(t, read).PromptTokensDetails.CachedTokens; got != old || bench.capture != 0 {
		t.Fatalf("read-only fork reused %d tokens, want %d without publication", got, old)
	}
	if got := bench.chat(t, req).PromptTokensDetails.CachedTokens; got != old || bench.capture == 0 || bench.krn.IMCSessions()[0].Context != old+64 {
		t.Fatalf("displaced request reused %d tokens, want %d and a fresh checkpoint", got, old)
	}

	bench.chat(t, base)
	req["messages"] = model.Messages(user, model.TextMessage(model.RoleAssistant, "Five."+strings.Repeat(" red", 50)), model.TextMessage(model.RoleUser, "How many?"))
	bench.chat(t, req)
	if got := bench.krn.IMCSessions()[0].Context; got != old+65 || bench.capture == 0 {
		t.Fatalf("checkpoint after 65-token extension = %d, want %d", got, old+65)
	}

	// Cancel during generation after a deferred extension. The next request
	// must recover from the previous checkpoint, not the canceled sequence.
	req["messages"] = model.Messages(req["messages"], model.TextMessage(model.RoleAssistant, "Five."), model.TextMessage(model.RoleUser, "Count from one to one hundred."))
	streamReq := req.Clone()
	streamReq["max_tokens"] = 256
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := bench.krn.ChatStreaming(ctx, streamReq)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := <-stream; !ok {
		t.Fatal("stream closed before cancellation")
	}
	cancel()
	for range stream {
	}
	if !bench.deferred || bench.krn.IMCSessions()[0].Context != old+65 {
		t.Fatal("cancellation lost the previous checkpoint")
	}
	if got := bench.chat(t, req).PromptTokensDetails.CachedTokens; got != old+65 || bench.capture == 0 {
		t.Fatalf("after cancellation reused %d tokens, want %d and a fresh checkpoint", got, old+65)
	}
}
