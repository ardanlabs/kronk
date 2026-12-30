package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/otel"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

// Handles such as Malina can stop accepting work after a terminal failure.
func handleReady(h loader.Handle) bool {
	r, ok := h.(interface{ Ready() bool })
	return !ok || r.Ready()
}

// Acquire returns the cached handle for req.Key, loading it if
// necessary. Concurrent calls for the same key are deduplicated via
// singleflight so only one Load runs at a time. If the previous handle is
// unloading, callers wait for its release or reuse it if eviction fails.
//
// The result is annotated with "hit", "miss", "dedup", "busy", or
// "error" metrics labels matching the prior pool behavior. Callers
// (Pool wrappers) typically log additional backend-specific fields
// after Acquire returns.
func (c *Pool[H]) Acquire(ctx context.Context, req loader.LoadRequest) (H, error) {
	var zero H
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	start := time.Now()
	ctx, span := otel.AddSpan(ctx, "pool-acquire")
	defer span.End()

	c.lifecycleMu.Lock()
	if c.shuttingDown {
		c.lifecycleMu.Unlock()
		return zero, ErrPoolClosed
	}
	entry, exists := c.cache.GetEntry(req.Key)
	c.lifecycleMu.Unlock()

	if exists && handleReady(entry.Value) {
		c.log(ctx, "acquire",
			"status", "cache-hit",
			"key", req.Key,
			"ttl-reset", c.ttl > 0,
			"expires-at", c.EntryExpiresAt(entry),
			"active-streams", entry.Value.ActiveStreams(),
		)
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		metrics.AddPoolAcquire("hit")
		metrics.ObservePoolAcquireDuration("hit", time.Since(start))
		span.SetAttributes(attribute.String("result", "hit"))
		return entry.Value, nil
	}

	c.log(ctx, "acquire",
		"status", "cache-miss",
		"key", req.Key,
	)

	// Use singleflight to prevent concurrent loads of the same key. The shared
	// load has a pool-owned lifetime; each caller independently stops waiting
	// when its request context is canceled.
	load := func() (any, error) {
		req := req // Prepared configuration belongs to this load attempt.
		loadCtx, finishLoad, err := c.beginLoad(ctx)
		if err != nil {
			return zero, err
		}
		defer finishLoad()

		if err := c.unloadRejected(loadCtx, req.Key); err != nil {
			return zero, fmt.Errorf("acquire: %w", err)
		}

		// Snapshot the ticket before checking the cache so a restoration
		// between the two can't leave us waiting on a fresh ticket.
		var timeout, recheck <-chan time.Time
		var busy bool
		for {
			t := c.ticket(req.Key)
			h, exists := c.cache.GetIfPresent(req.Key)
			if exists && handleReady(h) {
				return h, nil
			}

			// Only this flight can replace the key. Let active calls drain
			// before retiring the closed handle, then wait on its ticket.
			retiring := exists && !busy && h.ActiveStreams() == 0
			if retiring {
				t = c.invalidate(req.Key)
				recheck = nil
			}
			if t == nil {
				break
			}
			if timeout == nil {
				timeout = time.After(maxEvictionWait)
			}
			// Neither the last active call returning nor a concurrent TTL
			// refresh closes the ticket, so recheck those cases periodically.
			if !retiring && recheck == nil && (exists || c.ttl > 0) {
				recheck = time.Tick(10 * time.Millisecond)
			}
			select {
			case <-t.done:
				// The final idle check can race admission. Wait a tick before retrying.
				busy = errors.Is(t.err, ErrModelInUse)
				if retiring && t.err != nil && !busy {
					return zero, fmt.Errorf("acquire: retire closed handle: %w", t.err)
				}
			case <-recheck:
				busy = false
			case <-c.loadsCtx.Done():
				return zero, ErrPoolClosed
			case <-timeout:
				return zero, fmt.Errorf("acquire: timeout waiting for key[%s] to unload: %w", req.Key, ErrServerBusy)
			}
			if c.loadsCtx.Err() != nil {
				return zero, ErrPoolClosed
			}
		}

		if preparer, ok := c.loader.(loader.Preparer); ok {
			prepared, err := preparer.Prepare(loadCtx, req)
			if err != nil {
				metrics.AddPoolLoadFailure("plan")
				return zero, fmt.Errorf("acquire: prepare: %w", err)
			}
			req.Prepared = prepared
		}

		planReq, err := c.loader.Plan(loadCtx, req)
		if err != nil {
			metrics.AddPoolLoadFailure("plan")
			return zero, fmt.Errorf("acquire: plan: %w", err)
		}

		ticket, plan, err := c.reserveWithEviction(loadCtx, req.Key, planReq)
		if err != nil {
			return zero, fmt.Errorf("acquire: %w", err)
		}

		reservedArgs := append([]any{
			"status", "reserved",
			"key", req.Key,
		}, describePlan(plan)...)
		c.log(loadCtx, "acquire", reservedArgs...)
		c.LogResmanUsage(loadCtx, "post-reserve", "key", req.Key)

		h, err := c.loader.Load(loadCtx, req)
		if err != nil {
			c.ticketsMu.Lock()
			delete(c.loading, req.Key)
			c.resman.Release(ticket)
			c.pendingLoads--
			c.ticketsMu.Unlock()
			c.PublishMetrics()
			c.log(loadCtx, "acquire",
				"status", "load-failed-reservation-released",
				"key", req.Key,
				"ERROR", err,
			)
			c.LogResmanUsage(loadCtx, "post-failed-load", "key", req.Key)
			metrics.AddPoolLoadFailure("load")
			return zero, fmt.Errorf("acquire: %w", err)
		}

		if validator, ok := c.loader.(loader.Validator[H]); ok {
			if err := validator.Validate(loadCtx, req, h); err != nil {
				c.ticketsMu.Lock()
				delete(c.loading, req.Key)
				c.rejected[req.Key] = rejectedLoad{handle: h, reservation: ticket}
				c.ticketsMu.Unlock()
				c.PublishMetrics()

				unloadErr := c.unloadRejected(context.WithoutCancel(loadCtx), req.Key)
				status := "validation-failed-reservation-released"
				if unloadErr != nil {
					status = "validation-failed-cleanup-pending"
				}
				c.log(loadCtx, "acquire",
					"status", status,
					"key", req.Key,
					"ERROR", err,
					"unload-error", unloadErr,
				)
				c.LogResmanUsage(loadCtx, "post-failed-validation", "key", req.Key)
				metrics.AddPoolLoadFailure("validate")
				return zero, fmt.Errorf("acquire: validate loaded handle: %w", errors.Join(err, unloadErr))
			}
		}

		if accepted := c.storeLoaded(req.Key, ticket, h); !accepted {
			return zero, ErrPoolClosed
		}

		if entry, ok := c.cache.GetEntryQuietly(req.Key); ok {
			c.log(loadCtx, "acquire",
				"status", "cache-set",
				"key", req.Key,
				"expires-at", c.EntryExpiresAt(entry),
				"ttl", c.ttl.String(),
			)
		}

		return h, nil
	}

	sfStart := time.Now()
	var result H
	var err error
	var shared bool
	for range 2 {
		if err = ctx.Err(); err != nil {
			break
		}
		resultC := c.loadGroup.DoChan(req.Key, load)
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case r := <-resultC:
			err = r.Err
			shared = shared || r.Shared
		}
		if err != nil {
			break
		}

		// Even a lone waiter can race invalidation between publication and
		// delivery. Use the current ready entry or retry once.
		c.lifecycleMu.Lock()
		if c.shuttingDown {
			c.lifecycleMu.Unlock()
			err = ErrPoolClosed
			break
		}
		entry, ok := c.cache.GetEntryQuietly(req.Key)
		c.lifecycleMu.Unlock()
		if ok && handleReady(entry.Value) {
			if err = ctx.Err(); err != nil {
				break
			}
			result = entry.Value
			break
		}
		err = ErrServerBusy
	}

	if shared {
		metrics.ObservePoolSingleflightWait(time.Since(sfStart))
	}

	var acquireResult string
	switch {
	case err == nil && shared:
		acquireResult = "dedup"
		metrics.AddPoolAcquire("dedup")
	case err == nil:
		acquireResult = "miss"
		metrics.AddPoolAcquire("miss")
	case errors.Is(err, ErrServerBusy):
		acquireResult = "busy"
		metrics.AddPoolAcquire("busy")
	default:
		acquireResult = "error"
		metrics.AddPoolAcquire("error")
	}
	span.SetAttributes(attribute.String("result", acquireResult))
	metrics.ObservePoolAcquireDuration("miss", time.Since(start))

	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return zero, err
	}

	return result, nil
}

