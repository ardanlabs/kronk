// Package kronk provides support for working with models using llama.cpp via yzma.
package kronk

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/internal/drain"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Version contains the current version of the kronk package. Bump this in
// the same commit that prepares a `v<X.Y.Z>` release tag — CI guards the
// release pipeline (.github/workflows/release.yaml and docker.yml, via
// .github/scripts/check-version.sh) and refuses to publish a tag whose
// value does not match this constant.
const Version = "1.33.6-rc"

// =============================================================================

// Kronk provides a concurrently safe api for using llama.cpp to access models.
type Kronk struct {
	cfg           model.Config
	model         *model.Model
	admissionCh   chan struct{}
	activeStreams atomic.Int32
	shutdown      sync.Mutex
	state         shutdownState // Guarded by shutdown.
	modelInfo     model.ModelInfo
}

type shutdownState uint8

const (
	modelReady shutdownState = iota
	modelUnloading
	modelUnloadFailed
	modelUnloaded
)

// New provides the ability to use models in a concurrently safe way.
func New(opts ...model.Option) (*Kronk, error) {
	return NewWithContext(context.Background(), opts...)
}

// NewWithContext provides the ability to use models in a concurrently safe way.
// The context is used to support logging trace ids during model loading.
func NewWithContext(ctx context.Context, opts ...model.Option) (*Kronk, error) {
	if !Initialized() {
		return nil, fmt.Errorf("new: the Init() function has not been called")
	}

	// -------------------------------------------------------------------------

	cfg := model.NewConfig(opts...)

	if cfg.AutoTune && !cfg.AutoTuned {
		var err error
		cfg, err = ResolveAutoTuneConfig(ctx, cfg, nil)
		if err != nil {
			return nil, err
		}
	}

	// -------------------------------------------------------------------------

	mdl, err := model.NewModel(ctx, cfg)
	if err != nil {
		return nil, err
	}

	mi := mdl.ModelInfo()
	adjustedCfg := mdl.Config()

	// -------------------------------------------------------------------------
	// Embed/rerank models cap concurrent admissions at NSeqMax. Their model
	// runtime batches complete inputs from admitted calls on one shared context.
	// Text/vision/audio models use the generation batch engine with queue depth.

	var semCapacity int

	switch {
	case mi.IsEmbedModel || mi.IsRerankModel:
		semCapacity = embedOrRerankAdmissionCapacity(adjustedCfg)

	case mi.IsDecisionModel:
		semCapacity = decisionAdmissionCapacity(adjustedCfg)

	default:
		semCapacity = generationAdmissionCapacity(adjustedCfg)
	}

	// -------------------------------------------------------------------------

	krn := Kronk{
		cfg:         adjustedCfg,
		model:       mdl,
		admissionCh: make(chan struct{}, semCapacity),
		modelInfo:   mi,
	}

	return &krn, nil
}

func embedOrRerankAdmissionCapacity(cfg model.Config) int {
	return max(cfg.NSeqMax(), 1)
}

func decisionAdmissionCapacity(cfg model.Config) int {
	return max(cfg.NSeqMax(), 1) * cfg.QueueDepth()
}

func generationAdmissionCapacity(cfg model.Config) int {
	return max(cfg.NSeqMax(), 1) * cfg.QueueDepth()
}

// ModelConfig returns a copy of the configuration being used. This may be
// different from the configuration passed to New() if the model has
// overridden any of the settings.
func (krn *Kronk) ModelConfig() model.Config {
	return krn.cfg
}

// SystemInfo returns system information.
func (krn *Kronk) SystemInfo() map[string]string {
	result := make(map[string]string)

	for part := range strings.SplitSeq(llama.PrintSystemInfo(), "|") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		// Remove the "= 1" or similar suffix
		if idx := strings.Index(part, "="); idx != -1 {
			part = strings.TrimSpace(part[:idx])
		}

		// Check for "Key : Value" pattern
		switch kv := strings.SplitN(part, ":", 2); len(kv) {
		case 2:
			key := strings.TrimSpace(kv[0])
			value := strings.TrimSpace(kv[1])
			result[key] = value
		default:
			result[part] = "on"
		}
	}

	return result
}

// ModelInfo returns the model information.
func (krn *Kronk) ModelInfo() model.ModelInfo {
	return krn.modelInfo
}

