// Package resman provides a resource manager that admits or rejects model
// loads based on a memory budget rather than a fixed model count. It tracks
// per-GPU VRAM reservations and a system RAM reservation, ensuring the sum
// of in-flight reservations never exceeds the configured budget.
//
// The manager is purely an in-memory accountant. It does not perform any I/O
// against the GPU or the OS; the byte counts it works with are supplied by
// callers (typically derived from models.CalculateVRAM and a devices.List
// snapshot taken once at startup).
package resman

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ardanlabs/kronk/sdk/tools/devices"
)

// Manager is the in-memory resource accountant.
type Manager struct {
	budgetPercent int
	headroomBytes int64
	defaultGPU    bool
	defaultMargin bool
	unifiedMemory bool
	devices       []Device
	deviceByName  map[string]int
	deviceBudget  []int64
	ramTotal      int64
	ramBudget     int64
	mu            sync.Mutex
	deviceUsed    []int64
	ramUsed       int64
	reservations  map[string]LoadPlan
}

// New constructs a manager from the provided snapshot and budget settings.
// CPU entries in the snapshot are ignored; only GPU devices are tracked.
func New(cfg Config) (*Manager, error) {
	defaultGPU := cfg.BudgetPercent <= 0
	if defaultGPU {
		cfg.BudgetPercent = DefaultBudgetPercent
	}

	if cfg.BudgetPercent > 100 {
		return nil, fmt.Errorf("new: budget-percent[%d] must be between 1 and 100", cfg.BudgetPercent)
	}

	headroom := cfg.HeadroomBytes
	if headroom == 0 {
		headroom = DefaultHeadroomBytes
	}

	if headroom < 0 {
		headroom = 0
	}

	m := Manager{
		budgetPercent: cfg.BudgetPercent,
		headroomBytes: headroom,
		defaultGPU:    defaultGPU,
		defaultMargin: cfg.HeadroomBytes == 0,
		unifiedMemory: cfg.Snapshot.UnifiedMemory,
		deviceByName:  make(map[string]int),
		ramTotal:      cfg.Snapshot.RAMBytes,
		reservations:  make(map[string]LoadPlan),
	}

	for _, d := range cfg.Snapshot.Devices {
		if !strings.HasPrefix(d.Type, "gpu_") {
			continue
		}

		if _, exists := m.deviceByName[d.Name]; exists {
			return nil, fmt.Errorf("new: duplicate device name[%s] in snapshot", d.Name)
		}

		idx := len(m.devices)
		m.deviceByName[d.Name] = idx
		m.devices = append(m.devices, d)

		percent, margin := m.gpuBudget(d.UnifiedMemory || d.Type == "gpu_metal")
		budget := max(int64(float64(d.TotalBytes)*float64(percent)/100.0)-margin, 0)
		m.deviceBudget = append(m.deviceBudget, budget)
		m.deviceUsed = append(m.deviceUsed, 0)
	}

	if m.ramTotal > 0 {
		// Reserve a flat 5% of total RAM as headroom for allocator slop
		// and out-of-band llama.cpp / OS allocations the VRAM
		// calculator does not account for. Without this margin a
		// reservation that fits "on paper" can leave the loader unable
		// to back its buffers, aborting inside
		// ggml_backend_buft_alloc_buffer. The percentage scales with
		// the host so the same rule works on a 16 GiB CI runner and a
		// 128 GiB workstation.
		const ramHeadroomPercent = 5
		effectivePercent := max(cfg.BudgetPercent-ramHeadroomPercent, 0)
		m.ramBudget = int64(float64(m.ramTotal) * float64(effectivePercent) / 100.0)
	}

	return &m, nil
}

func (m *Manager) gpuBudget(shared bool) (percent int, margin int64) {
	percent, margin = m.budgetPercent, m.headroomBytes
	if m.defaultGPU && !m.unifiedMemory && !shared {
		percent = 100
		if m.defaultMargin {
			margin = 0
		}
	}
	return percent, margin
}

// GPURequiredFree returns the minimum free memory for a live GPU memory report.
func (m *Manager) GPURequiredFree(d devices.DeviceInfo) uint64 {
	percent, margin := m.gpuBudget(d.UsesUnifiedMemory())
	return d.TotalBytes*uint64(100-percent)/100 + uint64(margin)
}

