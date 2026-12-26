package kronk

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

func TestUnloadRetryAfterFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		krn := Kronk{
			cfg:         model.NewConfig(model.WithAdmissionTimeout(time.Second)),
			admissionCh: make(chan struct{}, 1),
		}
		ctx := t.Context()
		if _, err := krn.acquireAdmission(ctx); err != nil {
			t.Fatalf("admission before unload: %v", err)
		}
		krn.releaseAdmission()

		checkClosed := func() {
			t.Helper()
			if krn.Ready() {
				t.Error("Ready: got true after shutdown started, want false")
			}
			if _, err := krn.acquireAdmission(ctx); err == nil {
				krn.releaseAdmission()
				t.Error("admitted a request after shutdown started")
			} else if !errors.Is(err, ErrModelUnavailable) {
				t.Errorf("closed admission: got %v, want ErrModelUnavailable", err)
			}
		}

		// Once engine shutdown starts, only cleanup can be retried.
		for attempt := range 2 {
			deadline, cancel := context.WithTimeout(ctx, time.Second)
			started, err := krn.unload(deadline, attempt > 0, func(ctx context.Context) error {
				<-ctx.Done()
				return ctx.Err()
			})
			cancel()
			if !started || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("attempt %d: got %v, want deadline exceeded", attempt+1, err)
			}
			checkClosed()
		}

		// Hold the retry inside model cleanup while another caller tries to unload.
		var calls int
		finish := make(chan struct{})
		result := make(chan error, 1)
		go func() {
			_, err := krn.unload(ctx, true, func(ctx context.Context) error {
				calls++
				<-finish
				return ctx.Err()
			})
			result <- err
		}()
		synctest.Wait()
		checkClosed()

		unexpected := func(context.Context) error {
			t.Error("started a duplicate model unload")
			return nil
		}
		if _, err := krn.unload(ctx, false, unexpected); err == nil {
			t.Error("concurrent unload succeeded")
		}
		if started, err := krn.UnloadIfIdle(ctx); started || err != nil {
			t.Errorf("concurrent eviction: got %t, %v, want busy", started, err)
		}
		close(finish)
		if err := <-result; err != nil {
			t.Fatalf("retry with fresh context: %v", err)
		}
		if calls != 1 {
			t.Errorf("retry cleanup calls: got %d, want 1", calls)
		}
		if _, err := krn.unload(ctx, false, unexpected); err == nil {
			t.Error("accepted a second unload after success")
		}
		if completed, err := krn.UnloadIfIdle(ctx); !completed || err != nil {
			t.Errorf("retire unloaded handle: got %t, %v, want true, nil", completed, err)
		}
		checkClosed()
	})
}

func TestUnloadDrainsPermitHandoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		krn := newStreamTestKronk()
		ctx := t.Context()
		if _, err := krn.acquireAdmission(ctx); err != nil {
			t.Fatal(err)
		}

		// The waiter registers before shutdown but cannot run until the first
		// caller returns the only permit.
		waiter := make(chan error, 1)
		go func() {
			_, err := krn.acquireAdmission(ctx)
			waiter <- err
		}()
		synctest.Wait()
		if got := krn.ActiveStreams(); got != 2 {
			t.Fatalf("holder and waiter: got %d active, want 2", got)
		}

		var calls int
		done := make(chan error, 1)
		go func() {
			_, err := krn.unload(ctx, false, func(context.Context) error {
				calls++
				if krn.ActiveStreams() != 0 || len(krn.admissionCh) != 0 {
					t.Error("cleanup began with outstanding work")
				}
				return nil
			})
			done <- err
		}()
		synctest.Wait()
		if _, err := krn.acquireAdmission(ctx); !errors.Is(err, ErrModelUnavailable) {
			t.Fatalf("late arrival: got %v, want ErrModelUnavailable", err)
		}
		krn.releaseAdmission()
		if err := <-waiter; err != nil {
			t.Fatalf("registered waiter: %v", err)
		}
		// Keep the waiter active across multiple drain polls.
		synctest.Sleep(250 * time.Millisecond)
		if got := krn.ActiveStreams(); got != 1 || calls != 0 {
			t.Errorf("after handoff: got %d active, %d cleanups, want 1, 0", got, calls)
		}
		krn.releaseAdmission()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := krn.ActiveStreams(); got != 0 || calls != 1 || krn.Ready() {
			t.Errorf("after unload: got %d active, %d cleanups, ready=%t, want 0, 1, false", got, calls, krn.Ready())
		}
	})
}

func TestReadyChecksModel(t *testing.T) {
	// The handle is open, but its model has no serving engine.
	krn := Kronk{model: &model.Model{}}
	if krn.Ready() {
		t.Error("open handle reported ready with an unavailable model")
	}
}

func TestReadyDuringDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		krn := Kronk{
			cfg:         model.NewConfig(model.WithAdmissionTimeout(time.Second)),
			admissionCh: make(chan struct{}, 1),
		}
		if _, err := krn.acquireAdmission(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer krn.releaseAdmission()

		if started, err := krn.UnloadIfIdle(t.Context()); started || err != nil || !krn.Ready() {
			t.Fatalf("eviction during active use: got %t, %v, ready=%t", started, err, krn.Ready())
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- krn.Unload(ctx) }()
		synctest.Wait()

		started := time.Now()
		if krn.Ready() || time.Since(started) != 0 {
			t.Error("readiness should report the draining handle unavailable without waiting")
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || !krn.Ready() {
			t.Errorf("canceled drain: got %v, ready=%v, want canceled and ready", err, krn.Ready())
		}
	})
}

func TestUnloadCanceledWhileActive(t *testing.T) {
	krn := Kronk{
		cfg:         model.NewConfig(model.WithAdmissionTimeout(time.Second)),
		admissionCh: make(chan struct{}, 1),
	}
	if _, err := krn.acquireAdmission(t.Context()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := krn.Unload(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Unload: got %v, want context canceled", err)
	}

	expired, stop := context.WithTimeout(t.Context(), 0)
	defer stop()
	err := krn.Unload(expired)
	krn.releaseAdmission()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Unload: got %v, want deadline exceeded", err)
	}

	// The engine never started shutting down, so the handle is still usable.
	if !krn.Ready() {
		t.Error("Ready: got false after active request timeout, want true")
	}
	if _, err := krn.acquireAdmission(t.Context()); err != nil {
		t.Fatalf("admission after canceled wait: %v", err)
	}
	krn.releaseAdmission()
}
