package model

import (
	"errors"
	"fmt"
	"slices"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func (b *extendedBatch) outputFreeText() bool {
	if b.mediaRows != 0 {
		return false
	}
	for i := range b.entries {
		row := &b.entries[i]
		if !row.hasToken || len(row.embedding) != 0 || row.positionCount != 1 || row.output != extendedBatchOutputNone ||
			len(row.extraSequenceIDs) != 0 || row.poolSpan != 0 || row.attentionScope != 0 {
			return false
		}
	}
	return len(b.entries) > 0
}

// The batch loop owns these writable arrays across plain prefill and IMC
// replay. Batch.Add fills them in Go without per-token native calls.
func (e *batchEngine) resetTextBatch() error {
	if e.textBatch.Token == nil {
		e.textBatch = llama.BatchInit(int32(e.batch.capacity), 0, 1)
	}
	if err := e.textBatch.Clear(); err != nil {
		return fmt.Errorf("clear text batch: %w", err)
	}
	return nil
}

func (e *batchEngine) decodeTextBatch() (int32, error) {
	if err := e.resetTextBatch(); err != nil {
		return 0, err
	}
	for i := range e.batch.entries {
		row := &e.batch.entries[i]
		if err := e.textBatch.Add(row.token, row.positions[0], []llama.SeqId{row.sequenceID}, false); err != nil {
			return 0, fmt.Errorf("stage text batch row %d: %w", i, err)
		}
	}
	return llama.Decode(e.batch.ctx, e.textBatch)
}

// synchronizeDecode completes submitted target work. The caller holds decodeMu.
func (m *Model) synchronizeDecode() error {
	if err := llama.Synchronize(m.lctx); err != nil {
		return fmt.Errorf("synchronize target decode: %w", err)
	}
	m.pendingDecode = false
	return nil
}

// waitForPendingDecode is a boundary before target state is read, changed, or
// released. A mutex alone does not complete asynchronous GPU work.
func (m *Model) waitForPendingDecode() error {
	m.decodeMu.Lock()
	defer m.decodeMu.Unlock()
	if !m.pendingDecode {
		return nil
	}
	return m.synchronizeDecode()
}

// =============================================================================
// MTMD GENERATION BATCH DECODE HELPERS
// =============================================================================

// validateMediaBatchCapacity keeps non-causal chunks indivisible and prevents
// llama.cpp's native assertion when a chunk exceeds physical batch capacity.
func (m *Model) validateMediaBatchCapacity(nTokens int32, useNonCausal bool) error {
	if !useNonCausal || nTokens <= 0 {
		return nil
	}
	nBatch, nUBatch := m.cfg.EffectiveNBatch(), m.cfg.EffectiveNUBatch()
	if m.lctx != 0 {
		nBatch, nUBatch = int(llama.NBatch(m.lctx)), int(llama.NUBatch(m.lctx))
	}
	if int(nTokens) > min(nBatch, nUBatch) {
		return fmt.Errorf("non-causal media chunk requires %d tokens in one batch, but NBatch=%d and NUBatch=%d; increase ImageBatchTokenCapacity (image-batch-token-capacity) to at least %d", nTokens, nBatch, nUBatch, nTokens)
	}
	return nil
}

// decodeTextIsolated decodes text outside the shared generation tray.
// llama.cpp expands linear token positions for an M-RoPE context.
func (e *batchEngine) decodeTextIsolated(s *slot, tokens []llama.Token) error {
	if len(tokens) == 0 {
		return nil
	}

	batch := e.mropeBatch
	if err := stageMRoPEText(batch, tokens, s.nPast, s.seqIDs, extendedBatchOutputLogits); err != nil {
		return fmt.Errorf("stage M-RoPE text: %w", err)
	}

	e.model.decodeMu.Lock()
	err := e.processPrefillBatch(s, s.nPast+llama.Pos(len(tokens)), false)
	e.model.decodeMu.Unlock()
	if err != nil {
		return err
	}

	s.nPast += llama.Pos(len(tokens))
	return nil
}

// decodeMediaEmbeddings keeps a chunk indivisible to the scheduler. Causal
// chunks can span native batches; only the final range may request logits.
func (e *batchEngine) decodeMediaEmbeddings(s *slot, media *encodedMedia, nonCausal bool, finalOutput extendedBatchOutput) error {
	if media.nTokens == 0 {
		return nil
	}
	if err := e.model.validateMediaBatchCapacity(media.nTokens, nonCausal); err != nil {
		return err
	}

	batch := e.mropeBatch
	defer batch.clear()
	n := int(media.nTokens)

	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()

	for start := 0; start < n; start += batch.capacity {
		end := min(start+batch.capacity, n)
		output := extendedBatchOutputNone
		if end == n {
			output = finalOutput
		}
		batch.clear()
		if err := media.stage(batch, start, end, s.seqIDs, output); err != nil {
			return fmt.Errorf("stage media embeddings at row %d: %w", start, err)
		}

		nextPosition := media.base + llama.Pos(end)
		if media.mrope {
			nextPosition = media.base + media.nPos
		}
		if err := e.processPrefillBatch(s, nextPosition, nonCausal); err != nil {
			return err
		}
	}

	return nil
}

// The caller holds decodeMu through the draft handoff. Another decode can
// invalidate the target's borrowed hidden rows even when logits are disabled.
func (e *batchEngine) processPrefillBatch(s *slot, nextPosition llama.Pos, nonCausal bool) error {
	if nonCausal {
		wasCausal := llama.GetCausalAttn(e.model.lctx)
		llama.SetCausalAttn(e.model.lctx, false)
		defer llama.SetCausalAttn(e.model.lctx, wasCausal)
	}
	e.model.pendingDecode = true
	ret, err := e.mropeBatch.process(llama.ProcessTypeDecode)
	err = errors.Join(err, e.model.synchronizeDecode())
	if err != nil || ret != 0 {
		return decodeError(ret, err)
	}
	return e.afterDraftPrefill(s, e.mropeBatch, 0, nextPosition)
}

func stageMRoPEText(batch *extendedBatch, tokens []llama.Token, start llama.Pos, sequenceIDs []llama.SeqId, finalOutput extendedBatchOutput) error {
	batch.clear()

	for i, token := range tokens {
		position := start + llama.Pos(i)
		output := extendedBatchOutputNone
		if i == len(tokens)-1 {
			output = finalOutput
		}

		if _, err := batch.addToken(token, position, sequenceIDs, output); err != nil {
			return fmt.Errorf("add token at position %d: %w", position, err)
		}
	}

	return nil
}

func appendEmbeddingRange(batch *extendedBatch, embd []float32, nEmbd, nTokens int32, positions []llama.Pos, first, end int, sequenceIDs []llama.SeqId, finalOutput extendedBatchOutput) error {
	width, rows := int(nEmbd), int(nTokens)
	if width <= 0 || rows <= 0 || len(embd) != width*rows {
		return fmt.Errorf("embedding values: got %d, want %d rows of %d", len(embd), nTokens, nEmbd)
	}
	if len(positions)%int(nTokens) != 0 {
		return fmt.Errorf("embedding positions: got %d for %d rows", len(positions), nTokens)
	}

	positionCount := len(positions) / int(nTokens)
	if positionCount < 1 || positionCount > 4 {
		return fmt.Errorf("embedding positions: got %d planes, want 1 to 4", positionCount)
	}

	if batch == nil || first < 0 || first >= end || end > rows || end-first > batch.capacity-batch.len() {
		return fmt.Errorf("embedding range [%d,%d) outside %d rows or available batch capacity", first, end, rows)
	}

	// Projector memory is borrowed. Copy only this chunk, but index each
	// position plane with the original stride, including the last short chunk.
	owned := slices.Clone(embd[first*width : end*width])
	for i := first; i < end; i++ {
		start := (i - first) * width
		entry := extendedBatchEntry{
			embedding:     owned[start : start+width : start+width],
			embdWidth:     width,
			positionCount: positionCount,
			output:        extendedBatchOutputNone,
		}
		for plane := range positionCount {
			entry.positions[plane] = positions[i+plane*rows]
		}
		if i == end-1 {
			entry.output = finalOutput
		}
		if _, err := batch.addOwnedEntry(entry, sequenceIDs); err != nil {
			return fmt.Errorf("add embedding row %d: %w", i, err)
		}
	}

	return nil
}

func fillMRoPETextPositions(positions []llama.Pos, n int32, start llama.Pos) {
	for i := range n {
		pos := start + llama.Pos(i)
		positions[i] = pos
		positions[i+n] = pos
		positions[i+n*2] = pos
		positions[i+n*3] = pos
	}
}

func linearMRoPEPositions(n int32, start llama.Pos) []llama.Pos {
	positions := make([]llama.Pos, n*4)
	fillMRoPETextPositions(positions, n, start)
	return positions
}

func linearPositions(n int32, start llama.Pos) []llama.Pos {
	positions := make([]llama.Pos, n)
	for i := range n {
		positions[i] = start + llama.Pos(i)
	}
	return positions
}
