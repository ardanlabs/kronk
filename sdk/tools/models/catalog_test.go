package models

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/hf"
	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"go.yaml.in/yaml/v2"
)

// fakeHF is an in-memory HFClient for hermetic tests.
type fakeHF struct {
	// search maps "author|query" -> repos in order.
	search map[string][]string
	// metas maps "owner/repo" -> siblings.
	metas map[string][]string
	// missing repos return hf.ErrNotFound from ModelMeta.
	missing map[string]bool
	// hits records every Search/Meta call made for verification.
	calls []string
}

func newTestResolver(m *Models, filePath string, client hf.Client) *Resolver {
	return newResolver(m, filePath, client, func() bool { return true })
}

func TestCapabilitiesForSpecializedQwenModels(t *testing.T) {
	tests := []struct {
		name     string
		metadata map[string]string
		modelID  string
		want     CatalogCapabilities
	}{
		{
			name: "OpenJEV filename",
			metadata: map[string]string{
				"general.architecture": "qwen35",
				"general.name":         "Snapshot_Cfg",
			},
			modelID: "openjev/OpenJev-Q4_K_M",
			want:    CatalogCapabilities{Endpoint: "decision", Decision: true},
		},
		{
			name: "Jev-Style metadata",
			metadata: map[string]string{
				"general.architecture": "qwen35",
				"general.name":         "Jev-Style-0.8B-Decision-v3",
			},
			want: CatalogCapabilities{Endpoint: "decision", Decision: true},
		},
		{
			name: "standard decision metadata takes precedence over architecture purpose",
			metadata: map[string]string{
				"general.architecture":      "modern-bert",
				"modern-bert.decision.type": "laya",
			},
			modelID: "renamed-model",
			want:    CatalogCapabilities{Endpoint: "decision", Decision: true},
		},
		{
			name: "decision fallback respects name boundaries",
			metadata: map[string]string{
				"general.architecture": "qwen35",
				"general.name":         "Clever Chat",
			},
			modelID: "example/Clever-Q4_K_M",
			want: CatalogCapabilities{
				Endpoint:  "chat_completion",
				Streaming: true,
			},
		},
		{
			name: "Qwen3 embedding basename",
			metadata: map[string]string{
				"general.architecture": "qwen3",
				"general.basename":     "qwen3-embedding",
			},
			want: CatalogCapabilities{Endpoint: "embeddings", Embedding: true},
		},
		{
			name: "BERT reranker pooling",
			metadata: map[string]string{
				"general.architecture": "bert",
				"bert.pooling_type":    "4",
			},
			want: CatalogCapabilities{Endpoint: "rerank", Rerank: true},
		},
		{
			name: "Nomic BERT embedding basename",
			metadata: map[string]string{
				"general.architecture": "nomic-bert",
				"general.basename":     "nomic-embed-text",
			},
			want: CatalogCapabilities{Endpoint: "embeddings", Embedding: true},
		},
		{
			name: "Qwen3 chat remains generation",
			metadata: map[string]string{
				"general.architecture":    "qwen3",
				"general.name":            "Qwen3 8B",
				"tokenizer.chat_template": "template",
			},
			want: CatalogCapabilities{
				Endpoint:  "chat_completion",
				Streaming: true,
				Reasoning: true,
				Tooling:   true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CapabilitiesForModel(tt.metadata, false, tt.modelID)
			if got != tt.want {
				t.Errorf("CapabilitiesForModel: got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMTPMetadata(t *testing.T) {
	nemo := map[string]string{"general.architecture": "nemochonk", "nemochonk.nextn_predict_layers": "1"}
	if CapabilitiesFor(nemo, false).MTP || !MTPSourceFor(nemo, false).IsZero() {
		t.Error("NemoChonk advertised unqualified embedded MTP")
	}

	metadata := map[string]string{"qwen35moe.nextn_predict_layers": "1"}

	capabilities := CapabilitiesForModel(metadata, false, "")
	if !capabilities.MTP || capabilities.Draft != DraftMethodMTP {
		t.Errorf("CapabilitiesForModel: got %+v, want MTP drafting capability", capabilities)
	}
	if got := MTPSourceFor(metadata, false); got != MTPSourceEmbedded {
		t.Errorf("MTPSourceFor embedded: got %q, want %q", got, MTPSourceEmbedded)
	}
	if got := MTPSourceFor(metadata, true); got != MTPSourceCompanion {
		t.Errorf("MTPSourceFor companion precedence: got %q, want %q", got, MTPSourceCompanion)
	}
}

func TestEmbeddedCatalogCapabilities(t *testing.T) {
	filePath, err := defaults.CatalogFile("", t.TempDir())
	if err != nil {
		t.Fatalf("CatalogFile: unexpected error: %v", err)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("ReadFile: unexpected error: %v", err)
	}
	var schema struct {
		Models map[string]struct {
			Capabilities map[string]any `yaml:"capabilities"`
		} `yaml:"models"`
	}
	if err := yaml.Unmarshal(data, &schema); err != nil {
		t.Fatalf("Unmarshal: unexpected error: %v", err)
	}
	for id, entry := range schema.Models {
		if _, exists := entry.Capabilities["mtp"]; exists {
			t.Errorf("model %q retains obsolete mtp capability", id)
		}
	}

	catalog, err := NewResolver(nil, filePath).Load()
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}
	if catalog.Version != catalogVersion {
		t.Errorf("catalog version: got %q, want %q", catalog.Version, catalogVersion)
	}

	for id, entry := range catalog.Models {
		provider, _, ok := strings.Cut(id, "/")
		if !ok || provider != entry.Provider {
			t.Errorf("model %q provider: got %q, want %q", id, entry.Provider, provider)
		}
		if len(entry.Files) == 0 || len(entry.FileSizes) != len(entry.Files) {
			t.Errorf("model %q files: got %d files and %d sizes", id, len(entry.Files), len(entry.FileSizes))
		}

		switch entry.Capabilities.Endpoint {
		case "chat_completion":
			if entry.Capabilities.Embedding || entry.Capabilities.Rerank || entry.Capabilities.Decision || !entry.Capabilities.Streaming {
				t.Errorf("model %q has inconsistent chat capabilities: %+v", id, entry.Capabilities)
			}
		case "embeddings":
			if !entry.Capabilities.Embedding || entry.Capabilities.Rerank || entry.Capabilities.Decision || entry.Capabilities.Streaming {
				t.Errorf("model %q has inconsistent embedding capabilities: %+v", id, entry.Capabilities)
			}
		case "rerank":
			if entry.Capabilities.Embedding || !entry.Capabilities.Rerank || entry.Capabilities.Decision || entry.Capabilities.Streaming {
				t.Errorf("model %q has inconsistent rerank capabilities: %+v", id, entry.Capabilities)
			}
		case "decision":
			if entry.Capabilities.Embedding || entry.Capabilities.Rerank || !entry.Capabilities.Decision || entry.Capabilities.Streaming {
				t.Errorf("model %q has inconsistent decision capabilities: %+v", id, entry.Capabilities)
			}
		default:
			t.Errorf("model %q has unknown endpoint %q", id, entry.Capabilities.Endpoint)
		}
	}

	if _, exists := catalog.Models["ggml-org/embeddinggemma-300m-qat-Q8_0"]; exists {
		t.Error("legacy EmbeddingGemma model remains in the embedded catalog")
	}
	wantEndpoints := map[string]string{
		"nomic-ai/nomic-embed-text-v1.5.Q8_0":           "embeddings",
		"gpustack/bge-reranker-v2-m3-Q8_0":              "rerank",
		"ggml-org/jina-embeddings-v2-base-en-q8_0":      "embeddings",
		"second-state/all-MiniLM-L6-v2-Q8_0":            "embeddings",
		"openjev/OpenJev-Q4_K_M":                        "decision",
		"chaoliangUNSW/Jev-Style-0.8B-Decision-v3-Q8_0": "decision",
		"ggml-org/OpenJev-Q4_K_M":                       "decision",
		"ggml-org/lev-Q4_K_M":                           "decision",
		"ggml-org/Laya-Q8_0":                            "decision",
		"ggml-org/Julia-1-Q8_0":                         "decision",
		"ggml-org/Kev-4B-Q4_K_M":                        "decision",
		"ggml-org/Bespoke-Nimble-9B-v3-Q4_K_M":          "decision",
		"ggml-org/Clef-Flash-Q4_K_M":                    "decision",
		"ggml-org/Clef-Q4_K_M":                          "decision",
	}
	for id, wantEndpoint := range wantEndpoints {
		entry, exists := catalog.Models[id]
		if !exists {
			t.Errorf("required model %q is missing", id)
			continue
		}
		if entry.Capabilities.Endpoint != wantEndpoint {
			t.Errorf("model %q endpoint: got %q, want %q", id, entry.Capabilities.Endpoint, wantEndpoint)
		}
	}
	if _, exists := catalog.Models["ggml-org/qwen3-reranker-0.6b-q8_0"]; exists {
		t.Error("unproven Qwen3 reranker remains in the embedded catalog")
	}
	if _, exists := catalog.Models["unsloth/mtp-gemma-4-26B-A4B-it-UD-Q8_K_XL"]; exists {
		t.Error("Gemma MTP companion remains as a standalone model")
	}
	malformedIDs := []string{
		"Qwen/Qwen3-8B-GGUF/Qwen3-8B-Q8_0",
		"unsloth/Qwen3.5-0.8B-GGUF/Qwen3.5-0.8B-Q8_0",
	}
	for _, id := range malformedIDs {
		if _, exists := catalog.Models[id]; exists {
			t.Errorf("malformed model ID %q remains in the embedded catalog", id)
		}
	}

	const gemma4Q4 = "unsloth/gemma-4-26B-A4B-it-UD-Q4_K_M"
	entry, exists := catalog.Models[gemma4Q4]
	if !exists {
		t.Fatalf("required model %q is missing", gemma4Q4)
	}
	if entry.Draft.File != "mtp-gemma-4-26B-A4B-it-UD-Q4_K_M.gguf" ||
		entry.Draft.Original != "mtp-gemma-4-26B-A4B-it.gguf" ||
		entry.Draft.Size != 461766816 ||
		!entry.DraftChecked {
		t.Errorf("model %q has incomplete MTP companion metadata: %+v", gemma4Q4, entry)
	}
	if entry.MTPSource != MTPSourceCompanion || entry.Capabilities.Draft != DraftMethodMTP {
		t.Errorf("model %q MTP metadata: got source %q capability %t", gemma4Q4, entry.MTPSource, entry.Capabilities.MTP)
	}

	const flashNextQ2 = "unsloth/Qwen3.8-Flash-Next-UD-Q2_K_XL"
	entry, exists = catalog.Models[flashNextQ2]
	if !exists {
		t.Fatalf("required model %q is missing", flashNextQ2)
	}
	const wantMTPURL = "https://huggingface.co/unsloth/Qwen3.8-Flash-Next-GGUF/resolve/main/MTP/mtp-Qwen3.8-Flash-Next-Q8_0.gguf"
	if entry.Draft.Original != "MTP/mtp-Qwen3.8-Flash-Next-Q8_0.gguf" || entry.Draft.URL != "" || entry.Draft.Size != 4137429120 {
		t.Errorf("model %q has incomplete MTP companion metadata: %+v", flashNextQ2, entry)
	}
	if entry.MTPSource != MTPSourceCompanion || entry.Capabilities.Draft != DraftMethodMTP {
		t.Errorf("model %q MTP metadata: got source %q capability %t", flashNextQ2, entry.MTPSource, entry.Capabilities.MTP)
	}
	if got := NewFiles(entry).MTP.URL; got != wantMTPURL {
		t.Errorf("model %q MTP download URL: got %q, want %q", flashNextQ2, got, wantMTPURL)
	}

	const embeddedMTP = "unsloth/mtp-Qwen3.6-35B-A3B-UD-Q8_K_XL"
	entry, exists = catalog.Models[embeddedMTP]
	if !exists {
		t.Fatalf("required model %q is missing", embeddedMTP)
	}
	if entry.MTPSource != MTPSourceEmbedded || entry.Capabilities.Draft != DraftMethodMTP || entry.Draft.File != "" {
		t.Errorf("model %q MTP metadata: got source %q capability %t companion %q", embeddedMTP, entry.MTPSource, entry.Capabilities.MTP, entry.Draft.File)
	}
}

func TestReconcileCatalogEnrichesEmbeddedMTP(t *testing.T) {
	basePath := t.TempDir()
	m, err := NewWithPaths(basePath)
	if err != nil {
		t.Fatalf("NewWithPaths: unexpected error: %v", err)
	}

	filePath, err := defaults.CatalogFile("", basePath)
	if err != nil {
		t.Fatalf("CatalogFile: unexpected error: %v", err)
	}
	resolver := NewResolver(nil, filePath)
	legacy := Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{
		"example/model-Q8_0": {
			Provider:     "example",
			Family:       "model-GGUF",
			Revision:     "main",
			Files:        []string{"model-Q8_0.gguf"},
			DraftChecked: true,
		},
		"example/declared-Q8_0": {
			Provider: "example", Family: "model-GGUF", Revision: "main",
			Files: []string{"declared-Q8_0.gguf"}, DraftChecked: true,
			Capabilities: CatalogCapabilities{Draft: DraftMethodDSpark},
		},
	}}
	if err := resolver.Save(legacy); err != nil {
		t.Fatalf("Save: unexpected error: %v", err)
	}

	modelFile := filepath.Join(m.Path(), "example", "model-GGUF", "model-Q8_0.gguf")
	if err := os.MkdirAll(filepath.Dir(modelFile), 0755); err != nil {
		t.Fatalf("MkdirAll: unexpected error: %v", err)
	}
	writeCatalogTestGGUF(t, modelFile, map[string]any{"qwen35moe.nextn_predict_layers": uint32(1)})
	writeCatalogTestGGUF(t, filepath.Join(filepath.Dir(modelFile), "declared-Q8_0.gguf"), nil)

	log := func(context.Context, string, ...any) {}
	if err := m.ReconcileCatalog(context.Background(), log); err != nil {
		t.Fatalf("ReconcileCatalog: unexpected error: %v", err)
	}

	catalog, err := resolver.Load()
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}
	entry := catalog.Models["example/model-Q8_0"]
	if catalog.Version != catalogVersion {
		t.Errorf("catalog version: got %q, want %q", catalog.Version, catalogVersion)
	}
	if entry.MTPSource != MTPSourceEmbedded || !entry.Capabilities.MTP {
		t.Errorf("enriched MTP metadata: got source %q capability %t", entry.MTPSource, entry.Capabilities.MTP)
	}
	declared := catalog.Models["example/declared-Q8_0"]
	if declared.Capabilities.Draft != DraftMethodDSpark || declared.Capabilities.MTP || declared.Draft.File != "" {
		t.Errorf("enrichment changed declared DSpark capability: %+v", declared)
	}
}

func TestReconcileCatalogCorrectsLegacyChatPurposes(t *testing.T) {
	for _, test := range []struct {
		name       string
		arch       string
		template   string
		decoder    bool
		projection bool
		want       string
	}{
		{"qwen3-reranker-Q8_0", "qwen3", "", false, false, "rerank"},
		{"speech-Q8_0", "qwen3tts", "", false, false, "speech"},
		{"music-Q8_0", "qwen3", "", true, true, "speech"},
		{"omni-Q8_0", "qwen3", "chat template", true, true, "chat_completion"},
		{"vision-Q8_0", "qwen4exp", "chat template", false, true, "chat_completion"},
		{"legacy-vision-Q8_0", "qwen4exp", "", false, true, "chat_completion"},
	} {
		t.Run(test.name, func(t *testing.T) {
			basePath := t.TempDir()
			m, err := NewWithPaths(basePath)
			if err != nil {
				t.Fatal(err)
			}
			entry := CatalogEntry{
				Provider: "example", Family: "test-GGUF", Revision: "main",
				Files: []string{test.name + ".gguf"}, DraftChecked: true,
				ModelType: "Dense", Architecture: test.arch,
				Capabilities: CatalogCapabilities{Endpoint: "chat_completion", Streaming: true},
			}
			folder := filepath.Join(m.modelsPath, entry.Provider, entry.Family)
			if err := os.MkdirAll(folder, 0755); err != nil {
				t.Fatal(err)
			}
			metadata := map[string]any{"general.architecture": test.arch}
			if test.template != "" {
				metadata["tokenizer.chat_template"] = test.template
			}
			writeCatalogTestGGUF(t, filepath.Join(folder, entry.Files[0]), metadata)
			if test.projection {
				entry.MMProj = projOnDiskName(entry)
				writeCatalogTestGGUF(t, filepath.Join(folder, entry.MMProj), map[string]any{
					"general.architecture": "clip", "clip.has_gen_audio_encoder": test.decoder,
				})
			}
			file, err := defaults.CatalogFile("", basePath)
			if err != nil {
				t.Fatal(err)
			}
			id := "example/" + test.name
			data, err := yaml.Marshal(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{id: entry}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := m.ReconcileCatalog(t.Context(), testLog); err != nil {
				t.Fatal(err)
			}
			catalog, err := m.Catalog()
			if err != nil {
				t.Fatal(err)
			}
			if got := catalog.Models[id].Capabilities.Endpoint; got != test.want {
				t.Fatalf("endpoint: got %q, want %q", got, test.want)
			}
		})
	}
}

func writeCatalogTestGGUF(t *testing.T, file string, metadata map[string]any) {
	t.Helper()

	var data bytes.Buffer
	values := []any{gguf.Magic, uint32(3), uint64(0), uint64(len(metadata))}
	for _, value := range values {
		if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
			t.Fatalf("binary.Write: unexpected error: %v", err)
		}
	}
	for key, value := range metadata {
		if err := binary.Write(&data, binary.LittleEndian, uint64(len(key))); err != nil {
			t.Fatalf("binary.Write key length: unexpected error: %v", err)
		}
		if _, err := data.WriteString(key); err != nil {
			t.Fatalf("WriteString: unexpected error: %v", err)
		}
		valueType := gguf.MetadataValueTypeUInt32
		switch value.(type) {
		case string:
			valueType = gguf.MetadataValueTypeString
		case bool:
			valueType = gguf.MetadataValueTypeBool
		}
		if err := binary.Write(&data, binary.LittleEndian, valueType); err != nil {
			t.Fatalf("binary.Write value type: unexpected error: %v", err)
		}
		if text, ok := value.(string); ok {
			if err := binary.Write(&data, binary.LittleEndian, uint64(len(text))); err != nil {
				t.Fatal(err)
			}
			value = []byte(text)
		}
		if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
			t.Fatalf("binary.Write value: unexpected error: %v", err)
		}
	}
	if err := os.WriteFile(file, data.Bytes(), 0600); err != nil {
		t.Fatalf("WriteFile: unexpected error: %v", err)
	}
}

func TestReconcileCatalogDoesNotRestoreRemovedModels(t *testing.T) {
	basePath := t.TempDir()

	m, err := NewWithPaths(basePath)
	if err != nil {
		t.Fatalf("NewWithPaths: unexpected error: %v", err)
	}
	filePath, err := defaults.CatalogFile("", basePath)
	if err != nil {
		t.Fatalf("CatalogFile: unexpected error: %v", err)
	}
	resolver := NewResolver(nil, filePath)
	catalog, err := resolver.Load()
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}
	catalog.Models["example/custom-model-Q4_K_M"] = CatalogEntry{
		Provider:     "example",
		Family:       "custom-model-GGUF",
		Revision:     "private",
		Files:        []string{"custom-model-Q4_K_M.gguf"},
		FileSizes:    []int64{1234},
		DraftChecked: true,
		ModelType:    "Dense",
		Capabilities: CatalogCapabilities{
			Endpoint:  "chat_completion",
			Streaming: true,
		},
	}
	if err := resolver.Save(catalog); err != nil {
		t.Fatalf("Save: unexpected error: %v", err)
	}

	modelDir := filepath.Join(m.Path(), "example", "removed-model-GGUF")
	if err := os.MkdirAll(modelDir, 0755); err != nil {
		t.Fatalf("MkdirAll: unexpected error: %v", err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "removed-model-Q8_0.gguf"), []byte("downloaded"), 0644); err != nil {
		t.Fatalf("WriteFile: unexpected error: %v", err)
	}

	log := func(context.Context, string, ...any) {}
	if err := m.BuildIndex(log, false); err != nil {
		t.Fatalf("BuildIndex: unexpected error: %v", err)
	}
	if err := m.ReconcileCatalog(context.Background(), log); err != nil {
		t.Fatalf("ReconcileCatalog: unexpected error: %v", err)
	}

	catalog, err = resolver.Load()
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}
	if _, exists := catalog.Models["example/removed-model-Q8_0"]; exists {
		t.Error("ReconcileCatalog restored a removed on-disk model")
	}
	entry, exists := catalog.Models["example/custom-model-Q4_K_M"]
	if !exists {
		t.Fatal("ReconcileCatalog removed an existing custom entry")
	}
	if entry.Provider != "example" || entry.Revision != "private" || entry.FileSizes[0] != 1234 {
		t.Errorf("custom entry changed: got %+v", entry)
	}
}

