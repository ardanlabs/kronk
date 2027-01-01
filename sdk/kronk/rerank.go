package kronk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/ardanlabs/kronk/sdk/kronk/internal/drain"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

// Rerank provides support to interact with a reranker model.
//
// Supported options in d:
//   - query (string): the query to rank documents against (required)
//   - documents ([]string or []any of strings): the documents to rank (required)
//   - top_n (int): return only the top N results (optional, default: all)
//   - return_documents (bool): include document text in results (default: false)
//
// One model instance uses a shared context and sequence-batch engine. NSeqMax
// limits admitted requests and the number of complete query-document pairs in
// each batch; QueueDepth does not multiply this admission limit. A request with
// multiple documents can span batches, and overlapping calls can share a batch.
// PrefillBatchSize limits combined batch tokens independently of NSeqMax. Each
// formatted query-document pair must fit the context window and effective native
// batch limits; oversized pairs are rejected rather than truncated.
func (krn *Kronk) Rerank(ctx context.Context, d model.D) (model.RerankResponse, error) {
	if !krn.ModelInfo().IsRerankModel {
		return model.RerankResponse{}, fmt.Errorf("rerank: model doesn't support reranking")
	}

	f := func(m *model.Model) (model.RerankResponse, error) {
		ctx := context.WithValue(ctx, drain.ActiveStreamsKey{}, &krn.activeStreams)
		return m.Rerank(ctx, d)
	}

	return nonStreaming(ctx, krn, f)
}

// RerankHTTP provides http handler support for a rerank call.
func (krn *Kronk) RerankHTTP(ctx context.Context, log Logger, w http.ResponseWriter, d model.D) (model.RerankResponse, error) {
	resp, err := krn.Rerank(ctx, d)
	if err != nil {
		return model.RerankResponse{}, fmt.Errorf("rerank-http: %w", err)
	}

	data, err := json.Marshal(resp)
	if err != nil {
		return resp, fmt.Errorf("rerank-http: marshal: %w", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(data); err != nil {
		return resp, fmt.Errorf("rerank-http: %w: write response: %w", ErrResponseCommitted, err)
	}

	return resp, nil
}
