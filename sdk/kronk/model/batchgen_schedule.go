package model

import "github.com/hybridgroup/yzma/pkg/llama"

// hasActiveSlots returns true if any generation slot is currently processing.
func (e *batchEngine) hasActiveSlots() bool {
	for _, s := range e.slots {
		if s.active {
			return true
		}
	}
	return false
}

// hasRunnableSlots lets the engine sleep when all admitted requests are still
// doing CPU preparation. Workers wake the engine when their results are ready.
func (e *batchEngine) hasRunnableSlots() bool {
	for _, s := range e.slots {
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
	return false
}

// fillSlots assigns pending requests to available slots.
//
// Eligible IMC-off text prefers useful idle resident state. Other requests
// keep first-available assignment and their existing restore/prefill paths.
//
// Jobs that can't be assigned yet are held in pendingJobs (engine-local
// slice) rather than re-queued into requestQ, which would risk deadlocking
// the batch engine goroutine.
func (e *batchEngine) fillSlots(buf []byte) {
	// Drain new jobs from requestQ into pendingJobs.
	for {
		select {
		case job := <-e.requestQ:
			e.pendingJobs = append(e.pendingJobs, job)
			e.model.log(job.ctx, "request-lifecycle",
				"stage", 3,
				"stage_name", "schedule-job",
				"status", "queued",
				"id", job.id,
				"pending_jobs", len(e.pendingJobs),
			)
		default:
			goto assign
		}
	}

assign:
	// Try to assign pending jobs to available slots.
	remaining := e.pendingJobs[:0]
	for _, job := range e.pendingJobs {
		if job.ctx.Err() != nil {
			e.failJob(job, job.ctx.Err())
			continue
		}

		var tokens []llama.Token
		if e.residentBypassReason(job) == "" {
			tokens = job.textTokens
		}
		s := e.selectIdleSlot(tokens)
		if s == nil {
			remaining = append(remaining, job)
			continue
		}
		e.startSlot(s, job, buf)
	}
	e.pendingJobs = remaining
}

// selectIdleSlot ranks completed prefix matches above empty sequences, then
// partial matches, then LRU replacement. Equal matches prefer the oldest use,
// with slot order breaking ties. No tokens means ordinary first-available
// assignment. Native coverage is revalidated at startup, not during selection.
func (e *batchEngine) selectIdleSlot(tokens []llama.Token) *slot {
	var best *slot
	bestRank, bestReuse := -1, 0
	for _, s := range e.slots {
		if s.active || e.batchReleased[s.id] {
			continue
		}
		if len(tokens) == 0 {
			return s
		}

		prefix := commonTokenPrefixLen(tokens, s.residentTokens)
		reuse := min(prefix, len(tokens)-1)
		rank := 0 // No useful prefix: replace the oldest idle sequence.
		switch {
		case reuse > 0 && prefix == min(len(tokens), len(s.residentTokens)):
			rank = 3 // Complete continuation, identical input, or shorter repeat.
		case len(s.residentTokens) == 0:
			rank = 2 // Preserve resident conversations over incidental overlap.
		case reuse > 0:
			rank = 1
		}
		if rank > bestRank || (rank == bestRank && reuse > bestReuse) ||
			(rank == bestRank && reuse == bestReuse && s.lastUsed < best.lastUsed) {
			best, bestRank, bestReuse = s, rank, reuse
		}
	}
	return best
}
