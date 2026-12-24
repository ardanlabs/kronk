package model

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

func TestSequenceBatchLimits(t *testing.T) {
	for _, value := range []any{make([]string, 2049), make([]any, 2049)} {
		if _, err := sequenceStrings("input", value); !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), "2048") {
			t.Errorf("%T: got %v, want item limit error", value, err)
		}
	}
	if _, err := sequenceStrings("documents", make([]string, 2048)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		count, dim int
		wantErr    bool
	}{
		{1024, 0, false}, {1025, 0, true},
		{2048, 2048, false}, {2048, 2049, true},
		{1, 4097, true},
	} {
		err := validateEmbeddingSize(tc.count, tc.dim, 4096)
		if errors.Is(err, ErrInvalidRequest) != tc.wantErr {
			t.Errorf("count %d, dimensions %d: got %v, want invalid request %t", tc.count, tc.dim, err, tc.wantErr)
		}
	}
}

// Supply an embedding GGUF with different hidden/output widths to exercise
// projected embeddings. The same test also covers ordinary equal-width models.
func TestEmbeddingsOutputWidth(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	modelPath := installedTestModel(t, "KRONK_TEST_EMBED_MODEL", "nomic-embed-text-v1.5.Q8_0.gguf")
	libPath := libs.Path(os.Getenv("KRONK_TEST_LIB_PATH"))
	if err := llama.Load(libPath); err != nil {
		t.Fatalf("load llama.cpp: %v", err)
	}
	if err := mtmd.Load(libPath); err != nil {
		t.Fatalf("load mtmd: %v", err)
	}
	if err := llama.Init(); err != nil {
		t.Fatalf("initialize llama.cpp: %v", err)
	}
	llama.LogSet(llama.LogSilent())

	m, err := NewModel(t.Context(), NewConfig(
		WithModelFiles([]string{modelPath}), WithNGpuLayers(0),
		WithContextWindow(256), WithPrefillBatchSize(64),
		WithPhysicalBatchSize(64), WithNSeqMax(2),
		WithFlashAttention(FlashAttentionDisabled),
	))
	if err != nil {
		t.Fatalf("load embedding model: %v", err)
	}
	t.Cleanup(func() {
		if err := m.Unload(context.Background()); err != nil {
			t.Errorf("unload embedding model: %v", err)
		}
	})
	wantDim := int(llama.ModelNEmbdOut(m.model))
	if wantDim < 2 {
		t.Fatalf("output width: got %d, want at least 2", wantDim)
	}
	t.Logf("hidden width %d, output width %d", llama.ModelNEmbd(m.model), wantDim)

	inputs := []string{"search_query: ocean", "search_query: mountain trails in autumn"}
	full, err := m.Embeddings(t.Context(), D{"input": inputs})
	if err != nil {
		t.Fatalf("full embeddings: %v", err)
	}
	if llama.GetVocabType(m.vocab) == llama.VocabTypeWPM {
		tokens := llama.Tokenize(m.vocab, inputs[1], true, true)
		for _, direction := range []string{"left", "right"} {
			got, err := m.truncateEmbedding(tokens, 3, direction)
			if err != nil || len(got) != 3 || got[0] != llama.VocabBOS(m.vocab) || got[2] != llama.VocabSEP(m.vocab) {
				t.Errorf("%s: got %v, %v, want BOS, content, SEP", direction, got, err)
			}
		}
	}
	for _, tc := range []struct {
		name      string
		reduced   any
		oversized any
	}{
		{name: "int", reduced: wantDim - 1, oversized: wantDim + 1},
		{name: "float64", reduced: float64(wantDim - 1), oversized: float64(wantDim + 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Reject this before inference: accepting hidden width here could allow
			// reading past a smaller projected native output. Cancel the context so
			// a regression cannot reach an unsafe native read.
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			_, err := m.Embeddings(ctx, D{"input": "search_query: ocean", "dimensions": tc.oversized})
			if err == nil || !strings.Contains(err.Error(), "dimensions but model only has") {
				t.Fatalf("oversized dimensions: got %v, want dimension-limit error", err)
			}

			reduced, err := m.Embeddings(t.Context(), D{"input": inputs, "dimensions": tc.reduced})
			if err != nil {
				t.Fatalf("reduced embeddings: %v", err)
			}
			if len(full.Data) != len(inputs) || len(reduced.Data) != len(inputs) {
				t.Fatalf("response counts: got %d and %d, want %d", len(full.Data), len(reduced.Data), len(inputs))
			}
			for i := range inputs {
				if len(full.Data[i].Embedding) != wantDim || len(reduced.Data[i].Embedding) != wantDim-1 {
					t.Fatalf("input[%d] dimensions: got %d and %d, want %d and %d", i,
						len(full.Data[i].Embedding), len(reduced.Data[i].Embedding), wantDim, wantDim-1)
				}
				var fullNorm, prefixNorm float64
				for j, v := range full.Data[i].Embedding {
					fullNorm += float64(v) * float64(v)
					if j < wantDim-1 {
						prefixNorm += float64(v) * float64(v)
					}
				}
				if math.IsNaN(fullNorm) || math.Abs(fullNorm-1) > 1e-5 {
					t.Fatalf("input[%d] squared norm: got %v, want 1", i, fullNorm)
				}
				for j, v := range reduced.Data[i].Embedding {
					want := float64(full.Data[i].Embedding[j]) / math.Sqrt(prefixNorm)
					if math.IsNaN(float64(v)) || math.Abs(float64(v)-want) > 1e-5 {
						t.Errorf("input[%d] reduced[%d]: got %v, want %v", i, j, v, want)
					}
				}
			}
		})
	}
}

