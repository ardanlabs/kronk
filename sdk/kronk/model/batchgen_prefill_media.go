package model

import (
	"errors"
	"fmt"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
	"go.opentelemetry.io/otel/attribute"
)

// imageTokensDecoderPositions returns the four section-major decoder position
// planes for image tokens. The returned planes follow llama_batch ordering:
// temporal, y, x, then z.
func imageTokensDecoderPositions(imageTokens mtmd.ImageTokens, start llama.Pos, nTokens int32) ([]llama.Pos, error) {
	if imageTokens == 0 {
		return nil, fmt.Errorf("image tokens are nil")
	}
	if nTokens <= 0 {
		return nil, fmt.Errorf("invalid image token count %d", nTokens)
	}

	positions := make([]llama.Pos, nTokens*4)
	for i, pos := range mtmd.HelperImageGetDecoderPos(imageTokens, start) {
		positions[i] = llama.Pos(pos.T)
		positions[i+int(nTokens)] = llama.Pos(pos.Y)
		positions[i+int(nTokens)*2] = llama.Pos(pos.X)
		positions[i+int(nTokens)*3] = llama.Pos(pos.Z)
	}

	return positions, nil
}

func (e *batchEngine) nextMediaSlot() (*slot, int) {
	for offset := range e.slots {
		idx := (e.mediaNext + offset) % len(e.slots)
		s := e.slots[idx]
		if s.active && s.inputChunks != 0 && !s.mediaPrefillDone {
			return s, idx
		}
	}

	return nil, -1
}

func (e *batchEngine) planMediaSlot(s *slot) batchContributionPlan {
	if s.inputChunks == 0 || s.mediaPrefillDone || s.chunkIdx >= int(mtmd.InputChunksSize(s.inputChunks)) {
		return batchContributionPlan{}
	}

	chunk := mtmd.InputChunksGet(s.inputChunks, uint64(s.chunkIdx))
	chunkType := mtmd.InputChunkGetType(chunk)
	nRows := int(mtmd.InputChunkGetNTokens(chunk))
	requirements := batchContributionRequirements{
		positions: batchPositionLinear,
		attention: batchAttentionCausal,
		rows:      nRows,
	}
	if s.useMRoPE {
		requirements.positions = batchPositionMRoPE
	}

	switch chunkType {
	case mtmd.InputChunkTypeText:
		requirements.input = batchInputTokens
		requirements.rows = len(mtmd.InputChunkGetTokensText(chunk)) - s.chunkTokIdx

	case mtmd.InputChunkTypeImage, mtmd.InputChunkTypeAudio:
		requirements.input = batchInputEmbeddings
		requirements.mustFit = true
		if s.useNonCausal {
			requirements.attention = batchAttentionNonCausal
		}

	default:
		return batchContributionPlan{mode: batchExecutionIsolated, rows: nRows}
	}

	if requirements.rows <= 0 {
		return batchContributionPlan{mode: batchExecutionIsolated}
	}

	return planBatchContribution(
		e.model.modelInfo.profile.Batch.InputMixing,
		requirements,
		e.model.cfg.EffectiveNBatch()-e.batch.len(),
		e.model.cfg.PrefillBatchSize(),
	)
}

type stagedMediaContribution struct {
	slot            *slot
	rowStart        int
	nextChunkIdx    int
	nextChunkTokIdx int
	nextPast        llama.Pos
	outputIndex     int32
	complete        bool
	media           bool
	modelID         string
	started         time.Time
}

func (c stagedMediaContribution) commit() {
	c.slot.chunkIdx = c.nextChunkIdx
	c.slot.chunkTokIdx = c.nextChunkTokIdx
	c.slot.nPast = c.nextPast
	c.slot.iBatch = c.outputIndex
	c.slot.mediaPrefillDone = c.complete

	duration := time.Since(c.started)
	if c.complete && c.slot.span.IsRecording() {
		c.slot.span.SetAttributes(attribute.String("prefill-media", duration.String()))
	}
	if c.media {
		metrics.AddPrefillTime(c.modelID, "media", duration)
	}
}

