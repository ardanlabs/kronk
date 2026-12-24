// Package engine is the generic, backend-agnostic engine that powers
// every Kronk model pool.
//
// IMPORTANT: this package is for backend authors only. Application
// code should not import sdk/pool/engine directly. Use the top-level
// facade in sdk/pool, which constructs the kronk + bucky pools and a
// shared resource manager for you.
//
// Pool[H loader.Handle] owns the cache, eviction policy, budget
// reservations, ticket bookkeeping, and concurrent-load deduplication.
// It is plugged with a backend-specific loader.Loader[H] that knows
// how to predict a model's footprint, materialize the handle, and
// surface per-handle observability data. Each backend ships a typed
// wrapper around it — sdk/kronk/pool.Pool for llama and
// sdk/bucky/pool.Pool for whisper — that pins the handle type, builds
// the right Loader, and exposes any backend-specific extras
// (e.g. AquireCustom, ModelConfig).
package engine

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/maypok86/otter/v2"
	"golang.org/x/sync/singleflight"
)

var (
	// ErrServerBusy is returned when the pool cannot make room for a new
	// entry because no idle pool entry is available to evict — either
	// every cached entry has active streams, or the cache is empty/in flux
	// and there is nothing to reclaim.
	ErrServerBusy = errors.New("server busy: no idle pool entry available to evict")

	// ErrModelInUse is returned when invalidation races with a request that
	// begins using the selected model.
	ErrModelInUse = errors.New("model has active streams")

	// ErrPoolClosed is returned when an acquisition begins after pool shutdown.
	ErrPoolClosed = errors.New("pool is shutting down")
)

// Config carries the non-generic settings used to construct a Pool.
//
// Loader is supplied as a separate argument to New so callers do not
// have to repeat the type parameter on Config.
type Config struct {
	// Log is the logger used for all core events. Required.
	Log applog.Logger

	// Resman is the resource manager the core charges reservations
	// against. Multiple cores can share one manager so a single
	// machine-wide budget covers every registered backend's pool.
	Resman *resman.Manager

	// MaxItems is the safety-net cap on the number of distinct entries
	// the core keeps, independent of the byte budget.
	MaxItems int

	// TTL is the duration an entry can live in the cache without being
	// accessed before the cache evicts it. Zero disables idle expiration.
	TTL time.Duration

	// Backend identifies this pool in metrics. Empty defaults to "unknown".
	Backend string
}

// Pool is the generic pool engine.
type Pool[H loader.Handle] struct {
	log          applog.Logger
	loader       loader.Loader[H]
	cache        *otter.Cache[string, H]
	itemsInPool  atomic.Int32
	maxItems     int
	ttl          time.Duration
	backend      string
	loadGroup    singleflight.Group
	resman       *resman.Manager
	lifecycleMu  sync.Mutex
	loadsCtx     context.Context
	cancelLoads  context.CancelFunc
	loads        sync.WaitGroup
	shuttingDown bool
	cleanup      chan struct{} // One shutdown worker can own rejected handles at a time.
	ticketsMu    sync.Mutex
	tickets      map[string]*poolTicket
	loading      map[string]struct{} // Reserved loads through validation; guarded by ticketsMu.
	pendingLoads int                 // Slots held by loads in progress or awaiting cleanup; guarded by ticketsMu.
	rejected     map[string]rejectedLoad
	evictionErrs map[string]error
}

type rejectedLoad struct {
	handle      loader.Handle
	reservation resman.Ticket
}

// A ticket's done channel identifies one eviction attempt. A failed attempt
// keeps the reservation but gives the restored entry a fresh channel.
type poolTicket struct {
	reservation resman.Ticket
	done        chan struct{}
	err         error // Published by closing done.
}

const maxEvictionWait = 60 * time.Second