// reserveWithEviction reserves the request's memory footprint with the
// resource manager, evicting idle entries to free either the budget or
// the items-in-pool cap when necessary.
//
// On success it returns the ticket and the resolved plan, and the caller
// also holds an item slot (see tryReserveSlot). On failure
// it returns ErrServerBusy if no idle victims remain, or a wrapped
// error from the resource manager / context.
func (c *Pool[H]) reserveWithEviction(ctx context.Context, newKey string, req resman.PlanRequest) (resman.Ticket, resman.LoadPlan, error) {
	const maxAttempts = 64

	c.log(ctx, "reserve",
		"status", "begin",
		"key", newKey,
		"vram", HumanBytes(req.VRAMBytes),
		"ram", HumanBytes(req.RAMBytes),
		"devices", req.Devices,
		"items-in-pool", c.itemsInPool.Load(),
		"max-models-in-pool", c.maxItems,
	)

	// Reject infeasible reservations BEFORE evicting anything. Without
	// this check, a request whose footprint exceeds the total
	// configured budget (e.g. an over-spec'd context window) would
	// walk the eviction loop kicking out every loaded model in turn,
	// then fail with ErrServerBusy — leaving the user with no models
	// loaded and the pool empty. The reservation can only ever be
	// satisfied if its footprint fits inside the relevant budget when
	// nothing else is reserved.
	if err := c.checkRequestFitsBudget(newKey, req); err != nil {
		c.log(ctx, "reserve",
			"status", "infeasible",
			"key", newKey,
			"ERROR", err,
		)
		metrics.AddPoolLoadFailure("plan")
		metrics.AddResmanRejection("no_capacity")
		return resman.Ticket{}, resman.LoadPlan{}, fmt.Errorf("reserve: %w", err)
	}

	var hasSlot, reserved bool
	defer func() {
		if hasSlot && !reserved {
			c.releaseSlot()
		}
	}()

	for attempt := range maxAttempts {

		// Enforce the items-in-pool cap before attempting to reserve.
		// Even when budget allows, the cap bounds how many distinct
		// entries we keep in memory, including those still loading.
		if !hasSlot {
			hasSlot = c.tryReserveSlot()
		}
		if !hasSlot {
			c.log(ctx, "reserve",
				"status", "cap-hit",
				"key", newKey,
				"attempt", attempt,
				"items-in-pool", c.itemsInPool.Load(),
				"max-models-in-pool", c.maxItems,
			)
			if err := c.evictOneIdle(ctx, newKey, "cap", req); err != nil {
				c.log(ctx, "reserve",
					"status", "cap-evict-failed",
					"key", newKey,
					"ERROR", err,
				)
				metrics.AddPoolLoadFailure("evict")
				return resman.Ticket{}, resman.LoadPlan{}, err
			}
			continue
		}

		c.ticketsMu.Lock()
		ticket, plan, err := c.resman.Reserve(req)
		if err == nil {
			c.loading[newKey] = struct{}{}
		}
		c.ticketsMu.Unlock()
		if err == nil {
			c.PublishMetrics()
			c.log(ctx, "reserve",
				"status", "success",
				"key", newKey,
				"attempt", attempt,
			)
			reserved = true
			return ticket, plan, nil
		}

		// Track every Reserve failure as a resman rejection.
		// ErrNoCapacity rejections are common during eviction loops;
		// other classes indicate misconfiguration.
		metrics.AddResmanRejection(classifyResmanError(err))

		// Only ErrNoCapacity is recoverable via eviction.
		if !errors.Is(err, resman.ErrNoCapacity) {
			c.log(ctx, "reserve",
				"status", "fatal",
				"key", newKey,
				"attempt", attempt,
				"ERROR", err,
			)
			metrics.AddPoolLoadFailure("reserve")
			return resman.Ticket{}, resman.LoadPlan{}, fmt.Errorf("reserve: %w", err)
		}

		c.log(ctx, "reserve",
			"status", "no-capacity",
			"key", newKey,
			"attempt", attempt,
			"ERROR", err,
		)
		c.LogResmanUsage(ctx, "no-capacity", "key", newKey)

		if err := c.evictOneIdle(ctx, newKey, "budget", req); err != nil {
			c.log(ctx, "reserve",
				"status", "budget-evict-failed",
				"key", newKey,
				"ERROR", err,
			)
			metrics.AddPoolLoadFailure("evict")
			return resman.Ticket{}, resman.LoadPlan{}, err
		}
	}

	c.log(ctx, "reserve",
		"status", "gave-up",
		"key", newKey,
		"max-attempts", maxAttempts,
	)
	metrics.AddPoolLoadFailure("reserve")
	return resman.Ticket{}, resman.LoadPlan{}, fmt.Errorf("reserve: gave up after %d eviction attempts", maxAttempts)
}

