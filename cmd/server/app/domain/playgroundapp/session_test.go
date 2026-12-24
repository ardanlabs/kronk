package playgroundapp

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/pool/engine"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
)

// Exercise real tickets and eviction without loading native model weights.
type sessionHandle struct {
	active  atomic.Int32
	unloads int
	gate    chan error
}

func (h *sessionHandle) ActiveStreams() int { return int(h.active.Load()) }

func (h *sessionHandle) Unload(context.Context) error {
	if h.gate != nil {
		if err := <-h.gate; err != nil {
			return err
		}
	}
	h.unloads++
	return nil
}

type testSessionPool struct {
	*engine.Pool[*sessionHandle]
	handle  sessionHandle
	touches int
}

func (p *testSessionPool) Plan(_ context.Context, req loader.LoadRequest) (resman.PlanRequest, error) {
	return resman.PlanRequest{Key: req.Key, RAMBytes: 1}, nil
}

func (p *testSessionPool) Load(context.Context, loader.LoadRequest) (*sessionHandle, error) {
	return &p.handle, nil
}

func (p *testSessionPool) Display(*sessionHandle, string) loader.Display { return loader.Display{} }

func (p *testSessionPool) GetExisting(key string) (*kronk.Kronk, bool) {
	p.touches++
	_, ok := p.Pool.GetExisting(key)
	// The request deadline ends admission before native inference.
	return new(kronk.Kronk), ok
}

func newSessionApp(t *testing.T, custom bool) (*app, *testSessionPool) {
	t.Helper()
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 1024}, HeadroomBytes: -1})
	if err != nil {
		t.Fatal(err)
	}
	p := new(testSessionPool)
	p.Pool, err = engine.New(engine.Config{Log: func(context.Context, string, ...any) {}, Resman: rm, MaxItems: 1}, p)
	if err != nil {
		t.Fatal(err)
	}
	key := "test/model"
	if custom {
		key += "/playground/id"
	}
	if _, err := p.Acquire(t.Context(), loader.LoadRequest{Key: key}); err != nil {
		t.Fatal(err)
	}
	a := newApp(Config{Log: logger.New(io.Discard, logger.LevelInfo, "test", nil)})
	a.sessions["id"] = sessionEntry{cacheKey: key, custom: custom}
	go a.cleanupLoop(p)
	t.Cleanup(func() { close(a.done) })
	return a, p
}

func testSession(a *app) sessionEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions["id"]
}

func sessionChat(t *testing.T, a *app, p *testSessionPool, want errs.ErrCode) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	raw := model.D{"messages": []any{map[string]any{"role": "user", "content": "hello"}}}
	got := a.chatSession(ctx, p, "id", raw)
	if e, ok := got.(*errs.Error); !ok || e.Code != want {
		t.Fatalf("chat: got %v, want %s", got, want)
	}
}

func TestSessionTimeout(t *testing.T) {
	for _, custom := range []bool{true, false} {
		name := "shared"
		if custom {
			name = "private"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, p := newSessionApp(t, custom)
				key := testSession(a).cacheKey
				p.handle.active.Store(1)
				sessionChat(t, a, p, errs.DeadlineExceeded)
				synctest.Sleep(30 * time.Second)
				if !p.HasTicket(key) || p.handle.unloads != 0 {
					t.Fatal("timeout evicted active model")
				}
				if custom {
					if !testSession(a).pendingDelete {
						t.Fatal("timeout lost private cleanup owner")
					}
					sessionChat(t, a, p, errs.InvalidArgument)
				}
				p.handle.active.Store(0)
				synctest.Sleep(time.Minute)
				if entry := testSession(a); entry.cacheKey != "" || p.touches != 1 {
					t.Errorf("got session %+v and %d touches, want no session and one chat", entry, p.touches)
				}
				usage := p.ResourceManager().Usage()
				if !custom {
					if p.handle.unloads != 0 || !p.HasTicket(key) || usage.RAMUsed != 1 {
						t.Fatalf("shared timeout unloaded model: %+v", usage)
					}
					return
				}
				if p.handle.unloads != 1 || p.HasTicket(key) || len(usage.Reservations) != 0 || usage.RAMUsed != 0 {
					t.Fatalf("private retry: got %d unloads and %+v, want one unload and no reservation", p.handle.unloads, usage)
				}
			})
		})
	}
}

func TestSharedSessionTimeoutAndDelete(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, p := newSessionApp(t, false)
		entry := testSession(a)
		a.mu.Lock()
		a.sessions["peer"] = entry
		a.mu.Unlock()

		// Even an idle model must survive a shared chat deadline.
		sessionChat(t, a, p, errs.DeadlineExceeded)
		synctest.Sleep(30 * time.Second)
		if testSession(a).cacheKey != "" || p.handle.unloads != 0 || !p.HasTicket(entry.cacheKey) {
			t.Fatal("timeout should only detach the expired session")
		}
		if !a.closeSession(t.Context(), p, "peer", false) {
			t.Fatal("timeout detached the peer")
		}
		synctest.Wait()
		if p.handle.unloads != 1 || p.HasTicket(entry.cacheKey) {
			t.Fatal("explicit deletion of the last session did not release the model")
		}
	})
}

func TestSessionTimeoutDuringEviction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, p := newSessionApp(t, true)
		key := testSession(a).cacheKey
		p.handle.gate = make(chan error, 1)

		// A callback can outlive the bounded wait, then restore the entry.
		start := time.Now()
		sessionChat(t, a, p, errs.DeadlineExceeded)
		if elapsed := time.Since(start); elapsed != 5*time.Second {
			t.Errorf("cleanup wait: got %v, want 5s independent of the request deadline", elapsed)
		}
		synctest.Sleep(30 * time.Second)
		if !testSession(a).pendingDelete || !p.HasTicket(key) {
			t.Error("sweep dropped ownership during eviction")
		}
		p.handle.gate <- engine.ErrModelInUse
		close(p.handle.gate)
		synctest.Wait()
		if idle, tracked := p.Idle(key); !idle || !tracked || !testSession(a).pendingDelete {
			t.Fatal("busy eviction did not restore the pending entry")
		}
		synctest.Sleep(time.Minute)
		if testSession(a).cacheKey != "" || p.HasTicket(key) || p.handle.unloads != 1 || p.ResourceManager().Usage().RAMUsed != 0 {
			t.Fatal("sweep did not release the restored entry exactly once")
		}
	})
}

func TestSessionSweep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, p := newSessionApp(t, true)
		key := testSession(a).cacheKey
		synctest.Sleep(90 * time.Second)
		if entry := testSession(a); p.touches != 0 || entry.cacheKey != key {
			t.Errorf("idle sweeps: got %d touches and session %+v, want zero touches and key %q", p.touches, entry, key)
		}
		p.handle.gate = make(chan error, 1)
		p.Invalidate(key)
		synctest.Sleep(30 * time.Second)
		sessionChat(t, a, p, errs.NotFound)
		p.handle.gate <- errors.New("unload failed")
		close(p.handle.gate)
		synctest.Wait()
		if testSession(a).cacheKey != key || !p.HasTicket(key) {
			t.Fatal("lost session during temporary cache miss")
		}
		if err := p.InvalidateSync(t.Context(), key); err != nil {
			t.Fatal(err)
		}
		synctest.Sleep(30 * time.Second)
		if testSession(a).cacheKey != "" {
			t.Fatal("sweep did not prune released session")
		}
	})
}
