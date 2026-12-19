package mtp

import "testing"

func TestDepthRecovery(t *testing.T) {
	c := Controller{depths: make([]depthHistory, 2)}
	h := &c.depths[0]
	for i := range 16 {
		h.observe(VerifyResult{Drafted: 3, Complete: true})
		if i >= 7 && i < 15 && h.limit(3, 1) != 1 {
			t.Errorf("after %d rejections: got depth %d, want 1", i+1, h.limit(3, 1))
		}
	}
	for budget := range 4 {
		if got := h.limit(budget, 2); got != budget {
			t.Errorf("probe: got %d, want %d", got, budget)
		}
	}
	h.observe(VerifyResult{Drafted: 3, Complete: true})
	if err := c.StartRequest(1); err != nil {
		t.Fatal(err)
	}
	if got := h.limit(3, 1); got != 1 {
		t.Errorf("after peer reset: got %d, want 1", got)
	}
	for range 14 {
		d := h.limit(3, 1)
		h.observe(VerifyResult{Drafted: d, Accepted: d, Complete: true})
	}
	if got := h.limit(3, 1); got != 3 {
		t.Errorf("after sustained matches: got %d, want 3", got)
	}
	if err := c.StartRequest(0); err != nil {
		t.Fatal(err)
	}
	if *h != (depthHistory{}) {
		t.Error("new request inherited acceptance history")
	}
}

func TestDepthConditionalAcceptance(t *testing.T) {
	var h depthHistory
	for range 4 {
		h.observe(VerifyResult{Drafted: 3, Accepted: 3, Complete: true})
		h.observe(VerifyResult{Drafted: 3, Complete: true})
	}
	// Only four rounds reached the second and third proposals. All matched.
	if got := h.limit(3, 2); got != 3 {
		t.Errorf("unreached proposals: got %d, want 3", got)
	}
	for range 6 {
		h.observe(VerifyResult{Drafted: 3, Accepted: 1, Complete: false})
	}
	if got := h.limit(3, 2); got != 3 {
		t.Errorf("output stop counted as rejection: got %d, want 3", got)
	}

	h = depthHistory{}
	for range 6 {
		h.observe(VerifyResult{Drafted: 3, Accepted: 1, Complete: true})
	}
	for range 3 {
		h.observe(VerifyResult{Drafted: 3, Accepted: 2, Complete: true})
	}
	if got := h.limit(3, 1); got != 2 {
		t.Errorf("single slot: got %d, want 2", got)
	}
	if got := h.limit(3, 2); got != 1 {
		t.Errorf("shared batch: got %d, want 1", got)
	}
}