func TestEmbeddingRejectsNameWithoutPooling(t *testing.T) {
	if testing.Short() {
		t.Skip("model loading skipped in short mode")
	}
	file := installedTestModel(t, "KRONK_TEST_MODEL", "Qwen3-0.6B-Q8_0.gguf")
	alias := filepath.Join(t.TempDir(), "embedding.gguf")
	if err := os.Symlink(file, alias); err != nil {
		t.Fatal(err)
	}
	loadYzmaBindings(t)
	llama.LogSet(llama.LogSilent())
	m, err := NewModel(t.Context(), NewConfig(WithModelFiles([]string{alias}), WithContextWindow(512)))
	if err == nil {
		t.Errorf("accepted generation model with pooling %v", llama.GetPoolingType(m.lctx))
		if err := m.Unload(t.Context()); err != nil {
			t.Fatal(err)
		}
		return
	}
	if !strings.Contains(err.Error(), "requires sequence pooling") {
		t.Errorf("load: got %v, want missing pooling error", err)
	}
}

func TestEmbeddingEOS(t *testing.T) {
	file := os.Getenv("KRONK_TEST_QWEN_EMBED_MODEL")
	if testing.Short() || file == "" {
		t.Skip("set KRONK_TEST_QWEN_EMBED_MODEL to Qwen3-Embedding-0.6B-Q8_0.gguf")
	}
	m := newSequenceTestModel(t, file)
	if llama.VocabGetAddBOS(m.vocab) || !llama.VocabGetAddEOS(m.vocab) {
		t.Fatal("expected an EOS-only vocabulary")
	}
	input := "The capital of France is Paris."
	tokens := append(llama.Tokenize(m.vocab, input, false, false), llama.VocabEOS(m.vocab))
	ref, err := m.batchSeq.run(t.Context(), []batchSeqItem{{tokens: tokens}}, int(llama.ModelNEmbdOut(m.model)))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := m.Embeddings(t.Context(), D{"input": input})
	if err != nil {
		t.Fatal(err)
	}
	var dot, norm float64
	for i, v := range ref[0] {
		dot += float64(v) * float64(resp.Data[0].Embedding[i])
		norm += float64(v) * float64(v)
	}
	cosine := dot / math.Sqrt(norm)
	t.Logf("prompt tokens: %d, reference: %d, cosine with explicit EOS: %.8f", resp.Usage.PromptTokens, len(tokens), cosine)
	if resp.Usage.PromptTokens != len(tokens) || !(cosine > 0.9999) {
		t.Error("embedding differs from explicit EOS reference")
	}

	// Each space-prefixed word is one token in this fixture. Compare both
	// boundaries with the corresponding untruncated text at the exact limit.
	middle := strings.Repeat(" cat", 510)
	long := " dog" + middle + " fox"
	if _, err := m.Embeddings(t.Context(), D{"input": long}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("over limit: got %v, want invalid request", err)
	}
	for _, tc := range []struct{ direction, want string }{{"right", " dog" + middle}, {"left", middle + " fox"}} {
		want, err := m.Embeddings(t.Context(), D{"input": tc.want})
		if err != nil || want.Usage.PromptTokens != 512 {
			t.Fatalf("exact limit: got %d tokens, %v, want 512", want.Usage.PromptTokens, err)
		}
		got, err := m.Embeddings(t.Context(), D{"input": long, "truncate": true, "truncate_direction": tc.direction})
		if err != nil || got.Usage != want.Usage || !slices.EqualFunc(got.Data[0].Embedding, want.Data[0].Embedding, func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-5 }) {
			t.Errorf("%s: got %v, %v, want exact-limit embedding with EOS", tc.direction, got.Usage, err)
		}
	}
}

func TestNormalizeVector(t *testing.T) {
	for _, scale := range []float32{1, 1e20, 1e-30} {
		vec := []float32{3 * scale, 4 * scale}
		if err := normalizeVector(vec); err != nil || !slices.Equal(vec, []float32{0.6, 0.8}) {
			t.Errorf("scale %g: got %v, %v, want [0.6 0.8]", scale, vec, err)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1)} {
		if err := normalizeVector([]float32{float32(v)}); err == nil {
			t.Errorf("expected rejection of %v", v)
		}
	}
}

func TestSequenceRequestValidation(t *testing.T) {
	embed := Model{modelInfo: ModelInfo{IsEmbedModel: true}}
	rank := Model{modelInfo: ModelInfo{IsRerankModel: true}}
	for _, value := range []any{0, -1, 0.5, 1e40, math.NaN(), math.Inf(1), "1", false, nil} {
		if _, err := embed.Embeddings(t.Context(), D{"input": "text", "dimensions": value}); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("dimensions %v: got %v, want invalid request", value, err)
		}
		if _, err := rank.Rerank(t.Context(), D{"query": "q", "documents": []any{"doc"}, "top_n": value}); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("top_n %v: got %v, want invalid request", value, err)
		}
	}
	for _, value := range []any{nil, []string{}, []any{"text", 1}} {
		if _, err := embed.Embeddings(t.Context(), D{"input": value}); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("input %v: got %v, want invalid request", value, err)
		}
		if _, err := rank.Rerank(t.Context(), D{"query": "q", "documents": value}); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("documents %v: got %v, want invalid request", value, err)
		}
	}
}

func TestEmbeddingsRejectsOperationDuringUnload(t *testing.T) {
	m := Model{modelInfo: ModelInfo{IsEmbedModel: true}}
	m.unloaded.Store(true)

	if _, err := m.Embeddings(t.Context(), D{"input": "hello"}); err == nil {
		t.Fatal("Embeddings() error = nil, want unloading error")
	}
	if got := m.activeStreams.Load(); got != 0 {
		t.Errorf("active streams: got %d, want 0", got)
	}
}
