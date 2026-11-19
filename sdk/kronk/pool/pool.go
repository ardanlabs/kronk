// Package pool manages a pool of kronk APIs for specific llama models.
// Used by the model server to manage the number of models that are
// maintained in memory at any given time.
//
// The pool is a thin, llama-typed wrapper around the generic engine in
// sdk/pool. The cache, eviction policy, budget reservations, and
// concurrent-load deduplication live in the core; the llama-specific
// planning, loading, and display logic lives in this package's
// llama.go (which implements loader.Loader[*kronk.Kronk]). Sibling
// wrappers in sdk/bucky/pool (whisper) follow the same shape and
// share the resman.Manager passed in via Config.Resman so VRAM/RAM
// budgeting is unified across every backend.
package pool

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/pool/engine"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/modelconfig"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// ErrServerBusy is returned when the pool cannot make room for a new
// entry because no idle pool entry is available to evict. It aliases
// the core sentinel so errors.Is works across both packages.
var ErrServerBusy = engine.ErrServerBusy

// ErrNoCapacity is returned when a request's memory footprint can never
// fit in the configured budget on this hardware, even on an empty pool
// (e.g. an over-spec'd context window). It is the pool's public
// translation of the internal resman.ErrNoCapacity so callers can match
// on a pool-level sentinel without importing resman.
var ErrNoCapacity = errors.New("pool: insufficient memory budget")

// HumanBytes formats a byte count using binary (IEC) units. It aliases
// the core helper so existing callers of pool.HumanBytes keep working.
func HumanBytes(n int64) string {
	return engine.HumanBytes(n)
}

// Config represents settings for the kronk (llama) pool.
//
// Models is the pre-built catalog the pool consults for path / size
// resolution. Required.
//
// Resman is the shared resource manager. Building it outside the pool
// lets every backend (kronk, bucky, …) charge the same byte budget.
// Required.
//
// ModelConfigFile is the optional per-model override file. Empty means
// no overrides.
//
// ModelConfig supplies already parsed per-model overrides. When non-nil it
// takes precedence over ModelConfigFile.
//
// ModelsInPool is the safety-net cap on the number of distinct entries
// the pool keeps, independent of the byte budget. Defaults to 10 when
// zero.
//
// TTL is the time an existing model can live in the pool without being
// used. Zero disables idle expiration. Negative values are invalid.
//
// InsecureLogging, when true, logs potentially sensitive data such as
// message content and detailed model configuration.
type Config struct {
	Log    kronk.Logger
	Models *models.Models
	Resman *resman.Manager
	// StartupDevices is the immutable hardware snapshot AutoTune uses for
	// pooled catalog models. When nil, New captures devices.List once.
	StartupDevices  *devices.Devices
	ModelConfigFile string
	ModelConfig     map[string]models.ModelConfig
	ModelsInPool    int
	TTL             time.Duration
	InsecureLogging bool
}

// Default config value applied when ModelsInPool is zero.
const (
	defaultModelsInPool = 10
)

func validateConfig(cfg Config) (Config, error) {
	if cfg.Log == nil {
		return Config{}, errors.New("log is required")
	}
	if cfg.Models == nil {
		return Config{}, errors.New("models is required")
	}
	if cfg.Resman == nil {
		return Config{}, errors.New("resman is required")
	}

	if cfg.ModelsInPool <= 0 {
		cfg.ModelsInPool = defaultModelsInPool
	}
	if cfg.TTL < 0 {
		return Config{}, errors.New("ttl must be >= 0")
	}

	return cfg, nil
}

// =============================================================================

// Pool manages a set of Kronk APIs for use. It maintains a pool of
// these APIs and will unload them over time if not in use.
type Pool struct {
	engine *engine.Pool[*kronk.Kronk]
	llama  *Llama
	models *models.Models
	resman *resman.Manager
}

