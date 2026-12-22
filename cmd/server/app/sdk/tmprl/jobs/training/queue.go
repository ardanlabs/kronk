package training

import (
	"context"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/moxiedb"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"go.temporal.io/sdk/worker"
)

// queueWorker keeps admission alive exactly as long as the training worker.
// It never holds a Temporal session while deciding which execution goes next.
type queueWorker struct {
	worker.Worker
	job    *Job
	cancel context.CancelFunc
	done   chan struct{}
}

func (w *queueWorker) Start() error {
	if err := w.Worker.Start(); err != nil {
		return err
	}
	w.startQueue()
	return nil
}

func (w *queueWorker) Run(interrupt <-chan any) error {
	w.startQueue()
	defer w.stopQueue()
	return w.Worker.Run(interrupt)
}

func (w *queueWorker) Stop() {
	w.stopQueue()
	w.Worker.Stop()
}

func (w *queueWorker) stopQueue() {
	if w.cancel != nil {
		w.cancel()
		<-w.done
	}
}

func (w *queueWorker) startQueue() {
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel, w.done = cancel, make(chan struct{})
	go func() {
		defer close(w.done)
		for ctx.Err() == nil {
			attempt, end := context.WithTimeout(ctx, 10*time.Second)
			err := w.job.dispatchTraining(attempt)
			end()
			if err != nil && ctx.Err() == nil {
				w.job.cfg.Log(ctx, "training queue dispatch pending", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}()
}

func (j *Job) dispatchTraining(ctx context.Context) error {
	queue, err := j.cfg.MoxieDB.TrainingQueue(ctx, j.cfg.Namespace)
	if err != nil {
		return err
	}
	var next moxiedb.TrainingTurn
	for _, turn := range queue {
		run, err := j.jobs.Get(ctx, tmprl.Execution{WorkflowID: turn.WorkflowID, RunID: turn.RunID})
		if isMissingExecution(err) {
			// Closed history can expire before the catalog observes closure.
			continue
		}
		if err != nil {
			return err
		}
		switch {
		case run.Status.Terminal(), run.Status == tmprl.StatusPaused && run.WorkerHost == "":
			continue
		case !run.WaitingForTurn, run.Status != tmprl.StatusQueued, run.ControlRevision != turn.Revision:
			// Another execution owns the turn, or Resume is still settling.
			return nil
		case next.RunID == "":
			if run.StateStale {
				// Let a pending workflow task apply its controls or prior grant.
				return nil
			}
			next = turn
		}
	}
	if next.RunID == "" {
		return nil
	}
	return j.jobs.GrantTurn(ctx, tmprl.Execution{WorkflowID: next.WorkflowID, RunID: next.RunID}, next.Revision)
}
