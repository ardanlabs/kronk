// Package pool is the application-facing entry point for Kronk's
// model pools.
//
// One call to New gives you back a Pool that holds:
//
//   - a shared resman.Manager (built from the host's detected device
//     topology),
//   - a kronk (llama) pool wired around it,
//   - a bucky (whisper) pool wired around it,
//   - a malina (stable-diffusion) pool wired around it.
//
// Each domain-level HTTP handler then takes the typed sub-pool it
// needs: embedapp / chatapp / etc. take p.Kronk; audioapp takes
// p.Bucky. The application never has to wire the resman manually or
// know which backend a given endpoint serves — the endpoint itself
// already encodes that choice.
//
// The generic pool engine lives in sub-package sdk/pool/engine. It is
// for backend authors only; application code should not import it
// directly.
package pool

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	buckypool "github.com/ardanlabs/kronk/sdk/bucky/pool"
	kronkpool "github.com/ardanlabs/kronk/sdk/kronk/pool"
	malinapool "github.com/ardanlabs/kronk/sdk/malina/pool"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	buckymodels "github.com/ardanlabs/kronk/sdk/tools/bucky/models"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	malinamodels "github.com/ardanlabs/kronk/sdk/tools/malina/models"
	"github.com/ardanlabs/kronk/sdk/tools/modelconfig"
	kronkmodels "github.com/ardanlabs/kronk/sdk/tools/models"
)

// Config carries the settings for the application-facing pool.
//
// KronkModels, BuckyModels, and MalinaModels are the pre-built catalogs the
// underlying backend pools consult for path / size resolution. At
// least one must be supplied; any may be nil to disable that backend.
//
// BudgetPercent feeds the shared resman.Manager. When zero or negative, dedicated GPUs
// budget all VRAM and other memory keeps the default 90% policy.
// ModelsInPool applies to both backend pools and defaults to 10
// when zero. TTL also applies to both pools; zero disables idle
// expiration and negative values are invalid.
type Config struct {
	Log             applog.Logger
	KronkModels     *kronkmodels.Models
	BuckyModels     *buckymodels.Models
	MalinaModels    *malinamodels.Models
	ModelConfigFile string
	BudgetPercent   int
	ModelsInPool    int
	TTL             time.Duration
	InsecureLogging bool
}

// Pool is the application-facing pool. It owns the shared resource
// manager and the per-backend typed pools.
type Pool struct {
	Resman *resman.Manager
	Kronk  *kronkpool.Pool
	Bucky  *buckypool.Pool
	Malina *malinapool.Pool
}

// ModelDetail re-exports so observability code (BUI, toolapp) does not
// have to pull in the kronk sub-package just to format byte counts or
// talk about model status entries.
type ModelDetail = kronkpool.ModelDetail

// IMCSessionDetail re-exports the current state of one allocated IMC cache
// entry.
type IMCSessionDetail = kronkpool.IMCSessionDetail

// IMCSystemCacheDetail re-exports one immutable System preload entry.
type IMCSystemCacheDetail = kronkpool.IMCSystemCacheDetail

// BatchEngineDetail re-exports the current generation scheduler state for one
// loaded model.
type BatchEngineDetail = kronkpool.BatchEngineDetail

const (
	ModelStatusLoaded  = kronkpool.ModelStatusLoaded
	ModelStatusLoading = kronkpool.ModelStatusLoading
)

// HumanBytes formats a byte count using binary (IEC) units.
func HumanBytes(n int64) string {
	return kronkpool.HumanBytes(n)
}

// New builds the resource manager and every enabled backend pool.
//
// At least one model catalog must be set;
// otherwise no pools would be built and the facade would be useless.
func New(cfg Config) (*Pool, error) {
	if cfg.Log == nil {
		return nil, errors.New("new: log is required")
	}
	if cfg.KronkModels == nil && cfg.BuckyModels == nil && cfg.MalinaModels == nil {
		return nil, errors.New("new: at least one model catalog is required")
	}

	var modelCfg modelconfig.Document
	if cfg.ModelConfigFile != "" {
		var err error
		modelCfg, err = modelconfig.Load(cfg.ModelConfigFile)
		if err != nil {
			return nil, fmt.Errorf("new: loading model config: %w", err)
		}
	}

	devs := devices.List()
	rm, err := resman.New(resman.Config{
		Snapshot:      resman.FromDevices(devs),
		BudgetPercent: cfg.BudgetPercent,
	})
	if err != nil {
		return nil, fmt.Errorf("new: resource manager: %w", err)
	}

	p := Pool{
		Resman: rm,
	}

	if cfg.KronkModels != nil {
		kp, err := kronkpool.New(kronkpool.Config{
			Log:             cfg.Log,
			Models:          cfg.KronkModels,
			Resman:          rm,
			StartupDevices:  &devs,
			ModelConfig:     modelCfg.Models,
			ModelsInPool:    cfg.ModelsInPool,
			TTL:             cfg.TTL,
			InsecureLogging: cfg.InsecureLogging,
		})
		if err != nil {
			return nil, fmt.Errorf("new: kronk pool: %w", err)
		}
		p.Kronk = kp
	}

	if cfg.BuckyModels != nil {
		bp, err := buckypool.New(buckypool.Config{
			Log:          cfg.Log,
			Models:       cfg.BuckyModels,
			Resman:       rm,
			ModelConfig:  modelCfg.BuckyModels,
			ModelsInPool: cfg.ModelsInPool,
			TTL:          cfg.TTL,
		})
		if err != nil {
			return nil, fmt.Errorf("new: bucky pool: %w", err)
		}
		p.Bucky = bp
	}

	if cfg.MalinaModels != nil {
		mp, err := malinapool.New(malinapool.Config{
			Log:          cfg.Log,
			Models:       cfg.MalinaModels,
			Resman:       rm,
			ModelConfig:  modelCfg.MalinaModels,
			ModelsInPool: cfg.ModelsInPool,
			TTL:          cfg.TTL,
		})
		if err != nil {
			return nil, fmt.Errorf("new: malina pool: %w", err)
		}
		p.Malina = mp
	}

	return &p, nil
}

// Shutdown drains every enabled backend pool. It honors the supplied
// context deadline; each backend is given the same context.
func (p *Pool) Shutdown(ctx context.Context) error {
	var errs []error

	if p.Kronk != nil {
		if err := p.Kronk.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("kronk: %w", err))
		}
	}

	if p.Bucky != nil {
		if err := p.Bucky.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("bucky: %w", err))
		}
	}

	if p.Malina != nil {
		if err := p.Malina.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("malina: %w", err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("shutdown: %w", errors.Join(errs...))
	}
	return nil
}