// New constructs the pool for use.
func New(cfg Config) (*Pool, error) {
	cfg, err := validateConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("new: %w", err)
	}

	mc := cfg.ModelConfig
	if mc == nil && cfg.ModelConfigFile != "" {
		doc, err := modelconfig.Load(cfg.ModelConfigFile)
		if err != nil {
			return nil, fmt.Errorf("new: loading model config: %w", err)
		}
		mc = doc.Models
	}
	if mc == nil {
		mc = map[string]models.ModelConfig{}
	}
	for modelID := range mc {
		if _, err := models.ParseModelID(modelID); err != nil {
			return nil, fmt.Errorf("new: model config key: %w", err)
		}
	}

	var startupDevices devices.Devices
	if cfg.StartupDevices == nil {
		startupDevices = devices.List()
	} else {
		startupDevices = cloneDevices(*cfg.StartupDevices)
	}

	llama := newLlama(cfg.Log, cfg.Models, mc, cfg.Resman, startupDevices, cfg.InsecureLogging)

	c, err := engine.New(engine.Config{
		Log:      cfg.Log,
		Resman:   cfg.Resman,
		MaxItems: cfg.ModelsInPool,
		TTL:      cfg.TTL,
		Backend:  "kronk",
	}, llama)
	if err != nil {
		return nil, fmt.Errorf("new: constructing pool core: %w", err)
	}

	p := Pool{
		engine: c,
		llama:  llama,
		models: cfg.Models,
		resman: cfg.Resman,
	}

	c.LogResmanInit(context.Background())

	return &p, nil
}

func cloneDevices(src devices.Devices) devices.Devices {
	dst := src
	dst.Devices = slices.Clone(src.Devices)
	return dst
}

// ResourceManager returns the pool's underlying resource manager.
func (p *Pool) ResourceManager() *resman.Manager {
	return p.resman
}

// Shutdown releases all apis from the pool and performs a proper
// unloading.
func (p *Pool) Shutdown(ctx context.Context) error {
	return p.engine.Shutdown(ctx)
}

// AquireModel will provide a kronk API for the specified model. If
// the model is not in the pool, an API for the model will be created.
func (p *Pool) AquireModel(ctx context.Context, modelID string) (*kronk.Kronk, error) {
	id, err := models.ParseModelID(modelID)
	if err != nil {
		return nil, fmt.Errorf("acquire-model: %w", err)
	}
	if id.Profile != "" {
		if _, exists := p.llama.modelConfig[id.String()]; !exists {
			return nil, fmt.Errorf("acquire-model: %w: configuration %q", models.ErrModelNotFound, id.String())
		}
	}

	krn, err := p.engine.Acquire(ctx, loader.LoadRequest{
		ModelID: id.String(),
		Key:     id.String(),
	})
	return krn, translateCapacityError(err)
}

// AquireCustom will provide a kronk API for a model using a pre-built config.
// This bypasses the normal catalog resolution path. The key includes the
// canonical model ID followed by the custom workload name.
func (p *Pool) AquireCustom(ctx context.Context, key string, cfg model.Config) (*kronk.Kronk, error) {
	modelID, err := customModelID(key)
	if err != nil {
		return nil, err
	}
	cfg.ResponseModelID = modelID
	if cfg.AutoTune && !cfg.AutoTuned {
		budget := p.llama.autoTuneBudgetFor(cfg)
		cfg, err = kronk.ResolveAutoTuneConfig(ctx, cfg, &budget)
		if err != nil {
			return nil, translateCapacityError(err)
		}
	}
	krn, err := p.engine.Acquire(ctx, loader.LoadRequest{
		ModelID: modelID,
		Key:     key,
		Custom:  cfg,
	})
	return krn, translateCapacityError(err)
}

func customModelID(key string) (string, error) {
	if _, err := models.ParseModelID(key); err == nil {
		return "", fmt.Errorf("acquire-custom: key %q collides with a catalog model id", key)
	}

	// Skip the provider separator so a model named "training" is not
	// mistaken for the workload delimiter.
	providerEnd := strings.IndexByte(key, '/') + 1
	modelID := key
	if before, suffix, found := strings.Cut(key[providerEnd:], "/training/"); found && !strings.Contains(before, "/playground/") {
		if suffix == "" {
			return "", fmt.Errorf("acquire-custom: invalid key %q: empty training run/session suffix", key)
		}
		modelID = key[:providerEnd] + before
	} else {
		modelID = strings.TrimSuffix(key, "/custom/accuracy")
		modelID = strings.TrimSuffix(modelID, "/custom/efficiency")
		modelID = strings.TrimSuffix(modelID, "/custom/preparation")
		if before, _, found := strings.Cut(modelID, "/playground/"); found {
			modelID = before
		}
	}
	if modelID == key {
		return "", fmt.Errorf("acquire-custom: invalid key %q", key)
	}
	if _, err := models.ParseModelID(modelID); err != nil {
		return "", fmt.Errorf("acquire-custom: %w", err)
	}

	return modelID, nil
}

