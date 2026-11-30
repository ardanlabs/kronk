package model

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

func TestRerankTokenLimit(t *testing.T) {
	tests := []struct {
		name          string
		batchTokens   int
		contextTokens int
		want          int
	}{
		{"context limits sequence", 2048, 512, 512},
		{"batch limits sequence", 512, 2048, 512},
		{"equal limits", 2048, 2048, 2048},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rerankTokenLimit(tt.batchTokens, tt.contextTokens)
			if got != tt.want {
				t.Errorf("rerankTokenLimit: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestRerankRejectsOperationDuringUnload(t *testing.T) {
	m := Model{modelInfo: ModelInfo{IsRerankModel: true}}
	m.unloaded.Store(true)

	if _, err := m.Rerank(t.Context(), D{"query": "hello", "documents": []string{"world"}}); err == nil {
		t.Fatal("Rerank() error = nil, want unloading error")
	}
	if got := m.activeStreams.Load(); got != 0 {
		t.Errorf("active streams: got %d, want 0", got)
	}
}

func TestRerankRelevance(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}

	for _, name := range []string{"bge-reranker-v2-m3-Q8_0.gguf", "qwen3-reranker-0.6b-q8_0.gguf"} {
		t.Run(name, func(t *testing.T) {
			modelPath := installedTestModel(t, "KRONK_TEST_RERANK_MODEL", name)
			libPath := libs.Path(os.Getenv("KRONK_TEST_LIB_PATH"))
			if err := llama.Load(libPath); err != nil {
				t.Fatal(err)
			}
			if err := mtmd.Load(libPath); err != nil {
				t.Fatal(err)
			}
			if err := llama.Init(); err != nil {
				t.Fatal(err)
			}
			llama.LogSet(llama.LogSilent())

			m, err := NewModel(t.Context(), NewConfig(
				WithModelFiles([]string{modelPath}), WithContextWindow(1024),
				WithPrefillBatchSize(512), WithPhysicalBatchSize(512), WithNSeqMax(2),
			))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := m.Unload(context.Background()); err != nil {
					t.Errorf("unload: %v", err)
				}
			})

			check := func(t *testing.T) {
				documents := []string{
					"Paris is the capital and most populous city of France.",
					"Berlin is the capital of Germany.",
					"The Eiffel Tower is a wrought-iron lattice tower in Paris.",
					"To make pancakes, whisk flour, eggs and milk, then fry the batter.",
				}
				response, err := m.Rerank(t.Context(), D{
					"query": "What is the capital of France?", "documents": documents, "return_documents": true,
				})
				if err != nil {
					t.Fatal(err)
				}
				if len(response.Data) != len(documents) {
					t.Fatalf("results: got %d, want %d", len(response.Data), len(documents))
				}
				scores := make([]float32, len(documents))
				for _, result := range response.Data {
					if result.Index < 0 || result.Index >= len(documents) {
						t.Fatalf("invalid document index %d", result.Index)
					}
					if result.Document != documents[result.Index] {
						t.Errorf("document[%d]: got %q, want %q", result.Index, result.Document, documents[result.Index])
					}
					scores[result.Index] = result.RelevanceScore
				}
				t.Logf("scores in input order: %v", scores)
				if response.Data[0].Index != 0 {
					t.Errorf("first result: got document %d, want Paris", response.Data[0].Index)
				}
				// These fixtures strongly separate the direct answer from unrelated text.
				// Loose bounds allow backend variation but catch a second sigmoid.
				if math.IsNaN(float64(scores[0])) || scores[0] < 0.9 || scores[0] > 1 {
					t.Errorf("answer score: got %g, want [0.9, 1]", scores[0])
				}
				if math.IsNaN(float64(scores[3])) || scores[3] < 0 || scores[3] > 0.1 {
					t.Errorf("unrelated score: got %g, want [0, 0.1]", scores[3])
				}
				if _, err := m.Rerank(t.Context(), D{
					"query": "France", "documents": []string{strings.Repeat("pancakes ", 1024)},
				}); err == nil || !strings.Contains(err.Error(), "exceeds limit") {
					t.Errorf("oversized input: got %v, want token-limit error", err)
				}
				// A different query and document order must not reuse the previous scores.
				response, err = m.Rerank(t.Context(), D{
					"query":     "What is the capital of Germany?",
					"documents": []string{documents[3], documents[2], documents[1], documents[0]},
					"top_n":     1,
				})
				if err != nil {
					t.Fatal(err)
				}
				if len(response.Data) != 1 || response.Data[0].Index != 2 || response.Data[0].RelevanceScore < 0.9 {
					t.Errorf("second query: got %+v, want Berlin only with score >= 0.9", response.Data)
				}
			}
			t.Run("batchseq", check)
			t.Run("context_pool", func(t *testing.T) {
				pool, err := newContextPool(t.Context(), m.model, m.ctxParams, m.log, 1)
				if err != nil {
					t.Fatal(err)
				}
				engine := m.batchSeq
				m.batchSeq, m.pool = nil, pool
				t.Cleanup(func() {
					m.batchSeq, m.pool = engine, nil
					if err := pool.close(); err != nil {
						t.Errorf("close fallback pool: %v", err)
					}
				})
				check(t)
			})
		})
	}
}

func TestRerankRejectsNameWithoutHead(t *testing.T) {
	if testing.Short() {
		t.Skip("model loading skipped in short mode")
	}
	modelPath := installedTestModel(t, "KRONK_TEST_MODEL", "Qwen3-0.6B-Q8_0.gguf")
	// A name hint must not turn a generative GGUF into a supported reranker.
	alias := filepath.Join(t.TempDir(), "reranker.gguf")
	if err := os.Symlink(modelPath, alias); err != nil {
		t.Fatal(err)
	}
	libPath := libs.Path(os.Getenv("KRONK_TEST_LIB_PATH"))
	if err := llama.Load(libPath); err != nil {
		t.Fatal(err)
	}
	if err := llama.Init(); err != nil {
		t.Fatal(err)
	}
	llama.LogSet(llama.LogSilent())
	m, err := NewModel(t.Context(), NewConfig(WithModelFiles([]string{alias})))
	if err == nil {
		if err := m.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
		t.Fatal("model without rerank head accepted")
	}
	if !strings.Contains(err.Error(), "no supported reranking head") {
		t.Errorf("load: got %v, want missing-head error", err)
	}
}
