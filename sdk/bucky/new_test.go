package bucky

import (
	"strings"
	"testing"
	"time"
)

// Holding initMu stands in for an Init that is still running, so the test
// needs no native libraries.
func TestNewWaitsForInit(t *testing.T) {
	initMu.Lock()
	prev := initDone
	initDone = false

	started := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		close(started)
		_, err := NewWithContext(t.Context())
		result <- err
	}()
	<-started

	var early bool
	var err error
	select {
	case err = <-result:
		early = true
	case <-time.After(50 * time.Millisecond):
	}

	initDone = true
	initMu.Unlock()

	t.Cleanup(func() {
		initMu.Lock()
		defer initMu.Unlock()
		initDone = prev
	})

	if early {
		t.Fatalf("New returned while Init was running: %v", err)
	}

	// Without a model path, New fails right after its Init check.
	err = <-result
	if err == nil || !strings.Contains(err.Error(), "model path is required") {
		t.Fatalf("New after Init finished: got %v, want the model path error", err)
	}
}