func (e *batchEngine) stageMediaSlot(s *slot, plan batchContributionPlan) (*stagedMediaContribution, error) {
	if plan.mode != batchExecutionShared || plan.rows <= 0 {
		return nil, fmt.Errorf("stage media slot: invalid shared plan %+v", plan)
	}
	if err := s.job.ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-e.shutdownCh:
		return nil, fmt.Errorf("stage media slot: engine shutting down")
	default:
	}

	started := time.Now()
	numChunks := int(mtmd.InputChunksSize(s.inputChunks))
	chunk := mtmd.InputChunksGet(s.inputChunks, uint64(s.chunkIdx))
	chunkType := mtmd.InputChunkGetType(chunk)
	batchStart := e.batch.len()
	contribution := stagedMediaContribution{
		slot:            s,
		rowStart:        batchStart,
		nextChunkIdx:    s.chunkIdx,
		nextChunkTokIdx: s.chunkTokIdx,
		nextPast:        s.nPast,
		outputIndex:     -1,
		modelID:         e.model.modelInfo.ID,
		started:         started,
	}

	switch chunkType {
	case mtmd.InputChunkTypeText:
		tokens := mtmd.InputChunkGetTokensText(chunk)
		end := s.chunkTokIdx + plan.rows
		if end > len(tokens) {
			return nil, fmt.Errorf("stage media text: end %d exceeds %d tokens", end, len(tokens))
		}
		for i, token := range tokens[s.chunkTokIdx:end] {
			lastChunk := s.chunkIdx == numChunks-1
			lastRow := end == len(tokens) && i == plan.rows-1
			output := extendedBatchOutputNone
			if lastChunk && lastRow {
				output = extendedBatchOutputLogits
			}
			if _, err := e.batch.addToken(token, s.nPast+llama.Pos(i), s.seqIDs, output); err != nil {
				return nil, fmt.Errorf("stage media text token %d: %w", s.chunkTokIdx+i, errors.Join(err, e.batch.truncate(batchStart)))
			}
		}

		contribution.nextPast += llama.Pos(plan.rows)
		contribution.nextChunkTokIdx = end
		if end == len(tokens) {
			contribution.nextChunkIdx++
			contribution.nextChunkTokIdx = 0
		}

	case mtmd.InputChunkTypeImage, mtmd.InputChunkTypeAudio:
		e.model.log(s.job.ctx, "prefill-media", "status", "encoding-shared",
			"slot", s.id, "chunk", s.chunkIdx, "tokens", plan.rows)
		media, err := e.model.encodeMedia(s.mtmdCtx, chunk, s.nPast)
		if err != nil {
			return nil, fmt.Errorf("encode shared media chunk: %w", err)
		}
		defer media.close()

		output := extendedBatchOutputNone
		if s.chunkIdx == numChunks-1 {
			output = extendedBatchOutputLogits
		}
		if err := media.stage(e.batch, 0, plan.rows, s.seqIDs, output); err != nil {
			return nil, fmt.Errorf("stage shared media embeddings: %w", errors.Join(err, e.batch.truncate(batchStart)))
		}

		contribution.nextPast += media.nPos
		contribution.nextChunkIdx++
		contribution.nextChunkTokIdx = 0
		contribution.media = true

	default:
		return nil, fmt.Errorf("stage media slot: unsupported chunk type %d", chunkType)
	}

	contribution.complete = contribution.nextChunkIdx >= numChunks
	if contribution.complete {
		contribution.outputIndex = int32(e.batch.len() - 1)
	}

	return &contribution, nil
}

func (e *batchEngine) processIsolatedMediaSlot(s *slot, idx int, buf []byte) {
	if s.job.ctx.Err() != nil {
		e.finishSlot(s, s.job.ctx.Err())
		e.mediaNext = (idx + 1) % len(e.slots)
		return
	}

	// Publish the media-prefill phase before potentially slow projector or
	// embedding decode work so diagnostics clients can observe the overlap.
	e.publishDiagnostics(true)
	if !e.processIsolatedMediaChunk(s, buf) && s.job != nil {
		e.finishSlot(s, e.slotCancelError(s))
	}
	e.mediaNext = (idx + 1) % len(e.slots)
}