func (f *fakeHF) ModelMeta(_ context.Context, owner, repo, _ string) (hf.ModelMeta, error) {
	key := owner + "/" + repo
	f.calls = append(f.calls, "meta:"+key)
	if f.missing[key] {
		return hf.ModelMeta{}, hf.ErrNotFound
	}
	siblings, ok := f.metas[key]
	if !ok {
		return hf.ModelMeta{}, hf.ErrNotFound
	}
	return hf.ModelMeta{ID: key, Siblings: siblings}, nil
}

func (f *fakeHF) SearchModels(_ context.Context, author, query string) ([]string, error) {
	key := author + "|" + query
	f.calls = append(f.calls, "search:"+key)
	repos, ok := f.search[key]
	if !ok || len(repos) == 0 {
		return nil, hf.ErrNotFound
	}
	return repos, nil
}

func TestStripQuantSuffix(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"Qwen3.6-35B-A3B-UD-Q4_K_M", "Qwen3.6-35B-A3B"},
		{"Qwen3.6-35B-A3B-Q4_K_M", "Qwen3.6-35B-A3B"},
		{"Qwen3.6-35B-A3B", "Qwen3.6-35B-A3B"},
		{"gemma-4-26B-A4B-it-UD-IQ3_M", "gemma-4-26B-A4B-it"},
		{"Llama-3.3-70B-Instruct-Q8_0-00001-of-00002", "Llama-3.3-70B-Instruct"},
		{"some-model-BF16", "some-model"},
		{"some-model-F16", "some-model"},
		{"Qwen2-Audio-7B.Q8_0", "Qwen2-Audio-7B"},
		{"Qwen2-Audio-7B.Q4_K_M", "Qwen2-Audio-7B"},
	}
	for _, tt := range tests {
		got := stripQuantSuffix(tt.in)
		if got != tt.want {
			t.Errorf("stripQuantSuffix(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestHasQuantSuffix(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"Qwen3.6-35B-A3B-UD-Q4_K_M", true},
		{"Qwen3.6-35B-A3B-Q4_K_M", true},
		{"Qwen3.6-35B-A3B", false},
		{"gemma-4-26B-A4B-it", false},
		{"Llama-3.3-70B-Instruct-Q8_0-00001-of-00002", true},
		{"Qwen2-Audio-7B.Q8_0", true},
		{"Qwen2-Audio-7B.Q4_K_M", true},
	}
	for _, tt := range tests {
		got := hasQuantSuffix(tt.in)
		if got != tt.want {
			t.Errorf("hasQuantSuffix(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestExtractQuantTag(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"Qwen3.6-35B-A3B-UD-Q8_K_XL", "UD-Q8_K_XL"},
		{"Qwen3.6-35B-A3B-UD-Q4_K_M", "UD-Q4_K_M"},
		{"Qwen3.6-35B-A3B-Q4_K_M", "Q4_K_M"},
		{"gemma-4-26B-A4B-it-UD-IQ3_M", "UD-IQ3_M"},
		{"Llama-3.3-70B-Instruct-Q8_0-00001-of-00002", "Q8_0"},
		{"some-model-BF16", "BF16"},
		{"some-model-F16", "F16"},
		{"Qwen2-Audio-7B.Q8_0", "Q8_0"},
		{"Qwen3.6-35B-A3B", ""},
		{"gemma-4-26B-A4B-it", ""},
	}
	for _, tt := range tests {
		got := extractQuantTag(tt.in)
		if got != tt.want {
			t.Errorf("extractQuantTag(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSelectFiles_ExactMatch(t *testing.T) {
	siblings := []string{
		"README.md",
		"Qwen3.6-35B-A3B-Q4_K_M.gguf",
		"Qwen3.6-35B-A3B-UD-Q4_K_M.gguf",
		"mmproj-F16.gguf",
		"mmproj-Q8_0.gguf",
	}

	files, mmproj, _, ok := selectFiles(siblings, "", "Qwen3.6-35B-A3B-UD-Q4_K_M")
	if !ok {
		t.Fatal("expected match")
	}
	if !reflect.DeepEqual(files, []string{"Qwen3.6-35B-A3B-UD-Q4_K_M.gguf"}) {
		t.Errorf("files = %v", files)
	}
	if mmproj != "mmproj-F16.gguf" {
		t.Errorf("mmproj = %q, want mmproj-F16.gguf", mmproj)
	}
}

func TestSelectFiles_NoQuantPrefersUD(t *testing.T) {
	siblings := []string{
		"Qwen3-Q4_K_M.gguf",
		"Qwen3-UD-Q4_K_M.gguf",
		"Qwen3-Q5_K_M.gguf",
	}
	files, _, _, ok := selectFiles(siblings, "", "Qwen3")
	if !ok {
		t.Fatal("expected match")
	}
	if !reflect.DeepEqual(files, []string{"Qwen3-UD-Q4_K_M.gguf"}) {
		t.Errorf("files = %v, want [Qwen3-UD-Q4_K_M.gguf]", files)
	}
}

func TestSelectFiles_NoQuantFallsBackToQ4KM(t *testing.T) {
	siblings := []string{
		"Qwen3-Q4_K_M.gguf",
		"Qwen3-Q5_K_M.gguf",
	}
	files, _, _, ok := selectFiles(siblings, "", "Qwen3")
	if !ok {
		t.Fatal("expected match")
	}
	if !reflect.DeepEqual(files, []string{"Qwen3-Q4_K_M.gguf"}) {
		t.Errorf("files = %v", files)
	}
}

func TestSelectFiles_NoMatch(t *testing.T) {
	siblings := []string{
		"Qwen3-Q5_K_M.gguf",
		"Qwen3-Q8_0.gguf",
	}
	if _, _, _, ok := selectFiles(siblings, "", "Qwen3"); ok {
		t.Fatal("expected no match (no Q4_K_M variant)")
	}
}

func TestSelectFiles_Split(t *testing.T) {
	siblings := []string{
		"Llama-3.3-70B-Q8_0/Llama-3.3-70B-Q8_0-00001-of-00002.gguf",
		"Llama-3.3-70B-Q8_0/Llama-3.3-70B-Q8_0-00002-of-00002.gguf",
	}
	files, _, _, ok := selectFiles(siblings, "", "Llama-3.3-70B-Q8_0")
	if !ok {
		t.Fatal("expected match")
	}
	want := []string{
		"Llama-3.3-70B-Q8_0/Llama-3.3-70B-Q8_0-00001-of-00002.gguf",
		"Llama-3.3-70B-Q8_0/Llama-3.3-70B-Q8_0-00002-of-00002.gguf",
	}
	if !reflect.DeepEqual(files, want) {
		t.Errorf("files = %v, want %v", files, want)
	}
}

func TestSelectFiles_MmprojFallsBackWhenNoF16(t *testing.T) {
	// mradermacher and similar quantizers publish only quantized mmproj
	// variants. Falling back to the highest-quality available quant lets
	// these models work end-to-end instead of silently disabling media
	// support.
	siblings := []string{
		"Qwen-Q4_K_M.gguf",
		"mmproj-Q8_0.gguf",
	}
	_, mmproj, _, ok := selectFiles(siblings, "", "Qwen-Q4_K_M")
	if !ok {
		t.Fatal("expected match")
	}
	if mmproj != "mmproj-Q8_0.gguf" {
		t.Errorf("mmproj = %q, want mmproj-Q8_0.gguf (F16 absent — best quant fallback)", mmproj)
	}
}

func TestSelectFiles_MmprojEmbeddedNamingMradermacher(t *testing.T) {
	// mradermacher prefixes every artifact with the model id, including
	// the projection: "<id>.mmproj-<quant>.gguf". Earlier code only
	// recognized files starting with "mmproj", so these were
	// misclassified as model files and the projection was silently lost.
	siblings := []string{
		"Qwen2-Audio-7B.Q8_0.gguf",
		"Qwen2-Audio-7B.mmproj-Q8_0.gguf",
		"Qwen2-Audio-7B.mmproj-f16.gguf",
	}
	files, mmproj, _, ok := selectFiles(siblings, "", "Qwen2-Audio-7B.Q8_0")
	if !ok {
		t.Fatal("expected match")
	}
	if !reflect.DeepEqual(files, []string{"Qwen2-Audio-7B.Q8_0.gguf"}) {
		t.Errorf("files = %v, want [Qwen2-Audio-7B.Q8_0.gguf] (mmproj must not leak into model files)", files)
	}
	if mmproj != "Qwen2-Audio-7B.mmproj-f16.gguf" {
		t.Errorf("mmproj = %q, want Qwen2-Audio-7B.mmproj-f16.gguf", mmproj)
	}
}

func TestSelectFiles_MmprojBF16NotMisclassifiedAsF16(t *testing.T) {
	// BF16 is not F16. The F16 regex must not match BF16. When only
	// BF16 is available it is now accepted as a fallback projection
	// (better than no media support), but it must never be reported as
	// the F16 selection.
	siblings := []string{
		"gemma-Q4_K_M.gguf",
		"mmproj-BF16.gguf",
		"mmproj-F16.gguf",
	}
	_, mmproj, _, ok := selectFiles(siblings, "", "gemma-Q4_K_M")
	if !ok {
		t.Fatal("expected match")
	}
	if mmproj != "mmproj-F16.gguf" {
		t.Errorf("mmproj = %q, want mmproj-F16.gguf (must prefer F16 over BF16)", mmproj)
	}
}

func TestSelectFiles_MmprojBF16FallbackAcceptedWhenAlone(t *testing.T) {
	siblings := []string{
		"gemma-Q4_K_M.gguf",
		"mmproj-BF16.gguf",
	}
	_, mmproj, _, ok := selectFiles(siblings, "", "gemma-Q4_K_M")
	if !ok {
		t.Fatal("expected match")
	}
	if mmproj != "mmproj-BF16.gguf" {
		t.Errorf("mmproj = %q, want mmproj-BF16.gguf (only candidate available)", mmproj)
	}
}

func TestSelectFiles_MmprojPrefersF16OverOthers(t *testing.T) {
	siblings := []string{
		"gemma-Q4_K_M.gguf",
		"mmproj-BF16.gguf",
		"mmproj-F16.gguf",
		"mmproj-F32.gguf",
	}
	_, mmproj, _, ok := selectFiles(siblings, "", "gemma-Q4_K_M")
	if !ok {
		t.Fatal("expected match")
	}
	if mmproj != "mmproj-F16.gguf" {
		t.Errorf("mmproj = %q, want mmproj-F16.gguf", mmproj)
	}
}

func TestResolver_HFHit_PersistsAndReturnsURLs(t *testing.T) {
	hf := &fakeHF{
		search: map[string][]string{
			"unsloth|Qwen3.6-35B-A3B": {"unsloth/Qwen3.6-35B-A3B-GGUF"},
		},
		metas: map[string][]string{
			"unsloth/Qwen3.6-35B-A3B-GGUF": {
				"Qwen3.6-35B-A3B-Q4_K_M.gguf",
				"Qwen3.6-35B-A3B-UD-Q4_K_M.gguf",
				"mmproj-F16.gguf",
			},
		},
	}

	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, hf)

	res, err := r.Resolve(context.Background(), "unsloth/Qwen3.6-35B-A3B-UD-Q4_K_M")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if res.CanonicalID != "unsloth/Qwen3.6-35B-A3B-UD-Q4_K_M" {
		t.Errorf("CanonicalID = %q", res.CanonicalID)
	}
	if res.Provider != "unsloth" || res.Family != "Qwen3.6-35B-A3B-GGUF" {
		t.Errorf("provider/family = %q/%q", res.Provider, res.Family)
	}
	if !reflect.DeepEqual(res.Files, []string{"Qwen3.6-35B-A3B-UD-Q4_K_M.gguf"}) {
		t.Errorf("Files = %v", res.Files)
	}
	if res.MMProj != "mmproj-Qwen3.6-35B-A3B-UD-Q4_K_M.gguf" {
		t.Errorf("MMProj = %q", res.MMProj)
	}
	if res.MMProjOrig != "mmproj-F16.gguf" {
		t.Errorf("MMProjOrig = %q", res.MMProjOrig)
	}
	if got, want := res.DownloadURLs[0], "https://huggingface.co/unsloth/Qwen3.6-35B-A3B-GGUF/resolve/main/Qwen3.6-35B-A3B-UD-Q4_K_M.gguf"; got != want {
		t.Errorf("DownloadURLs[0] = %q, want %q", got, want)
	}
	if !strings.Contains(res.DownloadProj, "mmproj-F16.gguf") {
		t.Errorf("DownloadProj = %q", res.DownloadProj)
	}

	// Verify the file was persisted.
	persisted := loadResolved(t, rfile)
	entry, ok := persisted.Models["unsloth/Qwen3.6-35B-A3B-UD-Q4_K_M"]
	if !ok {
		t.Fatal("entry not persisted")
	}
	if entry.Provider != "unsloth" || entry.Family != "Qwen3.6-35B-A3B-GGUF" {
		t.Errorf("persisted entry wrong: %+v", entry)
	}
}

func TestResolver_OfflineDoesNotCallHFClient(t *testing.T) {
	hf := &fakeHF{
		search: map[string][]string{
			"unsloth|Qwen3.6-35B-A3B": {"unsloth/Qwen3.6-35B-A3B-GGUF"},
		},
	}
	rfile := filepath.Join(t.TempDir(), "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")
	r := newResolver(nil, rfile, hf, func() bool { return false })

	_, err := r.Resolve(context.Background(), "unsloth/Qwen3.6-35B-A3B-UD-Q4_K_M")
	if err == nil || !strings.Contains(err.Error(), "no network available") {
		t.Fatalf("Resolve() error = %v, want no network available", err)
	}
	if len(hf.calls) != 0 {
		t.Errorf("HF calls = %v, want none", hf.calls)
	}
}

func TestResolver_RejectsBareModelID(t *testing.T) {
	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, &fakeHF{})

	if _, err := r.Resolve(context.Background(), "Qwen3"); !errors.Is(err, ErrInvalidModelID) {
		t.Errorf("Resolve() error = %v, want ErrInvalidModelID", err)
	}
}

func TestResolver_ExplicitProvider(t *testing.T) {
	hf := &fakeHF{
		search: map[string][]string{
			"bartowski|Foo": {"bartowski/Foo-GGUF"},
		},
		metas: map[string][]string{
			"bartowski/Foo-GGUF": {"Foo-Q4_K_M.gguf"},
		},
	}
	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, hf)

	res, err := r.Resolve(context.Background(), "bartowski/Foo")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.CanonicalID != "bartowski/Foo" {
		t.Errorf("CanonicalID = %q", res.CanonicalID)
	}

	// Confirm we never asked unsloth or ggml-org.
	for _, c := range hf.calls {
		if strings.HasPrefix(c, "search:unsloth") || strings.HasPrefix(c, "search:ggml-org") {
			t.Errorf("explicit provider did not skip others: %v", hf.calls)
		}
	}
}

func TestResolver_CacheHitNoHFCall(t *testing.T) {
	hf := &fakeHF{}
	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")

	cached := Catalog{
		Version: catalogVersion,
		Models: map[string]CatalogEntry{
			"unsloth/Qwen3-Q4_K_M": {
				Provider:     "unsloth",
				Family:       "Qwen3-GGUF",
				Revision:     "main",
				Files:        []string{"Qwen3-Q4_K_M.gguf"},
				MMProj:       "mmproj-Qwen3-Q4_K_M.gguf",
				MMProjOrig:   "mmproj-F16.gguf",
				DraftChecked: true,
			},
		},
	}
	data, _ := yaml.Marshal(cached)
	mustWriteFile(t, rfile, string(data))

	r := newTestResolver(nil, rfile, hf)

	res, err := r.Resolve(context.Background(), "unsloth/Qwen3-Q4_K_M")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !res.FromCache {
		t.Error("expected FromCache=true")
	}
	if len(hf.calls) > 0 {
		t.Errorf("expected zero HF calls, got %v", hf.calls)
	}
	if !reflect.DeepEqual(res.Files, []string{"Qwen3-Q4_K_M.gguf"}) {
		t.Errorf("Files = %v", res.Files)
	}
}

func TestResolver_NotFoundAtProvider(t *testing.T) {
	hf := &fakeHF{}
	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, hf)

	_, err := r.Resolve(context.Background(), "unsloth/DoesNotExist")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want a 'not found' message", err)
	}
}

func TestResolver_HFNotFoundIsNotFatal(t *testing.T) {
	// Ensure the resolver treats hf.ErrNotFound from one provider as a
	// "skip" rather than a hard error.
	hf := &fakeHF{
		search: map[string][]string{
			"ggml-org|Qwen3": {"ggml-org/Qwen3-GGUF"},
		},
		metas: map[string][]string{
			"ggml-org/Qwen3-GGUF": {"Qwen3-Q4_K_M.gguf"},
		},
	}
	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, hf)

	res, err := r.Resolve(context.Background(), "ggml-org/Qwen3")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.Provider != "ggml-org" {
		t.Errorf("Provider = %q", res.Provider)
	}
}

