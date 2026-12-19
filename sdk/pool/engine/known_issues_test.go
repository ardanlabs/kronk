package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
)

// The tests in this file reproduce pool engine defects that the TLA+ model
// in .tla/pool predicts. Each asserts the correct behavior, so each fails
// against the current engine and is skipped unless KRONK_KNOWN_ISSUES=1.
//
//	KRONK_KNOWN_ISSUES=1 go test ./sdk/pool/engine/ -run TestKnownIssue -count=1 -race

// skipKnownIssue skips a reproduction of a known engine defect unless the
// developer opted in with KRONK_KNOWN_ISSUES=1.
func skipKnownIssue(t *testing.T, issue, invariant string) {
	t.Helper()

	if os.Getenv("KRONK_KNOWN_ISSUES") == "1" {
		return
	}

	t.Skipf("known issue: %s; see .tla/pool/PoolEngineKnown.cfg (%s)", issue, invariant)
}

// gatedHandle is a fake handle whose Unload can be parked, so a test can
// hold the eviction callback between cache removal and ticket release.
type gatedHandle struct {
	onUnload func()
}

func (*gatedHandle) ActiveStreams() int {
	return 0
}

func (h *gatedHandle) Unload(context.Context) error {
	if h.onUnload != nil {
		h.onUnload()
	}
	return nil
}

// gatedLoader is a fake loader that tracks how many handles are loaded and
// not yet unloaded, and lets a test park Load and Unload.
type gatedLoader struct {
	live atomic.Int32
	peak atomic.Int32

	// loadEntered receives one value per Load call. releaseLoad, when not
	// nil, parks Load after the handle is counted as live.
	loadEntered chan string
	releaseLoad chan struct{}

	// unloadEntered receives one value per Unload call. releaseUnload, when
	// not nil, parks Unload before the handle stops counting as live.
	unloadEntered chan struct{}
	releaseUnload chan struct{}
}

func (*gatedLoader) Plan(_ context.Context, req loader.LoadRequest) (resman.PlanRequest, error) {
	return resman.PlanRequest{Key: req.Key, RAMBytes: 1}, nil
}

func (gl *gatedLoader) Load(_ context.Context, req loader.LoadRequest) (*gatedHandle, error) {
	live := gl.live.Add(1)
	for {
		peak := gl.peak.Load()
		if live <= peak || gl.peak.CompareAndSwap(peak, live) {
			break
		}
	}

	if gl.loadEntered != nil {
		gl.loadEntered <- req.Key
	}
	if gl.releaseLoad != nil {
		<-gl.releaseLoad
	}

	h := gatedHandle{
		onUnload: func() {
			if gl.unloadEntered != nil {
				gl.unloadEntered <- struct{}{}
			}
			if gl.releaseUnload != nil {
				<-gl.releaseUnload
			}
			gl.live.Add(-1)
		},
	}

	return &h, nil
}

func (*gatedLoader) Display(*gatedHandle, string) loader.Display {
	return loader.Display{}
}

