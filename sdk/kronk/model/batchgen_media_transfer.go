package model

import (
	"errors"
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

// encodedMedia owns one projection across all decode ranges of a chunk.
// The slot owns the input chunk and must keep it alive until close.
type encodedMedia struct {
	batch   mtmd.Batch
	chunk   mtmd.InputChunk
	base    llama.Pos
	nTokens int32
	nPos    llama.Pos
	mrope   bool
	direct  bool

	width     int32
	embd      []float32
	positions []llama.Pos
}

func (m *Model) encodeMedia(ctx mtmd.Context, chunk mtmd.InputChunk, base llama.Pos) (*encodedMedia, error) {
	batch, err := mtmd.BatchInit(ctx)
	if err != nil {
		return nil, err
	}
	if rc := mtmd.BatchAddChunk(batch, chunk); rc != mtmd.BatchAddSuccess {
		mtmd.BatchFree(batch)
		return nil, fmt.Errorf("add media chunk: status %d", rc)
	}
	if err := mtmd.BatchEncode(batch); err != nil {
		mtmd.BatchFree(batch)
		return nil, err
	}

	rows := int32(mtmd.InputChunkGetNTokens(chunk))
	// Draft replay may need the actual embeddings and position planes.
	media := encodedMedia{
		batch:   batch,
		chunk:   chunk,
		base:    base,
		nTokens: rows,
		nPos:    llama.Pos(rows),
		mrope:   mtmd.DecodeUseMRope(ctx),
		direct:  m.draft == nil && mtmd.HasBatchTransfer(),
		width:   llama.ModelNEmbdInp(m.model),
	}
	if media.mrope {
		media.nPos = mtmd.InputChunkGetNPos(chunk)
	}
	return &media, nil
}

func (media *encodedMedia) close() {
	mtmd.BatchFree(media.batch)
	media.batch = 0
	media.embd = nil
}

// stage appends the final contribution to a tray. MTMD sets positions from
// the whole chunk's base, even for a short range with a nonzero offset.
func (media *encodedMedia) stage(b *extendedBatch, first, end int, seqIDs []llama.SeqId, output extendedBatchOutput) error {
	if !media.direct || len(seqIDs) != 1 {
		return media.stageHost(b, first, end, seqIDs, output)
	}
	if b.mediaRows != 0 {
		return fmt.Errorf("stage media: batch already has transferred rows")
	}
	if first < 0 || first >= end || end > int(media.nTokens) || end-first > b.capacity-b.len() {
		return fmt.Errorf("invalid media range [%d,%d) for %d rows and %d available", first, end, media.nTokens, b.capacity-b.len())
	}
	if err := b.render(); err != nil {
		return err
	}
	idx, err := mtmd.BatchTransferOutput(media.batch, media.chunk, b.native, seqIDs[0], media.base, int32(first), int32(end-first))
	if err != nil {
		// A rejected transfer leaves the destination unchanged. Reuse the
		// same projection rather than encoding the chunk a second time.
		media.direct = false
		if hostErr := media.stageHost(b, first, end, seqIDs, output); hostErr != nil {
			return errors.Join(err, hostErr)
		}
		return nil
	}
	if int(idx) != b.len() {
		return fmt.Errorf("transfer media: native index %d, want %d", idx, b.len())
	}
	if output == extendedBatchOutputLogits {
		if err := llama.BatchExtSetOutputLogits(b.native, idx+int32(end-first)-1, true); err != nil {
			return fmt.Errorf("set media logits: %w", err)
		}
	}
	b.mediaRows = end - first
	return nil
}

func (media *encodedMedia) stageHost(b *extendedBatch, first, end int, seqIDs []llama.SeqId, output extendedBatchOutput) error {
	if media.embd == nil {
		embd, err := mtmd.BatchGetOutputEmbd(media.batch, media.chunk, media.width*media.nTokens)
		if err != nil {
			return fmt.Errorf("get media embeddings: %w", err)
		}
		switch {
		case !media.mrope:
			media.positions = linearPositions(media.nTokens, media.base)
		case mtmd.InputChunkGetType(media.chunk) == mtmd.InputChunkTypeImage:
			media.positions, err = imageTokensDecoderPositions(mtmd.InputChunkGetTokensImage(media.chunk), media.base, media.nTokens)
			if err != nil {
				return err
			}
		default:
			media.positions = linearMRoPEPositions(media.nTokens, media.base)
		}
		media.embd = embd
	}
	if media.mrope && len(media.positions) != 4*int(media.nTokens) {
		return fmt.Errorf("mrope embedding positions: got %d, want %d", len(media.positions), 4*int(media.nTokens))
	}
	return appendEmbeddingRange(b, media.embd, media.width, media.nTokens, media.positions, first, end, seqIDs, output)
}