func TestErrNotFoundDetection(t *testing.T) {
	if !isNotFound(hf.ErrNotFound) {
		t.Error("isNotFound did not detect hf.ErrNotFound")
	}
	wrapped := errors.New("oh: " + hf.ErrNotFound.Error())
	if !isNotFound(wrapped) {
		t.Error("isNotFound did not detect wrapped err")
	}
	if isNotFound(errors.New("other")) {
		t.Error("isNotFound matched unrelated error")
	}
}

func TestNeedsParse(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		// Bare ids and canonical ids stay on the resolver path.
		{"Qwen3-0.6B-Q8_0", false},
		{"unsloth/Qwen3-0.6B-Q8_0", false},
		{"unsloth/Qwen3-0.6B-Q8_0.gguf", false},
		{"", false},

		// owner/repo/file shorthand has 2 slashes.
		{"unsloth/Qwen3-0.6B-GGUF/Qwen3-0.6B-Q8_0.gguf", true},

		// Schemes and HF host prefixes always parse.
		{"https://huggingface.co/owner/repo", true},
		{"http://huggingface.co/owner/repo/tree/main", true},
		{"hf.co/owner/repo", true},
		{"HF.CO/owner/repo", true},
		{"HUGGINGFACE.CO/owner/repo", true},
		{"huggingface.co/owner/repo/resolve/main/file.gguf", true},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			if got := needsParse(tc.input); got != tc.want {
				t.Errorf("needsParse(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestModelsResolveSource_AcceptedInputForms(t *testing.T) {
	// Pre-seed the catalog so the resolver hits the cache and no HF
	// network call is needed. Each input form below should normalise to
	// the same cached canonical id and return the same Resolution.
	dir := t.TempDir()
	catalogDir := filepath.Join(dir, "catalog")
	if err := os.MkdirAll(catalogDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rfile := filepath.Join(catalogDir, "catalog.yaml")

	cached := Catalog{
		Version: catalogVersion,
		Models: map[string]CatalogEntry{
			"unsloth/Qwen3-0.6B-Q8_0": {
				Provider:     "unsloth",
				Family:       "Qwen3-0.6B-GGUF",
				Revision:     "main",
				Files:        []string{"Qwen3-0.6B-Q8_0.gguf"},
				DraftChecked: true,
			},
		},
	}
	data, _ := yaml.Marshal(cached)
	mustWriteFile(t, rfile, string(data))

	m, err := NewWithPaths(dir)
	if err != nil {
		t.Fatalf("NewWithPaths: %v", err)
	}

	tests := []struct {
		name  string
		input string
	}{
		{"canonical-id", "unsloth/Qwen3-0.6B-Q8_0"},
		{"canonical-id-with-gguf", "unsloth/Qwen3-0.6B-Q8_0.gguf"},
		{"owner-repo-file", "unsloth/Qwen3-0.6B-GGUF/Qwen3-0.6B-Q8_0.gguf"},
		{"hf-co-shorthand", "hf.co/unsloth/Qwen3-0.6B-GGUF/Qwen3-0.6B-Q8_0.gguf"},
		{"resolve-url", "https://huggingface.co/unsloth/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf"},
		{"blob-url", "https://huggingface.co/unsloth/Qwen3-0.6B-GGUF/blob/main/Qwen3-0.6B-Q8_0.gguf"},
		{"trailing-whitespace", "  unsloth/Qwen3-0.6B-Q8_0  "},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := m.ResolveSource(context.Background(), tc.input)
			if err != nil {
				t.Fatalf("ResolveSource(%q): %v", tc.input, err)
			}
			if res.CanonicalID != "unsloth/Qwen3-0.6B-Q8_0" {
				t.Errorf("CanonicalID = %q, want unsloth/Qwen3-0.6B-Q8_0", res.CanonicalID)
			}
			if !res.FromCache {
				t.Error("expected FromCache=true (input should normalise to cached canonical id)")
			}
			if len(res.RepoFiles) != 0 {
				t.Errorf("RepoFiles = %v, want empty for resolved input", res.RepoFiles)
			}
		})
	}
}

func TestModelsResolveSource_EmptyInput(t *testing.T) {
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths: %v", err)
	}

	for _, in := range []string{"", "   ", "\t\n"} {
		_, err := m.ResolveSource(context.Background(), in)
		if err == nil {
			t.Errorf("ResolveSource(%q): expected error, got nil", in)
			continue
		}
		if !strings.Contains(err.Error(), "empty source") {
			t.Errorf("ResolveSource(%q): err = %v, want 'empty source'", in, err)
		}
	}
}