// InputCapabilities returns cached runtime input capabilities for the loaded model.
func (krn *Kronk) InputCapabilities() model.InputCapabilities {
	return krn.model.InputCapabilities()
}

// ModelID returns the identifier emitted by public inference responses.
func (krn *Kronk) ModelID() string {
	if krn.cfg.ResponseModelID != "" {
		return krn.cfg.ResponseModelID
	}

	return krn.modelInfo.ID
}

// ActiveStreams counts requests using or waiting for the model. Cancelled
// embedding and reranking requests remain active until the batch engine
// finishes their work.
func (krn *Kronk) ActiveStreams() int {
	return int(krn.activeStreams.Load())
}

// IMCSessions returns the current state of the model's allocated IMC cache
// entries. An unloaded model has no sessions.
func (krn *Kronk) IMCSessions() []model.IMCSessionDetail {
	krn.shutdown.Lock()
	defer krn.shutdown.Unlock()

	if krn.state != modelReady {
		return nil
	}

	return krn.model.IMCSessions()
}

// IMCSystemCaches returns the model's immutable System cache pool entries.
func (krn *Kronk) IMCSystemCaches() []model.IMCSystemCacheDetail {
	krn.shutdown.Lock()
	defer krn.shutdown.Unlock()

	if krn.state != modelReady {
		return nil
	}

	return krn.model.IMCSystemCaches()
}

// BatchEngineSnapshot returns the latest generation scheduler state. Models
// used only for embeddings or reranking do not expose a batch engine.
func (krn *Kronk) BatchEngineSnapshot() (model.BatchEngineSnapshot, bool) {
	krn.shutdown.Lock()
	defer krn.shutdown.Unlock()

	if krn.state != modelReady {
		return model.BatchEngineSnapshot{}, false
	}

	return krn.model.BatchEngineSnapshot()
}

// Ready reports whether the handle and its inference engine accept requests.
// A timeout waiting for active requests leaves a healthy model ready. A
// terminal engine failure or failed model shutdown makes it unavailable.
func (krn *Kronk) Ready() bool {
	krn.shutdown.Lock()
	defer krn.shutdown.Unlock()

	return krn.state == modelReady && (krn.model == nil || krn.model.Ready())
}

// Unload closes admission, waits for active requests to finish and releases
// the model. If the wait times out, admission reopens. If model shutdown
// fails, retry Unload with a fresh context to finish cleanup.
func (krn *Kronk) Unload(ctx context.Context) error {
	_, err := krn.unload(ctx, false, krn.model.Unload)
	return err
}

// UnloadIfIdle releases the model only when no requests or other unloads
// are active. It returns (false, nil) when busy and (true, nil) if cleanup
// already completed. A failed cleanup can be retried.
func (krn *Kronk) UnloadIfIdle(ctx context.Context) (bool, error) {
	return krn.unload(ctx, true, krn.model.Unload)
}

func (krn *Kronk) unload(ctx context.Context, idleOnly bool, unloadModel func(context.Context) error) (bool, error) {
	if _, exists := ctx.Deadline(); !exists {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}

	// Close admission under the same lock as the active-use check. Readiness
	// probes must not wait behind another caller's drain deadline.
	krn.shutdown.Lock()
	if krn.state == modelUnloading || krn.state == modelUnloaded {
		completed := krn.state == modelUnloaded
		krn.shutdown.Unlock()
		if idleOnly {
			return completed, nil
		}
		return false, fmt.Errorf("unload: already unloaded")
	}
	if idleOnly && krn.activeStreams.Load() > 0 {
		krn.shutdown.Unlock()
		return false, nil
	}
	krn.state = modelUnloading
	krn.shutdown.Unlock()

	if err := drain.Wait(ctx, &krn.activeStreams); err != nil {
		krn.shutdown.Lock()
		krn.state = modelReady
		krn.shutdown.Unlock()
		return false, fmt.Errorf("unload: cannot unload, too many active-streams[%d]: %w", krn.activeStreams.Load(), err)
	}

	// The engine may have stopped accepting work even if cleanup times out.
	// Allow another cleanup attempt without reopening admission.
	err := unloadModel(ctx)

	krn.shutdown.Lock()
	defer krn.shutdown.Unlock()

	if err != nil {
		krn.state = modelUnloadFailed
		return true, fmt.Errorf("unload: failed to unload model, model-id[%s]: %w", krn.modelInfo.ID, err)
	}

	krn.state = modelUnloaded
	return true, nil
}
