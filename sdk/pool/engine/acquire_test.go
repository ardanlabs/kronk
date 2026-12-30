package engine

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
)

type preparedHandle struct {
	activeStreams atomic.Int32
	streamChecks  atomic.Int32
	unloadCalls   atomic.Int32
	closed        atomic.Bool
	onReady       func()
	onStreamCheck func()
	unloadErr     error
	releaseUnload chan struct{}
}

func (h *preparedHandle) Ready() bool {
	if h.onReady != nil {
		h.onReady()
	}
	return !h.closed.Load()
}

func (h *preparedHandle) ActiveStreams() int {
	h.streamChecks.Add(1)
	if h.onStreamCheck != nil {
		h.onStreamCheck()
	}
	return int(h.activeStreams.Load())
}

func (h *preparedHandle) Unload(context.Context) error {
	h.unloadCalls.Add(1)
	if h.releaseUnload != nil {
		<-h.releaseUnload
	}
	return h.unloadErr
}

type preparedLoader struct {
	firstHandle  *preparedHandle
	ramBytes     int64
	prepareCalls int
	planPrepared any
	loadPrepared any
	handles      map[string]*preparedHandle
	validateErr  error
	loadStarted  chan struct{}
	releaseLoad  chan struct{}
	ignoreCancel bool
}

func (pl *preparedLoader) Prepare(context.Context, loader.LoadRequest) (any, error) {
	pl.prepareCalls++
	return new(int), nil
}

func (pl *preparedLoader) Plan(_ context.Context, req loader.LoadRequest) (resman.PlanRequest, error) {
	pl.planPrepared = req.Prepared
	return resman.PlanRequest{Key: req.Key, RAMBytes: max(1, pl.ramBytes)}, nil
}

func (pl *preparedLoader) Load(ctx context.Context, req loader.LoadRequest) (*preparedHandle, error) {
	pl.loadPrepared = req.Prepared
	if pl.loadStarted != nil {
		close(pl.loadStarted)
	}
	if pl.releaseLoad != nil {
		if pl.ignoreCancel {
			<-pl.releaseLoad
		} else {
			select {
			case <-pl.releaseLoad:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}

	h := &preparedHandle{}
	if pl.firstHandle != nil {
		h = pl.firstHandle
		pl.firstHandle = nil
	}
	if pl.handles != nil {
		pl.handles[req.Key] = h
	}

	return h, nil
}

func (*preparedLoader) Display(*preparedHandle, string) loader.Display {
	return loader.Display{}
}

func (pl *preparedLoader) Validate(context.Context, loader.LoadRequest, *preparedHandle) error {
	return pl.validateErr
}

func newTestResourceManager(t *testing.T) *resman.Manager {
	t.Helper()

	rm, err := resman.New(resman.Config{
		Snapshot:      resman.Snapshot{RAMBytes: 1024},
		BudgetPercent: 100,
		HeadroomBytes: -1,
	})
	if err != nil {
		t.Fatalf("resman.New: %v", err)
	}

	return rm
}

func TestAcquirePreparesRequestOnceForPlanAndLoad(t *testing.T) {
	pl := &preparedLoader{}
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   newTestResourceManager(t),
		MaxItems: 1,
		TTL:      time.Minute,
	}, pl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := p.Acquire(context.Background(), loader.LoadRequest{ModelID: "model", Key: "model"}); err != nil {
		t.Fatalf("Acquire: %v", err)
	}

	if pl.prepareCalls != 1 {
		t.Errorf("prepare calls: got %d, want 1", pl.prepareCalls)
	}
	if pl.planPrepared == nil {
		t.Fatal("Plan prepared value: got nil, want non-nil")
	}
	if pl.planPrepared != pl.loadPrepared {
		t.Error("prepared value differs between Plan and Load")
	}
}

func TestAcquireValidationFailureUnloadsAndReleases(t *testing.T) {
	wantErr := errors.New("backend memory exhausted")
	pl := &preparedLoader{
		handles:     make(map[string]*preparedHandle),
		validateErr: wantErr,
	}
	rm := newTestResourceManager(t)
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   rm,
		MaxItems: 1,
	}, pl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	_, err = p.Acquire(context.Background(), loader.LoadRequest{ModelID: "model", Key: "model"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Acquire error: got %v, want %v", err, wantErr)
	}
	if got := pl.handles["model"].unloadCalls.Load(); got != 1 {
		t.Errorf("Unload calls: got %d, want 1", got)
	}
	if got := len(rm.Usage().Reservations); got != 0 {
		t.Errorf("Reservations: got %d, want 0", got)
	}
	if _, exists := p.cache.GetIfPresent("model"); exists {
		t.Error("cache contains handle after validation failure")
	}

	pl.validateErr = nil
	if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: "other", Key: "other"}); err != nil {
		t.Fatalf("Acquire after validation failure: %v", err)
	}
	if err := p.InvalidateSync(t.Context(), "other"); err != nil {
		t.Fatal(err)
	}
}

