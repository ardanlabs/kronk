package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/hybridgroup/yzma/pkg/llama"
)

type rerankSpec struct {
	template      string
	outputs       int
	relevantIndex int
	probabilities bool
}

func loadRerankSpec(files []string, mi ModelInfo, mdl llama.Model) (rerankSpec, error) {
	spec := rerankSpec{
		template: llama.ModelChatTemplate(mdl, "rerank"),
		outputs:  int(llama.ModelNClsOut(mdl)),
	}
	var head, singleHead bool
	for _, file := range files {
		data, err := gguf.ReadHeaderBytes(file)
		if err != nil {
			return rerankSpec{}, fmt.Errorf("read rerank header: %w", err)
		}
		_, tensors, err := gguf.ParseHeaderAndTensors(data, 0)
		if err != nil {
			return rerankSpec{}, fmt.Errorf("parse rerank header: %w", err)
		}
		for _, tensor := range tensors {
			switch tensor.Name {
			case "cls.output.weight":
				// GGUF may omit the trailing singleton dimension of scalar heads.
				head = (len(tensor.Dims) == 1 && spec.outputs == 1) ||
					(len(tensor.Dims) == 2 && tensor.Dims[1] == int64(spec.outputs))
			case "cls.weight":
				// Jina's single-layer classifier has no cls.output projection.
				singleHead = len(tensor.Dims) == 1 || (len(tensor.Dims) == 2 && tensor.Dims[1] == 1)
			}
		}
	}
	if !head && !singleHead {
		return rerankSpec{}, errors.New("GGUF has no supported reranking head; use a GGUF converted for reranking (a rerank model name alone is insufficient)")
	}

	switch mi.Architecture {
	case "qwen3", "qwen3vl":
		// llama.cpp applies softmax to these rank outputs, unlike scalar heads.
		if !head || spec.outputs != 2 || mi.Metadata[mi.Architecture+".pooling_type"] != "4" || spec.template == "" {
			return rerankSpec{}, errors.New("qwen reranking requires rank pooling, a two-class head, and a named rerank template")
		}
		yes, no := -1, -1
		for i := range spec.outputs {
			switch llama.ModelClsLabel(mdl, uint32(i)) {
			case "yes":
				yes = i
			case "no":
				no = i
			}
		}
		if yes < 0 || no < 0 {
			return rerankSpec{}, errors.New("qwen reranking requires yes/no classifier labels")
		}
		spec.relevantIndex = yes
		spec.probabilities = true
	default:
		if spec.outputs != 1 {
			return rerankSpec{}, fmt.Errorf("unsupported reranking output: got %d classes, want a scalar score", spec.outputs)
		}
	}
	if spec.template != "" && (!strings.Contains(spec.template, "{query}") || !strings.Contains(spec.template, "{document}")) {
		return rerankSpec{}, errors.New("rerank template must contain {query} and {document}")
	}
	return spec, nil
}