// processIsolatedMediaChunk processes one media contribution outside the
// shared tray.
// Returns false if cancelled or an internal error occurs; true otherwise (even
// if still prefilling). Internal errors finish the slot before returning.
func (e *batchEngine) processIsolatedMediaChunk(s *slot, buf []byte) bool {
	numChunks := int(mtmd.InputChunksSize(s.inputChunks))

	// Check if all chunks have been processed.
	if s.chunkIdx >= numChunks {
		return true
	}

	// Check for cancellation.
	select {
	case <-e.shutdownCh:
		return false

	case <-s.job.ctx.Done():
		return false

	default:
	}

	prefillStart := time.Now()
	chunk := mtmd.InputChunksGet(s.inputChunks, uint64(s.chunkIdx))
	chunkType := mtmd.InputChunkGetType(chunk)
	nTokens := mtmd.InputChunkGetNTokens(chunk)

	switch chunkType {
	case mtmd.InputChunkTypeText:
		tokens := mtmd.InputChunkGetTokensText(chunk)
		if len(tokens) == 0 {
			s.chunkIdx++
			s.chunkTokIdx = 0
			return true
		}

		remaining := len(tokens) - s.chunkTokIdx
		chunkSize := mediaTextContributionSize(remaining, e.model.cfg.EffectiveNBatch(), e.model.cfg.PrefillBatchSize())
		end := s.chunkTokIdx + chunkSize
		if err := e.decodeTextIsolated(s, tokens[s.chunkTokIdx:end]); err != nil {
			e.finishSlot(s, fmt.Errorf("decode isolated text chunk: %w", err))
			return false
		}
		s.chunkTokIdx = end
		if s.chunkTokIdx >= len(tokens) {
			s.chunkTokIdx = 0
			s.chunkIdx++
		}

		// Check if this was the last chunk.
		switch s.chunkIdx >= numChunks {
		case true:
			if !e.sampleFirstToken(s, buf) {
				return false
			}
			s.mediaPrefillDone = true
			if s.span.IsRecording() {
				s.span.SetAttributes(attribute.String("prefill-media", time.Since(prefillStart).String()))
			}
		case false:
			s.iBatch = -1
		}

	case mtmd.InputChunkTypeImage, mtmd.InputChunkTypeAudio:
		status := "encoding-image"
		if chunkType == mtmd.InputChunkTypeAudio {
			status = "encoding-audio"
		}
		e.model.log(s.job.ctx, "prefill-media", "status", status,
			"slot", s.id, "chunk", s.chunkIdx, "tokens", nTokens)

		media, err := e.model.encodeMedia(s.mtmdCtx, chunk, s.nPast)
		if err != nil {
			e.finishSlot(s, fmt.Errorf("encode isolated media chunk: %w", err))
			return false
		}
		if media.mrope && chunkType == mtmd.InputChunkTypeImage {
			e.model.log(s.job.ctx, "prefill-media", "status", "decoding-image-mrope",
				"slot", s.id, "tokens", nTokens, "positions", media.nPos)
		}
		err = e.decodeMediaEmbeddings(s, media, s.useNonCausal, extendedBatchOutputLogits)
		media.close()
		if err != nil {
			e.finishSlot(s, fmt.Errorf("decode isolated media embeddings: %w", err))
			return false
		}
		s.nPast += media.nPos
		s.chunkIdx++

		switch s.chunkIdx >= numChunks {
		case true:
			// No shared batch will sample this chunk's final row.
			if !e.sampleFirstToken(s, buf) {
				return false
			}
			s.mediaPrefillDone = true
			if s.span.IsRecording() {
				s.span.SetAttributes(attribute.String("prefill-media", time.Since(prefillStart).String()))
			}

		case false:
			s.iBatch = -1
		}

		metrics.AddPrefillTime(e.model.modelInfo.ID, "media", time.Since(prefillStart))
	}

	return true
}

func mediaTextContributionSize(remaining, availableInBatch, chunkLimit int) int {
	return max(min(remaining, availableInBatch, chunkLimit), 0)
}
