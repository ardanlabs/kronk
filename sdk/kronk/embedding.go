package kronk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/ardanlabs/kronk/sdk/kronk/internal/drain"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

// Embeddings provides support to interact with an embedding model.
//
// Supported options in d:
//   - input (string, []string, or []any of strings): the text or texts to embed (required)
//   - truncate (bool): if true, truncate input to fit context window (default: false)
//   - truncate_direction (string): "right" (default) or "left"
//   - dimensions (int): reduce output to first N dimensions (for Matryoshka models)
//
// One model instance uses a shared context and sequence-batch engine. NSeqMax
// limits admitted requests and the number of complete inputs in each batch;
// QueueDepth does not multiply this admission limit. A multi-input request can
// span batches, and overlapping calls can share a batch. PrefillBatchSize limits
// combined batch tokens independently of NSeqMax. Each input must fit the
// context window and effective native batch limits, or use truncation.
func (krn *Kronk) Embeddings(ctx context.Context, d model.D) (model.EmbedReponse, error) {
	if !krn.ModelInfo().IsEmbedModel {
		return model.EmbedReponse{}, fmt.Errorf("embeddings: model doesn't support embedding")
	}

	f := func(m *model.Model) (model.EmbedReponse, error) {
		ctx := context.WithValue(ctx, drain.ActiveStreamsKey{}, &krn.activeStreams)
		return m.Embeddings(ctx, d)
	}

	return nonStreaming(ctx, krn, f)
}

// EmbeddingsHTTP provides http handler support for an embeddings call.
func (krn *Kronk) EmbeddingsHTTP(ctx context.Context, log Logger, w http.ResponseWriter, d model.D) (model.EmbedReponse, error) {
	resp, err := krn.Embeddings(ctx, d)
	if err != nil {
		return model.EmbedReponse{}, fmt.Errorf("embeddings-http: stream-response: %w", err)
	}

	data, err := json.Marshal(resp)
	if err != nil {
		return resp, fmt.Errorf("embeddings-http: marshal: %w", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(data); err != nil {
		return resp, fmt.Errorf("embeddings-http: %w: write response: %w", ErrResponseCommitted, err)
	}

	return resp, nil
}
