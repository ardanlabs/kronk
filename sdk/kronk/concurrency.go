package kronk

import (
	"context"
	"fmt"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

const streamChBuffer = 32

type nonStreamingFunc[T any] func(llama *model.Model) (T, error)

func nonStreaming[T any](ctx context.Context, krn *Kronk, f nonStreamingFunc[T]) (T, error) {
	var zero T

	mdl, err := krn.acquireAdmission(ctx)
	if err != nil {
		return zero, err
	}
	defer krn.releaseAdmission()

	return f(mdl)
}

// =============================================================================

type streamingFunc[T any] func(llama *model.Model) (<-chan T, error)
type errorFunc[T any] func(err error) T

func startStream[T, U any](ctx context.Context, krn *Kronk, f streamingFunc[T], ef errorFunc[U], forward func(<-chan T, chan<- U) error) (stream <-chan U, err error) {
	mdl, err := krn.acquireAdmission(ctx)
	if err != nil {
		return nil, err
	}

	// Startup can fail or panic before the forwarder owns the permit.
	defer func() {
		if stream == nil {
			krn.releaseAdmission()
		}
	}()

	source, err := f(mdl)
	if err != nil {
		return nil, err
	}

	out := make(chan U, streamChBuffer)
	go func() {
		// Model EOF signals cleanup. Release before exposing EOF to a caller
		// that may immediately evict this model for the next request.
		defer close(out)
		defer krn.releaseAdmission()
		var forwardErr error
		defer func() {
			if rec := recover(); rec != nil {
				forwardErr = fmt.Errorf("%v", rec)
			}
			if forwardErr != nil {
				for range source {
				}
				select {
				case out <- ef(forwardErr):
				case <-time.After(100 * time.Millisecond):
				}
			}
		}()
		forwardErr = forward(source, out)
	}()
	return out, nil
}

func sendMessage[T any](ctx context.Context, ch chan<- T, msg T) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case ch <- msg:
		return nil
	}
}

func streaming[T any](ctx context.Context, krn *Kronk, f streamingFunc[T], ef errorFunc[T]) (<-chan T, error) {
	return startStream(ctx, krn, f, ef, func(source <-chan T, out chan<- T) error {
		for msg := range source {
			if err := sendMessage(ctx, out, msg); err != nil {
				return err
			}
		}
		return nil
	})
}