func TestRejectedHandleCleanup(t *testing.T) {
	validateErr := errors.New("validation failed")
	unloadErr := errors.New("unload failed")
	req := loader.LoadRequest{ModelID: "model", Key: "model"}

	for _, retry := range []string{"acquire", "shutdown"} {
		t.Run(retry, func(t *testing.T) {
			first := &preparedHandle{unloadErr: unloadErr}
			pl := &preparedLoader{firstHandle: first, validateErr: validateErr, ramBytes: 100}
			rm := newTestResourceManager(t)
			p, err := New(Config{
				Log:      func(context.Context, string, ...any) {},
				Resman:   rm,
				MaxItems: 1,
			}, pl)
			if err != nil {
				t.Fatal(err)
			}

			h, err := p.Acquire(t.Context(), req)
			if h != nil || !errors.Is(err, validateErr) || !errors.Is(err, unloadErr) {
				t.Fatalf("Acquire: got %v, %v, want no handle and both errors", h, err)
			}
			if _, ok := p.GetExisting(req.Key); ok {
				t.Fatal("rejected handle published")
			}
			if entries, loading, _ := p.StatusSnapshot(); len(entries)+len(loading) != 0 {
				t.Error("rejected handle reported as resident or loading")
			}
			if got := rm.Usage().RAMUsed; got != 100 {
				t.Errorf("RAM after rejection: got %d, want 100", got)
			}

			pl.validateErr = nil
			// There is enough RAM for another load, but no free item slot.
			if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: "other", Key: "other"}); !errors.Is(err, ErrServerBusy) {
				t.Fatalf("other key: got %v, want ErrServerBusy", err)
			}

			switch retry {
			case "acquire":
				h, err = p.Acquire(t.Context(), req)
			case "shutdown":
				err = p.Shutdown(t.Context())
			}
			if h != nil || !errors.Is(err, unloadErr) || first.unloadCalls.Load() != 2 {
				t.Fatalf("retry: got %v, %v, unloads %d, want no handle and second unload failure", h, err, first.unloadCalls.Load())
			}
			if got := rm.Usage().RAMUsed; got != 100 {
				t.Fatalf("RAM after failed retry: got %d, want 100", got)
			}

			first.unloadErr = nil
			if retry == "acquire" {
				h, err = p.Acquire(t.Context(), req)
				if err != nil || h == nil || h == first || first.unloadCalls.Load() != 3 {
					t.Fatalf("Acquire: got %v, %v, want replacement after successful cleanup", h, err)
				}
			}
			if err := p.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := rm.Usage().RAMUsed; got != 0 || first.unloadCalls.Load() != 3 {
				t.Errorf("shutdown: got RAM %d, unloads %d, want 0 and 3", got, first.unloadCalls.Load())
			}
		})
	}
}

func newUnloadPool(t *testing.T, pl *preparedLoader, ttl time.Duration) (*Pool[*preparedHandle], loader.LoadRequest) {
	t.Helper()
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   newTestResourceManager(t),
		MaxItems: 2,
		TTL:      ttl,
	}, pl)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.cache.StopAllGoroutines() })
	req := loader.LoadRequest{ModelID: "a", Key: "a"}
	if _, err := p.Acquire(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	return p, req
}

func TestAcquireDuringTTLRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pl := &preparedLoader{}
		p, err := New(Config{
			Log:      func(context.Context, string, ...any) {},
			Resman:   newTestResourceManager(t),
			MaxItems: 1,
			TTL:      2 * time.Minute,
		}, pl)
		if err != nil {
			t.Fatal(err)
		}
		defer p.cache.StopAllGoroutines()

		// Model the gap between a miss at expiry and an earlier read
		// extending the same entry's TTL. No eviction closes the ticket.
		req := loader.LoadRequest{ModelID: "a", Key: "a"}
		p.tickets[req.Key] = &poolTicket{done: make(chan struct{})}
		old := &preparedHandle{}
		go func() {
			synctest.Wait()
			p.cache.Set(req.Key, old)
		}()

		start := time.Now()
		got, err := p.Acquire(t.Context(), req)
		if err != nil || got != old {
			t.Fatalf("Acquire: got %p, %v, want refreshed handle %p, nil", got, err, old)
		}
		if elapsed := time.Since(start); elapsed >= time.Second {
			t.Errorf("Acquire waited %v for a refreshed handle", elapsed)
		}
		if pl.prepareCalls != 0 || old.unloadCalls.Load() != 0 {
			t.Error("refresh should not load or unload a model")
		}
	})
}