// Rerank performs reranking for a query against multiple documents.
// It scores each document's relevance to the query and returns results
// sorted by relevance score (highest first).
//
// Supported options in d:
//   - query (string): the query to rank documents against (required)
//   - documents ([]string): the documents to rank (required)
//   - top_n (int): return only the top N results (optional, default: all)
//   - return_documents (bool): include document text in results (default: false)
//
// Supported models process documents together as a multi-sequence batch.
// Other models use the context-pool fallback.
func (m *Model) Rerank(ctx context.Context, d D) (response RerankResponse, err error) {
	if !m.modelInfo.IsRerankModel {
		return RerankResponse{}, fmt.Errorf("rerank: model doesn't support reranking")
	}
	if err := m.beginActiveOperation(); err != nil {
		return RerankResponse{}, fmt.Errorf("rerank: %w", err)
	}
	defer m.endActiveOperation()

	started := time.Now()
	runtimeName := "context_pool"
	if m.batchSeq != nil {
		runtimeName = "batchseq"
	}
	totalPromptTokens := 0
	metrics.AddInferenceActiveRequests(m.modelInfo.ID, "rerank", runtimeName, 1)
	defer func() {
		metrics.AddInferenceActiveRequests(m.modelInfo.ID, "rerank", runtimeName, -1)
		status := "ok"
		if err != nil {
			status = "error"
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				status = "cancel"
			}
		}
		metrics.ObserveInferenceRequest(m.modelInfo.ID, "rerank", runtimeName, status, time.Since(started), totalPromptTokens)
	}()

	query, ok := d["query"].(string)
	if !ok || query == "" {
		return RerankResponse{}, fmt.Errorf("rerank: missing or invalid query parameter")
	}

	var documents []string

	switch v := d["documents"].(type) {
	case []string:
		documents = v

	case []any:
		documents = make([]string, len(v))
		for i, item := range v {
			s, ok := item.(string)
			if !ok {
				return RerankResponse{}, fmt.Errorf("rerank: documents[%d] is not a string", i)
			}
			documents[i] = s
		}

	default:
		return RerankResponse{}, fmt.Errorf("rerank: missing or invalid documents parameter (expected []string)")
	}

	if len(documents) == 0 {
		return RerankResponse{}, fmt.Errorf("rerank: documents cannot be empty")
	}

	topN := len(documents)
	if n, ok := d["top_n"].(float64); ok && n > 0 {
		topN = int(n)
	}

	if n, ok := d["top_n"].(int); ok && n > 0 {
		topN = n
	}

	returnDocuments, _ := d["return_documents"].(bool)

	// -------------------------------------------------------------------------

	var results []RerankResult

	if m.batchSeq != nil {
		results, totalPromptTokens, err = m.processRerankBatchSeq(ctx, query, documents, returnDocuments)
	} else {
		// The fallback runtime processes concurrent requests on independent
		// single-sequence contexts.
		pc, acquireErr := m.pool.acquire(ctx)
		if acquireErr != nil {
			return RerankResponse{}, acquireErr
		}
		defer m.pool.release(pc)
		defer m.pool.graphAllocations[pc.idx].record(ctx, m.log, m.modelInfo.ID, "target", pc.lctx)

		results, totalPromptTokens, err = m.processRerank(ctx, pc, query, documents, returnDocuments)
	}
	if err != nil {
		return RerankResponse{}, err
	}

	// -------------------------------------------------------------------------

	// Sort results by relevance score (descending).
	sort.Slice(results, func(i, j int) bool {
		return results[i].RelevanceScore > results[j].RelevanceScore
	})

	// Apply top_n limit.
	if topN < len(results) {
		results = results[:topN]
	}

	// -------------------------------------------------------------------------

	rr := RerankResponse{
		Object:  "list",
		Created: time.Now().Unix(),
		Model:   m.responseModelID(),
		Data:    results,
		Usage: RerankUsage{
			PromptTokens: totalPromptTokens,
			TotalTokens:  totalPromptTokens,
		},
	}

	return rr, nil
}

// processRerankBatchSeq processes query-document pairs as multi-sequence
// batches on one llama context.
func (m *Model) processRerankBatchSeq(ctx context.Context, query string, documents []string, returnDocuments bool) ([]RerankResult, int, error) {
	maxTokens := rerankTokenLimit(m.batchSeq.maxTokens, m.cfg.ContextWindow())

	items := make([]batchSeqItem, len(documents))
	totalTokens := 0
	for i, doc := range documents {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}

		tokens := m.rerankTokens(query, doc)
		if len(tokens) > maxTokens {
			return nil, 0, fmt.Errorf("rerank: document[%d] pair has %d tokens, exceeds limit %d; shorten the query or document", i, len(tokens), maxTokens)
		}

		items[i] = batchSeqItem{index: i, tokens: tokens}
		totalTokens += len(tokens)
	}

	outputs, err := m.batchSeq.run(ctx, items, m.rerank.outputs)
	if err != nil {
		return nil, 0, fmt.Errorf("rerank: batchseq inference: %w", err)
	}

	results := make([]RerankResult, len(documents))
	for i, output := range outputs {
		score, err := m.rerank.score(output)
		if err != nil {
			return nil, 0, fmt.Errorf("rerank: document[%d]: %w", i, err)
		}
		result := RerankResult{
			Index:          i,
			RelevanceScore: score,
		}
		if returnDocuments {
			result.Document = documents[i]
		}
		results[i] = result
	}

	return results, totalTokens, nil
}