// FromDevices builds a Snapshot from a live devices.Devices result. The
// production wiring uses this to feed the manager from devices.List().
//
// On systems with unified memory the GPU and CPU share one physical pool.
// To avoid double-counting the same bytes against two budgets, FromDevices
// preserves the device snapshot's UnifiedMemory classification and drops
// GPU entries; the manager then tracks only system RAM.
func FromDevices(d devices.Devices) Snapshot {
	out := Snapshot{
		RAMBytes:      int64(d.SystemRAMBytes),
		UnifiedMemory: d.UnifiedMemory,
	}
	if out.UnifiedMemory {
		return out
	}

	for _, di := range d.Devices {
		if !strings.HasPrefix(di.Type, "gpu_") {
			continue
		}

		out.Devices = append(out.Devices, Device{
			Name:          di.Name,
			Type:          di.Type,
			TotalBytes:    int64(di.TotalBytes),
			UnifiedMemory: di.UsesUnifiedMemory(),
		})
	}

	return out
}

// HasGPUs reports whether the manager has any GPU devices in its snapshot.
func (m *Manager) HasGPUs() bool {
	return len(m.devices) > 0
}

// UnifiedMemory reports whether the manager was built against a
// unified-memory snapshot. Callers use this to
// switch their reservation/display math: on unified-memory systems
// the GPU and CPU share one physical pool, so charging the
// MoE-split-aware planner totals (TotalVRAM/TotalSystemRAMEst
// separately) misrepresents the real footprint. Both planner and
// observability paths should instead use a single combined "loaded
// footprint" figure (model bytes + KV cache + compute buffer).
func (m *Manager) UnifiedMemory() bool {
	return m.unifiedMemory
}

func (m *Manager) validateLocked(req PlanRequest) error {
	if req.Key == "" {
		return fmt.Errorf("reserve: key required: %w", ErrInvalidPlan)
	}
	if req.VRAMBytes < 0 || req.RAMBytes < 0 {
		return fmt.Errorf("reserve: bytes must be non-negative: %w", ErrInvalidPlan)
	}
	if _, exists := m.reservations[req.Key]; exists {
		return fmt.Errorf("reserve: key[%s]: %w", req.Key, ErrDuplicateKey)
	}
	return nil
}

func (m *Manager) availableLocked() []int64 {
	avail := make([]int64, len(m.devices))
	for i := range m.devices {
		avail[i] = m.deviceBudget[i] - m.deviceUsed[i]
	}
	return avail
}

// Reserve atomically plans and commits a reservation. On success it returns a
// ticket that must be passed to Release when the model is unloaded. On
// failure the manager state is unchanged.
func (m *Manager) Reserve(req PlanRequest) (Ticket, LoadPlan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.validateLocked(req); err != nil {
		return Ticket{}, LoadPlan{}, err
	}

	plan, err := m.planLocked(req, m.availableLocked())
	if err != nil {
		return Ticket{}, LoadPlan{}, err
	}

	if err := m.checkRAM(plan.RAMBytes, m.ramUsed); err != nil {
		return Ticket{}, LoadPlan{}, fmt.Errorf("reserve: %w", err)
	}

	for _, alloc := range plan.Per {
		m.deviceUsed[alloc.Index] += alloc.Bytes
	}

	m.ramUsed += plan.RAMBytes
	m.reservations[req.Key] = plan

	plan.Per = slices.Clone(plan.Per)
	return Ticket{Key: req.Key}, plan, nil
}