func TestModelsResolveSource_InvalidShorthand(t *testing.T) {
	// A shorthand that doesn't decompose into owner/repo (e.g. "owner//file")
	// must surface a clean parse error rather than reaching the resolver.
	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths: %v", err)
	}

	_, err = m.ResolveSource(context.Background(), "https://huggingface.co/")
	if err == nil {
		t.Fatal("expected error for empty owner/repo URL")
	}
	if !strings.Contains(err.Error(), "parse") {
		t.Errorf("err = %v, want 'parse' substring", err)
	}
}

// TestModelsResolveSource_RepoOnlyReturnsRepoFiles exercises the input
// forms that identify a repository without pinning a file (tree URL,
// bare repo URL). Both must skip the resolver entirely and return a
// Resolution carrying RepoFiles for the BUI picker. listRepoGGUFsFn is
// swapped to a hermetic stub so the test does not hit huggingface.co.
func TestModelsResolveSource_RepoOnlyReturnsRepoFiles(t *testing.T) {
	want := []hf.RepoFile{
		{Filename: "Qwen3-0.6B-Q4_K_M.gguf", Size: 100},
		{Filename: "Qwen3-0.6B-Q8_0.gguf", Size: 200},
	}

	var gotOwner, gotRepo string
	var calls int

	prev := listRepoGGUFsFn
	listRepoGGUFsFn = func(_ context.Context, owner, repo string) ([]hf.RepoFile, error) {
		calls++
		gotOwner, gotRepo = owner, repo
		return want, nil
	}
	t.Cleanup(func() { listRepoGGUFsFn = prev })

	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths: %v", err)
	}

	tests := []struct {
		name  string
		input string
	}{
		{"tree-url", "https://huggingface.co/unsloth/Qwen3-0.6B-GGUF/tree/main"},
		{"repo-url", "https://huggingface.co/unsloth/Qwen3-0.6B-GGUF"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls = 0

			res, err := m.ResolveSource(context.Background(), tc.input)
			if err != nil {
				t.Fatalf("ResolveSource(%q): %v", tc.input, err)
			}

			if calls != 1 {
				t.Errorf("listRepoGGUFsFn calls = %d, want 1", calls)
			}
			if gotOwner != "unsloth" || gotRepo != "Qwen3-0.6B-GGUF" {
				t.Errorf("listRepoGGUFsFn args = (%q, %q), want (unsloth, Qwen3-0.6B-GGUF)", gotOwner, gotRepo)
			}
			if res.Provider != "unsloth" || res.Family != "Qwen3-0.6B-GGUF" {
				t.Errorf("Resolution provider/family = %q/%q, want unsloth/Qwen3-0.6B-GGUF", res.Provider, res.Family)
			}
			if !reflect.DeepEqual(res.RepoFiles, want) {
				t.Errorf("RepoFiles = %v, want %v", res.RepoFiles, want)
			}
			if res.CanonicalID != "" || len(res.DownloadURLs) != 0 {
				t.Errorf("repo-only input must not produce a resolved download: canonical=%q urls=%v", res.CanonicalID, res.DownloadURLs)
			}
		})
	}
}

