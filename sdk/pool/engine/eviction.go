package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/maypok86/otter/v2"
)

// selectEvictionVictim uses LRU for a pure item cap. If memory also
// constrains placement, the same eviction must help relieve that pressure.
func selectEvictionVictim(reason string, req resman.PlanRequest, idle []string, m *resman.Manager) (string, string, error) {
	key, single, err := m.ReclaimCandidate(req, idle)
	switch {
	case errors.Is(err, resman.ErrNoCapacity):
		return "", "", ErrServerBusy
	case err != nil:
		return "", "", fmt.Errorf("select-eviction-victim: %w", err)
	case single:
		return key, "smallest-fit", nil
	case key != "":
		return key, "coldest-idle", nil
	case reason != "cap":
		// A concurrent release made room since Reserve failed.
		return "", "", nil
	case len(idle) == 0:
		return "", "", ErrServerBusy
	default:
		return idle[0], "coldest-idle", nil
	}
}

// evictOneIdle selects an idle pool entry to evict and waits for the
// eviction callback to release the reservation. Returns ErrServerBusy
// when no idle victim is available.
func (c *Pool[H]) evictOneIdle(ctx context.Context, newKey, reason string, req resman.PlanRequest) error {
	// A cap hit can coincide with memory pressure. Only stop at the first
	// idle entry when the request fits without reclaiming any memory.
	var capOnly bool
	if reason == "cap" {
		_, _, err := c.resman.ReclaimCandidate(req, nil)
		capOnly = err == nil
	}

	var victim string
	var idleColdestFirst []string
	for entry := range c.cache.Coldest() {
		if entry.Key == newKey {
			continue
		}
		if entry.Value.ActiveStreams() != 0 {
			continue
		}
		if capOnly {
			victim = entry.Key
			break
		}
		idleColdestFirst = append(idleColdestFirst, entry.Key)
	}

	if reason == "cap" {
		c.ticketsMu.Lock()
		hasRoom := int(c.itemsInPool.Load())+c.pendingLoads < c.maxItems
		c.ticketsMu.Unlock()
		if hasRoom {
			return nil
		}
	}

	victimSelectionMode := "coldest-idle"
	if victim == "" {
		var err error
		victim, victimSelectionMode, err = selectEvictionVictim(reason, req, idleColdestFirst, c.resman)
		if err != nil || victim == "" {
			return err
		}
	}

	c.log(ctx, "acquire",
		"status", "evict-before-load",
		"reason", reason,
		"selection", victimSelectionMode,
		"victim", victim,
		"items-in-pool", c.itemsInPool.Load(),
		"max-models-in-pool", c.maxItems,
	)

	metrics.AddPoolEvictBeforeLoad()
	metrics.AddPoolEviction(reason, victimSelectionMode)

	evictStart := time.Now()
	if err := c.InvalidateSync(ctx, victim); err != nil {
		if errors.Is(err, ErrModelInUse) {
			return fmt.Errorf("evict-one-idle: %w: %w", ErrServerBusy, err)
		}
		return fmt.Errorf("evict-one-idle: %w", err)
	}

	metrics.ObservePoolEvictWait(time.Since(evictStart))

	c.log(ctx, "acquire",
		"status", "evict-before-load-complete",
		"victim", victim,
		"items-in-pool", c.itemsInPool.Load(),
	)

	return nil
}

// idleUnloader lets handles whose direct Unload cancels work refuse eviction
// atomically with admission. A (false, nil) result means the handle is busy.
type idleUnloader interface {
	UnloadIfIdle(context.Context) (bool, error)
}