// New constructs a Pool wired to the supplied loader. The caller owns
// the resource manager passed in cfg.Resman and is responsible for its
// lifecycle.
func New[H loader.Handle](cfg Config, l loader.Loader[H]) (*Pool[H], error) {
	if cfg.Log == nil {
		return nil, errors.New("engine: new: log is required")
	}
	if cfg.Resman == nil {
		return nil, errors.New("engine: new: resman is required")
	}
	if l == nil {
		return nil, errors.New("engine: new: loader is required")
	}
	if cfg.MaxItems <= 0 {
		return nil, errors.New("engine: new: max-items must be > 0")
	}
	if cfg.TTL < 0 {
		return nil, errors.New("engine: new: ttl must be >= 0")
	}

	loadsCtx, cancelLoads := context.WithCancel(context.Background())
	if cfg.Backend == "" {
		cfg.Backend = "unknown"
	}

	c := Pool[H]{
		log:          cfg.Log,
		loader:       l,
		maxItems:     cfg.MaxItems,
		ttl:          cfg.TTL,
		backend:      cfg.Backend,
		resman:       cfg.Resman,
		loadsCtx:     loadsCtx,
		cancelLoads:  cancelLoads,
		cleanup:      make(chan struct{}, 1),
		tickets:      make(map[string]*poolTicket),
		loading:      make(map[string]struct{}),
		rejected:     make(map[string]rejectedLoad),
		evictionErrs: make(map[string]error),
	}

	opt := otter.Options[string, H]{
		MaximumSize: cfg.MaxItems,
		OnDeletion:  c.eviction,
	}
	if cfg.TTL > 0 {
		opt.ExpiryCalculator = otter.ExpiryAccessing[string, H](cfg.TTL)
	}

	cache, err := otter.New(&opt)
	if err != nil {
		return nil, fmt.Errorf("engine: new: constructing cache: %w", err)
	}

	c.cache = cache

	metrics.SetPoolMaxItemsInPool(cfg.Backend, cfg.MaxItems)
	c.PublishMetrics()

	return &c, nil
}

// ResourceManager returns the manager the core reserves against.
func (c *Pool[H]) ResourceManager() *resman.Manager {
	return c.resman
}

// ItemsInPool reports how many entries are currently resident.
func (c *Pool[H]) ItemsInPool() int {
	return int(c.itemsInPool.Load())
}

// MaxItems reports the configured items-in-pool cap.
func (c *Pool[H]) MaxItems() int {
	return c.maxItems
}

// GetExisting returns the handle for key if it is currently cached,
// without creating one. A hit refreshes the idle timeout.
func (c *Pool[H]) GetExisting(key string) (H, bool) {
	return c.cache.GetIfPresent(key)
}

// Idle reports whether key is cached without active streams and whether the
// pool still tracks it, without refreshing its idle timeout. During eviction
// the key remains tracked but is not idle until restored. This is a snapshot;
// invalidation rechecks active use before unloading.
func (c *Pool[H]) Idle(key string) (idle, tracked bool) {
	entry, ok := c.cache.GetEntryQuietly(key)
	if !ok {
		return false, c.HasTicket(key)
	}

	return entry.Value.ActiveStreams() == 0, true
}

// Invalidate removes a single entry from the cache, triggering unload
// asynchronously through the eviction callback. The resource
// reservation may not be released by the time this returns; use
// InvalidateSync when a consistent post-eviction view is required.
func (c *Pool[H]) Invalidate(key string) {
	c.invalidate(key)
}

// Capture the eviction we're starting or joining. A new load can reuse the
// key before the waiter runs, so checking for key absence can miss completion.
func (c *Pool[H]) invalidate(key string) *poolTicket {
	c.ticketsMu.Lock()
	defer c.ticketsMu.Unlock()
	delete(c.evictionErrs, key)
	c.cache.Invalidate(key)
	return c.tickets[key]
}

