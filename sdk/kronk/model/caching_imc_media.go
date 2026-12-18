package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/otel"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var errIMCMediaNativePrefix = errors.New("mtmd native prefix diverged")

const (
	imcMediaChunkText uint8 = iota + 1
	imcMediaChunkImage
	imcMediaChunkAudio
)

// imcMediaChunk records mtmd's authoritative native chunk stream. Logical
// prompt-plan media markers cannot be used here because one marker may expand
// into several native chunks and mtmd may inject text tokens around them.
type imcMediaChunk struct {
	kind    uint8
	tokens  []llama.Token
	nTokens int
	nPos    int
}

type imcMediaPrefixCursor struct {
	chunks      []imcMediaChunk
	chunkOffset int
	textOffset  int
}

func (c *imcMediaPrefixCursor) consumeText(tokens []llama.Token) ([]llama.Token, int, error) {
	skipped := 0
	for len(tokens) > 0 && !c.done() {
		cached := c.chunks[c.chunkOffset]
		if cached.kind != imcMediaChunkText {
			return nil, skipped, fmt.Errorf("%w at chunk %d: got text, want media", errIMCMediaNativePrefix, c.chunkOffset)
		}

		remaining := cached.tokens[c.textOffset:]
		n := min(len(tokens), len(remaining))
		if !slices.Equal(tokens[:n], remaining[:n]) {
			return nil, skipped, fmt.Errorf("%w at text chunk %d token %d", errIMCMediaNativePrefix, c.chunkOffset, c.textOffset)
		}

		tokens = tokens[n:]
		skipped += n
		c.textOffset += n
		if c.textOffset == len(cached.tokens) {
			c.chunkOffset++
			c.textOffset = 0
			c.skipEmptyText()
		}
	}

	return tokens, skipped, nil
}

func (c *imcMediaPrefixCursor) consumeMedia(chunk imcMediaChunk) (bool, error) {
	c.skipEmptyText()
	if c.done() {
		return false, nil
	}

	cached := c.chunks[c.chunkOffset]
	if c.textOffset != 0 || cached.kind != chunk.kind || cached.nTokens != chunk.nTokens || cached.nPos != chunk.nPos {
		return false, fmt.Errorf("%w at media chunk %d", errIMCMediaNativePrefix, c.chunkOffset)
	}

	c.chunkOffset++
	c.skipEmptyText()
	return true, nil
}

func (c *imcMediaPrefixCursor) done() bool {
	c.skipEmptyText()
	return c.chunkOffset == len(c.chunks)
}

func (c *imcMediaPrefixCursor) skipEmptyText() {
	for c.chunkOffset < len(c.chunks) && c.chunks[c.chunkOffset].kind == imcMediaChunkText && len(c.chunks[c.chunkOffset].tokens) == 0 {
		c.chunkOffset++
	}
}

// imcMediaPreparation owns the native stream and accounting across preparation
// turns. Its chunks are separate from ordinary suffix prefill so only the IMC
// scheduler can advance them. position is logical; physicalKVCells counts rows.
type imcMediaPreparation struct {
	ctx                  context.Context
	span                 trace.Span
	bitmaps              []mtmd.Bitmap
	inputChunks          mtmd.InputChunks
	chunkIdx             uint64
	textPrepared         bool
	textRemaining        []llama.Token
	prefixCursor         imcMediaPrefixCursor
	position             int
	physicalKVCells      int
	totalPhysicalTokens  int
	systemBoundaryTokens int
	mediaKVCounts        []int
	samplerPromptTokens  []llama.Token
	nativeChunks         []imcMediaChunk
}

func (p *imcMediaPreparation) free() {
	if p.inputChunks != 0 {
		mtmd.InputChunksFree(p.inputChunks)
		p.inputChunks = 0
	}
	for _, b := range p.bitmaps {
		if b != 0 {
			mtmd.BitmapFree(b)
		}
	}
	p.bitmaps = nil
	p.span.End()
}

