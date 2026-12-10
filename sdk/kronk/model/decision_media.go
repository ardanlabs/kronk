package model

import (
	"context"
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

// prepareDecisionMedia owns all native preparation resources. Returned rows own
// their embeddings, so queued work remains valid after cancellation or another
// encoder pass. Protocols own prompt layout and decision spans, not MTMD state.
func (m *Model) prepareDecisionMedia(ctx context.Context, prompt string, files [][]byte) ([]extendedBatchEntry, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	mctx, err := mtmd.InitFromFile(m.projFile, m.model, mtmdContextParams(m.cfg, m.projDevice))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: initialize decision projector: %w", ErrDecisionRequest, err)
	}
	defer mtmd.Free(mctx)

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