// checkRequestFitsBudget returns a non-nil error when the request can
// never be satisfied given the manager's current configuration — i.e.
// it asks for more bytes than the relevant budget would hold even if
// every other reservation were released. The core must refuse to evict
// in that case; otherwise it would gut the cache for nothing.
func (c *Pool[H]) checkRequestFitsBudget(newKey string, req resman.PlanRequest) error {
	// Delegate the VRAM verdict to the resman so the feasibility check
	// runs the exact same placement logic Reserve will use — single
	// device, pinned, explicit tensor split, or auto-split across all
	// GPUs (llama.cpp's default for an unpinned multi-GPU load). Checking
	// only the largest single-device budget here would wrongly reject a
	// model that is meant to be split across several cards.
	if err := c.resman.VRAMFeasible(req); err != nil {
		return fmt.Errorf("request[%s] needs vram=%s: %w",
			newKey, HumanBytes(req.VRAMBytes), err)
	}

	if err := c.resman.RAMFeasible(req); err != nil {
		return fmt.Errorf("request[%s] needs ram=%s: %w", newKey, HumanBytes(req.RAMBytes), err)
	}

	return nil
}

// classifyResmanError maps a resman error to a metrics rejection
// reason label.
func classifyResmanError(err error) string {
	switch {
	case errors.Is(err, resman.ErrNoCapacity):
		return "no_capacity"
	case errors.Is(err, resman.ErrUnknownDevice):
		return "unknown_device"
	case errors.Is(err, resman.ErrInvalidPlan):
		return "invalid_plan"
	case errors.Is(err, resman.ErrDuplicateKey):
		return "duplicate_key"
	case errors.Is(err, resman.ErrNoGPUs):
		return "no_gpus"
	default:
		return "other"
	}
}
