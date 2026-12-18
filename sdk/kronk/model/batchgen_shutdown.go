package model

import (
	"context"
	"errors"
	"fmt"
)

// drainSlots finishes all active generation slots and pending jobs during shutdown.
func (e *batchEngine) drainSlots() {
	ctx := context.Background()
	shutdownErr := fmt.Errorf("drain-slots: engine shutting down")

	activeCount := 0
	for _, s := range e.slots {
		if s.delivery != nil {
			e.resumeDelivery(s)
		}
		if s.active {
			activeCount++
			if s.mediaSetup != nil {
				s.mediaSetup.cancel()
			}
		}
	}

	pendingCount := len(e.requestQ) + len(e.pendingJobs)

	e.model.log(ctx, "batch-engine", "status", "drain-started", "active_slots", activeCount,
		"pending_jobs", pendingCount)

	// An idle resident slot can precede a slot with outstanding prefill.
	// Drain that shared target work before clearing either native sequence.
	shutdownErr = errors.Join(shutdownErr, e.model.waitForPendingDecode())

	for _, s := range e.slots {
		if s.active {
			e.finishSlot(s, shutdownErr)
		}
		if s.resident != nil {
			e.model.decodeMu.Lock()
			err := e.clearResidentSequence(s)
			e.model.decodeMu.Unlock()
			if err != nil {
				e.model.log(ctx, "batch-engine", "status", "resident-shutdown-clear-failed", "slot", s.id, "err", err)
			}
		}
	}

	// Fail pending jobs that were dequeued but not yet assigned to a slot.
	for _, job := range e.pendingJobs {
		e.failJob(job, shutdownErr)
	}
	e.pendingJobs = nil

	// Drain pending jobs still in the request queue.
	drained := 0
	for {
		select {
		case job := <-e.requestQ:
			e.failJob(job, shutdownErr)
			drained++

		default:
			e.model.log(ctx, "batch-engine", "status", "drain-finished", "drained_pending", drained)
			return
		}
	}
}
