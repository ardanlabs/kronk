package engine

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
)

const GiB int64 = 1 << 30

func TestIdleDoesNotRefreshTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		abandoned := new(preparedHandle)
		p, req := newUnloadPool(t, &preparedLoader{firstHandle: abandoned}, 2*time.Minute)
		chat, err := p.Acquire(t.Context(), loader.LoadRequest{Key: "chat"})
		if err != nil {
			t.Fatal(err)
		}

		for range 3 {
			synctest.Sleep(30 * time.Second)
			for _, key := range []string{req.Key, "chat"} {
				if idle, tracked := p.Idle(key); !idle || !tracked {
					t.Fatalf("Idle(%q): got %t, %t, want true, true", key, idle, tracked)
				}
			}
		}
		if h, ok := p.GetExisting("chat"); !ok || h != chat {
			t.Fatal("chat missed at 90 seconds")
		}

		synctest.Sleep(time.Minute)
		if idle, tracked := p.Idle(req.Key); idle || tracked || abandoned.unloadCalls.Load() != 1 {
			t.Error("abandoned entry was not released after its idle timeout")
		}
		if idle, tracked := p.Idle("chat"); !idle || !tracked || chat.unloadCalls.Load() != 0 {
			t.Error("chat did not extend the idle timeout")
		}
		synctest.Sleep(90 * time.Second)
		if u := p.ResourceManager().Usage(); len(u.Reservations) != 0 || u.RAMUsed != 0 || chat.unloadCalls.Load() != 1 {
			t.Errorf("after both expirations: got %d chat unloads and %+v, want one unload and no reservations", chat.unloadCalls.Load(), u)
		}
	})
}

func TestSelectEvictionVictim(t *testing.T) {
	// 114 GiB budget, 100 GiB reserved. The coldest entry is the largest.
	m, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 120 * GiB}, BudgetPercent: 100})
	if err != nil {
		t.Fatal(err)
	}
	idle := []string{"large", "medium", "small"}
	for i, size := range []int64{44, 33, 23} {
		if _, _, err := m.Reserve(resman.PlanRequest{Key: idle[i], RAMBytes: size * GiB}); err != nil {
			t.Fatal(err)
		}
	}

	for _, tt := range []struct {
		name, reason string
		idle         []string
		need         int64
		victim, mode string
		wantErr      error
	}{
		{"smallest fit", "budget", idle, 18, "small", "smallest-fit", nil},
		{"multiple needed", "budget", idle, 70, "large", "coldest-idle", nil},
		{"pure cap", "cap", idle, 1, "large", "coldest-idle", nil},
		{"no idle", "budget", nil, 18, "", "", ErrServerBusy},
		{"no idle at cap", "cap", nil, 1, "", "", ErrServerBusy},
		{"untracked", "budget", []string{"ghost", "small"}, 18, "small", "smallest-fit", nil},
		{"insufficient local RAM", "budget", []string{"small", "small"}, 40, "", "", ErrServerBusy},
		{"pressure cleared", "budget", idle, 14, "", "", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := resman.PlanRequest{Key: "new", RAMBytes: tt.need * GiB}
			victim, mode, err := selectEvictionVictim(tt.reason, req, tt.idle, m)
			if victim != tt.victim || mode != tt.mode || !errors.Is(err, tt.wantErr) {
				t.Errorf("selection: got (%q, %q, %v), want (%q, %q, %v)", victim, mode, err, tt.victim, tt.mode, tt.wantErr)
			}
		})
	}
}

func TestAcquireRetriesWhenForeignPressureClears(t *testing.T) {
	m := newTestResourceManager(t)
	foreign, _, err := m.Reserve(resman.PlanRequest{Key: "foreign", RAMBytes: 400})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate another pool releasing its reservation between the failed
	// Reserve and the eviction decision. Both local models now fit.
	log := func(_ context.Context, msg string, args ...any) {
		if msg == "reserve" && len(args) >= 2 && args[1] == "no-capacity" {
			m.Release(foreign)
		}
	}
	p, err := New(Config{Log: log, Resman: m, MaxItems: 2}, &preparedLoader{ramBytes: 400})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"old", "new"} {
		if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: key, Key: key}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := p.GetExisting("old"); !ok {
		t.Error("old model evicted despite concurrent release")
	}
	if err := p.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestCapStopsAtFirstIdle(t *testing.T) {
	pl := &preparedLoader{handles: make(map[string]*preparedHandle)}
	p, err := New(Config{Log: func(context.Context, string, ...any) {}, Resman: newTestResourceManager(t), MaxItems: 2}, pl)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"a", "b", "c"} {
		if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: key, Key: key}); err != nil {
			t.Fatal(err)
		}
		pl.handles[key].streamChecks.Store(0)
	}
	for _, key := range []string{"a", "b"} {
		h := pl.handles[key]
		if h.unloadCalls.Load() == 0 && h.streamChecks.Load() != 0 {
			t.Errorf("checked %s after finding an idle victim", key)
		}
	}
	if err := p.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestEvictOneIdleModelInUse(t *testing.T) {
	h := &preparedHandle{unloadErr: ErrModelInUse}
	p, err := New(Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   newTestResourceManager(t),
		MaxItems: 1,
	}, &preparedLoader{firstHandle: h})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: "old", Key: "old"}); err != nil {
		t.Fatal(err)
	}
	_, err = p.Acquire(t.Context(), loader.LoadRequest{ModelID: "new", Key: "new"})
	if !errors.Is(err, ErrServerBusy) || !errors.Is(err, ErrModelInUse) {
		t.Errorf("Acquire: got %v, want ErrServerBusy and ErrModelInUse", err)
	}
	if got, ok := p.GetExisting("old"); !ok || got != h {
		t.Error("old handle was not restored")
	}
	h.unloadErr = nil
	if err := p.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}