// InvalidateSync invalidates a cache entry and waits for the eviction callback
// to release the underlying resource manager reservation. If the model becomes
// active or unloading fails, the entry and reservation are restored and the
// unload error is returned.
func (c *Pool[H]) InvalidateSync(ctx context.Context, key string) error {
	t := c.invalidate(key)
	if t == nil {
		return nil
	}

	select {
	case <-t.done:
		if t.err != nil {
			return fmt.Errorf("invalidate-sync: unload key[%s]: %w", key, t.err)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(maxEvictionWait):
		return fmt.Errorf("invalidate-sync: timeout waiting for key[%s] to unload", key)
	}
}

// Shutdown invalidates every entry, retries rejected loads' cleanup and waits
// for eviction callbacks to drain. The caller waits up to its deadline (45s by
// default). Cleanup continues if a load outlives that deadline.
func (c *Pool[H]) Shutdown(ctx context.Context) error {
	const shutdownTimeout = 45 * time.Second
	if _, exists := ctx.Deadline(); !exists {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, shutdownTimeout)
		defer cancel()
	}

	c.lifecycleMu.Lock()
	c.shuttingDown = true
	c.cancelLoads()
	c.lifecycleMu.Unlock()

	c.clearEvictionErrors()
	c.cache.InvalidateAll()

	// Even an already-canceled caller must start cleanup if nobody owns it.
	// Only wait on the caller's context when a previous worker is still busy.
	select {
	case c.cleanup <- struct{}{}:
	default:
		select {
		case c.cleanup <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	loadsDone := make(chan error, 1)
	go func() {
		defer func() { <-c.cleanup }()
		c.loads.Wait()

		// No load can modify rejected now. Give late handles a chance to
		// release their reservations even if the caller has stopped waiting.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		var errs []error
		for key := range c.rejected {
			err := cleanupCtx.Err()
			if err == nil {
				err = c.unloadRejected(cleanupCtx, key)
			}
			if err != nil {
				// The caller may have stopped waiting for loadsDone.
				c.log(cleanupCtx, "shutdown", "status", "cleanup-failed", "key", key, "ERROR", err)
				errs = append(errs, err)
			}
		}
		loadsDone <- errors.Join(errs...)
	}()

	select {
	case err := <-loadsDone:
		if err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
	case <-ctx.Done():
		return ctx.Err()
	}

	for c.itemsInPool.Load() > 0 {
		if err := c.retryIdleEvictions(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.NewTimer(100 * time.Millisecond).C:
		}
	}

	return nil
}

// beginLoad creates a context whose values come from the singleflight leader
// but whose cancellation is owned by the pool lifecycle. Callers may stop
// waiting without canceling a load shared by other callers.
func (c *Pool[H]) beginLoad(parent context.Context) (context.Context, func(), error) {
	c.lifecycleMu.Lock()
	defer c.lifecycleMu.Unlock()

	if c.shuttingDown {
		return nil, nil, ErrPoolClosed
	}

	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	stop := context.AfterFunc(c.loadsCtx, cancel)
	c.loads.Add(1)

	done := func() {
		stop()
		cancel()
		c.loads.Done()
	}

	return ctx, done, nil
}

// tryReserveSlot claims room under the items-in-pool cap for a new load.
// A load holds its slot until publication or successful cleanup.
func (c *Pool[H]) tryReserveSlot() bool {
	c.ticketsMu.Lock()
	defer c.ticketsMu.Unlock()

	if int(c.itemsInPool.Load())+c.pendingLoads >= c.maxItems {
		return false
	}
	c.pendingLoads++

	return true
}

func (c *Pool[H]) releaseSlot() {
	c.ticketsMu.Lock()
	defer c.ticketsMu.Unlock()
	c.pendingLoads--
}

// unloadRejected runs in the key's singleflight or after all loads drain.
// Never publish an unvalidated handle, even when unloading it fails.
func (c *Pool[H]) unloadRejected(ctx context.Context, key string) error {
	c.ticketsMu.Lock()
	r, ok := c.rejected[key]
	c.ticketsMu.Unlock()
	if !ok {
		return nil
	}

	if err := r.handle.Unload(ctx); err != nil {
		return fmt.Errorf("unload rejected key[%s]: %w", key, err)
	}

	c.ticketsMu.Lock()
	c.resman.Release(r.reservation)
	c.pendingLoads--
	delete(c.rejected, key)
	c.ticketsMu.Unlock()
	c.PublishMetrics()
	return nil
}

// storeLoaded publishes the handle or leaves it and its pending slot for
// Shutdown to clean up after all loads drain.
func (c *Pool[H]) storeLoaded(key string, ticket resman.Ticket, h H) bool {
	defer c.PublishMetrics()
	c.lifecycleMu.Lock()
	defer c.lifecycleMu.Unlock()

	c.ticketsMu.Lock()
	defer c.ticketsMu.Unlock()
	delete(c.loading, key)
	if c.shuttingDown {
		c.rejected[key] = rejectedLoad{handle: h, reservation: ticket}
		return false
	}
	c.tickets[key] = &poolTicket{reservation: ticket, done: make(chan struct{})}
	c.cache.Set(key, h)
	c.itemsInPool.Add(1)
	c.pendingLoads--

	return true
}

// Coldest returns an iterator that yields cached entries in LRU
// (coldest-first) order. Used by wrappers for ModelStatus listings.
func (c *Pool[H]) Coldest() iter.Seq[otter.Entry[string, H]] {
	return c.cache.Coldest()
}

// EntryExpiresAt reports when an entry will expire from inactivity. It
// returns the zero time when idle expiration is disabled.
func (c *Pool[H]) EntryExpiresAt(entry otter.Entry[string, H]) time.Time {
	if c.ttl == 0 {
		return time.Time{}
	}

	return entry.ExpiresAt()
}

// All returns a weakly consistent iterator over the current cached handles.
// Unlike Coldest, it does not run cache maintenance or hold the eviction-policy
// lock while the caller consumes the iterator.
func (c *Pool[H]) All() iter.Seq2[string, H] {
	return c.cache.All()
}

// Loader returns the loader bound to this core.
func (c *Pool[H]) Loader() loader.Loader[H] {
	return c.loader
}

// =============================================================================

func (c *Pool[H]) ticket(key string) *poolTicket {
	c.ticketsMu.Lock()
	defer c.ticketsMu.Unlock()
	return c.tickets[key]
}

func (c *Pool[H]) releaseTicket(key string) bool {
	c.ticketsMu.Lock()
	defer c.ticketsMu.Unlock()
	t := c.tickets[key]
	if t == nil {
		return false
	}

	// Both new callers and existing waiters must see the released budget
	// and updated item count before they can try another reservation.
	c.resman.Release(t.reservation)
	c.itemsInPool.Add(-1)
	delete(c.tickets, key)
	delete(c.evictionErrs, key)
	close(t.done)
	return true
}

func (c *Pool[H]) clearEvictionErrors() {
	c.ticketsMu.Lock()
	defer c.ticketsMu.Unlock()
	clear(c.evictionErrs)
}

// A canceled request can return before its native work finishes. Retry only
// entries restored because they were busy. The callback rechecks active use.
func (c *Pool[H]) retryIdleEvictions() error {
	c.ticketsMu.Lock()
	defer c.ticketsMu.Unlock()
	for key, err := range c.evictionErrs {
		if !errors.Is(err, ErrModelInUse) {
			return fmt.Errorf("shutdown: unload key[%s]: %w", key, err)
		}
		if h, ok := c.cache.GetIfPresent(key); ok && h.ActiveStreams() == 0 {
			delete(c.evictionErrs, key)
			c.cache.Invalidate(key)
		}
	}
	return nil
}

// HasTicket reports whether key has a published or evicting handle.
func (c *Pool[H]) HasTicket(key string) bool {
	return c.ticket(key) != nil
}

// StatusSnapshot returns coldest-first residents, this pool's reserved loads
// and shared resource usage. Snapshot both sides of publication together so a
// load cannot disappear or appear twice while a wrapper enriches its metadata.
func (c *Pool[H]) StatusSnapshot() ([]otter.Entry[string, H], []resman.LoadPlan, resman.Usage) {
	c.ticketsMu.Lock()
	defer c.ticketsMu.Unlock()
	entries := slices.Collect(c.cache.Coldest())
	usage := c.resman.Usage()
	loading := make([]resman.LoadPlan, 0, len(c.loading))
	for _, r := range usage.Reservations {
		if _, ok := c.loading[r.Key]; ok {
			loading = append(loading, r)
		}
	}
	return entries, loading, usage
}