// eviction is the otter cache callback fired when a key is removed
// from the cache (TTL expiry, capacity overflow, explicit
// invalidation, or replacement). It unloads the handle, releases the
// reservation, and decrements the counter.
func (c *Pool[H]) eviction(event otter.DeletionEvent[string, H]) {
	const unloadTimeout = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), unloadTimeout)
	defer cancel()

	activeStreams := event.Value.ActiveStreams()
	c.log(ctx, "pool eviction", "key", event.Key, "cause", event.Cause.String(), "cause-code", int(event.Cause), "was-evicted", event.WasEvicted(), "active-streams", activeStreams)

	// A replacement event means this handle was already restored by an
	// earlier deletion callback and remains represented in the cache.
	if activeStreams > 0 && event.Cause == otter.CauseReplacement {
		c.log(ctx, "pool eviction skipped (replacement with active streams)", "key", event.Key, "active-streams", activeStreams)
		return
	}

	// ActiveStreams can change after a caller selects an idle victim. Recheck
	// in the callback so explicit invalidation has the same protection as
	// automatic eviction. The handle performs the authoritative final check for
	// the smaller race between this read and its shutdown lock.
	if activeStreams > 0 {
		err := fmt.Errorf("%w: key[%s] active-streams[%d]", ErrModelInUse, event.Key, activeStreams)
		c.restoreAfterFailedEviction(ctx, event, err)
		return
	}

	c.log(ctx, "pool eviction", "key", event.Key, "status", "unload-started", "active-streams", activeStreams)

	unloadStart := time.Now()

	var err error
	if h, ok := any(event.Value).(idleUnloader); ok {
		var started bool
		started, err = h.UnloadIfIdle(ctx)
		if !started && err == nil {
			err = fmt.Errorf("%w: key[%s]", ErrModelInUse, event.Key)
		}
	} else {
		err = event.Value.Unload(ctx)
	}
	if err != nil {
		metrics.ObservePoolUnloadDuration(event.Key, time.Since(unloadStart))
		c.restoreAfterFailedEviction(ctx, event, err)
		return
	}

	unloadDur := time.Since(unloadStart)
	metrics.ObservePoolUnloadDuration(event.Key, unloadDur)

	// Track the eviction reason as observed by the otter cache. The
	// "evict-before-load" path also fires this callback (via
	// Invalidate), so this counter is the union of TTL, replacement,
	// invalidation, and capacity-driven evictions.
	metrics.AddPoolEviction(otterCauseLabel(event.Cause), "")

	c.log(ctx, "pool eviction", "key", event.Key, "status", "unload-finished")

	metrics.ClearVRAM(event.Key)
	metrics.ClearPoolActiveStreams(event.Key)

	if c.releaseTicket(event.Key) {
		c.log(ctx, "pool eviction",
			"status", "reservation-released",
			"key", event.Key,
		)
		c.LogResmanUsage(ctx, "post-release", "key", event.Key)
	}

	c.PublishMetrics()
}

// restoreAfterFailedEviction puts a handle back in the cache while retaining
// its item count and resource reservation. Unload errors mean the engine must
// conservatively continue treating the model as resident.
func (c *Pool[H]) restoreAfterFailedEviction(ctx context.Context, event otter.DeletionEvent[string, H], err error) {
	c.ticketsMu.Lock()
	_, restored := c.cache.Set(event.Key, event.Value)
	c.evictionErrs[event.Key] = err
	if t := c.tickets[event.Key]; t != nil {
		c.tickets[event.Key] = &poolTicket{reservation: t.reservation, done: make(chan struct{})}
		t.err = err
		close(t.done)
	}
	c.ticketsMu.Unlock()

	c.log(ctx, "pool eviction",
		"key", event.Key,
		"status", "unload-failed-restored",
		"restored", restored,
		"ERROR", err,
	)
	c.PublishMetrics()
}

// otterCauseLabel maps the otter eviction cause to a metrics label.
func otterCauseLabel(cause otter.DeletionCause) string {
	switch cause {
	case otter.CauseExpiration:
		return "ttl"
	case otter.CauseOverflow:
		return "cap"
	case otter.CauseReplacement:
		return "replacement"
	case otter.CauseInvalidation:
		return "invalidation"
	default:
		return "unknown"
	}
}
