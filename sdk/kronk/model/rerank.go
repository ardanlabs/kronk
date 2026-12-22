package model

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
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
				head = (tensor.FitsRank(1) && spec.outputs == 1) ||
					(tensor.FitsRank(2) && tensor.Dims[1] == int64(spec.outputs))
			case "cls.weight":
				// Jina's single-layer classifier has no cls.output projection.
				singleHead = tensor.FitsRank(1)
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
// Documents share sequence batches with other requests on the same model.
func (m *Model) Rerank(ctx context.Context, d D) (response RerankResponse, err error) {
	if !m.modelInfo.IsRerankModel {
		return RerankResponse{}, fmt.Errorf("rerank: model doesn't support reranking")
	}
	if err := m.beginActiveOperation(); err != nil {
		return RerankResponse{}, fmt.Errorf("rerank: %w", err)
	}
	defer m.endActiveOperation()

	started := time.Now()
	metrics.AddInferenceActiveRequests(m.modelInfo.ID, "rerank", "batchseq", 1)
	defer func() {
		m.finishSequenceRequest("rerank", started, response.Usage.PromptTokens, err)
	}()

	query, ok := d["query"].(string)
	if !ok || query == "" {
		return RerankResponse{}, fmt.Errorf("%w: rerank: missing or invalid query parameter", ErrInvalidRequest)
	}

	documents, err := sequenceStrings("documents", d["documents"])
	if err != nil {
		return RerankResponse{}, fmt.Errorf("rerank: %w", err)
	}
	topN, err := sequenceCount(d, "top_n")
	if err != nil {
		return RerankResponse{}, fmt.Errorf("rerank: %w", err)
	}

	returnDocuments, _ := d["return_documents"].(bool)

	// -------------------------------------------------------------------------

	results, totalPromptTokens, err := m.processRerankBatchSeq(ctx, query, documents, returnDocuments)
	if err != nil {
		return RerankResponse{}, err
	}

	// -------------------------------------------------------------------------

	// Sort results by relevance score (descending).
	slices.SortFunc(results, func(a, b RerankResult) int {
		return cmp.Compare(b.RelevanceScore, a.RelevanceScore)
	})

	// Apply top_n limit.
	if topN > 0 && topN < len(results) {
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

	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	tokenize := m.rerankTokenizer(query)
	items := make([]batchSeqItem, len(documents))
	totalTokens := 0
	for i, doc := range documents {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}

		tokens := tokenize(doc)
		if len(tokens) == 0 {
			return nil, 0, fmt.Errorf("%w: rerank: document[%d] pair has no tokens", ErrInvalidRequest, i)
		}
		if len(tokens) > maxTokens {
			return nil, 0, fmt.Errorf("%w: rerank: document[%d] pair has %d tokens, exceeds limit %d; shorten the query or document", ErrInvalidRequest, i, len(tokens), maxTokens)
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

// Only the vocabulary-based pair format has an independent query prefix.
// Template substitutions can change token boundaries in the assembled prompt.
func (m *Model) rerankTokenizer(query string) func(string) []llama.Token {
	if m.rerank.template != "" {
		return func(document string) []llama.Token {
			// Replace in one pass so placeholders in user text remain literal.
			prompt := strings.NewReplacer("{query}", query, "{document}", document).Replace(m.rerank.template)
			return llama.Tokenize(m.vocab, prompt, false, true)
		}
	}

	// Match llama.cpp's pair formatter, including vocabulary-default specials.
	eos := llama.VocabEOS(m.vocab)
	if eos == -1 {
		eos = llama.VocabSEP(m.vocab)
	}
	var prefix, suffix []llama.Token
	if llama.VocabGetAddBOS(m.vocab) {
		prefix = append(prefix, llama.VocabBOS(m.vocab))
	}
	prefix = append(prefix, llama.Tokenize(m.vocab, query, false, false)...)
	if llama.VocabGetAddEOS(m.vocab) {
		prefix = append(prefix, eos)
		suffix = []llama.Token{eos}
	}
	if llama.VocabGetAddSEP(m.vocab) {
		prefix = append(prefix, llama.VocabSEP(m.vocab))
	}
	return func(document string) []llama.Token {
		return slices.Concat(prefix, llama.Tokenize(m.vocab, document, false, false), suffix)
	}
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
