package kronk

import (
	"context"
	"errors"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

func TestUnloadRetryAfterFailure(t *testing.T) {
	krn := Kronk{model: &model.Model{}}

	fail := func(context.Context) error { return context.DeadlineExceeded }
	if err := krn.unload(t.Context(), fail); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unload: got error %v, want %v", err, context.DeadlineExceeded)
	}

	if _, err := krn.acquireAdmission(t.Context()); err == nil {
		t.Fatal("acquireAdmission: got nil error after failed unload")
	}

	var calls int
	succeed := func(context.Context) error {
		calls++

		// A concurrent caller must not start a second unload.
		if err := krn.unload(t.Context(), fail); errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("unload during retry: got %v, want already unloaded", err)
		}
		return nil
	}
	if err := krn.unload(t.Context(), succeed); err != nil {
		t.Fatalf("unload retry: %v", err)
	}
	if calls != 1 {
		t.Fatalf("unload retry: model unload calls = %d, want 1", calls)
	}

	if err := krn.unload(t.Context(), succeed); err == nil {
		t.Fatal("unload after success: got nil error, want already unloaded")
	}
}