// translateCapacityError exposes resource-manager capacity failures through
// this package's public sentinel while preserving the detailed original error.
func translateCapacityError(err error) error {
	if errors.Is(err, resman.ErrNoCapacity) {
		return fmt.Errorf("%w: %w", ErrNoCapacity, err)
	}
	return err
}

// ModelConfig returns the loaded per-model configuration overrides.
func (p *Pool) ModelConfig() map[string]models.ModelConfig {
	return p.llama.ModelConfig()
}

// ResolvedModelConfig returns the same budgeted configuration used to prepare
// a model for planning and loading.
func (p *Pool) ResolvedModelConfig(modelID string) (models.ModelConfig, error) {
	return p.llama.ResolvedModelConfig(modelID)
}

// ResolvedKronkConfig returns the same budgeted runtime configuration used to
// prepare a model for planning and loading.
func (p *Pool) ResolvedKronkConfig(modelID string) (model.Config, error) {
	return p.llama.ResolvedKronkConfig(modelID)
}

// GetExisting returns a pooled model if it exists, without creating
// one.
func (p *Pool) GetExisting(key string) (*kronk.Kronk, bool) {
	return p.engine.GetExisting(key)
}

// Invalidate removes a single entry from the pool, triggering unload.
//
// This is fire-and-forget: the eviction callback runs asynchronously,
// so the resource manager's reservation may not be released by the
// time this returns. Callers that need a consistent post-eviction view
// of the pool should use InvalidateSync instead.
func (p *Pool) Invalidate(key string) {
	p.engine.Invalidate(key)
}

// InvalidateSync invalidates a cache entry and waits for the eviction callback
// to release the underlying resource manager reservation. If unloading fails,
// the model and reservation remain in the pool and the error is returned.
func (p *Pool) InvalidateSync(ctx context.Context, key string) error {
	return p.engine.InvalidateSync(ctx, key)
}

// =============================================================================

