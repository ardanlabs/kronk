package engine

import (
	"context"
	"fmt"
	"sync"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
)

// LogResmanInit emits a one-time summary of the resource manager's
// configuration and detected hardware. Useful for confirming the pool
// is reasoning about the right machine at startup.
func (c *Pool[H]) LogResmanInit(ctx context.Context) {
	u := c.resman.Usage()

	args := []any{
		"status", "resman-init",
		"budget-percent", u.BudgetPercent,
		"headroom", HumanBytes(u.HeadroomBytes),
		"gpu-count", len(u.Devices),
		"ram-budget", HumanBytes(u.RAMBudget),
		"max-models-in-pool", c.maxItems,
	}

	for _, d := range u.Devices {
		args = append(args,
			fmt.Sprintf("gpu[%d]", d.Index),
			fmt.Sprintf("name=%s type=%s total=%s budget=%s",
				d.Name, d.Type, HumanBytes(d.TotalBytes), HumanBytes(d.BudgetBytes)),
		)
	}

	c.log(ctx, "pool", args...)
}

// LogResmanUsage emits the manager's current per-device and RAM
// accounting. Called at key transitions (after reserve, after release,
// on eviction) so logs correlate with the budget at that moment.
func (c *Pool[H]) LogResmanUsage(ctx context.Context, op string, extra ...any) {
	u := c.resman.Usage()

	args := make([]any, 0, 6+len(u.Devices)*2+len(extra))
	args = append(args,
		"status", "resman-usage",
		"op", op,
		"reservations", len(u.Reservations),
		"ram-used", HumanBytes(u.RAMUsed),
		"ram-budget", HumanBytes(u.RAMBudget),
	)

	for _, d := range u.Devices {
		args = append(args,
			fmt.Sprintf("gpu[%d]", d.Index),
			fmt.Sprintf("name=%s used=%s/%s (%s free)",
				d.Name,
				HumanBytes(d.UsedBytes),
				HumanBytes(d.BudgetBytes),
				HumanBytes(d.BudgetBytes-d.UsedBytes)),
		)
	}

	args = append(args, extra...)
	c.log(ctx, "pool", args...)
}

// describePlan formats a resman.LoadPlan into compact key/value pairs
// suitable for inclusion in a log call.
func describePlan(plan resman.LoadPlan) []any {
	args := []any{
		"plan-vram", HumanBytes(plan.VRAMBytes),
		"plan-ram", HumanBytes(plan.RAMBytes),
	}
	for i, alloc := range plan.Per {
		args = append(args,
			fmt.Sprintf("alloc[%d]", i),
			fmt.Sprintf("device=%s bytes=%s", alloc.Name, HumanBytes(alloc.Bytes)),
		)
	}
	return args
}

// HumanBytes formats a byte count using binary (IEC) units. The output
// is short and stable for log scraping (e.g. "12.9GiB", "256.0MiB", "0B").
func HumanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}

	div, exp := int64(unit), 0
	for x := n / unit; x >= unit && exp < 4; x /= unit {
		div *= unit
		exp++
	}

	suffixes := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	if exp >= len(suffixes) {
		exp = len(suffixes) - 1
	}

	return fmt.Sprintf("%.1f%s", float64(n)/float64(div), suffixes[exp])
}

// The resman gauges are shared by all backends and reset on each publish.
// Serialize snapshot through publication so an older update cannot win.
var publishMu sync.Mutex

// PublishMetrics refreshes the pool and resource gauges after a transition.
func (c *Pool[H]) PublishMetrics() {
	publishMu.Lock()
	defer publishMu.Unlock()

	c.ticketsMu.Lock()
	items, inflight := c.itemsInPool.Load(), len(c.loading)
	c.ticketsMu.Unlock()
	u := c.resman.Usage()

	pu := metrics.ResmanUsage{
		BudgetPercent: u.BudgetPercent,
		HeadroomBytes: u.HeadroomBytes,
		UnifiedMemory: u.UnifiedMemory,
		RAMTotal:      u.RAMTotal,
		RAMBudget:     u.RAMBudget,
		RAMUsed:       u.RAMUsed,

		Devices: make([]metrics.ResmanDeviceUsage, 0, len(u.Devices))}
	for _, d := range u.Devices {
		pu.Devices = append(pu.Devices, metrics.ResmanDeviceUsage{
			Name:        d.Name,
			Type:        d.Type,
			TotalBytes:  d.TotalBytes,
			BudgetBytes: d.BudgetBytes,
			UsedBytes:   d.UsedBytes,
		})
	}

	pu.Reservations = make([]metrics.ResmanReservation, 0, len(u.Reservations))
	for _, r := range u.Reservations {
		per := make([]metrics.ResmanPerDevice, 0, len(r.Per))
		for _, a := range r.Per {
			per = append(per, metrics.ResmanPerDevice{Name: a.Name, Bytes: a.Bytes})
		}
		pu.Reservations = append(pu.Reservations, metrics.ResmanReservation{
			Key:       r.Key,
			RAMBytes:  r.RAMBytes,
			VRAMBytes: r.VRAMBytes,
			Per:       per,
		})
	}

	metrics.PublishResmanUsage(pu)
	metrics.SetPoolItemsInPool(c.backend, int(items))
	metrics.SetPoolInflightLoads(c.backend, inflight)
}
