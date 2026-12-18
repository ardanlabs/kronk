package model

import (
	"fmt"
	"slices"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func (b *extendedBatch) outputFreeText() bool {
	for i := range b.entries {
		row := &b.entries[i]
		if !row.hasToken || len(row.embedding) != 0 || row.positionCount != 1 || row.output != extendedBatchOutputNone ||
			len(row.extraSequenceIDs) != 0 || row.poolSpan != 0 || row.attentionScope != 0 {
			return false
		}
	}
	return len(b.entries) > 0
}

// Batch.Add writes the native arrays in Go. Only plain prefill uses the
// compatibility decoder, which converts the whole array in one native call.
// Keep generation, draft handoff and mixed rows on the reusable BatchExt.
func (e *batchEngine) decodeTextBatch() (int32, error) {
	if e.textBatch.Token == nil {
		e.textBatch = llama.BatchInit(int32(e.batch.capacity), 0, 1)
	}
	if err := e.textBatch.Clear(); err != nil {
		return 0, fmt.Errorf("clear text batch: %w", err)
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
	ret, err := batch.process(llama.ProcessTypeDecode)
	if err == nil && ret == 0 {
		llama.Synchronize(e.model.lctx)
		err = e.afterDraftPrefill(s, batch, 0, s.nPast+llama.Pos(len(tokens)))
	}
	e.model.decodeMu.Unlock()

	if err != nil || ret != 0 {
		return decodeError(ret, err)
	}

	s.nPast += llama.Pos(len(tokens))
	return nil
}

// decodeEmbeddingsNormal decodes image embeddings with standard linear positioning.
// Used for non-M-RoPE models where positions are simply sequential integers.
func (e *batchEngine) decodeEmbeddingsNormal(s *slot, embd []float32, nEmbd, nTokens int32) error {
	if nTokens == 0 {
		return nil
	}
	positions := linearPositions(nTokens, s.nPast)
	return e.decodeMediaEmbeddings(s, embd, nEmbd, nTokens, positions, llama.Pos(nTokens))
}

// decodeEmbeddingsMRoPE decodes embeddings with M-RoPE positioning. Positions
// are laid out as 4 contiguous arrays:
//
//	[dim0: n_tokens] [dim1: n_tokens] [dim2: n_tokens] [dim3: n_tokens]
func (e *batchEngine) decodeEmbeddingsMRoPE(s *slot, embd []float32, nEmbd, nTokens int32, positions []llama.Pos, nPos llama.Pos) error {
	if len(positions) != int(nTokens*4) {
		return fmt.Errorf("mrope embedding positions: got %d, want %d", len(positions), nTokens*4)
	}
	return e.decodeMediaEmbeddings(s, embd, nEmbd, nTokens, positions, nPos)
}

// decodeMediaEmbeddings splits causal chunks to fit the native batch while
// keeping non-causal chunks intact and advancing the slot only after success.
func (e *batchEngine) decodeMediaEmbeddings(s *slot, embd []float32, nEmbd, nTokens int32, positions []llama.Pos, nPos llama.Pos) error {
	if nTokens == 0 {
		return nil
	}
	if err := e.model.validateMediaBatchCapacity(nTokens, s.useNonCausal); err != nil {
		return err
	}
	if nEmbd <= 0 || nTokens < 0 || len(embd) != int(nEmbd*nTokens) {
		return fmt.Errorf("embedding values: got %d, want %d rows of %d", len(embd), nTokens, nEmbd)
	}

	batch := e.mropeBatch
	nBatch := batch.capacity
	n := int(nTokens)
	positionCount := len(positions) / n

	e.model.decodeMu.Lock()
	defer e.model.decodeMu.Unlock()

	for start := 0; start < n; start += nBatch {
		end := min(start+nBatch, n)
		output := extendedBatchOutputNone
		if end == n {
			output = extendedBatchOutputLogits
		}
		batch.clear()
		if err := appendEmbeddingRange(batch, embd, nEmbd, nTokens, positions, start, end, s.seqIDs, output); err != nil {
			return fmt.Errorf("stage media embeddings at row %d: %w", start, err)
		}

		wasCausal := false
		if s.useNonCausal {
			wasCausal = llama.GetCausalAttn(e.model.lctx)
			llama.SetCausalAttn(e.model.lctx, false)
		}
		ret, err := batch.process(llama.ProcessTypeDecode)
		if s.useNonCausal {
			llama.SetCausalAttn(e.model.lctx, wasCausal)
		}
		if err != nil || ret != 0 {
			return decodeError(ret, err)
		}
		llama.Synchronize(e.model.lctx)
		nextPosition := s.nPast + nPos
		if positionCount == 1 {
			nextPosition = s.nPast + llama.Pos(end)
		}
		// M-RoPE's logical end is authoritative, as in the IMC decoder.
		if err := e.afterDraftPrefill(s, batch, 0, nextPosition); err != nil {
			return err
		}
	}

	s.nPast += nPos
	return nil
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

func stageEmbeddingRows(batch *extendedBatch, embd []float32, nEmbd, nTokens int32, positions []llama.Pos, sequenceIDs []llama.SeqId, finalOutput extendedBatchOutput) error {
	batch.clear()
	return appendEmbeddingRows(batch, embd, nEmbd, nTokens, positions, sequenceIDs, finalOutput)
}

func appendEmbeddingRows(batch *extendedBatch, embd []float32, nEmbd, nTokens int32, positions []llama.Pos, sequenceIDs []llama.SeqId, finalOutput extendedBatchOutput) error {
	return appendEmbeddingRange(batch, embd, nEmbd, nTokens, positions, 0, int(nTokens), sequenceIDs, finalOutput)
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