func TestSplitProviderRepoTag(t *testing.T) {
	tests := []struct {
		name                        string
		in                          string
		wantOK                      bool
		wantProv, wantRepo, wantTag string
	}{
		{
			name:     "valid",
			in:       "unsloth/Qwen3.6-35B-A3B-GGUF:UD-Q4_K_XL",
			wantOK:   true,
			wantProv: "unsloth", wantRepo: "Qwen3.6-35B-A3B-GGUF", wantTag: "UD-Q4_K_XL",
		},
		{
			name:     "valid-simple-quant",
			in:       "ggml-org/embeddinggemma-300m-qat:Q8_0",
			wantOK:   true,
			wantProv: "ggml-org", wantRepo: "embeddinggemma-300m-qat", wantTag: "Q8_0",
		},
		{
			name:   "no-colon",
			in:     "unsloth/Qwen3-0.6B-Q8_0",
			wantOK: false,
		},
		{
			name:   "no-slash",
			in:     "Qwen3-GGUF:Q4_K_M",
			wantOK: false,
		},
		{
			name:   "two-slashes",
			in:     "unsloth/Qwen3-0.6B-GGUF/Qwen3-0.6B-Q8_0.gguf",
			wantOK: false,
		},
		{
			name:   "two-slashes-with-tag",
			in:     "unsloth/Qwen3-0.6B-GGUF/sub:Q8_0",
			wantOK: false,
		},
		{
			name:   "empty-tag",
			in:     "unsloth/Qwen3-GGUF:",
			wantOK: false,
		},
		{
			name:   "empty-repo",
			in:     "unsloth/:Q8_0",
			wantOK: false,
		},
		{
			name:   "empty-provider",
			in:     "/repo:Q8_0",
			wantOK: false,
		},
		{
			name:   "double-colon",
			in:     "unsloth/repo:Q8:0",
			wantOK: false,
		},
		{
			name:   "empty",
			in:     "",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider, repo, tag, ok := splitProviderRepoTag(tt.in)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if provider != tt.wantProv || repo != tt.wantRepo || tag != tt.wantTag {
				t.Errorf("got (%q, %q, %q), want (%q, %q, %q)",
					provider, repo, tag, tt.wantProv, tt.wantRepo, tt.wantTag)
			}
		})
	}
}

func TestFileMatchesTag(t *testing.T) {
	tests := []struct {
		file, tag string
		want      bool
	}{
		{"Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf", "UD-Q4_K_XL", true},
		{"Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf", "Q4_K_XL", true},    // suffix still matches
		{"Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf", "Q4_K_M", false},    // distinct quants
		{"Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf", "ud-q4_k_xl", true}, // case-insensitive
		{"Qwen2-Audio-7B.Q8_0.gguf", "Q8_0", true},              // dot separator
		{"Qwen3-Q4_K_M-00001-of-00002.gguf", "Q4_K_M", true},    // split suffix stripped
		{"Qwen3-Q8_0.gguf", "", false},
		{"Qwen3-Q8_0.gguf", "9_0", false}, // partial without separator must not match
	}

	for _, tt := range tests {
		got := fileMatchesTag(tt.file, tt.tag)
		if got != tt.want {
			t.Errorf("fileMatchesTag(%q, %q) = %v, want %v", tt.file, tt.tag, got, tt.want)
		}
	}
}

func TestSelectFilesByTag(t *testing.T) {
	t.Run("exact-match", func(t *testing.T) {
		siblings := []string{
			"README.md",
			"Qwen3.6-35B-A3B-Q4_K_M.gguf",
			"Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf",
			"mmproj-F16.gguf",
		}
		files, mmproj, _, ok := selectFilesByTag(siblings, "", "UD-Q4_K_XL")
		if !ok {
			t.Fatal("expected match")
		}
		if !reflect.DeepEqual(files, []string{"Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf"}) {
			t.Errorf("files = %v", files)
		}
		if mmproj != "mmproj-F16.gguf" {
			t.Errorf("mmproj = %q", mmproj)
		}
	})

	t.Run("prefers-ud-when-multiple", func(t *testing.T) {
		siblings := []string{
			"Qwen3-Q4_K_XL.gguf",
			"Qwen3-UD-Q4_K_XL.gguf",
		}
		files, _, _, ok := selectFilesByTag(siblings, "", "Q4_K_XL")
		if !ok {
			t.Fatal("expected match")
		}
		if !reflect.DeepEqual(files, []string{"Qwen3-UD-Q4_K_XL.gguf"}) {
			t.Errorf("files = %v, want [Qwen3-UD-Q4_K_XL.gguf]", files)
		}
	})

	t.Run("no-match", func(t *testing.T) {
		siblings := []string{
			"Qwen3-Q5_K_M.gguf",
			"Qwen3-Q8_0.gguf",
		}
		if _, _, _, ok := selectFilesByTag(siblings, "", "Q4_K_XL"); ok {
			t.Fatal("expected no match")
		}
	})

	t.Run("split-files", func(t *testing.T) {
		siblings := []string{
			"Llama-3.3-70B-Q8_0/Llama-3.3-70B-Q8_0-00001-of-00002.gguf",
			"Llama-3.3-70B-Q8_0/Llama-3.3-70B-Q8_0-00002-of-00002.gguf",
		}
		files, _, _, ok := selectFilesByTag(siblings, "", "Q8_0")
		if !ok {
			t.Fatal("expected match")
		}
		want := []string{
			"Llama-3.3-70B-Q8_0/Llama-3.3-70B-Q8_0-00001-of-00002.gguf",
			"Llama-3.3-70B-Q8_0/Llama-3.3-70B-Q8_0-00002-of-00002.gguf",
		}
		if !reflect.DeepEqual(files, want) {
			t.Errorf("files = %v, want %v", files, want)
		}
	})

	t.Run("dot-separator-mradermacher", func(t *testing.T) {
		siblings := []string{
			"Qwen2-Audio-7B.Q8_0.gguf",
			"Qwen2-Audio-7B.mmproj-f16.gguf",
		}
		files, mmproj, _, ok := selectFilesByTag(siblings, "", "Q8_0")
		if !ok {
			t.Fatal("expected match")
		}
		if !reflect.DeepEqual(files, []string{"Qwen2-Audio-7B.Q8_0.gguf"}) {
			t.Errorf("files = %v", files)
		}
		if mmproj != "Qwen2-Audio-7B.mmproj-f16.gguf" {
			t.Errorf("mmproj = %q", mmproj)
		}
	})

	t.Run("empty-tag", func(t *testing.T) {
		siblings := []string{"Qwen3-Q8_0.gguf"}
		if _, _, _, ok := selectFilesByTag(siblings, "", ""); ok {
			t.Fatal("expected no match for empty tag")
		}
	})
}

func TestResolver_TagForm_HFLookup(t *testing.T) {
	// Tag form should hit ModelMeta directly (no SearchModels), pick the
	// matching sibling, build correct download URLs, and persist the
	// resulting catalog entry under the canonical id derived from the
	// chosen file's basename.
	hfc := &fakeHF{
		metas: map[string][]string{
			"unsloth/Qwen3.6-35B-A3B-GGUF": {
				"Qwen3.6-35B-A3B-Q4_K_M.gguf",
				"Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf",
				"mmproj-F16.gguf",
			},
		},
	}

	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, hfc)

	res, err := r.Resolve(context.Background(), "unsloth/Qwen3.6-35B-A3B-GGUF:UD-Q4_K_XL")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	wantCanonical := "unsloth/Qwen3.6-35B-A3B-UD-Q4_K_XL"
	if res.CanonicalID != wantCanonical {
		t.Errorf("CanonicalID = %q, want %q", res.CanonicalID, wantCanonical)
	}
	if res.Provider != "unsloth" || res.Family != "Qwen3.6-35B-A3B-GGUF" {
		t.Errorf("Provider/Family = %q/%q", res.Provider, res.Family)
	}

	wantURL := "https://huggingface.co/unsloth/Qwen3.6-35B-A3B-GGUF/resolve/main/Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf"
	if !reflect.DeepEqual(res.DownloadURLs, []string{wantURL}) {
		t.Errorf("DownloadURLs = %v\nwant [%s]", res.DownloadURLs, wantURL)
	}

	wantProj := "https://huggingface.co/unsloth/Qwen3.6-35B-A3B-GGUF/resolve/main/mmproj-F16.gguf"
	if res.DownloadProj != wantProj {
		t.Errorf("DownloadProj = %q\nwant %q", res.DownloadProj, wantProj)
	}

	// Ensure we did NOT call SearchModels — only ModelMeta.
	for _, c := range hfc.calls {
		if strings.HasPrefix(c, "search:") {
			t.Errorf("unexpected SearchModels call: %s", c)
		}
	}

	// And the entry was persisted under the canonical id.
	saved := loadResolved(t, rfile)
	if _, ok := saved.Models[wantCanonical]; !ok {
		t.Errorf("catalog missing %q; have %v", wantCanonical, mapKeys(saved.Models))
	}
}

