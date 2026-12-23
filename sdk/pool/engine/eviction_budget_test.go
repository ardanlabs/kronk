package engine

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
)

type budgetLoader struct {
	preparedLoader
	plans map[string]resman.PlanRequest
}

func (bl *budgetLoader) Plan(_ context.Context, req loader.LoadRequest) (resman.PlanRequest, error) {
	return bl.plans[req.Key], nil
}

func TestAcquireBudgetEviction(t *testing.T) {
	// Two 10 GiB cards. GPU 0 holds 6 GiB locally and GPU 1 holds
	// only 1 GiB. A foreign reservation is never eligible for eviction.
	other := resman.PlanRequest{Key: "other", Devices: []string{"GPU1"}, VRAMBytes: GiB, RAMBytes: GiB}
	local := resman.PlanRequest{Key: "local", Devices: []string{"GPU0"}, VRAMBytes: 6 * GiB}
	first := resman.PlanRequest{Key: "first", Devices: []string{"GPU0"}, VRAMBytes: 3 * GiB}
	second := resman.PlanRequest{Key: "second", Devices: []string{"GPU0"}, VRAMBytes: 3 * GiB}
	pinned := resman.PlanRequest{Key: "new", Devices: []string{"GPU0"}, VRAMBytes: 8 * GiB}
	split := resman.PlanRequest{Key: "new", Devices: []string{"GPU1", "GPU0"}, VRAMBytes: 10 * GiB, DeviceBytes: []int64{2 * GiB, 8 * GiB}}
	tensor := resman.PlanRequest{Key: "new", AllowSplit: true, TensorSplit: []float32{4, 1}, VRAMBytes: 10 * GiB}
	foreign := resman.PlanRequest{Key: "foreign", Devices: []string{"GPU0"}, VRAMBytes: 4 * GiB}
	ram := resman.PlanRequest{Key: "foreign", RAMBytes: 17 * GiB}

	for _, tt := range []struct {
		name     string
		maxItems int
		resident []resman.PlanRequest
		foreign  resman.PlanRequest
		req      resman.PlanRequest
		wantGone []string
		wantErr  error
	}{
		{"pinned", 4, []resman.PlanRequest{other, local}, resman.PlanRequest{}, pinned, []string{"local"}, nil},
		{"cap and pinned", 2, []resman.PlanRequest{other, local}, resman.PlanRequest{}, pinned, []string{"local"}, nil},
		{"explicit device bytes", 4, []resman.PlanRequest{other, local}, resman.PlanRequest{}, split, []string{"local"}, nil},
		{"tensor split", 4, []resman.PlanRequest{other, local}, resman.PlanRequest{}, tensor, []string{"local"}, nil},
		{"multiple contributors", 4, []resman.PlanRequest{other, first, second}, resman.PlanRequest{}, pinned, []string{"first", "second"}, nil},
		{"foreign GPU", 4, []resman.PlanRequest{other}, foreign, pinned, nil, ErrServerBusy},
		{"foreign GPU at cap", 2, []resman.PlanRequest{other, local}, foreign, pinned, nil, ErrServerBusy},
		{"insufficient RAM", 4, []resman.PlanRequest{other, local}, ram, resman.PlanRequest{Key: "new", RAMBytes: 3 * GiB}, nil, ErrServerBusy},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, err := resman.New(resman.Config{
				Snapshot: resman.Snapshot{RAMBytes: 20 * GiB, Devices: []resman.Device{
					{Name: "GPU0", Type: "gpu_cuda", TotalBytes: 10 * GiB},
					{Name: "GPU1", Type: "gpu_cuda", TotalBytes: 10 * GiB},
				}},
				BudgetPercent: 100, HeadroomBytes: -1,
			})
			if err != nil {
				t.Fatal(err)
			}
			if tt.foreign.Key != "" {
				ticket, _, err := m.Reserve(tt.foreign)
				if err != nil {
					t.Fatal(err)
				}
				defer m.Release(ticket)
			}
			bl := &budgetLoader{plans: map[string]resman.PlanRequest{"new": tt.req}}
			bl.handles = make(map[string]*preparedHandle)
			p, err := New(Config{Log: func(context.Context, string, ...any) {}, Resman: m, MaxItems: tt.maxItems}, bl)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := p.Shutdown(t.Context()); err != nil {
					t.Error(err)
				}
			}()
			for _, r := range tt.resident {
				bl.plans[r.Key] = r
				if _, err := p.Acquire(t.Context(), loader.LoadRequest{Key: r.Key, ModelID: r.Key}); err != nil {
					t.Fatal(err)
				}
			}
			_, err = p.Acquire(t.Context(), loader.LoadRequest{Key: "new", ModelID: "new"})
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Acquire: got %v, want %v", err, tt.wantErr)
			}
			for _, r := range tt.resident {
				var want int32
				if slices.Contains(tt.wantGone, r.Key) {
					want = 1
				}
				if got := bl.handles[r.Key].unloadCalls.Load(); got != want {
					t.Errorf("%s unloads: got %d, want %d", r.Key, got, want)
				}
			}
		})
	}
}
