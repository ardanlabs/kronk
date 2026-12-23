package malina

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ardanlabs/kronk/sdk/pool/engine"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
)

type evictionLoader struct {
	handle *Malina
}

func (el evictionLoader) Plan(_ context.Context, req loader.LoadRequest) (resman.PlanRequest, error) {
	return resman.PlanRequest{Key: req.Key, RAMBytes: 1}, nil
}

func (el evictionLoader) Load(context.Context, loader.LoadRequest) (*Malina, error) {
	return el.handle, nil
}

func (el evictionLoader) Display(*Malina, string) loader.Display {
	return loader.Display{}
}

func TestEvictionDuringAdmission(t *testing.T) {
	rm, err := resman.New(resman.Config{
		Snapshot:      resman.Snapshot{RAMBytes: 1024},
		BudgetPercent: 100,
		HeadroomBytes: -1,
	})
	if err != nil {
		t.Fatalf("resman.New: %v", err)
	}

	fb := fakeBackend{entered: make(chan struct{}), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(fb.release) })
	var stops atomic.Int32
	fb.stop = func() {
		stops.Add(1)
		release()
	}
	m := newTestMalina(t, &fb, 1, 0)
	defer func() {
		release()
		if err := m.Unload(t.Context()); err != nil {
			t.Errorf("Unload: %v", err)
		}
	}()

	// Start work on the previously acquired handle after the callback's
	// activity snapshot but before it asks the handle to shut down.
	generated := make(chan error, 1)
	start := sync.OnceFunc(func() {
		go func() {
			_, err := m.Generate(t.Context(), testParams())
			generated <- err
		}()
		<-fb.entered
	})
	p, err := engine.New(engine.Config{
		Log: func(_ context.Context, msg string, args ...any) {
			if msg == "pool eviction" && slices.Contains(args, any("unload-started")) {
				start()
			}
		},
		Resman:   rm,
		MaxItems: 1,
	}, evictionLoader{handle: m})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	if _, err := p.Acquire(t.Context(), loader.LoadRequest{ModelID: "image", Key: "image"}); err != nil {
		t.Fatalf("Acquire: %v", err)
	}

	if err := p.InvalidateSync(t.Context(), "image"); !errors.Is(err, engine.ErrModelInUse) {
		t.Fatalf("InvalidateSync: got %v, want ErrModelInUse", err)
	}
	if got := stops.Load(); got != 0 {
		t.Errorf("Stop calls: got %d, want 0", got)
	}
	if h, ok := p.GetExisting("image"); !ok || h != m || !h.Ready() {
		t.Error("expected the same ready handle after refused eviction")
	}
	if got := len(rm.Usage().Reservations); got != 1 {
		t.Errorf("reservations: got %d, want 1", got)
	}

	release()
	if err := <-generated; err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := p.InvalidateSync(t.Context(), "image"); err != nil {
		t.Fatalf("idle InvalidateSync: %v", err)
	}
	if got := len(rm.Usage().Reservations); got != 0 {
		t.Errorf("idle reservations: got %d, want 0", got)
	}
}

func TestDirectUnloadStopsActiveGeneration(t *testing.T) {
	fb := fakeBackend{entered: make(chan struct{}), release: make(chan struct{})}
	fb.stop = func() { close(fb.release) }
	m := newTestMalina(t, &fb, 1, 0)
	generated := make(chan error, 1)
	go func() {
		_, err := m.Generate(t.Context(), testParams())
		generated <- err
	}()
	<-fb.entered

	if err := m.Unload(t.Context()); err != nil {
		t.Fatalf("Unload: %v", err)
	}
	if err := <-generated; err != nil {
		t.Errorf("Generate: %v", err)
	}
	if _, err := m.Generate(t.Context(), testParams()); !errors.Is(err, ErrClosed) {
		t.Errorf("Generate after Unload: got %v, want ErrClosed", err)
	}
}
