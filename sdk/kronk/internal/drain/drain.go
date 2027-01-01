// Package drain waits for active requests after admission closes.
package drain

import (
	"context"
	"sync/atomic"
	"time"
)

// ActiveStreamsKey carries the handle's *atomic.Int32 for sequence jobs that
// can outlive their caller. Admission is still released when the call returns.
type ActiveStreamsKey struct{}

// Wait polls until active reaches zero or the caller cancels shutdown.
func Wait(ctx context.Context, active *atomic.Int32) error {
	if active.Load() == 0 {
		return nil
	}

	const interval = 100 * time.Millisecond
	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			if active.Load() == 0 {
				return nil
			}
			timer.Reset(interval)
		}
	}
}
