package model

import (
	"context"
	"fmt"
	"runtime"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	internalspec "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	dflash2engine "github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dflash2"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// dflash2Drafter exposes borrowed resource views and checkpoints independently
// owned KV without an auxiliary algorithm-state vector.
type dflash2Drafter struct {
	c   *draftCore
	r   *dflash2engine.Resources
	log applog.Logger
}

func (*dflash2Drafter) sealedDrafter()                             {}
func (*dflash2Drafter) kind() draftKind                            { return draftDFlash2 }
func (*dflash2Drafter) mtp() bool                                  { return false }
func (d *dflash2Drafter) core() *draftCore                         { return d.c }
func (d *dflash2Drafter) draftKVCtx() llama.Context                { return d.r.Context }
func (d *dflash2Drafter) startDraftSequence(seq llama.SeqId) error { return d.r.Reset(seq) }
func (d *dflash2Drafter) clearDraftSequence(seq llama.SeqId) error { return d.r.Reset(seq) }

func (d *dflash2Drafter) draftCheckpointState(s *slot, position llama.Pos) ([]float32, bool) {
	return nil, d.r.CheckpointReady(s.seqID, position)
}

func (d *dflash2Drafter) restoreDraftCheckpoint(s *slot, position llama.Pos, state []float32) bool {
	return len(state) == 0 && d.r.RestoreCheckpoint(s.seqID, position)
}

func (d *dflash2Drafter) clearDraftCheckpoint(s *slot) {
	d.r.ClearCheckpoint(s.seqID)
}

func (d *dflash2Drafter) retainDraftSequence(s *slot) ([]float32, bool) {
	return nil, d.r.CheckpointReady(s.seqID, s.nPast)
}

func (d *dflash2Drafter) resumeDraftSequence(s *slot, position llama.Pos, _ []float32) string {
	if !d.r.CheckpointReady(s.seqID, position) {
		return "dflash2-coverage"
	}
	return ""
}

func (d *dflash2Drafter) unload() {
	if err := d.r.Free(); err != nil {
		d.log(context.Background(), "draft-model-dflash2", "status", "cleanup-error", "err", err)
	}
}

func loadDFlash2(ctx context.Context, log applog.Logger, cfg Config, targetCtx llama.Context, targetModel llama.Model, targetParams llama.ContextParams, plan internalspec.Plan) (drafter, error) {
	metadata, tensors, err := readDFlash2Artifacts(cfg)
	if err != nil {
		return nil, err
	}
	r, err := dflash2engine.Load(dflash2engine.LoadRequest{
		TargetContext: targetCtx, TargetModel: targetModel, TargetParams: targetParams,
		TargetMetadata: metadata[0], DraftMetadata: metadata[1], DraftTensors: tensors,
		NDraft: plan.NDraft,
		LoadCompanion: func() (llama.Model, error) {
			cfgCopy := cfg
			params, ka, err := buildModelParams(ctx, &cfgCopy, false, log)
			if err != nil {
				return 0, fmt.Errorf("DFlash2 model parameters: %w", err)
			}
			model, err := loadModelFromFiles(ctx, log, []string{cfg.DrafterFile}, params)
			runtime.KeepAlive(ka)
			return model, err
		},
	})
	if err != nil {
		return nil, err
	}
	d := dflash2Drafter{
		c: &draftCore{model: r.Model, vocab: llama.ModelGetVocab(r.Model), lctx: r.Context, mem: r.Memory, nDraft: plan.NDraft},
		r: r, log: log,
	}
	log(ctx, "draft-model-dflash2", "status", "loaded", "file", cfg.DrafterFile,
		"nDraft", plan.NDraft, "nCtx", llama.NCtx(r.Context), "device_rows", r.DeviceRows())
	return &d, nil
}

var _ drafter = (*dflash2Drafter)(nil)
var _ draftSequenceLifecycle = (*dflash2Drafter)(nil)
var _ draftKVExternalizer = (*dflash2Drafter)(nil)
var _ draftResidentSequence = (*dflash2Drafter)(nil)
