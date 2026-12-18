package toolapp

import (
	"encoding/json"

	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
)

// DeviceBudget describes the budget accounting for a single device.
type DeviceBudget struct {
	Index       int    `json:"index"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	TotalBytes  int64  `json:"total_bytes"`
	BudgetBytes int64  `json:"budget_bytes"`
	UsedBytes   int64  `json:"used_bytes"`
}

// ReservationDevice records a per-device allocation belonging to a reservation.
type ReservationDevice struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// Reservation describes a single active reservation held by the resource
// manager.
type Reservation struct {
	Key       string              `json:"key"`
	VRAMBytes int64               `json:"vram_bytes"`
	RAMBytes  int64               `json:"ram_bytes"`
	Per       []ReservationDevice `json:"per"`
}

// PoolBudgetResponse describes the resource manager's current budget and
// usage. Used by the BUI to verify that BudgetPercent is being applied.
type PoolBudgetResponse struct {
	BudgetPercent int            `json:"budget_percent"`
	HeadroomBytes int64          `json:"headroom_bytes"`
	UnifiedMemory bool           `json:"unified_memory"`
	RAMTotal      int64          `json:"ram_total"`
	RAMBudget     int64          `json:"ram_budget"`
	RAMUsed       int64          `json:"ram_used"`
	Devices       []DeviceBudget `json:"devices"`
	Reservations  []Reservation  `json:"reservations"`
}

// Encode implements the encoder interface.
func (app PoolBudgetResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toPoolBudget(u resman.Usage) PoolBudgetResponse {
	out := PoolBudgetResponse{
		BudgetPercent: u.BudgetPercent,
		HeadroomBytes: u.HeadroomBytes,
		UnifiedMemory: u.UnifiedMemory,
		RAMTotal:      u.RAMTotal,
		RAMBudget:     u.RAMBudget,
		RAMUsed:       u.RAMUsed,
		Devices:       make([]DeviceBudget, len(u.Devices)),
		Reservations:  make([]Reservation, len(u.Reservations)),
	}

	for i, d := range u.Devices {
		out.Devices[i] = DeviceBudget{
			Index:       d.Index,
			Name:        d.Name,
			Type:        d.Type,
			TotalBytes:  d.TotalBytes,
			BudgetBytes: d.BudgetBytes,
			UsedBytes:   d.UsedBytes,
		}
	}

	for i, r := range u.Reservations {
		per := make([]ReservationDevice, len(r.Per))
		for j, alloc := range r.Per {
			per[j] = ReservationDevice{
				Index: alloc.Index,
				Name:  alloc.Name,
				Bytes: alloc.Bytes,
			}
		}
		out.Reservations[i] = Reservation{
			Key:       r.Key,
			VRAMBytes: r.VRAMBytes,
			RAMBytes:  r.RAMBytes,
			Per:       per,
		}
	}

	return out
}

// =============================================================================

// DevicesResponse returns information about available compute devices.
type DevicesResponse devices.Devices

// Encode implements the encoder interface.
func (d DevicesResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(d)
	return data, "application/json", err
}
