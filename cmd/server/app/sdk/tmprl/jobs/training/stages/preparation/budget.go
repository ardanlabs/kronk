package preparation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/providers"
)

// ErrTimeLimit is a planned suspension, never a rejected model response.
var ErrTimeLimit = errors.New("preparation processing time exhausted")

// Budget lives above the preview and full-generation checkpoints. A failed
// provider call still costs time, even if no record can be committed.
type Budget struct {
	Limit             time.Duration
	Used              time.Duration
	Evaluation        time.Duration
	ActiveSince       time.Time
	VerifiedRecords   int
	EvaluationRecords int
	CanFinish         bool
	FinishRequested   bool `json:"-"`
	PauseRevision     int64
	workspace         *os.Root
}

// ReadBudget reads the run's processing clock without charging downtime.
func ReadBudget(root *os.Root) (*Budget, error) {
	data, err := root.ReadFile("processing.json")
	if err != nil {
		return nil, err
	}
	b := &Budget{workspace: root}
	if err := json.Unmarshal(data, b); err != nil {
		return nil, err
	}
	if b.Limit <= 0 || b.Used < 0 || b.Used > b.Limit || b.Evaluation < 0 || b.Evaluation > b.Used {
		return nil, fmt.Errorf("invalid preparation processing clock")
	}
	return b, b.CheckFinish()
}

// RequestFinish publishes a one-way, run-local request independently of the
// worker's clock snapshots. Repeated requests have the same effect.
func RequestFinish(root *os.Root) error {
	return tmprl.WriteJSON(root, "finish.json", true)
}

// CheckFinish observes the request between batches, including after a restart.
func (b *Budget) CheckFinish() error {
	_, err := b.workspace.Stat("finish.json")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	b.FinishRequested = err == nil
	return nil
}

// OpenBudget initializes the clock during extraction only. Losing a clock
// mid-run must never silently grant a fresh allowance.
func OpenBudget(root *os.Root, limit time.Duration, initialize bool) (*Budget, error) {
	b, err := ReadBudget(root)
	if initialize && errors.Is(err, os.ErrNotExist) {
		b = &Budget{workspace: root, Limit: limit}
		return b, b.Save()
	}
	if err != nil {
		return nil, err
	}
	if !b.ActiveSince.IsZero() {
		// A previous worker disappeared during a request. Keep its most
		// recent charge without counting the time waiting for a new worker.
		b.ActiveSince = time.Time{}
		return b, b.Save()
	}
	return b, nil
}

// Save publishes a consistent snapshot for polling and worker recovery.
func (b *Budget) Save() error {
	return tmprl.WriteJSON(b.workspace, "processing.json", b)
}

// Verified counts only records committed by verification, never candidates.
func (b *Budget) Verified(records []training.Record) error {
	if b == nil {
		return nil
	}
	b.VerifiedRecords = training.TrainingRecordCount(records)
	b.EvaluationRecords = len(records) - b.VerifiedRecords
	return b.Save()
}

func (b *Budget) complete(ctx context.Context, c TimedCompleter, request providers.CompletionRequest) (providers.Completion, error) {
	if err := ctx.Err(); err != nil {
		return providers.Completion{}, err
	}
	remaining := b.Limit - b.Used
	if remaining <= 0 {
		return providers.Completion{}, ErrTimeLimit
	}
	b.ActiveSince = time.Now()
	if err := b.Save(); err != nil {
		return providers.Completion{}, err
	}
	call, cancel := context.WithTimeoutCause(ctx, remaining, ErrTimeLimit)
	defer cancel()
	start := time.Now()
	// A killed process can't report a final duration. Bound the unreported
	// portion to one tick, and join the writer before the final atomic save.
	saved := make(chan error, 1)
	go func(snapshot Budget) {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-call.Done():
				saved <- nil
				return
			case now := <-ticker.C:
				elapsed := now.Sub(start)
				if elapsed >= remaining {
					continue
				}
				snapshot.ActiveSince = now
				snapshot.Used = b.Used + elapsed
				if c.Evaluation {
					snapshot.Evaluation = b.Evaluation + elapsed
				}
				if err := snapshot.Save(); err != nil {
					cancel()
					saved <- err
					return
				}
			}
		}
	}(*b)
	completion, err := c.ModelCompleter.Complete(call, request)
	elapsed := min(time.Since(start), remaining)
	cancel()
	if saveErr := <-saved; saveErr != nil {
		return providers.Completion{}, saveErr
	}
	if errors.Is(context.Cause(call), ErrTimeLimit) || elapsed == remaining {
		elapsed, err = remaining, ErrTimeLimit
	}
	b.ActiveSince = time.Time{}
	b.Used += elapsed
	if c.Evaluation {
		b.Evaluation += elapsed
	}
	c.Result.ProcessingTime, c.Result.EvaluationTime = b.Used, b.Evaluation
	if saveErr := b.Save(); saveErr != nil {
		return providers.Completion{}, saveErr
	}
	return completion, err
}
