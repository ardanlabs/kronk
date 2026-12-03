package model

import (
	"context"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Shared drafter contracts and classic cleanup live here. Internal MTP owns its
// native resources; its model-facing adapters are defined in mtp.go.

// drafter is the model-owned resource adapter for speculative decoding. A nil
// drafter means no speculation. Algorithm controllers own the decoding lifecycle;
// their model-facing host methods access native resources through core().
type drafter interface {
	// sealedDrafter keeps native resource adapters in the model package.
	// Algorithm controllers live behind the internal speculation contract.
	sealedDrafter()

	// kind reports the strategy for logging/metrics only.
	kind() draftKind

	// mtp reports whether this is an MTP (multi-token-prediction) head
	// strategy. True for any MTP mode (own- or shared-KV). It does not
	// grant permission to mutate or externalize the draft KV cache.
	mtp() bool

	// core returns the shared llama resources (context, memory, sampler,
	// batches, reusable buffers). Operations on these handles must respect
	// the adapter's KV ownership and externalization capabilities.
	core() *draftCore

	// unload releases owned resources without freeing borrowed target state.
	unload()
}

// draftSequenceLifecycle pairs companion sequence cleanup with the target.
// Start may retain checkpoint-restored state; clear must respect KV ownership.
// The caller drains pending decode and holds decodeMu for both operations.
type draftSequenceLifecycle interface {
	drafter
	startDraftSequence(seq llama.SeqId) error
	clearDraftSequence(seq llama.SeqId) error
}

// draftResidentSequence validates live continuation separately from checkpoint
// externalization. Shared-KV strategies can retain state without serializing it.
// The caller drains pending decode and holds decodeMu for both operations.
type draftResidentSequence interface {
	draftSequenceLifecycle

	// retainDraftSequence transfers any request-owned continuation state only
	// when the sidecar covers s.nPast. Resource-owned state stays in place.
	retainDraftSequence(s *slot) (state []float32, ok bool)

	// resumeDraftSequence validates live coverage before consuming transferred
	// state. A nonempty reason rejects reuse without changing the live state.
	resumeDraftSequence(s *slot, position llama.Pos, state []float32) string
}

// draftPromptCache owns independently reusable draft prompt state. It is
// distinct from target-paired sequence state and checkpoint externalization.
type draftPromptCache interface {
	drafter
	finishDraftPrompt(ctx context.Context, log applog.Logger, s *slot)
}

// draftKVExternalizer is implemented ONLY by strategies that OWN their
// draft KV cache and participate in IMC draft-KV state externalization
// (snapshot to / restore from a RAM checkpoint in lock-step with the target seq).
//
// A shared-KV strategy (Gemma4 gemma4-assistant, ctx_other==target)
// MUST NOT implement this: llama.StateSeqSetData on a shared draft context
// writes through aliased tensor pointers into the TARGET's KV buffer and
// corrupts it. Because the shared-KV type does not satisfy this interface,
// the IMC draft snapshot/restore blocks — the only sites that perform
// StateSeqGetData/StateSeqSetData on a draft context — are unreachable for
// it at compile time.
type draftKVExternalizer interface {
	drafter

	// draftKVCtx returns the draft context whose per-seq KV state may be
	// safely serialized/restored. Only own-draft-KV strategies expose it.
	draftKVCtx() llama.Context

	// draftCheckpointState returns borrowed algorithm state and whether the
	// exact accepted prefix can be checkpointed. KV-only state is nil/true;
	// strategies requiring an auxiliary vector must reject its absence.
	draftCheckpointState(s *slot, position llama.Pos) (state []float32, ok bool)

	// restoreDraftCheckpoint validates and restores algorithm state after a
	// complete native KV transfer. It must not retain the borrowed state slice.
	restoreDraftCheckpoint(s *slot, position llama.Pos, state []float32) bool

	// clearDraftCheckpoint invalidates algorithm state after failed recovery.
	// The caller has already removed the independent native sequence.
	clearDraftCheckpoint(s *slot)
}

// =============================================================================

// freeCommon releases classic draft resources: the per-slot
// draft sampler registration, the greedy sampler, and the token batch.
// It does NOT free the context or the model — unload sequences
// those. MTP uses its internal resource owner's cleanup instead.
func (dc *draftCore) freeCommon() {
	if dc.registeredSampler != 0 {
		llama.SetSampler(dc.lctx, dc.registeredSeqID, 0)
		dc.registeredSampler = 0
	}

	llama.SamplerFree(dc.sampler)
	dc.batch.free()
}

// =============================================================================

// classicDrafter is a separate-GGUF, vocab-matched draft model. It owns
// both its llama_model and its KV cache.
type classicDrafter struct {
	c *draftCore
}

func (*classicDrafter) sealedDrafter()     {}
func (*classicDrafter) kind() draftKind    { return draftClassic }
func (*classicDrafter) mtp() bool          { return false }
func (d *classicDrafter) core() *draftCore { return d.c }

func (d *classicDrafter) finishDraftPrompt(ctx context.Context, log applog.Logger, s *slot) {
	trimPos := llama.Pos(len(s.draftCachedTokens))
	switch {
	case trimPos > 0:
		removed, rmErr := llama.MemorySeqRm(d.c.mem, s.seqID, trimPos, -1)
		switch {
		case rmErr != nil || !removed:
			llama.MemorySeqRm(d.c.mem, s.seqID, -1, -1)
			s.draftCachedTokens = s.draftCachedTokens[:0]
			log(ctx, "speculative", "status", "draft-kv-trim-fallback-clear",
				"slot", s.id, "seq", s.seqID, "trim_pos", trimPos, "err", rmErr)
		default:
			log(ctx, "speculative", "status", "draft-kv-trimmed",
				"slot", s.id, "seq", s.seqID, "trim_pos", trimPos)
		}
	default:
		llama.MemorySeqRm(d.c.mem, s.seqID, -1, -1)
		log(ctx, "speculative", "status", "draft-kv-cleared", "slot", s.id, "seq", s.seqID)
	}
}

func (d *classicDrafter) unload() {
	d.c.freeCommon()
	llama.Free(d.c.lctx)
	// Classic drafts own their llama_model — free it.
	llama.ModelFree(d.c.model)
}

// =============================================================================

var _ drafter = (*classicDrafter)(nil)
var _ draftPromptCache = (*classicDrafter)(nil)
