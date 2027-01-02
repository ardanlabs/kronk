package metrics

import (
	"sync"

	"github.com/prometheus/client_golang/prometheus"
)

// resmanMemoryCollector owns the per-device and per-reservation gauges. They
// are rebuilt from scratch on every publish, so they are collected as one unit:
// a scrape sees either the previous publish or the new one, never the gap
// between the reset and the refill.
type resmanMemoryCollector struct {
	mu sync.RWMutex

	deviceTotal  *prometheus.GaugeVec // labels: device, type.
	deviceBudget *prometheus.GaugeVec // labels: device, type.
	deviceUsed   *prometheus.GaugeVec // labels: device, type.
	deviceFree   *prometheus.GaugeVec // labels: device, type.
	reservation  *prometheus.GaugeVec // labels: model_id, kind=ram|vram, device.
}

func newResmanMemoryCollector() *resmanMemoryCollector {
	deviceLabels := []string{"device", "type"}

	c := resmanMemoryCollector{
		deviceTotal: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "resman_device_total_bytes",
			Help: "Per-GPU total memory in bytes.",
		}, deviceLabels),
		deviceBudget: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "resman_device_budget_bytes",
			Help: "Per-GPU budget in bytes after BudgetPercent and headroom.",
		}, deviceLabels),
		deviceUsed: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "resman_device_used_bytes",
			Help: "Per-GPU bytes currently reserved.",
		}, deviceLabels),
		deviceFree: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "resman_device_free_bytes",
			Help: "Per-GPU bytes currently free within the budget.",
		}, deviceLabels),
		reservation: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "resman_reservation_bytes",
			Help: "Per-reservation bytes, labeled by model_id, kind=ram|vram, and device.",
		}, []string{"model_id", "kind", "device"}),
	}

	return &c
}

func (c *resmanMemoryCollector) gauges() []*prometheus.GaugeVec {
	return []*prometheus.GaugeVec{c.deviceTotal, c.deviceBudget, c.deviceUsed, c.deviceFree, c.reservation}
}

func (c *resmanMemoryCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, g := range c.gauges() {
		g.Describe(ch)
	}
}

func (c *resmanMemoryCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, g := range c.gauges() {
		g.Collect(ch)
	}
}

func (c *resmanMemoryCollector) publish(u ResmanUsage) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Reset the gauges so devices that disappeared between calls do not show
	// stale values. Reservations are reset for the same reason.
	for _, g := range c.gauges() {
		g.Reset()
	}

	for _, d := range u.Devices {
		c.deviceTotal.WithLabelValues(d.Name, d.Type).Set(float64(d.TotalBytes))
		c.deviceBudget.WithLabelValues(d.Name, d.Type).Set(float64(d.BudgetBytes))
		c.deviceUsed.WithLabelValues(d.Name, d.Type).Set(float64(d.UsedBytes))
		c.deviceFree.WithLabelValues(d.Name, d.Type).Set(float64(max(d.BudgetBytes-d.UsedBytes, 0)))
	}

	for _, r := range u.Reservations {
		id := normalizeModelID(r.Key)
		if r.RAMBytes > 0 {
			c.reservation.WithLabelValues(id, "ram", "host").Set(float64(r.RAMBytes))
		}
		for _, p := range r.Per {
			if p.Bytes > 0 {
				c.reservation.WithLabelValues(id, "vram", p.Name).Set(float64(p.Bytes))
			}
		}
	}
}
