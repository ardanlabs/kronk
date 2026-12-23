package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
)

func TestReservedLoadOutlivesWaiter(t *testing.T) {
	pl := &preparedLoader{loadStarted: make(chan struct{}), releaseLoad: make(chan struct{}), ramBytes: 100}
	cfg := Config{
		Log:      func(context.Context, string, ...any) {},
		Resman:   newTestResourceManager(t),
		MaxItems: 1,
		Backend:  "owner",
	}
	p, err := New(cfg, pl)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Backend = "foreign"
	foreign, err := New(cfg, &preparedLoader{})
	if err != nil {
		t.Fatal(err)
	}

	checkGauges := func(items, loading float64) {
		t.Helper()
		want := map[string]float64{"pool_items_in_pool": items, "pool_inflight_loads": loading}
		families, err := metrics.Gatherer().Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, family := range families {
			value, ok := want[family.GetName()]
			if !ok {
				continue
			}
			for _, m := range family.Metric {
				if len(m.Label) == 1 && m.Label[0].GetValue() == p.backend {
					if got := m.GetGauge().GetValue(); got != value {
						t.Errorf("%s: got %v, want %v", family.GetName(), got, value)
					}
					delete(want, family.GetName())
				}
			}
		}
		if len(want) != 0 {
			t.Errorf("missing gauges: %v", want)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := p.Acquire(ctx, loader.LoadRequest{Key: "model", ModelID: "model"})
		result <- err
	}()
	<-pl.loadStarted
	checkGauges(0, 1)
	if entries, loading, _ := p.StatusSnapshot(); len(entries) != 0 || len(loading) != 1 || loading[0].Key != "model" || loading[0].RAMBytes != 100 {
		t.Errorf("during load: got %d residents, loading %v, want only model reserving 100 bytes", len(entries), loading)
	}
	if _, loading, _ := foreign.StatusSnapshot(); len(loading) != 0 {
		t.Errorf("foreign pool: got loading %v, want none", loading)
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Errorf("Acquire: got %v, want context.Canceled", err)
	}
	checkGauges(0, 1)
	close(pl.releaseLoad)
	p.loads.Wait()
	checkGauges(1, 0)
	if entries, loading, _ := p.StatusSnapshot(); len(entries) != 1 || entries[0].Key != "model" || len(loading) != 0 {
		t.Errorf("after load: got %d residents, loading %v, want only resident model", len(entries), loading)
	}
	if err := p.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
}