func TestResolver_PinnedFileIgnoresSameTagCacheEntries(t *testing.T) {
	hfc := &fakeHF{
		metas: map[string][]string{
			"unsloth/gemma-4-26B-A4B-it-GGUF": {
				"gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf",
				"mmproj-F16.gguf",
				"mtp-gemma-4-26B-A4B-it.gguf",
			},
		},
	}

	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	cached := Catalog{
		Version: catalogVersion,
		Models: map[string]CatalogEntry{
			"unsloth/gemma-4-26B-A4B-it-UD-Q8_K_XL": {
				Provider:     "unsloth",
				Family:       "gemma-4-26B-A4B-it-GGUF",
				Revision:     "main",
				Files:        []string{"gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf"},
				DraftChecked: true,
			},
			"unsloth/other-model-UD-Q8_K_XL": {
				Provider:     "unsloth",
				Family:       "gemma-4-26B-A4B-it-GGUF",
				Revision:     "main",
				Files:        []string{"other-model-UD-Q8_K_XL.gguf"},
				DraftChecked: true,
			},
			"unsloth/mtp-gemma-4-26B-A4B-it-UD-Q8_K_XL": {
				Provider:     "unsloth",
				Family:       "gemma-4-26B-A4B-it-GGUF",
				Revision:     "main",
				Files:        []string{"mtp-gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf"},
				DraftChecked: true,
			},
		},
	}
	data, _ := yaml.Marshal(cached)
	mustWriteFile(t, rfile, string(data))

	r := newTestResolver(nil, rfile, hfc)
	res, err := r.resolvePinned(context.Background(), "unsloth", "gemma-4-26B-A4B-it-GGUF", "gemma-4-26B-A4B-it-UD-Q8_K_XL", true)
	if err != nil {
		t.Fatalf("resolvePinned: %v", err)
	}

	wantModel := "https://huggingface.co/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf"
	if !reflect.DeepEqual(res.DownloadURLs, []string{wantModel}) {
		t.Errorf("DownloadURLs = %v, want [%s]", res.DownloadURLs, wantModel)
	}
	wantProj := "https://huggingface.co/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/mmproj-F16.gguf"
	if res.DownloadProj != wantProj {
		t.Errorf("DownloadProj = %q, want %q", res.DownloadProj, wantProj)
	}
	wantMTP := "https://huggingface.co/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/mtp-gemma-4-26B-A4B-it.gguf"
	if res.DownloadDraft != wantMTP {
		t.Errorf("DownloadDraft = %q, want %q", res.DownloadDraft, wantMTP)
	}
	if res.FromCache {
		t.Error("expected exact pinned lookup to bypass conflicting cache entries")
	}
	if !reflect.DeepEqual(hfc.calls, []string{"meta:unsloth/gemma-4-26B-A4B-it-GGUF"}) {
		t.Errorf("HF calls = %v, want one exact repo metadata lookup", hfc.calls)
	}
}

func TestResolver_PinnedFileDedicatedMTPRepo(t *testing.T) {
	hfc := &fakeHF{
		metas: map[string][]string{
			"unsloth/Qwen3.6-35B-A3B-MTP-GGUF": {
				"Qwen3.6-35B-A3B-UD-Q8_K_XL.gguf",
			},
		},
	}

	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, hfc)
	res, err := r.resolvePinned(context.Background(), "unsloth", "Qwen3.6-35B-A3B-MTP-GGUF", "Qwen3.6-35B-A3B-UD-Q8_K_XL", true)
	if err != nil {
		t.Fatalf("resolvePinned: %v", err)
	}

	if res.CanonicalID != "unsloth/mtp-Qwen3.6-35B-A3B-UD-Q8_K_XL" {
		t.Errorf("CanonicalID = %q, want the renamed MTP model id", res.CanonicalID)
	}
	wantURL := "https://huggingface.co/unsloth/Qwen3.6-35B-A3B-MTP-GGUF/resolve/main/Qwen3.6-35B-A3B-UD-Q8_K_XL.gguf"
	if !reflect.DeepEqual(res.DownloadURLs, []string{wantURL}) {
		t.Errorf("DownloadURLs = %v, want [%s]", res.DownloadURLs, wantURL)
	}
	if !reflect.DeepEqual(hfc.calls, []string{"meta:unsloth/Qwen3.6-35B-A3B-MTP-GGUF"}) {
		t.Errorf("HF calls = %v, want one exact repo metadata lookup", hfc.calls)
	}

	persisted, err := r.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	entry, ok := persisted.Models[res.CanonicalID]
	if !ok {
		t.Fatalf("persisted catalog missing %q", res.CanonicalID)
	}
	if entry.Family != "Qwen3.6-35B-A3B-MTP-GGUF" {
		t.Errorf("persisted Family = %q, want Qwen3.6-35B-A3B-MTP-GGUF", entry.Family)
	}
	if !reflect.DeepEqual(entry.Files, []string{"Qwen3.6-35B-A3B-UD-Q8_K_XL.gguf"}) {
		t.Errorf("persisted Files = %v, want the upstream GGUF filename", entry.Files)
	}
}

func TestResolver_TagForm_PinsExplicitRepo(t *testing.T) {
	// Regression: when two repos under the same provider publish the
	// same quant basename (e.g. ".../Qwen3.6-35B-A3B-GGUF" and the
	// sibling ".../Qwen3.6-35B-A3B-MTP-GGUF" both ship
	// "Qwen3.6-35B-A3B-UD-Q8_K_XL.gguf"), an "owner/repo/file" input
	// from the BUI Pull screen must land in the repo the user named. The
	// tag form hits ModelMeta on the explicit repo and never reaches
	// SearchModels (which could pick the wrong sibling).
	hfc := &fakeHF{
		metas: map[string][]string{
			"unsloth/Qwen3.6-35B-A3B-GGUF": {
				"Qwen3.6-35B-A3B-UD-Q8_K_XL.gguf",
			},
			"unsloth/Qwen3.6-35B-A3B-MTP-GGUF": {
				"Qwen3.6-35B-A3B-UD-Q8_K_XL.gguf",
				"mmproj-F16.gguf",
			},
		},
		// If the resolver ever falls back to SearchModels, the MTP
		// repo would be returned first and the test would fail.
		search: map[string][]string{
			"unsloth|Qwen3.6-35B-A3B": {
				"unsloth/Qwen3.6-35B-A3B-MTP-GGUF",
				"unsloth/Qwen3.6-35B-A3B-GGUF",
			},
		},
	}

	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, hfc)

	res, err := r.Resolve(context.Background(), "unsloth/Qwen3.6-35B-A3B-GGUF:UD-Q8_K_XL")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if res.Family != "Qwen3.6-35B-A3B-GGUF" {
		t.Errorf("Family = %q, want Qwen3.6-35B-A3B-GGUF (NOT the MTP sibling)", res.Family)
	}

	wantURL := "https://huggingface.co/unsloth/Qwen3.6-35B-A3B-GGUF/resolve/main/Qwen3.6-35B-A3B-UD-Q8_K_XL.gguf"
	if !reflect.DeepEqual(res.DownloadURLs, []string{wantURL}) {
		t.Errorf("DownloadURLs = %v\nwant [%s]", res.DownloadURLs, wantURL)
	}

	// Must have hit ModelMeta on the explicit repo only — never
	// SearchModels, never the MTP repo.
	for _, c := range hfc.calls {
		if strings.HasPrefix(c, "search:") {
			t.Errorf("unexpected SearchModels call: %s", c)
		}
		if strings.Contains(c, "MTP") {
			t.Errorf("unexpected call against MTP sibling: %s", c)
		}
	}
}

func TestResolver_TagForm_CacheHit(t *testing.T) {
	// A pre-seeded entry whose family+tag match the request should serve
	// from cache without any HF call.
	hfc := &fakeHF{}
	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")

	cached := Catalog{
		Version: catalogVersion,
		Models: map[string]CatalogEntry{
			"unsloth/Qwen3.6-35B-A3B-UD-Q4_K_XL": {
				Provider:     "unsloth",
				Family:       "Qwen3.6-35B-A3B-GGUF",
				Revision:     "main",
				Files:        []string{"Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf"},
				MMProj:       "mmproj-Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf",
				MMProjOrig:   "mmproj-F16.gguf",
				DraftChecked: true,
			},
		},
	}
	data, _ := yaml.Marshal(cached)
	mustWriteFile(t, rfile, string(data))

	r := newTestResolver(nil, rfile, hfc)

	res, err := r.Resolve(context.Background(), "unsloth/Qwen3.6-35B-A3B-GGUF:UD-Q4_K_XL")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !res.FromCache {
		t.Error("expected FromCache=true")
	}
	if len(hfc.calls) > 0 {
		t.Errorf("expected zero HF calls, got %v", hfc.calls)
	}

	wantURL := "https://huggingface.co/unsloth/Qwen3.6-35B-A3B-GGUF/resolve/main/Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf"
	if !reflect.DeepEqual(res.DownloadURLs, []string{wantURL}) {
		t.Errorf("DownloadURLs = %v", res.DownloadURLs)
	}
}

func TestResolver_TagForm_TagNotFound(t *testing.T) {
	hfc := &fakeHF{
		metas: map[string][]string{
			"unsloth/Qwen3-GGUF": {
				"Qwen3-Q4_K_M.gguf",
				"Qwen3-Q8_0.gguf",
			},
		},
	}
	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, hfc)

	_, err := r.Resolve(context.Background(), "unsloth/Qwen3-GGUF:UD-Q4_K_XL")
	if err == nil {
		t.Fatal("expected error for missing tag")
	}
	if !strings.Contains(err.Error(), "tag") {
		t.Errorf("err = %v, want a 'tag' message", err)
	}
}