func TestAcquireDuringUnload(t *testing.T) {
	for _, tt := range []struct {
		name      string
		ttl       time.Duration
		full      bool
		closed    bool
		draining  bool
		unloadErr error
	}{
		{name: "invalidate"},
		{name: "closed handle", closed: true},
		{name: "closed handle draining", closed: true, draining: true},
		{name: "closed handle unload failed", closed: true, unloadErr: errors.New("unload failed")},
		{name: "expired", ttl: time.Second},
		{name: "at item cap", full: true},
		{name: "restored", unloadErr: errors.New("unload failed")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				old := &preparedHandle{unloadErr: tt.unloadErr, releaseUnload: make(chan struct{})}
				pl := &preparedLoader{firstHandle: old}
				p, req := newUnloadPool(t, pl, tt.ttl)
				items := 1
				if tt.full {
					if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: "b", Key: "b"}); err != nil {
						t.Fatal(err)
					}
					items++
				}

				switch {
				case tt.closed:
					old.closed.Store(true)
					if tt.draining {
						old.activeStreams.Store(1)
					}
				case tt.ttl > 0:
					synctest.Sleep(tt.ttl)
				default:
					p.Invalidate(req.Key)
				}

				type result struct {
					h   *preparedHandle
					err error
				}
				results := make(chan result, 3)
				acquire := func(ctx context.Context) {
					h, err := p.Acquire(ctx, req)
					results <- result{h, err}
				}
				ctx, cancel := context.WithCancel(t.Context())
				go acquire(ctx)
				synctest.Wait()
				if _, loading, _ := p.StatusSnapshot(); len(loading) != 0 {
					t.Errorf("during unload: got loading %v, want none", loading)
				}
				go acquire(t.Context())
				go acquire(t.Context())
				synctest.Wait()
				cancel()
				synctest.Wait()
				if len(results) != 1 || pl.prepareCalls != items {
					t.Errorf("before release: got %d results and %d preparations, want only the cancellation and %d preparations", len(results), pl.prepareCalls, items)
				}
				if tt.draining {
					if old.unloadCalls.Load() != 0 {
						t.Error("unloaded handle while still active")
					}
					old.activeStreams.Store(0)
				}
				close(old.releaseUnload)
				if got := <-results; !errors.Is(got.err, context.Canceled) {
					t.Fatalf("first Acquire: got %v, want context.Canceled", got.err)
				}

				first, second := <-results, <-results
				switch {
				case tt.closed && tt.unloadErr != nil:
					if !errors.Is(first.err, tt.unloadErr) || !errors.Is(second.err, tt.unloadErr) || first.h != nil || second.h != nil {
						t.Fatalf("expected unload failure without a handle, got %+v and %+v", first, second)
					}
				case first.err != nil || second.err != nil || first.h != second.h || first.h == nil:
					t.Fatalf("expected one shared handle, got %+v and %+v", first, second)
				case (first.h == old) != (tt.unloadErr != nil):
					t.Errorf("reused old handle: %t, unload error: %v", first.h == old, tt.unloadErr)
				}
				if got := old.unloadCalls.Load(); got != 1 {
					t.Errorf("Unload calls: got %d, want 1", got)
				}
				if u := p.ResourceManager().Usage(); len(u.Reservations) != items || u.RAMUsed != int64(items) || p.ItemsInPool() != items {
					t.Errorf("got %d items and usage %+v, want %d resident models", p.ItemsInPool(), u, items)
				}
			})
		})
	}
}