// ModelStatus returns information about the current models in the
// pool.
//
// The result includes both fully loaded models (entries currently in
// the cache) and in-flight loads (memory reservations that have not
// yet completed their GGUF read). The latter are returned with
// Status=ModelStatusLoading so BUI/observability can show them as
// occupying budget while still being unavailable to serve requests.
//
// Cache keys use provider/modelID or provider/modelID/profile. The catalog
// resolver recovers the physical model metadata without discarding a profile.
func (p *Pool) ModelStatus() ([]ModelDetail, error) {
	ps := make([]ModelDetail, 0)
	loadedKeys := make(map[string]struct{})
	entries := slices.Collect(p.engine.Coldest())
	usage := p.resman.Usage()

	// Build the catalog view once per status request. Looking it up for every
	// loaded key rereads and decodes the index and stats every installed model.
	filesByID := make(map[string]models.File)
	if files, err := p.models.Files(); err == nil {
		for _, file := range files {
			filesByID[file.OwnedBy+"/"+file.ID] = file
		}
	}

	reservationBytes := make(map[string]int64, len(usage.Reservations))
	for _, reservation := range usage.Reservations {
		reservationBytes[reservation.Key] = reservation.VRAMBytes + reservation.RAMBytes
	}

	for _, entry := range entries {
		modelID, err := models.ParseModelID(catalogModelID(entry.Key))
		if err != nil {
			continue
		}

		mi, ok := filesByID[modelID.Base()]
		if !ok {
			continue
		}

		krn := entry.Value
		disp := p.llama.Display(krn, modelID.Base())

		if usage.UnifiedMemory {
			if bytes, exists := reservationBytes[entry.Key]; exists {
				disp.VRAMTotal = bytes
			}
		}

		ps = append(ps, ModelDetail{
			ID:            entry.Key,
			Backend:       "kronk",
			OwnedBy:       mi.OwnedBy,
			ModelFamily:   mi.ModelFamily,
			Size:          mi.Size,
			VRAMTotal:     disp.VRAMTotal,
			KVCache:       disp.KVCache,
			Slots:         max(disp.Slots, 1),
			ExpiresAt:     p.engine.EntryExpiresAt(entry),
			ActiveStreams: krn.ActiveStreams(),
			Status:        ModelStatusLoaded,
		})
		loadedKeys[entry.Key] = struct{}{}
	}

	// Surface any in-flight reservations (memory accounted for by the
	// resource manager but the underlying kronk.Kronk has not finished
	// loading and is not yet in the cache). Without this, the
	// "Active Reservations" panel and the "Running Models" grid
	// disagree during the SHA-verify + GGUF-read window.
	//
	// The resman is shared across backends, so filter by
	// p.engine.HasTicket to only surface kronk's own in-flight loads.
	// Without this guard, bucky reservations leak in as fake "loading"
	// kronk entries with no size/owner/family populated.
	for _, r := range usage.Reservations {
		if _, ok := loadedKeys[r.Key]; ok {
			continue
		}
		if !p.engine.HasTicket(r.Key) {
			continue
		}

		var ownedBy, modelFamily string
		var size int64
		if modelID, err := models.ParseModelID(catalogModelID(r.Key)); err == nil {
			if mi, ok := filesByID[modelID.Base()]; ok {
				ownedBy = mi.OwnedBy
				modelFamily = mi.ModelFamily
				size = mi.Size
			}
		}

		ps = append(ps, ModelDetail{
			ID:          r.Key,
			Backend:     "kronk",
			OwnedBy:     ownedBy,
			ModelFamily: modelFamily,
			Size:        size,
			VRAMTotal:   r.VRAMBytes + r.RAMBytes,
			Status:      ModelStatusLoading,
		})
	}

	return ps, nil
}

func catalogModelID(key string) string {
	if modelID, _, found := strings.Cut(key, "/playground/"); found {
		return modelID
	}
	return key
}

// IMCSessions returns the current IMC cache entries for loaded models. It does
// not load models or retain session history.
func (p *Pool) IMCSessions() []IMCSessionDetail {
	details := make([]IMCSessionDetail, 0)

	for key, krn := range p.engine.All() {
		for _, session := range krn.IMCSessions() {
			details = append(details, IMCSessionDetail{
				ModelID:          key,
				IMCSessionDetail: session,
			})
		}
	}

	slices.SortFunc(details, func(a, b IMCSessionDetail) int {
		if n := cmp.Compare(a.ModelID, b.ModelID); n != 0 {
			return n
		}
		return cmp.Compare(a.ID, b.ID)
	})

	return details
}

// IMCSystemCaches returns System cache pool entries for loaded models.
func (p *Pool) IMCSystemCaches() []IMCSystemCacheDetail {
	details := make([]IMCSystemCacheDetail, 0)

	for key, krn := range p.engine.All() {
		for _, cache := range krn.IMCSystemCaches() {
			details = append(details, IMCSystemCacheDetail{
				ModelID:              key,
				IMCSystemCacheDetail: cache,
			})
		}
	}

	slices.SortFunc(details, func(a, b IMCSystemCacheDetail) int {
		if n := cmp.Compare(a.ModelID, b.ModelID); n != 0 {
			return n
		}
		return cmp.Compare(a.ID, b.ID)
	})

	return details
}

// BatchEngineSnapshots returns the latest generation scheduler state for each
// loaded language model. Embedding and reranking models are omitted.
func (p *Pool) BatchEngineSnapshots() []BatchEngineDetail {
	details := make([]BatchEngineDetail, 0)

	for key, krn := range p.engine.All() {
		snapshot, ok := krn.BatchEngineSnapshot()
		if !ok {
			continue
		}
		details = append(details, BatchEngineDetail{
			ModelID:             key,
			BatchEngineSnapshot: snapshot,
		})
	}

	slices.SortFunc(details, func(a, b BatchEngineDetail) int {
		return cmp.Compare(a.ModelID, b.ModelID)
	})

	return details
}