func TestResolver_TagForm_RepoNotFound(t *testing.T) {
	hfc := &fakeHF{
		missing: map[string]bool{
			"unsloth/Bogus-GGUF": true,
		},
	}
	dir := t.TempDir()
	rfile := filepath.Join(dir, "catalog.yaml")
	mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

	r := newTestResolver(nil, rfile, hfc)

	_, err := r.Resolve(context.Background(), "unsloth/Bogus-GGUF:Q8_0")
	if err == nil {
		t.Fatal("expected error for missing repo")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want 'not found'", err)
	}
}

func TestResolver_AllInputForms_ProduceSameDownloadURL(t *testing.T) {
	// Every accepted input shape that points at a specific file must
	// produce the same set of download URLs as the canonical id form.
	const wantURL = "https://huggingface.co/unsloth/Qwen3.6-35B-A3B-GGUF/resolve/main/Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf"

	cached := Catalog{
		Version: catalogVersion,
		Models: map[string]CatalogEntry{
			"unsloth/Qwen3.6-35B-A3B-UD-Q4_K_XL": {
				Provider:     "unsloth",
				Family:       "Qwen3.6-35B-A3B-GGUF",
				Revision:     "main",
				Files:        []string{"Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf"},
				DraftChecked: true,
			},
		},
	}
	data, _ := yaml.Marshal(cached)

	tests := []struct {
		name  string
		input string
	}{
		{"canonical-id", "unsloth/Qwen3.6-35B-A3B-UD-Q4_K_XL"},
		{"canonical-id-with-gguf", "unsloth/Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf"},
		{"tag-form", "unsloth/Qwen3.6-35B-A3B-GGUF:UD-Q4_K_XL"},
		{"tag-form-with-gguf", "unsloth/Qwen3.6-35B-A3B-GGUF:UD-Q4_K_XL.gguf"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			rfile := filepath.Join(dir, "catalog.yaml")
			mustWriteFile(t, rfile, string(data))

			r := newTestResolver(nil, rfile, &fakeHF{})

			res, err := r.Resolve(context.Background(), tc.input)
			if err != nil {
				t.Fatalf("Resolve(%q): %v", tc.input, err)
			}
			if !reflect.DeepEqual(res.DownloadURLs, []string{wantURL}) {
				t.Errorf("DownloadURLs = %v\nwant [%s]", res.DownloadURLs, wantURL)
			}
		})
	}
}

func TestResolverConcurrentUpdatesPreserveEntries(t *testing.T) {
	const count = 16

	filePath := filepath.Join(t.TempDir(), "catalog.yaml")
	errCh := make(chan error, count)

	var wg sync.WaitGroup
	for i := range count {
		wg.Go(func() {

			resolver := NewResolver(nil, filePath)
			id := fmt.Sprintf("owner/model-%02d", i)
			errCh <- resolver.saveEntry(id, CatalogEntry{
				Provider: "owner",
				Family:   fmt.Sprintf("repo-%02d", i),
				Files:    []string{fmt.Sprintf("model-%02d.gguf", i)},
			})
		})
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("saveEntry: %v", err)
		}
	}

	catalog, err := NewResolver(nil, filePath).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(catalog.Models) != count {
		t.Fatalf("catalog entries: got %d, want %d", len(catalog.Models), count)
	}
}

// =============================================================================

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mapKeys(m map[string]CatalogEntry) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func loadResolved(t *testing.T, path string) Catalog {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var rm Catalog
	if err := yaml.Unmarshal(b, &rm); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return rm
}

// =============================================================================
// MTP companion selection

func TestResolveMTPCompanionWithEmbeddedHead(t *testing.T) {
	t.Setenv("KRONK_SKIP_NETWORK_CHECK", "true")
	for _, tt := range []struct {
		name      string
		nextN     uint32
		tensor    string
		laterHead bool
		override  bool
		invalid   bool
		wantDraft bool
	}{
		{name: "Qwen4 embedded", nextN: 1, tensor: "blk.40.nextn.eh_proj.weight"},
		{name: "embedded in later shard", nextN: 1, tensor: "blk.40.nextn.eh_proj.weight", laterHead: true},
		{name: "Flash Next without embedded head", wantDraft: true},
		{name: "stripped head metadata", nextN: 1, tensor: "blk.39.nextn.eh_proj.weight", wantDraft: true},
		{name: "catalog override", nextN: 1, tensor: "blk.40.nextn.eh_proj.weight", override: true, wantDraft: true},
		{name: "unreadable header retains companion", invalid: true, wantDraft: true},
	} {
		for _, form := range []string{"canonical", "tag", "pinned"} {
			t.Run(tt.name+"/"+form, func(t *testing.T) {
				const modelID = "Qwen4-35B-A3B-UD-Q2_K_XL"
				const canonical = "test/" + modelID
				files := []string{modelID + "-00001-of-00002.gguf", modelID + "-00002-of-00002.gguf"}
				const companion = "MTP/mtp-Qwen4-35B-A3B-Q8_0.gguf"
				first := mtpTestHeader(t, tt.nextN)
				second := mtpTestHeader(t, 0)
				if tt.tensor != "" {
					if tt.laterHead {
						second = mtpTestHeader(t, 0, tt.tensor)
					} else {
						first = mtpTestHeader(t, tt.nextN, tt.tensor)
					}
				}
				if tt.invalid {
					first = []byte("invalid GGUF")
				}
				contents := map[string][]byte{
					"/test/repo/resolve/main/" + files[0]: first,
					"/test/repo/resolve/main/" + files[1]: second,
				}
				if tt.wantDraft {
					contents["/test/repo/resolve/main/"+companion] = []byte("companion weights")
				}
				srv := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					body, ok := contents[req.URL.Path]
					if !ok || req.Header.Get("Range") == "" {
						t.Errorf("unexpected header request: %s range %q", req.URL, req.Header.Get("Range"))
						w.WriteHeader(http.StatusNotFound)
						return
					}
					if _, err := w.Write(body); err != nil {
						t.Errorf("write header: %v", err)
					}
				}))
				previous := http.DefaultTransport
				http.DefaultTransport = srv.Client().Transport
				t.Cleanup(func() { http.DefaultTransport = previous })
				withFakeGetter(t, &fakeGetter{contents: contents})
				m := newTestModels(t)
				r := newTestResolver(m, filepath.Join(m.BasePath(), "catalog", "catalog.yaml"), &fakeHF{
					search: map[string][]string{"test|Qwen4-35B-A3B": {"test/repo"}},
					metas:  map[string][]string{"test/repo": append(files, companion)},
				})
				if tt.override {
					entry := CatalogEntry{Provider: "test", Family: "repo", Revision: "main", Files: files,
						Draft: mtpDraft("mtp-"+modelID+".gguf", companion), DraftChecked: true}
					if err := r.Save(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{canonical: entry}}); err != nil {
						t.Fatal(err)
					}
				}
				var res Resolution
				var err error
				switch form {
				case "canonical":
					res, err = r.Resolve(t.Context(), canonical)
				case "tag":
					res, err = r.Resolve(t.Context(), "test/repo:UD-Q2_K_XL")
				case "pinned":
					res, err = r.resolvePinned(t.Context(), "test", "repo", modelID, true)
				}
				if err != nil {
					t.Fatal(err)
				}
				if (res.Draft.File != "") != tt.wantDraft || (res.DownloadDraft != "") != tt.wantDraft {
					t.Fatalf("resolved draft = %+v, URL %q, want draft %t", res.Draft, res.DownloadDraft, tt.wantDraft)
				}
				mp, err := m.Download(t.Context(), testLog, canonical)
				if err != nil {
					t.Fatal(err)
				}
				if (mp.MTPFile != "") != tt.wantDraft {
					t.Errorf("installed MTP file = %q, want companion %t", mp.MTPFile, tt.wantDraft)
				}
				cat := loadResolved(t, r.FilePath())
				entry := cat.Models[canonical]
				if (entry.Draft.File != "") != tt.wantDraft || !entry.DraftChecked {
					t.Errorf("persisted draft = %+v, checked %t, want companion %t", entry.Draft, entry.DraftChecked, tt.wantDraft)
				}
			})
		}
	}
}

func mtpTestHeader(t *testing.T, nextN uint32, tensors ...string) []byte {
	t.Helper()
	var data bytes.Buffer
	values := []any{
		gguf.Header{Magic: gguf.Magic, Version: gguf.Version, TensorCount: uint64(len(tensors)), MetadataKvCount: 3},
		uint64(len("general.architecture")), []byte("general.architecture"), gguf.MetadataValueTypeString,
		uint64(len("qwen4exp")), []byte("qwen4exp"),
		uint64(len("qwen4exp.block_count")), []byte("qwen4exp.block_count"), gguf.MetadataValueTypeUInt32, uint32(41),
		uint64(len("qwen4exp.nextn_predict_layers")), []byte("qwen4exp.nextn_predict_layers"), gguf.MetadataValueTypeUInt32, nextN,
	}
	for _, tensor := range tensors {
		values = append(values, uint64(len(tensor)), []byte(tensor), uint32(1), uint64(1), uint32(0), uint64(0))
	}
	for _, value := range values {
		if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
			t.Fatal(err)
		}
	}
	return data.Bytes()
}

func TestSelectFiles_MTPCompanionCoLocated(t *testing.T) {
	// Gemma-style: a normal GGUF repo ships the main model plus a
	// co-located "mtp-" drafter at the repo root. Downloading the main
	// model must also surface the drafter as a companion (not a model).
	siblings := []string{
		"gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf",
		"gemma-4-26B-A4B-it-Q8_0.gguf",
		"mtp-gemma-4-26B-A4B-it.gguf",
		"MTP/gemma-4-26B-A4B-it-Q8_0-MTP.gguf",
		"mmproj-F16.gguf",
	}

	files, mmproj, mtp, ok := selectFiles(siblings, "gemma-4-26B-A4B-it-GGUF", "gemma-4-26B-A4B-it-UD-Q8_K_XL")
	if !ok {
		t.Fatal("expected match")
	}
	if !reflect.DeepEqual(files, []string{"gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf"}) {
		t.Errorf("files = %v, want [gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf] (mtp must not leak into model files)", files)
	}
	if mmproj != "mmproj-F16.gguf" {
		t.Errorf("mmproj = %q, want mmproj-F16.gguf", mmproj)
	}
	if mtp.Original != "mtp-gemma-4-26B-A4B-it.gguf" {
		t.Errorf("draft = %+v, want mtp-gemma-4-26B-A4B-it.gguf", mtp)
	}
}

