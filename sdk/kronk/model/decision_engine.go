package model

import (
	"context"
	"errors"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/decision"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Logit protocols share this many output positions across a batch.
const decisionMaxLogitOutputs = 255

type decisionReadout struct {
	position       int
	candidates     []llama.Token
	embeddingWidth int
}

type decisionWork struct {
	tokens          []llama.Token
	prefixRows      []extendedBatchEntry // Owned media prefix; never borrows MTMD buffers.
	position        int                  // Logical position of the first text token after the prefix.
	prefixLen       int
	readouts        []decisionReadout
	poolSpans       []int32
	poolSpanTypes   []llama.PoolSpanType
	attentionScopes []int32
	jointScores     int
}

func (w decisionWork) rowCount() int {
	return len(w.prefixRows) + len(w.tokens)
}

// decisionEngine performs only model execution. Protocol implementations own
// prompting, candidate selection, calibration, and multi-pass decisions.
type decisionEngine struct {
	lctx             llama.Context
	mem              llama.Memory
	batch            *extendedBatch
	nVocab           int
	contextWindow    int
	maxTokens        int
	maxSequences     int
	maxOutputs       int
	scheduler        *decisionScheduler
	modelID          string
	log              applog.Logger
	graphAllocations graphAllocationLog
}

func decisionContextParams(base llama.ContextParams, cfg Config) llama.ContextParams {
	execution := modelprofile.DecisionContractFor(cfg.DecisionProtocol.String()).Execution
	params := base
	nSeqMax := max(cfg.NSeqMax(), 1)
	params.NCtx = uint32(cfg.ContextWindow() * nSeqMax)
	params.NBatch = uint32(cfg.ContextWindow())
	// PhysicalBatchSize is a generation request, not a decision-protocol override.
	physical := cfg.EffectiveNUBatch()
	if cfg.PtrPhysicalBatchSize != nil {
		physical = cfg.BatchBaseSize()
	}
	params.NUbatch = min(uint32(physical), params.NBatch)
	params.NSeqMax = uint32(nSeqMax)
	params.NOutputsMax = decisionMaxLogitOutputs
	params.KVUnified = 1
	params.NoPerf = 1
	if execution.Embeddings {
		params.Embeddings = 1
		params.PoolingType = llama.PoolingTypeNone
	}
	switch execution.Batch {
	case modelprofile.DecisionBatchPhysical:
		params.NBatch = params.NUbatch
	case modelprofile.DecisionBatchWholePrompt:
		params.NUbatch = uint32(cfg.ContextWindow())
		params.NBatch = params.NUbatch
	}
	if execution.SingleSequence {
		params.NSeqMax = 1
		params.NCtx = params.NBatch
	}
	if execution.NonCausal {
		params.AttentionType = llama.AttentionTypeNonCausal
	}
	if execution.AllTokenOutputs {
		params.NOutputsMax = params.NBatch
	}
	params.NOutputsMaxPerSeq = params.NOutputsMax
	// Native output_reserve also needs at least one slot per sequence.
	params.NOutputsMax = max(params.NOutputsMax, params.NSeqMax)
	return params
}

func initDecisionRuntime(m *Model) error {
	params := decisionContextParams(m.ctxParams, m.cfg)
	lctx, err := llama.InitFromModel(m.model, params)
	if err != nil {
		return fmt.Errorf("init-decision-runtime: init context: %w", err)
	}

	mem, err := llama.GetMemory(lctx)
	if err != nil {
		llama.Free(lctx)
		return fmt.Errorf("init-decision-runtime: get memory: %w", err)
	}

	if mem != 0 {
		if err := llama.MemoryClear(mem, true); err != nil {
			llama.Free(lctx)
			return fmt.Errorf("init-decision-runtime: clear memory: %w", err)
		}
	}

	batch, err := newExtendedBatch(lctx)
	if err != nil {
		llama.Free(lctx)
		return fmt.Errorf("init-decision-runtime: create batch: %w", err)
	}

	if err := m.applyAdapters(lctx); err != nil {
		batchErr := batch.free()
		llama.Free(lctx)
		return errors.Join(fmt.Errorf("init-decision-runtime: %w", err), batchErr)
	}

	m.ctxParams = params
	m.lctx = lctx
	m.mem = mem
	m.cfg.nBatch = int(llama.NBatch(lctx))
	m.cfg.nUBatch = int(llama.NUBatch(lctx))

	engine := decisionEngine{
		lctx:          lctx,
		mem:           mem,
		batch:         batch,
		nVocab:        int(llama.VocabNTokens(m.vocab)),
		contextWindow: m.cfg.ContextWindow(),
		maxTokens:     min(m.cfg.nBatch, int(params.NBatch)),
		maxSequences:  int(params.NSeqMax),
		maxOutputs:    int(params.NOutputsMax),
		modelID:       m.modelInfo.ID,
		log:           m.log,
	}
	engine.scheduler = newDecisionScheduler(&engine, m.cfg.QueueDepth())
	engine.scheduler.start()
	m.decision = &engine

	return nil
}

func (e *decisionEngine) run(ctx context.Context, work []decisionWork) ([][][]float32, error) {
	if len(work) == 0 {
		return nil, nil
	}
	if err := e.validate(work); err != nil {
		return nil, err
	}

	return e.scheduler.run(ctx, work)
}

func (e *decisionEngine) validate(work []decisionWork) error {
	for i, item := range work {
		if len(item.tokens) == 0 {
			return fmt.Errorf("decision work[%d] has no tokens", i)
		}
		if len(item.attentionScopes) != 0 && len(item.attentionScopes) != len(item.tokens) {
			return fmt.Errorf("decision work[%d] has %d attention scopes for %d tokens", i, len(item.attentionScopes), len(item.tokens))
		}

		if item.rowCount() > e.contextWindow || item.rowCount() > e.maxTokens {
			return fmt.Errorf("%w: decision work[%d] needs %d text/image rows, context limit is %d and batch limit is %d; increase context-window or prefill-batch-size", ErrDecisionBudget, i, item.rowCount(), e.contextWindow, e.maxTokens)
		}

		if item.prefixLen < 0 || item.prefixLen > len(item.tokens) {
			return fmt.Errorf("decision work[%d] has invalid prefix length %d", i, item.prefixLen)
		}

		if item.jointScores > 0 {
			if len(item.readouts) != 0 {
				return fmt.Errorf("decision work[%d] requests joint scores and positional readouts", i)
			}
			if item.jointScores > decision.MaxJointScores {
				return fmt.Errorf("decision work[%d] needs %d joint scores, limit is %d", i, item.jointScores, decision.MaxJointScores)
			}
			if item.jointScores > len(item.tokens) {
				return fmt.Errorf("decision work[%d] needs %d joint scores from %d tokens", i, item.jointScores, len(item.tokens))
			}
			if len(item.poolSpans) != len(item.tokens) {
				return fmt.Errorf("decision work[%d] has %d pool spans for %d tokens", i, len(item.poolSpans), len(item.tokens))
			}
			var options int
			for _, typ := range item.poolSpanTypes {
				if typ == llama.PoolSpanTypeDecisionOption {
					options++
				}
			}
			if options != item.jointScores {
				return fmt.Errorf("decision work[%d] has %d option spans for %d joint scores", i, options, item.jointScores)
			}
			for _, span := range item.poolSpans {
				if span < 0 || int(span) > len(item.poolSpanTypes) {
					return fmt.Errorf("decision work[%d] has invalid pool span %d", i, span)
				}
			}
			continue
		}

		if len(item.poolSpans) != 0 || len(item.poolSpanTypes) != 0 {
			return fmt.Errorf("decision work[%d] has pool spans without joint scores", i)
		}
		if len(item.readouts) == 0 {
			return fmt.Errorf("decision work[%d] has no readouts", i)
		}

		for j, readout := range item.readouts {
			if j > 0 && readout.position <= item.readouts[j-1].position {
				return fmt.Errorf("decision work[%d] readout positions are not strictly increasing", i)
			}

			if readout.position < item.position+item.prefixLen || readout.position >= item.position+len(item.tokens) {
				return fmt.Errorf("decision work[%d] readout[%d] position %d is outside [%d,%d)", i, j, readout.position, item.position+item.prefixLen, item.position+len(item.tokens))
			}

			if len(readout.candidates) == 0 && readout.embeddingWidth <= 0 {
				return fmt.Errorf("decision work[%d] readout[%d] has no candidates or embedding width", i, j)
			}
			if len(readout.candidates) > 0 && readout.embeddingWidth > 0 {
				return fmt.Errorf("decision work[%d] readout[%d] requests logits and embeddings", i, j)
			}
			if (readout.embeddingWidth > 0) != (item.readouts[0].embeddingWidth > 0) {
				return fmt.Errorf("decision work[%d] mixes logit and embedding readouts", i)
			}

			for _, token := range readout.candidates {
				if token < 0 || int(token) >= e.nVocab {
					return fmt.Errorf("decision work[%d] readout[%d] has invalid candidate token %d", i, j, token)
				}
			}
		}
	}
	return nil
}

func (e *decisionEngine) clear() error {
	if e.mem == 0 {
		return nil
	}
	if err := llama.MemoryClear(e.mem, true); err != nil {
		return fmt.Errorf("decision clear memory: %w", err)
	}

	return nil
}

type decisionPart struct {
	tokens          []llama.Token
	prefixRows      []extendedBatchEntry
	position        int
	sequence        llama.SeqId
	readouts        []decisionReadout
	poolSpans       []int32
	poolSpanTypes   []llama.PoolSpanType
	attentionScopes []int32
	jointScores     int
}

func (e *decisionEngine) decode(parts ...decisionPart) ([][][]float32, bool, error) {
	var total int
	for _, part := range parts {
		total += len(part.prefixRows) + len(part.tokens)
	}

	if total == 0 {
		return make([][][]float32, len(parts)), false, nil
	}

	indices, err := stageDecisionParts(e.batch, parts)
	if err != nil {
		return nil, true, fmt.Errorf("decision stage batch: %w", err)
	}

	code, err := e.batch.process(llama.ProcessTypeDecode)
	if err != nil {
		return nil, true, fmt.Errorf("decision process: %w", err)
	}

	if code != 0 {
		return nil, code < 0, fmt.Errorf("decision process returned %d", code)
	}

	result := make([][][]float32, len(parts))
	for partIndex, part := range parts {
		if part.jointScores > 0 {
			if len(indices[partIndex]) != part.jointScores {
				return nil, true, fmt.Errorf("decision produced %d option spans, want %d", len(indices[partIndex]), part.jointScores)
			}
			scores := make([]float32, part.jointScores)
			for scoreIndex, span := range indices[partIndex] {
				embedding, err := llama.GetEmbeddingsPoolSpan(e.lctx, span, 1)
				if err != nil {
					return nil, true, fmt.Errorf("decision get joint score for span %d: %w", span, err)
				}
				if len(embedding) != 1 {
					return nil, true, fmt.Errorf("decision joint score for span %d has width %d, want 1", span, len(embedding))
				}
				scores[scoreIndex] = embedding[0]
			}
			result[partIndex] = [][]float32{scores}
			continue
		}

		if len(indices[partIndex]) != len(part.readouts) {
			return nil, true, fmt.Errorf("decision produced %d readout rows, want %d", len(indices[partIndex]), len(part.readouts))
		}

		result[partIndex] = make([][]float32, len(part.readouts))

		for readoutIndex, batchIndex := range indices[partIndex] {
			readout := part.readouts[readoutIndex]
			if readout.embeddingWidth > 0 {
				embeddings, err := llama.GetEmbeddingsIth(e.lctx, batchIndex, int32(readout.embeddingWidth))
				if err != nil {
					return nil, true, fmt.Errorf("decision get embeddings at batch index %d: %w", batchIndex, err)
				}
				if embeddings == nil {
					return nil, true, fmt.Errorf("decision has no embeddings at batch index %d", batchIndex)
				}
				result[partIndex][readoutIndex] = append([]float32(nil), embeddings...)
				continue
			}

			allLogits, err := llama.GetLogitsIth(e.lctx, batchIndex, e.nVocab)
			if err != nil {
				return nil, true, fmt.Errorf("decision get logits at batch index %d: %w", batchIndex, err)
			}
			if allLogits == nil {
				return nil, true, fmt.Errorf("decision has no logits at batch index %d", batchIndex)
			}

			result[partIndex][readoutIndex] = make([]float32, len(readout.candidates))
			for i, token := range readout.candidates {
				result[partIndex][readoutIndex][i] = allLogits[token]
			}
		}
	}

	return result, false, nil
}

func stageDecisionParts(batch *extendedBatch, parts []decisionPart) ([][]int32, error) {
	batch.clear()

	indices := make([][]int32, len(parts))
	for partIndex, part := range parts {
		// Joint heads return option scores by span ID, not token output index.
		for i, typ := range part.poolSpanTypes {
			if typ == llama.PoolSpanTypeDecisionOption {
				indices[partIndex] = append(indices[partIndex], int32(i+1))
			}
		}
		sequenceIDs := []llama.SeqId{part.sequence}
		allRows := decisionEmbeddingOutputs(part.readouts, part.jointScores)
		for _, row := range part.prefixRows {
			row.poolSpan = 0
			row.poolSpanType = llama.PoolSpanTypeDefault
			row.output = extendedBatchOutputNone
			if allRows {
				row.output = extendedBatchOutputEmbeddings
			}
			// prepareDecisionMedia already copied the projector output. The
			// scheduler owns these immutable Go rows through the decode.
			_, err := batch.addOwnedEntry(row, sequenceIDs)
			if err != nil {
				return nil, fmt.Errorf("add part[%d] prefix row: %w", partIndex, err)
			}
		}
		// Positions are strictly increasing. Only return requested indices,
		// even when the native batch produces embeddings for every row.
		next := 0
		for i, token := range part.tokens {
			position := part.position + i
			read := next < len(part.readouts) && part.readouts[next].position == position
			output := extendedBatchOutputNone
			if allRows {
				output = extendedBatchOutputEmbeddings
			} else if read {
				output = extendedBatchOutputLogits
			}

			idx, err := batch.addToken(token, llama.Pos(position), sequenceIDs, output)
			if err != nil {
				return nil, fmt.Errorf("add part[%d] token at position %d: %w", partIndex, position, err)
			}
			if read {
				indices[partIndex] = append(indices[partIndex], idx)
				next++
			}
			if len(part.poolSpans) > 0 {
				span := part.poolSpans[i]
				batch.entries[idx].poolSpan = span
				if span != 0 {
					batch.entries[idx].poolSpanType = part.poolSpanTypes[span-1]
				}
			}
			if len(part.attentionScopes) > 0 {
				batch.entries[idx].attentionScope = part.attentionScopes[i]
			}
		}
	}

	return indices, nil
}

func (e *decisionEngine) evaluate(entries []decisionScheduledEntry) ([][][]float32, bool, error) {
	defer e.graphAllocations.record(context.Background(), e.log, e.modelID, "target", e.lctx)

	parts := make([]decisionPart, len(entries))
	for i, entry := range entries {
		parts[i] = decisionPart{
			tokens:          entry.work.tokens,
			prefixRows:      entry.work.prefixRows,
			position:        entry.work.position,
			sequence:        llama.SeqId(i),
			readouts:        entry.work.readouts,
			poolSpans:       entry.work.poolSpans,
			poolSpanTypes:   entry.work.poolSpanTypes,
			attentionScopes: entry.work.attentionScopes,
			jointScores:     entry.work.jointScores,
		}
	}

	outputs, fatal, err := e.decode(parts...)
	if err != nil {
		clearErr := e.clear()
		return nil, fatal || clearErr != nil, errors.Join(err, clearErr)
	}

	if e.mem != 0 {
		for i := range entries {
			if _, err := llama.MemorySeqRm(e.mem, llama.SeqId(i), -1, -1); err != nil {
				return nil, true, errors.Join(fmt.Errorf("decision remove sequence %d: %w", i, err), e.clear())
			}
		}
	}

	return outputs, false, nil
}