func TestAcquireCanceledDuringReadiness(t *testing.T) {
	h := &preparedHandle{}
	pl := &preparedLoader{firstHandle: h}
	p, err := New(Config{Log: func(context.Context, string, ...any) {}, Resman: newTestResourceManager(t), MaxItems: 1}, pl)
	if err != nil {
		t.Fatal(err)
	}
	req := loader.LoadRequest{Key: "model"}
	for _, path := range []string{"publication", "cache hit"} {
		ctx, cancel := context.WithCancel(t.Context())
		h.onReady = cancel
		if got, err := p.Acquire(ctx, req); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("%s: got %p, %v, want nil, canceled", path, got, err)
		}
		cancel()
	}
	if pl.prepareCalls != 1 || h.unloadCalls.Load() != 0 {
		t.Error("canceled waiters should leave the shared handle resident")
	}
	if err := p.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireAlreadyCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		warm := &preparedHandle{}
		pl := &preparedLoader{firstHandle: warm}
		p, err := New(Config{Log: func(context.Context, string, ...any) {}, Resman: newTestResourceManager(t), MaxItems: 1}, pl)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Acquire(t.Context(), loader.LoadRequest{Key: "warm"}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		for _, key := range []string{"warm", "cold"} {
			if h, err := p.Acquire(ctx, loader.LoadRequest{Key: key}); h != nil || !errors.Is(err, context.Canceled) {
				t.Errorf("Acquire %s: got %p, %v, want nil, canceled", key, h, err)
			}
		}
		synctest.Wait()
		if h, ok := p.GetExisting("warm"); !ok || h != warm || warm.unloadCalls.Load() != 0 || pl.prepareCalls != 1 {
			t.Error("canceled caller displaced the warm handle or started another load")
		}
		if err := p.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestAcquireAfterInvalidatedFlight(t *testing.T) {
	loadErr := errors.New("replacement failed validation")
	for _, tt := range []struct {
		name            string
		validateErr     error
		invalidateAgain bool
		waiters         int
		wantErr         error
		wantItems       int
	}{
		{name: "single replacement", wantItems: 1},
		{name: "single replacement invalidated", invalidateAgain: true, wantErr: ErrServerBusy},
		{name: "shared replacement", waiters: 2, wantItems: 1},
		{name: "replacement fails", waiters: 2, validateErr: loadErr, wantErr: loadErr},
		{name: "replacement invalidated", waiters: 2, invalidateAgain: true, wantErr: ErrServerBusy},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Pause after publication, before singleflight delivers the handle.
				resume := make(chan struct{})
				log := func(_ context.Context, event string, args ...any) {
					if event == "acquire" && len(args) >= 2 && args[1] == "cache-set" {
						<-resume
					}
				}
				old := &preparedHandle{}
				pl := &preparedLoader{firstHandle: old}
				rm := newTestResourceManager(t)
				p, err := New(Config{Log: log, Resman: rm, MaxItems: 1}, pl)
				if err != nil {
					t.Fatal(err)
				}

				ctx := t.Context()
				req := loader.LoadRequest{ModelID: "a", Key: "a"}
				type result struct {
					h   *preparedHandle
					err error
				}
				results := make(chan result, 1+tt.waiters)
				acquire := func() {
					h, err := p.Acquire(ctx, req)
					results <- result{h, err}
				}
				go acquire()
				synctest.Wait()
				if err := p.InvalidateSync(ctx, req.Key); err != nil {
					t.Fatal(err)
				}
				if old.unloadCalls.Load() != 1 || len(results) != 0 {
					t.Fatal("expected the first handle unloaded before Acquire returned")
				}

				// Hold the replacement open until any extra waiters can join it.
				pl.validateErr = tt.validateErr
				pl.releaseLoad = make(chan struct{})
				for range tt.waiters {
					go acquire()
				}
				synctest.Wait()
				resume <- struct{}{}
				synctest.Wait()
				close(pl.releaseLoad)
				if tt.invalidateAgain {
					synctest.Wait()
					if err := p.InvalidateSync(ctx, req.Key); err != nil {
						t.Fatal(err)
					}
				}
				close(resume)

				for range 1 + tt.waiters {
					got := <-results
					if !errors.Is(got.err, tt.wantErr) {
						t.Fatalf("Acquire: got %v, want %v", got.err, tt.wantErr)
					}
					current, ok := p.GetExisting(req.Key)
					if got.h == old || got.h != current || ok != (tt.wantErr == nil) {
						t.Fatalf("Acquire: got %p, current %p, unloaded %p", got.h, current, old)
					}
				}
				if pl.prepareCalls != 2 {
					t.Errorf("preparations: got %d, want 2", pl.prepareCalls)
				}
				if got := len(rm.Usage().Reservations); got != tt.wantItems || p.ItemsInPool() != tt.wantItems {
					t.Errorf("got %d reservations and %d items, want %d each", got, p.ItemsInPool(), tt.wantItems)
				}
				if err := p.Shutdown(ctx); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}

func TestAcquireDuringUnloadForBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old := &preparedHandle{releaseUnload: make(chan struct{})}
		p, req := newUnloadPool(t, &preparedLoader{firstHandle: old, ramBytes: 600}, 0)
		results := make(chan error, 2)
		acquire := func(r loader.LoadRequest) {
			_, err := p.Acquire(t.Context(), r)
			results <- err
		}
		go acquire(loader.LoadRequest{ModelID: "b", Key: "b"})
		synctest.Wait()
		go acquire(req)
		synctest.Wait()
		if old.unloadCalls.Load() != 1 || len(results) != 0 {
			t.Error("expected both acquisitions to wait for a to unload")
		}
		close(old.releaseUnload)

		// Only one reservation fits. The loser may see the winner still
		// loading (busy) or already cached (eligible for eviction).
		for range 2 {
			if err := <-results; err != nil && !errors.Is(err, ErrServerBusy) {
				t.Errorf("Acquire: %v", err)
			}
		}
		if u := p.ResourceManager().Usage(); len(u.Reservations) != 1 || u.RAMUsed != 600 || p.ItemsInPool() != 1 {
			t.Errorf("got %d items and usage %+v, want one 600-byte model", p.ItemsInPool(), u)
		}
	})
}

func TestAcquireDuringUnloadTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old := &preparedHandle{releaseUnload: make(chan struct{})}
		p, req := newUnloadPool(t, &preparedLoader{firstHandle: old}, 0)
		defer close(old.releaseUnload)
		p.Invalidate(req.Key)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := p.Acquire(ctx, req); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Acquire: got %v, want deadline exceeded", err)
		}
		if _, err := p.Acquire(t.Context(), req); !errors.Is(err, ErrServerBusy) {
			t.Fatalf("Acquire: got %v, want ErrServerBusy", err)
		}
	})
}

func TestAcquireDuringUnloadShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old := &preparedHandle{releaseUnload: make(chan struct{})}
		pl := &preparedLoader{firstHandle: old}
		p, req := newUnloadPool(t, pl, 0)
		p.Invalidate(req.Key)
		acquired := make(chan error, 1)
		go func() {
			_, err := p.Acquire(t.Context(), req)
			acquired <- err
		}()
		synctest.Wait()
		shutdown := make(chan error, 1)
		go func() { shutdown <- p.Shutdown(t.Context()) }()
		synctest.Wait()
		if len(acquired) != 1 || len(shutdown) != 0 {
			t.Error("expected shutdown to interrupt acquisition and wait for unload")
		}
		close(old.releaseUnload)
		if err := <-acquired; !errors.Is(err, ErrPoolClosed) {
			t.Errorf("Acquire: got %v, want ErrPoolClosed", err)
		}
		if err := <-shutdown; err != nil {
			t.Fatal(err)
		}
		if pl.prepareCalls != 1 || p.ItemsInPool() != 0 || p.ResourceManager().Usage().RAMUsed != 0 {
			t.Error("shutdown should release the original reservation without preparing another load")
		}
	})
}

