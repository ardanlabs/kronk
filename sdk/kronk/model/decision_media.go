package model

import (
	"context"
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

type decisionProjectorKey struct{}

// A protocol prepares prompts serially within one Decision call. The projector
// is never shared by concurrent callers or retained by the model.
type decisionProjector struct {
	handle mtmd.Context
}

func (p *decisionProjector) close() error {
	if p.handle == 0 {
		return nil
	}
	err := mtmd.Free(p.handle)
	p.handle = 0
	return err
}

// Each prompt owns its bitmaps, chunks and copied embeddings. The next encode
// can overwrite the projector's output even before this request is queued.
func (m *Model) prepareDecisionMedia(ctx context.Context, prompt string, files [][]byte) ([]extendedBatchEntry, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	projector, ok := ctx.Value(decisionProjectorKey{}).(*decisionProjector)
	if !ok {
		return nil, 0, fmt.Errorf("%w: missing decision media context", ErrDecisionRequest)
	}
	if projector.handle == 0 {
		mctx, err := mtmd.InitFromFile(m.projFile, m.model, mtmdContextParams(m.cfg, m.projDevice))
		if err != nil {
			return nil, 0, fmt.Errorf("%w: initialize decision projector: %w", ErrDecisionRequest, err)
		}
		projector.handle = mctx
	}
	mctx := projector.handle

	bitmaps := make([]mtmd.Bitmap, len(files))
	defer func() {
		for _, bitmap := range bitmaps {
			if bitmap != 0 {
				mtmd.BitmapFree(bitmap)
			}
		}
	}()
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		bitmap, err := newMediaBitmap(mctx, file)
		if err != nil {
			return nil, 0, fmt.Errorf("%w: media[%d]: %w", ErrDecisionRequest, i, err)
		}
		bitmaps[i] = bitmap
	}
	chunks := mtmd.InputChunksInit()
	defer mtmd.InputChunksFree(chunks)
	// Decision protocols construct their own prompts with the default marker;
	// they do not use the chat renderer's private placeholders.
	if err := tokenizeMedia(mctx, chunks, renderedPrompt{text: prompt, mediaMarker: mtmd.DefaultMarker()}, bitmaps); err != nil {
		return nil, 0, fmt.Errorf("%w: decision media prompt: %w", ErrDecisionRequest, err)
	}

	limit := min(m.decision.contextWindow, m.decision.maxTokens)
	rows := int(mtmd.HelperGetNTokens(chunks))
	if rows > limit {
		return nil, 0, fmt.Errorf("%w: media prompt needs %d rows, limit is %d; increase context-window or prefill-batch-size", ErrDecisionBudget, rows, limit)
	}

	batch := extendedBatch{capacity: limit}
	seq := []llama.SeqId{0}
	var position llama.Pos
	width := llama.ModelNEmbdInp(m.model)
	for i := range mtmd.InputChunksSize(chunks) {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		chunk := mtmd.InputChunksGet(chunks, i)
		switch mtmd.InputChunkGetType(chunk) {
		case mtmd.InputChunkTypeText:
			for _, token := range mtmd.InputChunkGetTokensText(chunk) {
				if _, err := batch.addToken(token, position, seq, extendedBatchOutputNone); err != nil {
					return nil, 0, err
				}
				position++
			}
		case mtmd.InputChunkTypeImage, mtmd.InputChunkTypeAudio:
			if err := mtmd.EncodeChunk(mctx, chunk); err != nil {
				return nil, 0, fmt.Errorf("encode decision media: %w", err)
			}
			count := int32(mtmd.InputChunkGetNTokens(chunk))
			embeddings, err := mtmd.GetOutputEmbd(mctx, width*count)
			if err != nil {
				return nil, 0, fmt.Errorf("decision media embeddings: %w", err)
			}
			imageMRoPE := mtmd.InputChunkGetType(chunk) == mtmd.InputChunkTypeImage && mtmd.DecodeUseMRope(mctx)
			var decoderPositions []mtmd.DecoderPos
			if imageMRoPE {
				decoderPositions = mtmd.HelperImageGetDecoderPos(mtmd.InputChunkGetTokensImage(chunk), position)
			}
			for j := range count {
				p := position + llama.Pos(j)
				positions := []llama.Pos{p, p, p, p}
				if imageMRoPE {
					rel := decoderPositions[j]
					positions = []llama.Pos{llama.Pos(rel.T), llama.Pos(rel.Y), llama.Pos(rel.X), llama.Pos(rel.Z)}
				}
				if _, err := batch.addEmbedding(embeddings[j*width:(j+1)*width], int(width), positions, seq, extendedBatchOutputNone); err != nil {
					return nil, 0, err
				}
			}
			if imageMRoPE {
				position += mtmd.InputChunkGetNPos(chunk)
			} else {
				position += llama.Pos(count)
			}
		default:
			return nil, 0, fmt.Errorf("%w: unsupported decision media chunk", ErrDecisionRequest)
		}
	}
	return batch.entries, int(position), ctx.Err()
}
