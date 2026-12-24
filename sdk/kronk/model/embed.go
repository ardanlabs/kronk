package model

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Embeddings embeds one string or a nonempty array of strings in input.
// Set truncate to discard excess content from the right (default) or set
// truncate_direction to "left" to discard it from the beginning. Set dimensions
// to a positive integer to select a vector prefix before normalization.
func (m *Model) Embeddings(ctx context.Context, d D) (response EmbedReponse, err error) {
	if !m.modelInfo.IsEmbedModel {
		return EmbedReponse{}, fmt.Errorf("embeddings: model doesn't support embedding")
	}
	if err := m.beginActiveOperation(); err != nil {
		return EmbedReponse{}, fmt.Errorf("embeddings: %w", err)
	}
	defer m.endActiveOperation()

	started := time.Now()
	metrics.AddInferenceActiveRequests(m.modelInfo.ID, "embedding", "batchseq", 1)
	defer func() {
		m.finishSequenceRequest("embedding", started, response.Usage.PromptTokens, err)
	}()

	input := d["input"]
	if text, ok := input.(string); ok {
		input = []string{text}
	}
	inputs, err := sequenceStrings("input", input)
	if err != nil {
		return EmbedReponse{}, fmt.Errorf("embeddings: %w", err)
	}
	dim, err := sequenceCount(d, "dimensions")
	if err != nil {
		return EmbedReponse{}, fmt.Errorf("embeddings: %w", err)
	}
	nativeDim := int(llama.ModelNEmbdOut(m.model))
	if err := validateEmbeddingSize(len(inputs), dim, nativeDim); err != nil {
		return EmbedReponse{}, err
	}

	truncate, _ := d["truncate"].(bool)
	direction, _ := d["truncate_direction"].(string)
	maxTokens := min(m.batchSeq.maxTokens, m.cfg.ContextWindow())
	items := make([]batchSeqItem, len(inputs))
	totalTokens := 0
	for i, input := range inputs {
		if err := ctx.Err(); err != nil {
			return EmbedReponse{}, err
		}

		// addSpecial lets the vocabulary choose BOS, EOS and SEP independently.
		tokens := llama.Tokenize(m.vocab, input, true, true)
		if len(tokens) == 0 {
			return EmbedReponse{}, fmt.Errorf("%w: embeddings: input[%d] has no tokens", ErrInvalidRequest, i)
		}
		if len(tokens) > maxTokens {
			if !truncate {
				return EmbedReponse{}, fmt.Errorf("%w: embeddings: input[%d] has %d tokens but max is %d (set truncate=true to auto-truncate)", ErrInvalidRequest, i, len(tokens), maxTokens)
			}
			originalLen := len(tokens)
			tokens, err = m.truncateEmbedding(tokens, maxTokens, direction)
			if err != nil {
				return EmbedReponse{}, fmt.Errorf("embeddings: input[%d]: %w", i, err)
			}
			m.log(ctx, "embeddings", "status", "truncated input", "index", i, "original_tokens", originalLen, "max_tokens", maxTokens, "direction", direction, "truncated_tokens", len(tokens))
		}
		items[i] = batchSeqItem{index: i, tokens: tokens, dimensions: dim}
		totalTokens += len(tokens)
	}

	outputs, err := m.batchSeq.run(ctx, items, nativeDim)
	if err != nil {
		return EmbedReponse{}, fmt.Errorf("embeddings: batchseq inference: %w", err)
	}
	data := make([]EmbedData, len(outputs))
	for i, output := range outputs {
		if err := normalizeVector(output); err != nil {
			return EmbedReponse{}, fmt.Errorf("embeddings: input[%d]: %w", i, err)
		}
		data[i] = EmbedData{Object: "embedding", Index: i, Embedding: output}
	}
	return EmbedReponse{
		Object:  "list",
		Created: time.Now().Unix(),
		Model:   m.responseModelID(),
		Data:    data,
		Usage:   EmbedUsage{PromptTokens: totalTokens, TotalTokens: totalTokens},
	}, nil
}

func validateEmbeddingSize(count, dim, nativeDim int) error {
	if dim > nativeDim {
		return fmt.Errorf("%w: embeddings: requested %d dimensions but model only has %d", ErrInvalidRequest, dim, nativeDim)
	}

	// Limit retained vectors to 16 MiB before JSON encoding. The sequence
	// engine copies only the requested prefix of each native vector.
	const maxValues = 4 << 20
	if cmp.Or(dim, nativeDim) > maxValues/count {
		return fmt.Errorf("%w: embeddings: batch exceeds %d output values; reduce input count or dimensions", ErrInvalidRequest, maxValues)
	}
	return nil
}

// Keep vocabulary boundaries even when truncating from the pooling end.
func (m *Model) truncateEmbedding(tokens []llama.Token, limit int, direction string) ([]llama.Token, error) {
	start, end := 0, len(tokens)
	// WordPiece always wraps the content with BOS and SEP when addSpecial
	// is enabled, regardless of the individual flags.
	wordPiece := llama.GetVocabType(m.vocab) == llama.VocabTypeWPM
	if (wordPiece || m.addBOSToken) && tokens[0] == llama.VocabBOS(m.vocab) {
		start++
	}
	if (wordPiece || llama.VocabGetAddSEP(m.vocab)) && tokens[end-1] == llama.VocabSEP(m.vocab) {
		end--
	}
	if !wordPiece && end > start && llama.VocabGetAddEOS(m.vocab) && tokens[end-1] == llama.VocabEOS(m.vocab) {
		end--
	}
	keep := limit - start - (len(tokens) - end)
	if keep < 0 {
		return nil, fmt.Errorf("%w: token limit %d cannot hold required special tokens", ErrInvalidRequest, limit)
	}
	content := tokens[start:end]
	if direction == "left" {
		content = content[len(content)-keep:]
	}
	return slices.Concat(tokens[:start], content[:keep], tokens[end:]), nil
}

// normalizeVector operates on the request-owned copy, never on native memory.
func normalizeVector(vec []float32) error {
	var sum float64
	for _, v := range vec {
		sum += float64(v) * float64(v)
	}
	if math.IsNaN(sum) || math.IsInf(sum, 0) {
		return errors.New("non-finite embedding")
	}
	if sum == 0 {
		return nil
	}
	norm := 1 / math.Sqrt(sum)
	for i, v := range vec {
		vec[i] = float32(float64(v) * norm)
	}
	return nil
}