func TestAcquireForeignReservation(t *testing.T) {
	rm := newTestResourceManager(t)
	ticket, _, err := rm.Reserve(resman.PlanRequest{Key: "a", RAMBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer rm.Release(ticket)
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   rm,
		MaxItems: 1,
	}, &preparedLoader{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: "a", Key: "a"}); !errors.Is(err, resman.ErrDuplicateKey) {
		t.Fatalf("Acquire: got %v, want ErrDuplicateKey", err)
	}

	if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: "b", Key: "b"}); err != nil {
		t.Fatalf("Acquire after reservation failure: %v", err)
	}
	if err := p.InvalidateSync(t.Context(), "b"); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireCallerCancellationDoesNotCancelSharedLoad(t *testing.T) {
	pl := &preparedLoader{
		loadStarted: make(chan struct{}),
		releaseLoad: make(chan struct{}),
	}
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   newTestResourceManager(t),
		MaxItems: 1,
	}, pl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := p.Acquire(ctx, loader.LoadRequest{ModelID: "model", Key: "model"})
		first <- err
	}()
	<-pl.loadStarted

	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("first Acquire error: got %v, want %v", err, context.Canceled)
	}

	second := make(chan error, 1)
	go func() {
		_, err := p.Acquire(context.Background(), loader.LoadRequest{ModelID: "model", Key: "model"})
		second <- err
	}()
	close(pl.releaseLoad)

	if err := <-second; err != nil {
		t.Fatalf("second Acquire: %v", err)
	}
}

func TestShutdownRejectsLoadCompletingAfterShutdown(t *testing.T) {
	t.Run("deadline during load", func(t *testing.T) { testLateLoadCleanup(t, false) })
	t.Run("already canceled", func(t *testing.T) { testLateLoadCleanup(t, true) })
}

func testLateLoadCleanup(t *testing.T, canceled bool) {
	synctest.Test(t, func(t *testing.T) {
		h := &preparedHandle{}
		pl := &preparedLoader{firstHandle: h, releaseLoad: make(chan struct{}), ignoreCancel: true}
		rm := newTestResourceManager(t)
		p, err := New(Config{Log: func(context.Context, string, ...any) {}, Resman: rm, MaxItems: 1}, pl)
		if err != nil {
			t.Fatal(err)
		}
		acquired := make(chan error, 1)
		go func() {
			_, err := p.Acquire(t.Context(), loader.LoadRequest{Key: "late"})
			acquired <- err
		}()
		synctest.Wait()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		want := context.DeadlineExceeded
		if canceled {
			cancel()
			want = context.Canceled
		}
		if err := p.Shutdown(ctx); !errors.Is(err, want) {
			t.Fatalf("Shutdown: got %v, want %v", err, want)
		}
		close(pl.releaseLoad)
		if err := <-acquired; !errors.Is(err, ErrPoolClosed) {
			t.Fatalf("Acquire: got %v, want ErrPoolClosed", err)
		}
		synctest.Wait()
		if p.ItemsInPool() != 0 || p.pendingLoads != 0 || len(rm.Usage().Reservations) != 0 || h.unloadCalls.Load() != 1 {
			t.Error("late load was not cleaned up after the shutdown deadline")
		}
		if _, err := p.Acquire(t.Context(), loader.LoadRequest{Key: "other"}); !errors.Is(err, ErrPoolClosed) {
			t.Fatalf("Acquire after Shutdown: got %v, want ErrPoolClosed", err)
		}
	})
}

func TestShutdownKeepsLateLoadPrivate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		unloadErr := errors.New("unload failed")
		var logged bool
		log := func(_ context.Context, event string, args ...any) {
			if event == "shutdown" && len(args) == 6 && args[1] == "cleanup-failed" && args[3] == "late" {
				err, ok := args[5].(error)
				logged = ok && errors.Is(err, unloadErr)
			}
		}
		h := &preparedHandle{unloadErr: unloadErr}
		pl := &preparedLoader{firstHandle: h, releaseLoad: make(chan struct{}), ignoreCancel: true}
		rm := newTestResourceManager(t)
		p, err := New(Config{Log: log, Resman: rm, MaxItems: 1}, pl)
		if err != nil {
			t.Fatal(err)
		}
		acquired := make(chan error, 1)
		go func() {
			_, err := p.Acquire(t.Context(), loader.LoadRequest{Key: "late"})
			acquired <- err
		}()
		synctest.Wait()
		shutdown := make(chan error, 1)
		go func() { shutdown <- p.Shutdown(t.Context()) }()
		synctest.Wait()
		close(pl.releaseLoad)
		if err := <-acquired; !errors.Is(err, ErrPoolClosed) {
			t.Fatalf("Acquire: got %v, want ErrPoolClosed", err)
		}
		if err := <-shutdown; !errors.Is(err, unloadErr) {
			t.Fatalf("Shutdown: got %v, want unload failure", err)
		}
		if _, ok := p.GetExisting("late"); ok || p.ItemsInPool() != 0 || rm.Usage().RAMUsed != 1 {
			t.Fatal("late load must remain private and charged after failed cleanup")
		}

		// A detached worker must report failures even after its caller leaves.
		logged = false
		h.releaseUnload = make(chan struct{})
		deadline, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		if err := p.Shutdown(deadline); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("detached Shutdown: got %v, want deadline", err)
		}
		close(h.releaseUnload)
		synctest.Wait()
		if !logged || rm.Usage().RAMUsed != 1 || p.pendingLoads != 1 {
			t.Error("detached cleanup must log the failure and retain the reservation")
		}

		// The backend can outlive the next retry's deadline. A second retry
		// must join cleanup rather than unload the same handle twice.
		h.unloadErr = nil
		h.releaseUnload = make(chan struct{})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := p.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("blocked Shutdown: got %v, want deadline", err)
		}
		go func() { shutdown <- p.Shutdown(t.Context()) }()
		synctest.Wait()
		if h.unloadCalls.Load() != 3 || rm.Usage().RAMUsed != 1 || p.pendingLoads != 1 {
			t.Error("overlapping shutdown retried unload or released capacity early")
		}
		close(h.releaseUnload)
		if err := <-shutdown; err != nil {
			t.Fatal(err)
		}
		if h.unloadCalls.Load() != 3 || len(rm.Usage().Reservations) != 0 || p.pendingLoads != 0 {
			t.Error("shutdown did not release the pending load exactly once")
		}
	})
}

func TestShutdownWaitsForActiveStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &preparedHandle{}
		p, _ := newUnloadPool(t, &preparedLoader{firstHandle: h}, 0)
		h.activeStreams.Store(1)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := p.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Shutdown while active: got %v, want deadline", err)
		}

		shutdown := make(chan error, 1)
		go func() { shutdown <- p.Shutdown(t.Context()) }()
		synctest.Sleep(time.Second)
		if len(shutdown) != 0 || h.unloadCalls.Load() != 0 || p.resman.Usage().RAMUsed != 1 {
			t.Fatal("shutdown must wait and retain the active model's reservation")
		}

		h.activeStreams.Store(0)
		if err := <-shutdown; err != nil {
			t.Fatal(err)
		}
		if h.unloadCalls.Load() != 1 || p.ItemsInPool() != 0 || len(p.resman.Usage().Reservations) != 0 {
			t.Error("shutdown must unload the drained model and release its reservation exactly once")
		}
	})
}

func TestShutdownReportsUnloadFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &preparedHandle{unloadErr: errors.New("unload failed")}
		p, _ := newUnloadPool(t, &preparedLoader{firstHandle: h}, 0)
		if err := p.Shutdown(t.Context()); !errors.Is(err, h.unloadErr) {
			t.Fatalf("Shutdown: got %v, want %v", err, h.unloadErr)
		}
		if h.unloadCalls.Load() != 1 || p.resman.Usage().RAMUsed != 1 {
			t.Error("shutdown must retain the reservation without retrying an unload failure")
		}
	})
}

func TestInvalidateSyncRestoresHandleWhenUnloadFails(t *testing.T) {
	wantErr := errors.New("unload failed")
	pl := &preparedLoader{handles: make(map[string]*preparedHandle)}
	rm := newTestResourceManager(t)
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   rm,
		MaxItems: 1,
	}, pl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const key = "model"
	if _, err := p.Acquire(context.Background(), loader.LoadRequest{ModelID: key, Key: key}); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	pl.handles[key].unloadErr = wantErr

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.InvalidateSync(ctx, key); !errors.Is(err, wantErr) {
		t.Fatalf("InvalidateSync error: got %v, want %v", err, wantErr)
	}
	if _, exists := p.GetExisting(key); !exists {
		t.Error("cache entry: got missing after unload failure, want restored")
	}
	if got := p.ItemsInPool(); got != 1 {
		t.Errorf("ItemsInPool: got %d, want 1", got)
	}
	if got := len(rm.Usage().Reservations); got != 1 {
		t.Errorf("Reservations: got %d, want 1", got)
	}

	pl.handles[key].unloadErr = nil
	if err := p.InvalidateSync(ctx, key); err != nil {
		t.Fatalf("second InvalidateSync: %v", err)
	}
	if got := p.ItemsInPool(); got != 0 {
		t.Errorf("ItemsInPool after successful retry: got %d, want 0", got)
	}
	if got := len(rm.Usage().Reservations); got != 0 {
		t.Errorf("Reservations after successful retry: got %d, want 0", got)
	}
}

func TestInvalidateSyncRestoresActiveHandle(t *testing.T) {
	pl := &preparedLoader{handles: make(map[string]*preparedHandle)}
	rm := newTestResourceManager(t)
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   rm,
		MaxItems: 1,
	}, pl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const key = "model"
	if _, err := p.Acquire(context.Background(), loader.LoadRequest{ModelID: key, Key: key}); err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	pl.handles[key].activeStreams.Store(1)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.InvalidateSync(ctx, key); !errors.Is(err, ErrModelInUse) {
		t.Fatalf("InvalidateSync error: got %v, want %v", err, ErrModelInUse)
	}
	if got := pl.handles[key].unloadCalls.Load(); got != 0 {
		t.Errorf("Unload calls: got %d, want 0", got)
	}
	if _, exists := p.GetExisting(key); !exists {
		t.Error("cache entry: got missing while active, want restored")
	}
	if got := p.ItemsInPool(); got != 1 {
		t.Errorf("ItemsInPool: got %d, want 1", got)
	}
	if got := len(rm.Usage().Reservations); got != 1 {
		t.Errorf("Reservations: got %d, want 1", got)
	}

	pl.handles[key].activeStreams.Store(0)
	if err := p.InvalidateSync(ctx, key); err != nil {
		t.Fatalf("second InvalidateSync: %v", err)
	}
}

