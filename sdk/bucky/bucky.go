package bucky

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ardanlabs/kronk/sdk/bucky/model"
	"github.com/ardanlabs/kronk/sdk/kronk"
)

// Version contains the current version of the bucky SDK package.
const Version = kronk.Version

// ErrAdmissionTimeout indicates that a request could not obtain an admission
// permit within the configured admission timeout.
var ErrAdmissionTimeout = kronk.ErrAdmissionTimeout

// ErrModelUnavailable indicates that the handle is unloading or has been unloaded.
var ErrModelUnavailable = kronk.ErrModelUnavailable

// =============================================================================

// Bucky provides a concurrently safe API for using whisper.cpp. Each Bucky
// owns one model.Model and shared whisper.Context. The model maintains a pool
// of independent whisper.State values. The admission channel permits up to
// Config.NSeqMax concurrent operations plus Config.QueueDepth waiting calls.
type Bucky struct {
	cfg           model.Config
	model         *model.Model
	admissionCh   chan struct{}
	activeStreams atomic.Int32
	shutdown      sync.Mutex
	shutdownFlag  bool
	modelInfo     model.ModelInfo
}

// New provides the ability to use a whisper model in a concurrently
// safe way.
func New(opts ...model.Option) (*Bucky, error) {
	return NewWithContext(context.Background(), opts...)
}

// NewWithContext provides the ability to use a whisper model in a
// concurrently safe way. The context is used to support logging trace
// ids during model loading.
func NewWithContext(ctx context.Context, opts ...model.Option) (*Bucky, error) {
	if !Initialized() {
		return nil, fmt.Errorf("new: the Init() function has not been called")
	}

	// -------------------------------------------------------------------------

	cfg := model.NewConfig(opts...)

	mdl, err := model.NewModel(ctx, cfg)
	if err != nil {
		return nil, err
	}

	resolved := mdl.Config()

	// The state pool limits active inference to NSeqMax. QueueDepth
	// admits additional calls to wait for a state.
	admissionCapacity := max(resolved.NSeqMax, 1) + resolved.QueueDepth

	b := Bucky{
		cfg:         resolved,
		model:       mdl,
		admissionCh: make(chan struct{}, admissionCapacity),
		modelInfo:   mdl.ModelInfo(),
	}

	return &b, nil
}

// ModelConfig returns a copy of the resolved configuration being
// used.
func (b *Bucky) ModelConfig() model.Config {
	return b.cfg
}

// ModelInfo returns the static information about the loaded model.
func (b *Bucky) ModelInfo() model.ModelInfo {
	return b.modelInfo
}

// ActiveStreams returns the number of in-flight transcribe calls.
func (b *Bucky) ActiveStreams() int {
	return int(b.activeStreams.Load())
}

// SystemInfo returns the whisper.cpp system info string parsed into a
// key/value map for observability output.
func (b *Bucky) SystemInfo() map[string]string {
	return model.SystemInfo()
}

// Unload rejects new requests with ErrModelUnavailable, waits for active
// requests to finish and releases the model. If the wait times out or is
// canceled, the handle accepts requests again.
func (b *Bucky) Unload(ctx context.Context) error {
	if _, exists := ctx.Deadline(); !exists {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}

	// -------------------------------------------------------------------------

	b.shutdown.Lock()
	if b.shutdownFlag {
		b.shutdown.Unlock()
		return fmt.Errorf("unload: already unloaded or unloading")
	}
	b.shutdownFlag = true
	b.shutdown.Unlock()

	for b.activeStreams.Load() > 0 {
		select {
		case <-ctx.Done():
			active := b.activeStreams.Load()
			b.shutdown.Lock()
			b.shutdownFlag = false
			b.shutdown.Unlock()
			return fmt.Errorf("unload: cannot unload, too many active-streams[%d]: %w", active, ctx.Err())

		case <-time.After(100 * time.Millisecond):
		}
	}

	// -------------------------------------------------------------------------

	if err := b.model.Unload(ctx); err != nil {
		return fmt.Errorf("unload: failed to unload model, model-id[%s]: %w", b.model.ModelInfo().ID, err)
	}

	return nil
}
