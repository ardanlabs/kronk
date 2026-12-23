package resman_test

import (
	"errors"
	"math"
	"testing"

	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
)

func TestSplitRequiresDistinctDevices(t *testing.T) {
	for _, tt := range []struct {
		name    string
		second  string
		split   []float32
		wantErr error
	}{
		{"implicit", "CUDA1", nil, resman.ErrInvalidPlan},
		{"explicit", "CUDA1", []float32{1, 1}, resman.ErrInvalidPlan},
		{"duplicate before capacity", "CUDA1", []float32{1, 0}, resman.ErrInvalidPlan},
		{"distinct", "CUDA0", []float32{1, 1}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, err := resman.New(noHeadroom(snapshot24_12(), 100))
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			req := resman.PlanRequest{Key: "split", Devices: []string{"CUDA1", tt.second}, TensorSplit: tt.split, VRAMBytes: 18 * GiB, RAMBytes: GiB}
			if err := m.VRAMFeasible(req); !errors.Is(err, tt.wantErr) {
				t.Errorf("VRAMFeasible: got %v, want %v", err, tt.wantErr)
			}
			ticket, _, err := m.Reserve(req)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Reserve: got %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil {
				m.Release(ticket)
			}
			u := m.Usage()
			if len(u.Reservations) != 0 || u.RAMUsed != 0 || u.Devices[0].UsedBytes != 0 || u.Devices[1].UsedBytes != 0 {
				t.Errorf("usage: got %+v, want no reservations or memory in use", u)
			}
		})
	}
}

func TestRAMBudgetHeadroom(t *testing.T) {
	for _, tt := range []struct {
		name        string
		percent     int
		total, need int64
		wantErr     error
	}{
		{"below headroom", 1, 10000, 1, resman.ErrNoCapacity},
		{"at headroom", 5, 10000, 1, resman.ErrNoCapacity},
		{"exact fit", 6, 10000, 100, nil},
		{"over budget", 6, 10000, 101, resman.ErrNoCapacity},
		{"unknown", 5, 0, 20 * GiB, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: tt.total}, BudgetPercent: tt.percent})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			req := resman.PlanRequest{Key: "a", RAMBytes: tt.need}
			if err := m.RAMFeasible(req); !errors.Is(err, tt.wantErr) {
				t.Errorf("RAMFeasible: got %v, want %v", err, tt.wantErr)
			}
			ticket, _, err := m.Reserve(req)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Reserve: got %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			defer m.Release(ticket)
			if err := m.RAMFeasible(req); err != nil {
				t.Errorf("RAMFeasible with reservation: got %v, want nil", err)
			}
			if tt.total == 0 {
				return
			}
			if _, _, err := m.Reserve(resman.PlanRequest{Key: "overflow", RAMBytes: math.MaxInt64}); !errors.Is(err, resman.ErrNoCapacity) {
				t.Errorf("Reserve overflow: got %v, want ErrNoCapacity", err)
			}
		})
	}
}