// gatedLoader holds every load open until gate is closed.
type gatedLoader struct {
	started atomic.Int32
	gate    chan struct{}
	loadErr error
}

func (*gatedLoader) Plan(_ context.Context, req loader.LoadRequest) (resman.PlanRequest, error) {
	return resman.PlanRequest{Key: req.Key, RAMBytes: 1}, nil
}

func (gl *gatedLoader) Load(context.Context, loader.LoadRequest) (*preparedHandle, error) {
	gl.started.Add(1)
	<-gl.gate
	if gl.loadErr != nil {
		return nil, gl.loadErr
	}
	return &preparedHandle{}, nil
}

func (*gatedLoader) Display(*preparedHandle, string) loader.Display {
	return loader.Display{}
}

// Loads still in progress must count against the items-in-pool cap, and a
// load that fails must give its slot back.
func TestAcquireConcurrentLoadsRespectMaxItems(t *testing.T) {
	loadErr := errors.New("load failed")

	for _, tt := range []struct {
		name      string
		loadErr   error
		wantItems int
	}{
		{name: "loads succeed", wantItems: 2},
		{name: "loads fail", loadErr: loadErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gl := &gatedLoader{gate: make(chan struct{}), loadErr: tt.loadErr}
				p, err := New(Config{
					Log:      func(context.Context, string, ...any) {},
					Resman:   newTestResourceManager(t),
					MaxItems: 2,
				}, gl)
				if err != nil {
					t.Fatalf("New: %v", err)
				}

				keys := []string{"a", "b", "c"}
				errs := make(chan error, len(keys))
				for _, key := range keys {
					go func() {
						_, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: key, Key: key})
						errs <- err
					}()
				}
				synctest.Wait()

				if got := gl.started.Load(); got != 2 {
					t.Errorf("loads in progress: got %d, want 2", got)
				}
				close(gl.gate)

				var busy int
				for range keys {
					switch err := <-errs; {
					case errors.Is(err, ErrServerBusy):
						busy++
					case !errors.Is(err, tt.loadErr):
						t.Errorf("Acquire: got %v, want %v", err, tt.loadErr)
					}
				}
				if busy != 1 {
					t.Errorf("server busy errors: got %d, want 1", busy)
				}
				if got := p.ItemsInPool(); got != tt.wantItems {
					t.Errorf("ItemsInPool: got %d, want %d", got, tt.wantItems)
				}

				// Failed loads must give their slots back.
				gl.loadErr = nil
				for _, key := range []string{"d", "e"} {
					if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: key, Key: key}); err != nil {
						t.Fatalf("Acquire %s: %v", key, err)
					}
				}
				synctest.Wait()
				if got := p.ItemsInPool(); got != 2 {
					t.Errorf("ItemsInPool after more loads: got %d, want 2", got)
				}

				if err := p.Shutdown(t.Context()); err != nil {
					t.Fatalf("Shutdown: %v", err)
				}
			})
		})
	}
}

func TestAcquireResidentAndLoadingRespectMaxItems(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gl := &gatedLoader{gate: make(chan struct{})}
		close(gl.gate)
		p, err := New(Config{
			Log:      func(context.Context, string, ...any) {},
			Resman:   newTestResourceManager(t),
			MaxItems: 2,
		}, gl)
		if err != nil {
			t.Fatal(err)
		}

		ctx := t.Context()
		a, err := p.Acquire(ctx, loader.LoadRequest{ModelID: "a", Key: "a"})
		if err != nil {
			t.Fatal(err)
		}
		a.activeStreams.Store(1)

		// Keep B loading while C competes for the last slot. A is not evictable.
		gl.gate = make(chan struct{})
		acquire := func(key string) <-chan error {
			result := make(chan error, 1)
			go func() {
				_, err := p.Acquire(ctx, loader.LoadRequest{ModelID: key, Key: key})
				result <- err
			}()
			synctest.Wait()
			return result
		}
		b := acquire("b")
		c := acquire("c")
		if got := p.ItemsInPool(); got != 1 {
			t.Errorf("ItemsInPool while loading b: got %d, want 1", got)
		}
		if got := gl.started.Load(); got != 2 {
			t.Errorf("loads started: got %d, want 2", got)
		}
		select {
		case err := <-c:
			if !errors.Is(err, ErrServerBusy) {
				t.Errorf("Acquire c: got %v, want ErrServerBusy", err)
			}
		default:
			t.Error("Acquire c blocked instead of returning ErrServerBusy")
		}

		close(gl.gate)
		if err := <-b; err != nil {
			t.Errorf("Acquire b: %v", err)
		}
		if got := p.ItemsInPool(); got != 2 {
			t.Errorf("ItemsInPool after loading b: got %d, want 2", got)
		}
		a.activeStreams.Store(0)
		if err := p.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
	})
}