// processRerank processes all documents on a single context.
func (m *Model) processRerank(ctx context.Context, pc poolContext, query string, documents []string, returnDocuments bool) ([]RerankResult, int, error) {
	maxTokens := rerankTokenLimit(min(int(llama.NBatch(pc.lctx)), int(llama.NUBatch(pc.lctx))), m.cfg.ContextWindow())

	results := make([]RerankResult, len(documents))
	totalTokens := 0

	for i, doc := range documents {
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()

		default:
		}

		tokens := m.rerankTokens(query, doc)
		if len(tokens) > maxTokens {
			return nil, 0, fmt.Errorf("rerank: document[%d] pair has %d tokens, exceeds limit %d; shorten the query or document", i, len(tokens), maxTokens)
		}

		totalTokens += len(tokens)

		pc.batch.clear()
		for pos, token := range tokens {
			if _, err := pc.batch.addToken(token, llama.Pos(pos), []llama.SeqId{0}, extendedBatchOutputEmbeddings); err != nil {
				return nil, 0, fmt.Errorf("rerank: add token %d for document[%d]: %w", pos, i, err)
			}
		}

		ret, err := pc.batch.process(llama.ProcessTypeDecode)
		if err != nil {
			return nil, 0, fmt.Errorf("rerank: decode failed for document[%d]: %w", i, err)
		}

		if ret != 0 {
			return nil, 0, fmt.Errorf("rerank: decode returned non-zero for document[%d]: %d", i, ret)
		}

		// Get the rank output.
		rawScore, err := llama.GetEmbeddingsSeq(pc.lctx, 0, int32(m.rerank.outputs))
		if err != nil {
			return nil, 0, fmt.Errorf("rerank: unable to get score for document[%d]: %w", i, err)
		}

		score, err := m.rerank.score(rawScore)
		if err != nil {
			return nil, 0, fmt.Errorf("rerank: document[%d]: %w", i, err)
		}

		results[i] = RerankResult{
			Index:          i,
			RelevanceScore: score,
		}

		if returnDocuments {
			results[i].Document = doc
		}

		// Clear KV cache before next document.
		llama.MemoryClear(pc.mem, true)
	}

	return results, totalTokens, nil
}

func (m *Model) rerankTokens(query, document string) []llama.Token {
	if m.rerank.template != "" {
		// Replace in one pass so placeholders in user text remain literal.
		prompt := strings.NewReplacer("{query}", query, "{document}", document).Replace(m.rerank.template)
		return llama.Tokenize(m.vocab, prompt, false, true)
	}

	// Match llama.cpp's pair formatter, including vocabulary-default specials.
	eos := llama.VocabEOS(m.vocab)
	if eos == -1 {
		eos = llama.VocabSEP(m.vocab)
	}
	var tokens []llama.Token
	if llama.VocabGetAddBOS(m.vocab) {
		tokens = append(tokens, llama.VocabBOS(m.vocab))
	}
	tokens = append(tokens, llama.Tokenize(m.vocab, query, false, false)...)
	if llama.VocabGetAddEOS(m.vocab) {
		tokens = append(tokens, eos)
	}
	if llama.VocabGetAddSEP(m.vocab) {
		tokens = append(tokens, llama.VocabSEP(m.vocab))
	}
	tokens = append(tokens, llama.Tokenize(m.vocab, document, false, false)...)
	if llama.VocabGetAddEOS(m.vocab) {
		tokens = append(tokens, eos)
	}
	return tokens
}

func (spec rerankSpec) score(output []float32) (float32, error) {
	if len(output) != spec.outputs {
		return 0, fmt.Errorf("rerank output has %d values, want %d", len(output), spec.outputs)
	}
	score := output[spec.relevantIndex]
	if math.IsNaN(float64(score)) || math.IsInf(float64(score), 0) {
		return 0, fmt.Errorf("non-finite rerank score: %g", score)
	}
	if !spec.probabilities {
		return sigmoid(score), nil
	}
	if score < 0 || score > 1 {
		return 0, fmt.Errorf("rerank probability outside [0, 1]: %g", score)
	}
	return score, nil
}

func rerankTokenLimit(batchTokens, contextTokens int) int {
	return min(batchTokens, contextTokens)
}

// sigmoid applies the sigmoid function to normalize a raw logit to [0, 1].
func sigmoid(x float32) float32 {
	return float32(1.0 / (1.0 + math.Exp(-float64(x))))
}
