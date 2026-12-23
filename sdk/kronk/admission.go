package kronk

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

// ErrAdmissionTimeout indicates that a request could not obtain an admission
// permit within the configured admission timeout.
var ErrAdmissionTimeout = errors.New("admission timeout")

// ErrModelUnavailable indicates that the handle has closed admission for
// shutdown. Pool callers must acquire a fresh handle before retrying.
var ErrModelUnavailable = errors.New("model is unloading or has been unloaded")

func (krn *Kronk) acquireAdmission(ctx context.Context) (*model.Model, error) {
	started := time.Now()
	if krn.cfg.Log != nil {
		krn.cfg.Log(ctx, "request-lifecycle",
			"stage", 1,
			"stage_name", "admit-request",
			"status", "started",
			"capacity", cap(krn.admissionCh),
			"admitted", len(krn.admissionCh),
		)
	}

	err := func() error {
		krn.shutdown.Lock()
		defer krn.shutdown.Unlock()

		if krn.state != modelReady {
			return fmt.Errorf("acquire-admission: %w", ErrModelUnavailable)
		}

		krn.activeStreams.Add(1)
		return nil
	}()

	if err != nil {
		if krn.cfg.Log != nil {
			krn.cfg.Log(ctx, "request-lifecycle",
				"stage", 1,
				"stage_name", "admit-request",
				"status", "error",
				"elapsed", time.Since(started).String(),
				"err", err,
			)
		}
		return nil, err
	}

	// Bound only the admission wait. Once admitted, model processing continues
	// under the caller's original context.
	admissionCtx, cancel := context.WithTimeoutCause(ctx, krn.cfg.AdmissionTimeout(), ErrAdmissionTimeout)
	defer cancel()

	var admitted bool
	select {
	case <-admissionCtx.Done():
	case krn.admissionCh <- struct{}{}:
		admitted = true
	}

	// Both cases can be ready. Cancellation wins even if the send succeeded.
	if admissionErr := admissionCtx.Err(); admissionErr != nil {
		if admitted {
			<-krn.admissionCh
		}
		krn.activeStreams.Add(-1)
		if cause := context.Cause(admissionCtx); errors.Is(cause, ErrAdmissionTimeout) {
			admissionErr = cause
		}
		if krn.cfg.Log != nil {
			status := "cancel"
			if admissionCtx.Err() == context.DeadlineExceeded {
				status = "timeout"
			}
			krn.cfg.Log(ctx, "request-lifecycle",
				"stage", 1,
				"stage_name", "admit-request",
				"status", status,
				"elapsed", time.Since(started).String(),
				"capacity", cap(krn.admissionCh),
				"admitted", len(krn.admissionCh),
				"err", admissionErr,
			)
		}
		return nil, admissionErr
	}

	if krn.cfg.Log != nil {
		// The caller cannot release the permit if its logger panics before
		// acquireAdmission returns.
		var logged bool
		defer func() {
			if !logged {
				krn.releaseAdmission()
			}
		}()
		krn.cfg.Log(ctx, "request-lifecycle",
			"stage", 1,
			"stage_name", "admit-request",
			"status", "complete",
			"elapsed", time.Since(started).String(),
			"capacity", cap(krn.admissionCh),
			"admitted", len(krn.admissionCh),
		)
		logged = true
	}

	return krn.model, nil
}

func (krn *Kronk) releaseAdmission() {
	<-krn.admissionCh
	krn.activeStreams.Add(-1)
}
