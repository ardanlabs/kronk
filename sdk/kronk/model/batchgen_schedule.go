package model

import (
	"cmp"
	"time"
)

// hasActiveSlots returns true if any generation slot is currently processing.
func (e *batchEngine) hasActiveSlots() bool {
	for _, s := range e.slots {
		if s.active || s.delivery != nil {
			return true
		}
	}
	return false
}

// Workers wake the engine when media preparation or stream delivery finishes.
func (e *batchEngine) hasRunnableSlots() bool {
	for _, s := range e.slots {
		if s.delivery != nil {
			select {
			case <-s.delivery.done:
				return true
			default:
				continue
			}
		}
		if !s.active {
			if len(e.pendingJobs) > 0 {
				return true
			}
			continue
		}
		if s.mediaSetup == nil || s.mediaSetup.ready {
			return true
		}
		select {
		case <-s.mediaSetup.done:
			return true
		default:
		}
	}
	for _, job := range e.pendingJobs {
		if job.ctx.Err() != nil {
			return true
		}
	}
	return false
}

// releaseCanceledSlots runs before assembly so a cancelled non-owner need not
// wait for another slot's prefill to complete. resumeMediaSetup handles workers
// still borrowing slot resources once they signal completion.
func (e *batchEngine) releaseCanceledSlots() {
	for _, s := range e.slots {
		if s.delivery != nil {
			select {
			case <-s.delivery.done:
				e.resumeDelivery(s)
			default:
				continue
			}
		}
		if !s.active || (s.mediaSetup != nil && !s.mediaSetup.ready) {
			continue
		}
		if err := s.job.ctx.Err(); err != nil {
			e.finishSlot(s, err)
		} else if len(s.job.pending) > 0 {
			e.parkDelivery(s, nil)
		}
	}
}

// Outside batch assembly, release markers belong to the previous iteration.
func (e *batchEngine) slotAvailable(s *slot) bool {
	return !s.active && !s.finishPending && s.delivery == nil && (!e.batchAssembling || !e.batchReleased[s.id])
}

func (e *batchEngine) enqueuePendingJob(job *chatJob) {
	if !job.queuedAt.IsZero() {
		job.enginePickupWait = time.Since(job.queuedAt)
	}
	for _, s := range e.slots {
		if e.slotAvailable(s) {
			job.availableAtPickup++
		}
	}
	e.pendingJobs = append(e.pendingJobs, job)
	e.model.log(job.ctx, "request-lifecycle",
		"stage", 3,
		"stage_name", "schedule-job",
		"status", "queued",
		"id", job.id,
		"pending_jobs", len(e.pendingJobs),
	)
}

// fillSlots assigns pending requests to available slots.
//
// Prefer the idle slot with the longest usable resident prefix. Startup checks
// native coverage before using it; all misses retain checkpoint restoration.
//
// Jobs that can't be assigned yet are held in pendingJobs (engine-local
// slice) rather than re-queued into requestQ, which would risk deadlocking
// the batch engine goroutine.
func (e *batchEngine) fillSlots(buf []byte) {
	// Drain new jobs from requestQ into pendingJobs.
	for {
		select {
		case job := <-e.requestQ:
			e.enqueuePendingJob(job)
		default:
			goto assign
		}
	}

assign:
	// Once full, no slot can become available during this pass. Still check
	// cancellation for every pending job.
	var full bool
	remaining := e.pendingJobs[:0]
	for _, job := range e.pendingJobs {
		if job.ctx.Err() != nil {
			e.failJob(job, job.ctx.Err())
			continue
		}
		if full {
			remaining = append(remaining, job)
			continue
		}

		selected := e.selectIdleSlot(job)
		if selected == nil {
			full = true
			remaining = append(remaining, job)
			continue
		}
		e.startSlot(selected, job, buf)
	}
	clear(e.pendingJobs[len(remaining):])
	e.pendingJobs = remaining
}

// selectIdleSlot prefers the longest usable prefix. If every slot needs a
// restore, keep a continuation on its previous slot instead of displacing
// another conversation. A session ID alone never establishes continuity.
func (e *batchEngine) selectIdleSlot(job *chatJob) *slot {
	var first, empty, continuation, reusable *slot
	var bestPrefix int
	slotOnly := !e.model.cfg.IMCRAMCopy()
	overlap := int(job.imcRestorePosition)
	for _, s := range e.slots {
		if !e.slotAvailable(s) {
			continue
		}
		first = cmp.Or(first, s)
		if s.resident == nil {
			empty = cmp.Or(empty, s)
			continue
		}
		match := e.matchResident(s, job)
		if match.position > bestPrefix {
			reusable, bestPrefix = s, match.position
		}
		if slotOnly && match.position >= s.resident.stableTokens && match.position > overlap {
			continuation, overlap = s, match.position
		}
		if job.imcRestorePosition > 0 && s.resident.sessionID == job.imcSessionID && match.commonPrefix > overlap {
			continuation, overlap = s, match.commonPrefix
		}
	}

	// Without a RAM copy, preserve the only copy of a conversation unless
	// the new prompt matches its entire stable input or every slot is used.
	if slotOnly && empty != nil {
		return cmp.Or(continuation, empty)
	}
	return cmp.Or(reusable, continuation, empty, first)
}