// TestKnownIssueAcquireDuringEvictionReturnsDuplicateKey reproduces the
// NoDuplicateKeyError trace: Invalidate removes the key from the cache at
// once, but the eviction callback releases the reservation only after Unload
// returns. An Acquire in that window misses the cache, starts a new load and
// has its reservation rejected with resman.ErrDuplicateKey.
//
// Tracked in https://github.com/ardanlabs/kronk/issues/1300
func TestKnownIssueAcquireDuringEvictionReturnsDuplicateKey(t *testing.T) {
	skipKnownIssue(t, "Acquire for a key whose eviction is still running fails with resman.ErrDuplicateKey", "NoDuplicateKeyError")

	// A fixed engine may make the Acquire wait for the eviction. Give the
	// current engine this long to return its error before Unload is released.
	const raceWindow = 250 * time.Millisecond
	const key = "model"

	gl := gatedLoader{
		unloadEntered: make(chan struct{}, 4),
		releaseUnload: make(chan struct{}),
	}
	releaseUnload := sync.OnceFunc(func() { close(gl.releaseUnload) })
	t.Cleanup(releaseUnload)

	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   newTestResourceManager(t),
		MaxItems: 2,
	}, &gl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	if _, err := p.Acquire(ctx, loader.LoadRequest{ModelID: key, Key: key}); err != nil {
		t.Fatalf("first Acquire: %v", err)
	}

	p.Invalidate(key)

	// The eviction callback is now parked in Unload: the key has left the
	// cache and its ticket is still held.
	select {
	case <-gl.unloadEntered:
	case <-ctx.Done():
		t.Fatalf("waiting for eviction to reach Unload: %v", ctx.Err())
	}
	if _, exists := p.GetExisting(key); exists {
		t.Fatal("cache entry: got present while eviction is running, want removed")
	}
	if !p.HasTicket(key) {
		t.Fatal("ticket: got released while Unload is parked, want held")
	}

	acquired := make(chan error, 1)
	go func() {
		_, err := p.Acquire(ctx, loader.LoadRequest{ModelID: key, Key: key})
		acquired <- err
	}()

	select {
	case err := <-acquired:
		releaseUnload()
		if errors.Is(err, resman.ErrDuplicateKey) {
			t.Fatalf("Acquire during eviction: got %q, want success once the eviction finishes", err)
		}
		if err != nil {
			t.Fatalf("Acquire during eviction: %v", err)
		}
		return
	case <-time.After(raceWindow):
	}

	releaseUnload()

	select {
	case err := <-acquired:
		if err != nil {
			t.Fatalf("Acquire after eviction finished: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("waiting for Acquire after eviction finished: %v", ctx.Err())
	}
}

// TestKnownIssueConcurrentColdLoadsExceedMaxItems reproduces the CapRespected
// trace: the items cap is checked against a counter that rises only after
// Load returns, so concurrent cold loads of different keys all pass the check
// and more than MaxItems handles are loaded at once.
//
// Tracked in https://github.com/ardanlabs/kronk/issues/1301
func TestKnownIssueConcurrentColdLoadsExceedMaxItems(t *testing.T) {
	skipKnownIssue(t, "concurrent cold loads of different keys all pass the MaxItems check", "CapRespected")

	// A fixed engine keeps the extra load out of Load. Give the current
	// engine this long to get every load into Load at the same time.
	const raceWindow = 500 * time.Millisecond
	const maxItems = 2
	const loads = maxItems + 1

	gl := gatedLoader{
		loadEntered: make(chan string, loads),
		releaseLoad: make(chan struct{}),
	}
	releaseLoad := sync.OnceFunc(func() { close(gl.releaseLoad) })
	t.Cleanup(releaseLoad)

	// The budget holds far more than loads one-byte models, so only the
	// items cap can keep a load out.
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   newTestResourceManager(t),
		MaxItems: maxItems,
	}, &gl)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	errs := make([]error, loads)
	var wg sync.WaitGroup
	for i := range loads {
		wg.Go(func() {
			key := fmt.Sprintf("model-%d", i)
			_, errs[i] = p.Acquire(ctx, loader.LoadRequest{ModelID: key, Key: key})
		})
	}

	// Hold every load inside Load until all of them are there, or until the
	// window closes because the engine kept one out.
	window := time.After(raceWindow)
	var entered int
	for entered < loads {
		select {
		case <-gl.loadEntered:
			entered++
			continue
		case <-window:
		}
		break
	}

	releaseLoad()
	wg.Wait()

	for i, err := range errs {
		t.Logf("Acquire model-%d: err=%v", i, err)
	}
	t.Logf("loads inside Load at the same time: %d, peak loaded handles: %d, max items: %d", entered, gl.peak.Load(), maxItems)

	if got := int(gl.peak.Load()); got > maxItems {
		t.Fatalf("peak loaded handles: got %d, want at most %d (MaxItems)", got, maxItems)
	}
}
