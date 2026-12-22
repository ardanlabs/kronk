package model

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func newSequenceTestModel(t testing.TB, file string) *Model {
	t.Helper()
	loadYzmaBindings(t)
	llama.LogSet(llama.LogSilent())
	m, err := NewModel(t.Context(), NewConfig(WithModelFiles([]string{file}),
		WithContextWindow(512), WithPrefillBatchSize(512), WithNSeqMax(4)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	return m
}

func BenchmarkScheduleBatchSeq(b *testing.B) {
	jobs := make([]*batchSeqJob, 8)
	for i := range jobs {
		items := make([]batchSeqItem, 16)
		for j := range items {
			items[j].tokens = make([]llama.Token, (i+1)*32)
		}
		jobs[i] = newBatchSeqJob(b.Context(), items, 1)
	}
	for b.Loop() {
		for _, job := range jobs {
			job.next = 0
		}
		if _, _, err := scheduleBatchSeq(jobs, 8, 512); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBatchSeq(b *testing.B) {
	if testing.Short() {
		b.Skip("requires installed models")
	}
	texts := []string{"Paris", "The capital of France is Paris.", "Berlin is in Germany.", strings.Repeat("A walk along the Seine. ", 8)}
	b.Run("Embed", func(b *testing.B) {
		m := newSequenceTestModel(b, installedTestModel(b, "KRONK_TEST_EMBED_MODEL", "nomic-embed-text-v1.5.Q8_0.gguf"))
		b.Run("Stage512", func(b *testing.B) {
			entries := make([]batchSeqScheduledEntry, 4)
			for i := range entries {
				entries[i].item.tokens = make([]llama.Token, 128)
			}
			for b.Loop() {
				if err := stageBatchSeqEntries(m.batchSeq.batch, entries); err != nil {
					b.Fatal(err)
				}
				if err := m.batchSeq.batch.render(); err != nil {
					b.Fatal(err)
				}
			}
		})
		if m.mem != 0 {
			b.Run("Clear", func(b *testing.B) {
				for b.Loop() {
					if err := llama.MemoryClear(m.mem, true); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
		for _, width := range []int{int(llama.ModelNEmbdOut(m.model)), 128} {
			b.Run(fmt.Sprint(width), func(b *testing.B) {
				d := D{"input": texts, "dimensions": width}
				for b.Loop() {
					if _, err := m.Embeddings(b.Context(), d); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	})
	b.Run("Rerank", func(b *testing.B) {
		m := newSequenceTestModel(b, installedTestModel(b, "KRONK_TEST_RERANK_MODEL", "bge-reranker-v2-m3-Q8_0.gguf"))
		query := "What is the capital of France?"
		b.Run("Inference", func(b *testing.B) {
			d := D{"query": query, "documents": texts}
			for b.Loop() {
				if _, err := m.Rerank(b.Context(), d); err != nil {
					b.Fatal(err)
				}
			}
		})
		for _, n := range []int{1, 16, 100} {
			b.Run(fmt.Sprintf("Tokens/%d", n), func(b *testing.B) {
				for b.Loop() {
					tokenize := m.rerankTokenizer(query)
					for i := range n {
						tokenize(texts[i%len(texts)])
					}
				}
			})
		}
	})
}