// newIMCMediaPreparation tokenizes the cache document but does not encode or
// prefill it. The caller owns the returned native resources until completion
// or slot teardown.
func (m *Model) newIMCMediaPreparation(ctx context.Context, cacheD D, seqID llama.SeqId, mtmdCtx mtmd.Context) (*imcMediaPreparation, error) {
	ctx, span := otel.AddSpan(ctx, "imc-media-cache-build",
		attribute.Int("seq", int(seqID)),
	)
	p := imcMediaPreparation{ctx: ctx, span: span}
	ready := false
	defer func() {
		if !ready {
			p.free()
		}
	}()

	// Step 1: Create prompt and extract media bytes from the cache document.
	prompt, media, err := m.createPrompt(ctx, cacheD)
	if err != nil {
		return nil, fmt.Errorf("imc-media-cache: unable to create prompt: %w", err)
	}

	m.log(ctx, "imc-media-cache", "status", "prompt-created", "seq", seqID,
		"prompt_len", len(prompt.text), "media_count", len(media))

	// Step 2: Create bitmaps from raw media bytes. Images are decoded in Go
	// (newMediaBitmap) and built via the stable mtmd_bitmap_init core API;
	// audio still goes through the mtmd-helper. Reject any payload that fails
	// to decode so we surface a precise error instead of a generic tokenization
	// failure.
	p.bitmaps = make([]mtmd.Bitmap, len(media))
	for i, med := range media {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(med) == 0 {
			return nil, fmt.Errorf("imc-media-cache: media[%d] is empty", i)
		}
		bmp, err := newMediaBitmap(mtmdCtx, med)
		if err != nil {
			return nil, fmt.Errorf("imc-media-cache: media[%d]: %w", i, err)
		}
		p.bitmaps[i] = bmp
	}

	// Step 3: Tokenize the rendered prompt as explicit ordered text and bitmap
	// parts, producing the same interleaved chunk stream used for generation.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.inputChunks = mtmd.InputChunksInit()

	if err := tokenizeMedia(mtmdCtx, p.inputChunks, prompt, p.bitmaps); err != nil {
		return nil, fmt.Errorf("imc-media-cache: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	useMRoPE := mtmd.DecodeUseMRope(mtmdCtx)
	useNonCausal := mtmd.DecodeUseNonCausal(mtmdCtx, 0)

	numChunks := mtmd.InputChunksSize(p.inputChunks)
	p.totalPhysicalTokens = int(mtmd.HelperGetNTokens(p.inputChunks))

	m.log(ctx, "imc-media-cache", "status", "tokenized", "seq", seqID,
		"num_chunks", numChunks, "use_mrope", useMRoPE, "use_noncausal", useNonCausal)

	ready = true
	return &p, nil
}

// advanceIMCMediaChunk processes one complete media chunk or one bounded text
// slice. An image's internal decode batches remain indivisible to scheduling.
func (e *batchEngine) advanceIMCMediaChunk(p *imcMediaPreparation, s *slot) (bool, error) {
	m, seqID, mtmdCtx := e.model, s.seqID, s.mtmdCtx
	if err := p.ctx.Err(); err != nil {
		return false, err
	}
	numChunks := mtmd.InputChunksSize(p.inputChunks)
	if p.chunkIdx >= numChunks {
		if !p.prefixCursor.done() {
			return false, fmt.Errorf("%w: current stream ended first", errIMCMediaNativePrefix)
		}
		return true, nil
	}
	chunk := mtmd.InputChunksGet(p.inputChunks, p.chunkIdx)
	chunkType := mtmd.InputChunkGetType(chunk)
	nTokens := int32(mtmd.InputChunkGetNTokens(chunk))
	nPos := int(mtmd.InputChunkGetNPos(chunk))
	useMRoPE := mtmd.DecodeUseMRope(mtmdCtx)
	useNonCausal := mtmd.DecodeUseNonCausal(mtmdCtx, 0)

	switch chunkType {
	case mtmd.InputChunkTypeText:
		if !p.textPrepared {
			tokens := mtmd.InputChunkGetTokensText(chunk)
			p.nativeChunks = append(p.nativeChunks, imcMediaChunk{kind: imcMediaChunkText, tokens: slices.Clone(tokens)})
			p.samplerPromptTokens = append(p.samplerPromptTokens, tokens...)
			remaining, _, err := p.prefixCursor.consumeText(tokens)
			if err != nil {
				return false, err
			}
			p.textRemaining = remaining
			p.textPrepared = true
		}
		n := min(len(p.textRemaining), m.cfg.PrefillBatchSize(), e.mropeBatch.capacity)
		if p.systemBoundaryTokens > p.position {
			n = min(n, p.systemBoundaryTokens-p.position)
		}
		if n > 0 {
			if err := e.decodeIMCExtendedText(s, p.textRemaining[:n], p.position); err != nil {
				return false, fmt.Errorf("imc-media-cache: text chunk %d: %w", p.chunkIdx, err)
			}
			p.position += n
			p.physicalKVCells += n
			p.textRemaining = p.textRemaining[n:]
		}
		if len(p.textRemaining) == 0 {
			p.textPrepared = false
			p.chunkIdx++
		}

	case mtmd.InputChunkTypeImage, mtmd.InputChunkTypeAudio:
		kind := imcMediaChunkImage
		if chunkType == mtmd.InputChunkTypeAudio {
			kind = imcMediaChunkAudio
		}
		nativeChunk := imcMediaChunk{kind: kind, nTokens: int(nTokens), nPos: nPos}
		cached, err := p.prefixCursor.consumeMedia(nativeChunk)
		if err != nil {
			return false, err
		}
		if !cached {
			m.log(p.ctx, "imc-media-cache", "status", "encoding-media-chunk", "seq", seqID,
				"chunk", p.chunkIdx, "kind", kind, "tokens", nTokens, "pos", p.position)
			encodeStarted := time.Now()
			if err := mtmd.EncodeChunk(mtmdCtx, chunk); err != nil {
				return false, fmt.Errorf("imc-media-cache: encode media chunk %d: %w", p.chunkIdx, err)
			}
			m.log(p.ctx, "imc-media-cache", "status", "encoded-media-chunk", "seq", seqID,
				"chunk", p.chunkIdx, "tokens", nTokens, "elapsed", fmtDur(time.Since(encodeStarted)))
			nEmbd := llama.ModelNEmbdInp(m.model)
			embd, err := mtmd.GetOutputEmbd(mtmdCtx, nEmbd*nTokens)
			if err != nil {
				return false, fmt.Errorf("imc-media-cache: get media embeddings chunk %d: %w", p.chunkIdx, err)
			}
			m.log(p.ctx, "imc-media-cache", "status", "decoding-media-chunk", "seq", seqID,
				"chunk", p.chunkIdx, "tokens", nTokens, "pos", p.position,
				"use_mrope", useMRoPE, "use_noncausal", useNonCausal)
			decodeStarted := time.Now()
			var positions []llama.Pos
			switch {
			case !useMRoPE:
				positions = linearPositions(nTokens, llama.Pos(p.position))
				nPos = int(nTokens)
			case chunkType == mtmd.InputChunkTypeImage:
				positions, err = imageTokensDecoderPositions(mtmd.InputChunkGetTokensImage(chunk), llama.Pos(p.position), nTokens)
				if err != nil {
					return false, err
				}
			default:
				positions = linearMRoPEPositions(nTokens, llama.Pos(p.position))
			}
			if err := e.decodeEmbeddingsIntoCache(s, embd, nEmbd, nTokens, positions, useMRoPE, useNonCausal, llama.Pos(p.position+nPos)); err != nil {
				return false, fmt.Errorf("imc-media-cache: decode media chunk %d: %w", p.chunkIdx, err)
			}
			decoded := int(nTokens)
			p.position += nPos
			p.physicalKVCells += decoded
			p.mediaKVCounts = append(p.mediaKVCounts, decoded)
			m.log(p.ctx, "imc-media-cache", "status", "decoded-media-chunk", "seq", seqID,
				"chunk", p.chunkIdx, "decoded_tokens", decoded,
				"next_logical_position", p.position, "elapsed", fmtDur(time.Since(decodeStarted)))
		}
		p.nativeChunks = append(p.nativeChunks, nativeChunk)
		p.chunkIdx++

	default:
		return false, fmt.Errorf("imc-media-cache: unsupported chunk type %d", chunkType)
	}
	// Completion is a separate turn: generation can advance after the last
	// chunk before snapshotting and suffix setup occupy the engine again.
	return false, nil
}

// Keep a media chunk indivisible across native batches. M-RoPE uses the
// logical end reported by mtmd even when it differs from the row count.
func (e *batchEngine) decodeEmbeddingsIntoCache(s *slot, embd []float32, nEmbd, nTokens int32, positions []llama.Pos, useMRoPE, useNonCausal bool, nextPosition llama.Pos) error {
	if useMRoPE && len(positions) != int(nTokens*4) {
		return fmt.Errorf("mrope embedding positions: got %d, want %d", len(positions), nTokens*4)
	}
	if nTokens == 0 {
		return nil
	}
	m := e.model
	if err := m.validateMediaBatchCapacity(nTokens, useNonCausal); err != nil {
		return err
	}

	batch := e.mropeBatch
	defer batch.clear() // Release the last projector copy even on failure.

	m.decodeMu.Lock()
	defer m.decodeMu.Unlock()

	if useNonCausal {
		wasCausal := llama.GetCausalAttn(m.lctx)
		llama.SetCausalAttn(m.lctx, false)
		defer llama.SetCausalAttn(m.lctx, wasCausal)
	}

	for start := 0; start < int(nTokens); start += batch.capacity {
		end := min(start+batch.capacity, int(nTokens))
		batch.clear()
		if err := appendEmbeddingRange(batch, embd, nEmbd, nTokens, positions, start, end, s.seqIDs, extendedBatchOutputNone); err != nil {
			return fmt.Errorf("imc media cache: stage embedding rows at row %d: %w", start, err)
		}
		if !useMRoPE {
			nextPosition = positions[end-1] + 1
		}
		if err := e.processIMCReplay(s, nextPosition); err != nil {
			return err
		}
	}

	return nil
}
