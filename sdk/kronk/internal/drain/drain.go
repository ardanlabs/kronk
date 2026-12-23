// Package drain waits for active requests after admission closes.
package drain

import (
	"context"
	"sync/atomic"
	"time"
)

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
