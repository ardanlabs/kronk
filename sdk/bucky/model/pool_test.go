package model

import (
	"context"
	"errors"
	"testing"

	"github.com/ardanlabs/bucky/pkg/whisper"
)

func TestStatePoolCanceledHandoff(t *testing.T) {
	p := statePool{states: []whisper.State{1}, avail: make(chan int, 1)}
	p.avail <- 0
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	// Both select cases are ready. Either choice must leave the state free.
	for range 64 {
		if _, err := p.acquire(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("acquire: got %v, want context.Canceled", err)
		}
		if got := len(p.avail); got != 1 {
			t.Fatalf("available states: got %d, want 1", got)
		}
	}

	ps, err := p.acquire(t.Context())
	if err != nil {
		t.Fatalf("reuse: %v", err)
	}
	defer p.release(ps)
	if ps.state != p.states[0] {
		t.Errorf("reuse: got state %d, want %d", ps.state, p.states[0])
	}
}