// Release returns the ticket's reservation to the budget. Releasing an
// unknown ticket is a no-op.
func (m *Manager) Release(t Ticket) {
	if t.Key == "" {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	plan, exists := m.reservations[t.Key]
	if !exists {
		return
	}

	for _, alloc := range plan.Per {
		m.deviceUsed[alloc.Index] -= alloc.Bytes
		if m.deviceUsed[alloc.Index] < 0 {
			m.deviceUsed[alloc.Index] = 0
		}
	}

	m.ramUsed -= plan.RAMBytes
	if m.ramUsed < 0 {
		m.ramUsed = 0
	}

	delete(m.reservations, t.Key)
}

// Usage returns a copy of the manager's current accounting.
func (m *Manager) Usage() Usage {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := Usage{
		BudgetPercent: m.budgetPercent,
		HeadroomBytes: m.headroomBytes,
		UnifiedMemory: m.unifiedMemory,
		RAMTotal:      m.ramTotal,
		RAMBudget:     m.ramBudget,
		RAMUsed:       m.ramUsed,
		Devices:       make([]DeviceUsage, len(m.devices)),
		Reservations:  make([]LoadPlan, 0, len(m.reservations)),
	}

	for i, d := range m.devices {
		out.Devices[i] = DeviceUsage{
			Index:       i,
			Name:        d.Name,
			Type:        d.Type,
			TotalBytes:  d.TotalBytes,
			BudgetBytes: m.deviceBudget[i],
			UsedBytes:   m.deviceUsed[i],
		}
	}

	for _, p := range m.reservations {
		p.Per = slices.Clone(p.Per)
		out.Reservations = append(out.Reservations, p)
	}

	return out
}

// =============================================================================

// ReclaimCandidate identifies one reservation to release from idle, ordered
// coldest first. An empty key with no error means req fits already. A single
// release is preferred; ErrNoCapacity means even releasing all idle keys
// cannot help. This is advisory: retry Reserve after each actual release.
func (m *Manager) ReclaimCandidate(req PlanRequest, idle []string) (key string, single bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.validateLocked(req); err != nil {
		return "", false, err
	}

	// Only scratch balances change. Every trial uses the same reservations
	// and the same per-device placement and RAM checks as Reserve.
	avail, used := m.availableLocked(), m.ramUsed
	check := func() error {
		if _, err := m.planLocked(req, avail); err != nil {
			return err
		}
		return m.checkRAM(req.RAMBytes, used)
	}
	if check() == nil {
		return "", false, nil
	}

	adjust := func(p LoadPlan, direction int64) {
		used -= direction * p.RAMBytes
		for _, a := range p.Per {
			avail[a.Index] += direction * a.Bytes
		}
	}

	// Prefer the smallest sufficient reservation, breaking ties by age.
	var best LoadPlan
	var candidates []LoadPlan
	seen := make(map[string]bool, len(idle))
	for _, k := range idle {
		p, ok := m.reservations[k]
		if !ok || seen[k] {
			continue
		}
		seen[k] = true
		candidates = append(candidates, p)
		adjust(p, 1)
		if check() == nil && (best.Key == "" || max(p.RAMBytes, p.VRAMBytes) < max(best.RAMBytes, best.VRAMBytes)) {
			best = p
		}
		adjust(p, -1)
	}
	if best.Key != "" {
		return best.Key, true, nil
	}

	// If all releases suffice, put back the hottest entries first wherever
	// placement still succeeds. The coldest remaining release is necessary
	// for this feasible set, even when several GPUs could host the load.
	for _, p := range candidates {
		adjust(p, 1)
	}
	if err := check(); err != nil {
		return "", false, err
	}
	var coldest string
	for _, p := range slices.Backward(candidates) {
		adjust(p, -1)
		if check() != nil {
			adjust(p, 1)
			coldest = p.Key
		}
	}
	return coldest, false, nil
}

// RAMFeasible reports whether req fits the RAM budget with no reservations.
// An unknown RAM total imposes no limit, unlike a known zero budget.
func (m *Manager) RAMFeasible(req PlanRequest) error {
	return m.checkRAM(req.RAMBytes, 0)
}

func (m *Manager) checkRAM(need, used int64) error {
	if m.ramTotal > 0 && need > m.ramBudget-used {
		return fmt.Errorf("RAM[used=%d + need=%d > budget=%d]: %w", used, need, m.ramBudget, ErrNoCapacity)
	}
	return nil
}

// VRAMFeasible reports whether req's VRAM footprint could ever be placed
// if the manager held no other reservations — i.e. it runs the exact same
// placement logic as Reserve, but against each device's full budget rather
// than its remaining budget. It returns nil when the request can fit on an
// empty manager and a wrapped ErrNoCapacity (or ErrInvalidPlan /
// ErrUnknownDevice / ErrNoGPUs) otherwise.
//
// Callers use this to reject impossible requests up front, before evicting
// any loaded models: a footprint that does not fit on an empty manager can
// never be satisfied by freeing other reservations, so walking the eviction
// loop would only gut the cache for nothing. Because it shares planLocked
// with Reserve, the feasibility verdict can never drift from the real
// split the manager would compute (single-device, pinned, explicit split,
// or auto-split across all GPUs).
//
// Use RAMFeasible separately for system memory.
func (m *Manager) VRAMFeasible(req PlanRequest) error {
	if req.VRAMBytes <= 0 && len(req.DeviceBytes) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// Plan against each device's full budget (empty-manager state).
	avail := make([]int64, len(m.devices))
	copy(avail, m.deviceBudget)

	if _, err := m.planLocked(req, avail); err != nil {
		return err
	}

	return nil
}

// planLocked resolves a PlanRequest into a LoadPlan. avail holds the bytes
// currently available on each device (indexed by device index); Reserve
// passes the remaining budget while VRAMFeasible passes the full budget.
// The caller must hold m.mu.
func (m *Manager) planLocked(req PlanRequest, avail []int64) (LoadPlan, error) {
	plan := LoadPlan{
		Key:       req.Key,
		VRAMBytes: req.VRAMBytes,
		RAMBytes:  req.RAMBytes,
	}

	if len(req.DeviceBytes) > 0 {
		return m.planDevicesLocked(req, plan, avail)
	}

	if req.VRAMBytes == 0 {
		return plan, nil
	}

	if len(m.devices) == 0 {
		return LoadPlan{}, fmt.Errorf("plan: VRAM[%d] requested: %w", req.VRAMBytes, ErrNoGPUs)
	}

	// Multi-device with explicit tensor split.
	if len(req.Devices) > 1 || (len(req.Devices) > 0 && len(req.TensorSplit) > 0) {
		return m.planSplitLocked(req, plan, avail)
	}

	// Single pinned device by name.
	if len(req.Devices) == 1 {
		idx, ok := m.deviceByName[req.Devices[0]]
		if !ok {
			return LoadPlan{}, fmt.Errorf("plan: device[%s]: %w", req.Devices[0], ErrUnknownDevice)
		}

		if !fits(avail, idx, req.VRAMBytes) {
			return LoadPlan{}, m.noCapacityErr(req.Devices[0], idx, req.VRAMBytes, avail)
		}

		plan.Per = []DeviceAllocation{{Index: idx, Name: m.devices[idx].Name, Bytes: req.VRAMBytes}}

		return plan, nil
	}

	// Unpinned but splittable: account the aggregate request across all GPUs.
	// Callers with placement-aware estimates use DeviceBytes instead.
	if req.AllowSplit && len(m.devices) > 1 {
		splitReq := req
		splitReq.Devices = make([]string, len(m.devices))
		for i, d := range m.devices {
			splitReq.Devices[i] = d.Name
		}
		return m.planSplitLocked(splitReq, plan, avail)
	}

	// Free choice: best-fit by remaining headroom.
	bestIdx := -1
	var bestRoom int64 = -1
	for idx := range m.devices {
		room := avail[idx]

		if room < req.VRAMBytes {
			continue
		}

		if room > bestRoom {
			bestRoom = room
			bestIdx = idx
		}
	}

	if bestIdx < 0 {
		return LoadPlan{}, fmt.Errorf("plan: no GPU has %d bytes free across %d device(s): %w",
			req.VRAMBytes, len(m.devices), ErrNoCapacity)
	}

	plan.Per = []DeviceAllocation{{
		Index: bestIdx,
		Name:  m.devices[bestIdx].Name,
		Bytes: req.VRAMBytes,
	}}

	return plan, nil
}

// resolveDevicesLocked ensures each GPU is charged at most once before
// comparing any individual allocation against its available capacity.
func (m *Manager) resolveDevicesLocked(names []string) ([]DeviceAllocation, error) {
	per := make([]DeviceAllocation, len(names))
	seen := make(map[int]bool, len(names))
	for i, name := range names {
		idx, ok := m.deviceByName[name]
		if !ok {
			return nil, fmt.Errorf("plan: device[%s]: %w", name, ErrUnknownDevice)
		}
		if seen[idx] {
			return nil, fmt.Errorf("plan: duplicate device[%s]: %w", name, ErrInvalidPlan)
		}
		seen[idx] = true
		per[i] = DeviceAllocation{Index: idx, Name: name}
	}
	return per, nil
}

// planSplitLocked handles the multi-device case. When TensorSplit is supplied
// it is used as the proportion vector; otherwise the request is split
// proportional to each listed device's TotalBytes (matching llama.cpp's
// auto-split heuristic). avail holds the bytes available on each device.
func (m *Manager) planSplitLocked(req PlanRequest, plan LoadPlan, avail []int64) (LoadPlan, error) {
	if len(req.TensorSplit) > 0 && len(req.TensorSplit) != len(req.Devices) {
		return LoadPlan{}, fmt.Errorf("plan: devices[%d] != tensor-split[%d]: %w",
			len(req.Devices), len(req.TensorSplit), ErrInvalidPlan)
	}

	per, err := m.resolveDevicesLocked(req.Devices)
	if err != nil {
		return LoadPlan{}, err
	}
	weights := make([]float64, len(req.Devices))
	var sum float64

	switch {
	case len(req.TensorSplit) > 0:
		for i, s := range req.TensorSplit {
			if s < 0 {
				return LoadPlan{}, fmt.Errorf("plan: negative tensor-split[%d]: %w", i, ErrInvalidPlan)
			}

			weights[i] = float64(s)
			sum += weights[i]
		}

	default:
		for i, alloc := range per {
			weights[i] = float64(m.devices[alloc.Index].TotalBytes)
			sum += weights[i]
		}
	}

	if sum <= 0 {
		return LoadPlan{}, fmt.Errorf("plan: tensor-split sum is zero: %w", ErrInvalidPlan)
	}

	var assigned int64
	for i, alloc := range per {
		var bytes int64
		if i == len(req.Devices)-1 {
			// Assign the remainder to the last device so rounding never causes
			// the sum of allocations to drift below req.VRAMBytes.
			bytes = req.VRAMBytes - assigned
		} else {
			bytes = int64(float64(req.VRAMBytes) * weights[i] / sum)
			assigned += bytes
		}

		if !fits(avail, alloc.Index, bytes) {
			return LoadPlan{}, m.noCapacityErr(alloc.Name, alloc.Index, bytes, avail)
		}

		per[i].Bytes = bytes
	}

	plan.Per = per
	return plan, nil
}

// planDevicesLocked validates calculator-provided allocations rather than
// deriving a second placement from the aggregate VRAM estimate.
func (m *Manager) planDevicesLocked(req PlanRequest, plan LoadPlan, avail []int64) (LoadPlan, error) {
	if len(req.DeviceBytes) != len(req.Devices) {
		return LoadPlan{}, fmt.Errorf("plan: devices[%d] != device-bytes[%d]: %w", len(req.Devices), len(req.DeviceBytes), ErrInvalidPlan)
	}

	per, err := m.resolveDevicesLocked(req.Devices)
	if err != nil {
		return LoadPlan{}, err
	}
	var assigned int64
	for i, bytes := range req.DeviceBytes {
		if bytes < 0 || bytes > req.VRAMBytes-assigned {
			return LoadPlan{}, fmt.Errorf("plan: invalid allocation for device[%s]: %w", per[i].Name, ErrInvalidPlan)
		}
		assigned += bytes
		per[i].Bytes = bytes
	}
	if assigned != req.VRAMBytes {
		return LoadPlan{}, fmt.Errorf("plan: device bytes[%d] != vram[%d]: %w", assigned, req.VRAMBytes, ErrInvalidPlan)
	}
	plan.Per = per
	for _, allocation := range plan.Per {
		if !fits(avail, allocation.Index, allocation.Bytes) {
			return LoadPlan{}, m.noCapacityErr(allocation.Name, allocation.Index, allocation.Bytes, avail)
		}
	}

	return plan, nil
}

// fits reports whether the device at idx can absorb an additional `need`
// bytes given the available bytes in avail.
func fits(avail []int64, idx int, need int64) bool {
	return need <= avail[idx]
}

// noCapacityErr produces a descriptive ErrNoCapacity error for a specific
// device. avail holds the bytes available on each device. Caller must hold
// m.mu.
func (m *Manager) noCapacityErr(name string, idx int, need int64, avail []int64) error {
	return fmt.Errorf("plan: device[%s] cannot fit need=%d bytes (free=%d budget=%d): %w",
		name, need, avail[idx], m.deviceBudget[idx], ErrNoCapacity)
}