func TestNewTTL(t *testing.T) {
	tests := []struct {
		name    string
		ttl     time.Duration
		wantErr bool
	}{
		{name: "negative", ttl: -time.Second, wantErr: true},
		{name: "disabled"},
		{name: "enabled", ttl: time.Minute},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(Config{
				Log:      func(context.Context, string, ...any) {},
				Resman:   newTestResourceManager(t),
				MaxItems: 1,
				TTL:      tt.ttl,
			}, &preparedLoader{})
			if (err != nil) != tt.wantErr {
				t.Fatalf("New() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestTTLDisabled(t *testing.T) {
	pl := &preparedLoader{}
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   newTestResourceManager(t),
		MaxItems: 1,
		TTL:      0,
	}, pl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := p.Acquire(context.Background(), loader.LoadRequest{ModelID: "model", Key: "model"}); err != nil {
		t.Fatalf("Acquire: %v", err)
	}

	entry, exists := p.cache.GetEntryQuietly("model")
	if !exists {
		t.Fatal("cache entry: got missing, want present")
	}

	const noExpiration = time.Duration(1<<63 - 1)
	if got := entry.ExpiresAfter(); got != noExpiration {
		t.Errorf("ExpiresAfter: got %s, want %s", got, noExpiration)
	}
	if got := p.EntryExpiresAt(entry); !got.IsZero() {
		t.Errorf("EntryExpiresAt: got %s, want zero time", got)
	}
}

type ramBudgetLoader struct{ preparedLoader }

func (pl *ramBudgetLoader) Plan(_ context.Context, req loader.LoadRequest) (resman.PlanRequest, error) {
	return resman.PlanRequest{Key: req.Key, RAMBytes: pl.ramBytes}, nil
}

func TestAcquireZeroRAMBudgetKeepsResident(t *testing.T) {
	rm, err := resman.New(resman.Config{
		Snapshot:      resman.Snapshot{RAMBytes: 16 * GiB, UnifiedMemory: true},
		BudgetPercent: 5,
	})
	if err != nil {
		t.Fatalf("resman.New: %v", err)
	}
	pl := &ramBudgetLoader{}
	pl.handles = make(map[string]*preparedHandle)
	p, err := New(Config{Log: func(context.Context, string, ...any) {}, Resman: rm, MaxItems: 1}, pl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: "resident", Key: "resident"}); err != nil {
		t.Fatalf("Acquire resident: %v", err)
	}
	pl.ramBytes = 20 * GiB
	if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: "large", Key: "large"}); !errors.Is(err, resman.ErrNoCapacity) {
		t.Errorf("Acquire large: got %v, want ErrNoCapacity", err)
	}
	if got := pl.handles["resident"].unloadCalls.Load(); got != 0 || pl.handles["large"] != nil {
		t.Errorf("got %d unloads and large handle %p, want 0 and nil", got, pl.handles["large"])
	}
	if err := p.Shutdown(t.Context()); err != nil {
		t.Errorf("Shutdown: %v", err)
	}
}

func TestTTLDisabledStillAllowsCapacityEviction(t *testing.T) {
	pl := &preparedLoader{handles: make(map[string]*preparedHandle)}
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   newTestResourceManager(t),
		MaxItems: 1,
		TTL:      0,
	}, pl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx := context.Background()
	if _, err := p.Acquire(ctx, loader.LoadRequest{ModelID: "model-a", Key: "model-a"}); err != nil {
		t.Fatalf("Acquire model-a: %v", err)
	}
	if _, err := p.Acquire(ctx, loader.LoadRequest{ModelID: "model-b", Key: "model-b"}); err != nil {
		t.Fatalf("Acquire model-b: %v", err)
	}

	if _, exists := p.GetExisting("model-a"); exists {
		t.Error("model-a: got resident, want capacity-evicted")
	}
	if _, exists := p.GetExisting("model-b"); !exists {
		t.Error("model-b: got missing, want resident")
	}
	if got := pl.handles["model-a"].unloadCalls.Load(); got != 1 {
		t.Errorf("model-a unload calls: got %d, want 1", got)
	}
}

func TestCapacityEvictionRetainsModelWhenUnloadFails(t *testing.T) {
	wantErr := errors.New("unload failed")
	pl := &preparedLoader{handles: make(map[string]*preparedHandle)}
	rm := newTestResourceManager(t)
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   rm,
		MaxItems: 1,
	}, pl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx := context.Background()
	if _, err := p.Acquire(ctx, loader.LoadRequest{ModelID: "model-a", Key: "model-a"}); err != nil {
		t.Fatalf("Acquire model-a: %v", err)
	}
	pl.handles["model-a"].unloadErr = wantErr

	if _, err := p.Acquire(ctx, loader.LoadRequest{ModelID: "model-b", Key: "model-b"}); !errors.Is(err, wantErr) {
		t.Fatalf("Acquire model-b error: got %v, want %v", err, wantErr)
	}
	if _, exists := p.GetExisting("model-a"); !exists {
		t.Error("model-a: got missing after unload failure, want restored")
	}
	if _, exists := p.GetExisting("model-b"); exists {
		t.Error("model-b: got resident after failed eviction, want missing")
	}
	if got := p.ItemsInPool(); got != 1 {
		t.Errorf("ItemsInPool: got %d, want 1", got)
	}
	if got := len(rm.Usage().Reservations); got != 1 {
		t.Errorf("Reservations: got %d, want 1", got)
	}
}
