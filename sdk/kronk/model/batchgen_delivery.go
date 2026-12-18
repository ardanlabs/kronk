package model

import (
	"errors"
	"time"
)

// send keeps the normal path synchronous and allocation-free beyond the
// response itself. Once a send stalls, queue the rest of this round behind
// it, including any speculative tokens, tool deltas, finish and usage.
func (j *chatJob) send(resp ChatResponse) error {
	if err := j.ctx.Err(); err != nil {
		return err
	}
	if len(j.pending) == 0 {
		select {
		case j.ch <- resp:
			return nil
		default:
		}
	}
	j.pending = append(j.pending, resp)
	return nil
}

// The worker owns only the pending responses. The batch loop retains all
// native state and runs finish, if present, before reassigning the slot.
type slotDelivery struct {
	done   chan struct{}
	err    error
	finish func(error)
}

func (e *batchEngine) parkDelivery(s *slot, finish func(error)) {
	d := &slotDelivery{done: make(chan struct{}), finish: finish}
	s.delivery = d
	s.active = false
	// The engine may sleep after this batch. Publish the parked phase at
	// the next snapshot boundary even within the normal throttle interval.
	e.diagnosticLastPublished = time.Time{}
	ctx, ch, pending := s.job.ctx, s.job.ch, s.job.pending
	s.job.pending = nil
	go func() {
		defer func() {
			close(d.done)
			e.wake()
		}()
		for _, resp := range pending {
			select {
			case <-ctx.Done():
				d.err = ctx.Err()
				return
			case <-e.shutdownCh:
				d.err = errors.New("deliver response: engine shutting down")
				return
			case ch <- resp:
			}
		}
	}()
}

func (e *batchEngine) resumeDelivery(s *slot) {
	d := s.delivery
	<-d.done
	s.delivery = nil
	s.active = true
	if d.finish != nil {
		d.finish(errors.Join(d.err, e.model.waitForPendingDecode()))
		return
	}
	if d.err != nil {
		e.finishSlot(s, d.err)
	}
}