func TestSelectFiles_MTPCompanionSubdirectory(t *testing.T) {
	siblings := []string{
		"Qwen3.8-27B-UD-Q4_K_XL.gguf",
		"MTP/mtp-Qwen3.8-27B-Q4_0.gguf",
	}

	files, _, mtp, ok := selectFiles(siblings, "Qwen3.8-27B-GGUF", "Qwen3.8-27B-UD-Q4_K_XL")
	if !ok {
		t.Fatal("expected match")
	}
	if !reflect.DeepEqual(files, []string{"Qwen3.8-27B-UD-Q4_K_XL.gguf"}) {
		t.Errorf("files = %v, want Qwen3.8 target only", files)
	}
	if mtp.Original != "MTP/mtp-Qwen3.8-27B-Q4_0.gguf" {
		t.Errorf("draft = %+v, want nested Qwen3.8 companion", mtp)
	}
}

func TestSelectFiles_MTPCompanionSelectsFlashNext(t *testing.T) {
	siblings := []string{
		"Qwen3.8-Flash-Next-IQ4_NL-00001-of-00002.gguf",
		"Qwen3.8-Flash-Next-IQ4_NL-00002-of-00002.gguf",
		"mtp-Qwen3.8-Flash-Next-BF16.gguf",
		"mtp-Qwen3.8-Flash-Next-Q4_0.gguf",
		"mtp-Qwen3.8-Flash-Next-Q8_0.gguf",
	}

	_, _, mtp, ok := selectFiles(siblings, "Qwen3.8-Flash-Next-GGUF", "Qwen3.8-Flash-Next-IQ4_NL")
	if !ok {
		t.Fatal("expected match")
	}
	if mtp.Original != "mtp-Qwen3.8-Flash-Next-Q8_0.gguf" {
		t.Errorf("draft = %+v, want self-contained Qwen4Exp Q8_0 companion", mtp)
	}
}

func TestSelectFiles_MTPDedicatedRepoIsStandalone(t *testing.T) {
	// A dedicated "*-MTP-GGUF" repo holds standalone MTP models. Its files
	// must remain selectable as the model and never be treated as a
	// companion of some other model.
	siblings := []string{
		"Qwen3.6-35B-A3B-UD-Q8_K_XL.gguf",
	}

	files, _, mtp, ok := selectFilesByTag(siblings, "Qwen3.6-35B-A3B-MTP-GGUF", "UD-Q8_K_XL")
	if !ok {
		t.Fatal("expected match")
	}
	if !reflect.DeepEqual(files, []string{"Qwen3.6-35B-A3B-UD-Q8_K_XL.gguf"}) {
		t.Errorf("files = %v, want the MTP repo file selected as a model", files)
	}
	if mtp != (CatalogDraft{}) {
		t.Errorf("draft = %+v, want empty (dedicated MTP repo has no companion)", mtp)
	}
}

func TestSelectFiles_ExplicitMTPRequestIsStandalone(t *testing.T) {
	// When the requested id itself carries the "mtp-" marker the request
	// targets the drafter directly, so the "mtp-" sibling must stay in the
	// model bucket and resolve as the model.
	siblings := []string{
		"mtp-gemma-4-26B-A4B-it.gguf",
	}

	files, _, mtp, ok := selectFiles(siblings, "gemma-4-26B-A4B-it-GGUF", "mtp-gemma-4-26B-A4B-it")
	if !ok {
		t.Fatal("expected match")
	}
	if !reflect.DeepEqual(files, []string{"mtp-gemma-4-26B-A4B-it.gguf"}) {
		t.Errorf("files = %v, want the mtp file selected as a model", files)
	}
	if mtp != (CatalogDraft{}) {
		t.Errorf("draft = %+v, want empty (explicit mtp request is standalone)", mtp)
	}
}

func TestSelectFiles_MTPNoCompanionWhenUnrelated(t *testing.T) {
	// An "mtp-" sibling for a different family must not attach to an
	// unrelated main model.
	siblings := []string{
		"gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf",
		"mtp-some-other-model.gguf",
	}

	_, _, mtp, ok := selectFiles(siblings, "gemma-4-26B-A4B-it-GGUF", "gemma-4-26B-A4B-it-UD-Q8_K_XL")
	if !ok {
		t.Fatal("expected match")
	}
	if mtp != (CatalogDraft{}) {
		t.Errorf("draft = %+v, want empty (unrelated mtp file must not attach)", mtp)
	}
}

func TestMatchMTPToModel(t *testing.T) {
	modelfiles := map[string][]string{
		"gemma-4-26B-A4B-it-UD-Q8_K_XL": {"/m/gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf"},
		"gemma-4-26B-A4B-it-UD-Q4_K_M":  {"/m/gemma-4-26B-A4B-it-UD-Q4_K_M.gguf"},
	}

	// Canonical companion name re-keys to one exact model.
	if id, ok := matchMTPToModel("/m/mtp-gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf", modelfiles); !ok || id != "gemma-4-26B-A4B-it-UD-Q8_K_XL" {
		t.Errorf("exact match = %q,%v, want gemma-4-26B-A4B-it-UD-Q8_K_XL,true", id, ok)
	}

	// Upstream (no-quant) name falls back to a family match.
	if id, ok := matchMTPToModel("/m/mtp-gemma-4-26B-A4B-it.gguf", modelfiles); !ok || id == "" {
		t.Errorf("family match = %q,%v, want a family match,true", id, ok)
	}

	// Unrelated companion matches nothing.
	if id, ok := matchMTPToModel("/m/mtp-llama-3.gguf", modelfiles); ok {
		t.Errorf("unrelated match = %q,%v, want no match", id, ok)
	}
}

// TestResolver_DiscoverDraft verifies that an unchecked catalog entry gets a
// companion discovered and recorded by a single HF sibling scan.
func TestResolver_DiscoverDraft(t *testing.T) {
	for _, tt := range []struct {
		method   DraftMethod
		original string
	}{
		{DraftMethodMTP, "MTP/mtp-Qwen3.8-27B-Q4_0.gguf"},
		{DraftMethodDSpark, "dspark-Qwen3.8-27B-Q8_0.gguf"},
		{DraftMethodDFlash2, "dflash2-Qwen3.8-27B-BF16.gguf"},
	} {
		t.Run(tt.method.String(), func(t *testing.T) {
			hfc := &fakeHF{
				metas: map[string][]string{
					"unsloth/Qwen3.8-27B-GGUF": {
						"Qwen3.8-27B-UD-Q4_K_XL.gguf",
						tt.original,
					},
				},
			}
			dir := t.TempDir()
			rfile := filepath.Join(dir, "catalog.yaml")
			mustWriteFile(t, rfile, "version: 3\nmodels: {}\n")

			r := newTestResolver(nil, rfile, hfc)

			entry := CatalogEntry{
				Provider: "unsloth",
				Family:   "Qwen3.8-27B-GGUF",
				Revision: "main",
				Files:    []string{"Qwen3.8-27B-UD-Q4_K_XL.gguf"},
			}

			got, ok := r.discoverCompanions(context.Background(), entry, testLog)
			if !ok {
				t.Fatalf("discoverCompanions ok=false, want true")
			}
			if !got.DraftChecked {
				t.Error("DraftChecked not set after a successful scan")
			}
			if got.Draft.Original != tt.original || got.Draft.Method != tt.method {
				t.Errorf("Draft = %+v, want method %s and source %q", got.Draft, tt.method, tt.original)
			}
			if got.Draft.File != tt.method.String()+"-Qwen3.8-27B-UD-Q4_K_XL.gguf" {
				t.Errorf("Draft.File = %q, want canonical Qwen3.8 companion name", got.Draft.File)
			}

			// A repo with no companion still stamps draft_checked so the scan is
			// not retried on every reconcile.
			hfc.metas["unsloth/Qwen3-GGUF"] = []string{"Qwen3-Q8_0.gguf", "mmproj-F16.gguf"}
			none := CatalogEntry{
				Provider: "unsloth",
				Family:   "Qwen3-GGUF",
				Revision: "main",
				Files:    []string{"Qwen3-Q8_0.gguf"},
			}
			got2, ok := r.discoverCompanions(context.Background(), none, testLog)
			if !ok {
				t.Fatalf("discoverCompanions (no companion) ok=false, want true")
			}
			if !got2.DraftChecked {
				t.Error("DraftChecked not set when no companion exists")
			}
			if got2.Draft != (CatalogDraft{}) {
				t.Errorf("expected empty draft, got %+v", got2.Draft)
			}
		})
	}
}

// TestResolver_DiscoverCompanions_RecoverMMProj verifies the mmproj
// recovery path: an entry whose projection metadata was clobbered by a
// URL-based pull (no mmproj recorded) but whose renamed projection file is
// still on disk gets its mmproj source name recovered from an HF re-scan.
// An entry with nothing to look up performs no HF call.
func TestResolver_DiscoverCompanions_RecoverMMProj(t *testing.T) {
	m := newTestModels(t)
	hfc := &fakeHF{
		metas: map[string][]string{
			"unsloth/gemma-4-26B-A4B-it-GGUF": {
				"gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf",
				"mmproj-F16.gguf",
				"mtp-gemma-4-26B-A4B-it.gguf",
			},
		},
	}
	rfile := filepath.Join(t.TempDir(), "catalog.yaml")
	r := newTestResolver(m, rfile, hfc)

	// The renamed projection is on disk; the catalog entry forgot it.
	dir := filepath.Join(m.modelsPath, "unsloth", "gemma-4-26B-A4B-it-GGUF")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	projOnDisk := "mmproj-gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf"
	mustWriteFile(t, filepath.Join(dir, projOnDisk), "proj-bytes")

	entry := CatalogEntry{
		Provider:     "unsloth",
		Family:       "gemma-4-26B-A4B-it-GGUF",
		Revision:     "main",
		Files:        []string{"gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf"},
		DraftChecked: true, // only the mmproj needs recovery
	}

	got, ok := r.discoverCompanions(context.Background(), entry, testLog)
	if !ok {
		t.Fatalf("discoverCompanions ok=false, want true (mmproj recovery)")
	}
	if got.MMProjOrig != "mmproj-F16.gguf" {
		t.Errorf("MMProjOrig = %q, want mmproj-F16.gguf", got.MMProjOrig)
	}
	if got.MMProj != projOnDisk {
		t.Errorf("MMProj = %q, want %q", got.MMProj, projOnDisk)
	}

	// An entry already checked with no on-disk projection has nothing to
	// look up: no HF call, ok=false.
	hfc.calls = nil
	done := CatalogEntry{
		Provider:     "unsloth",
		Family:       "gemma-4-26B-A4B-it-GGUF",
		Revision:     "main",
		Files:        []string{"some-other-model-Q8_0.gguf"},
		DraftChecked: true,
	}
	if _, ok := r.discoverCompanions(context.Background(), done, testLog); ok {
		t.Error("discoverCompanions ok=true, want false (nothing to discover)")
	}
	if len(hfc.calls) != 0 {
		t.Errorf("expected zero HF calls for a no-op scan, got %v", hfc.calls)
	}
}
