package model

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestYzmaTokenizeNUL(t *testing.T) {
	libPath := libs.Path(os.Getenv("KRONK_TEST_LIB_PATH"))
	modelPath := installedTestModel(t, "KRONK_TEST_MODEL", "Qwen3-0.6B-Q8_0.gguf")

	if err := llama.Load(libPath); err != nil {
		t.Fatalf("load llama.cpp: %v", err)
	}
	if err := llama.Init(); err != nil {
		t.Fatalf("initialize llama.cpp: %v", err)
	}

	params := llama.ModelDefaultParams()
	params.VocabOnly = 1
	mdl, err := llama.ModelLoadFromFile(modelPath, params)
	if err != nil {
		t.Fatalf("load model vocabulary: %v", err)
	}
	t.Cleanup(func() {
		if err := llama.ModelFree(mdl); err != nil {
			t.Errorf("free model: %v", err)
		}
	})

	vocab := llama.ModelGetVocab(mdl)
	tokens := llama.Tokenize(vocab, "left\x00right", false, true)
	if len(tokens) == 0 {
		t.Fatal("tokenize embedded NUL: got no tokens")
	}
	if prefix := llama.Tokenize(vocab, "left", false, true); slices.Equal(tokens, prefix) {
		t.Fatalf("tokenize embedded NUL: got prefix tokens %v; bytes after NUL had no effect", tokens)
	}

	// Force a retry for pieces longer than a single byte.
	var decoded []byte
	for _, token := range tokens {
		piece, err := tokenPiece(vocab, token, make([]byte, 1))
		if err != nil {
			t.Fatal(err)
		}
		decoded = append(decoded, piece...)
	}
	if string(decoded) != "left\x00right" {
		t.Fatalf("decoded pieces: got %q, want embedded NUL preserved", decoded)
	}
}

func TestYzmaStateSeqCompatID(t *testing.T) {
	libPath := libs.Path(os.Getenv("KRONK_TEST_LIB_PATH"))
	modelPath := installedTestModel(t, "KRONK_TEST_MODEL", "Qwen3-0.6B-Q8_0.gguf")

	if err := llama.Load(libPath); err != nil {
		t.Fatalf("load llama.cpp: %v", err)
	}
	if err := llama.Init(); err != nil {
		t.Fatalf("initialize llama.cpp: %v", err)
	}

	mdl, err := llama.ModelLoadFromFile(modelPath, llama.ModelDefaultParams())
	if err != nil {
		t.Fatalf("load model: %v", err)
	}
	t.Cleanup(func() {
		if err := llama.ModelFree(mdl); err != nil {
			t.Errorf("free model: %v", err)
		}
	})

	newContext := func(base float32) llama.Context {
		t.Helper()
		params := llama.ContextDefaultParams()
		params.NCtx = 512
		params.NBatch = 32
		params.NUbatch = 32
		params.RopeFreqBase = base
		ctx, err := llama.InitFromModel(mdl, params)
		if err != nil {
			t.Fatalf("create context: %v", err)
		}
		t.Cleanup(func() {
			if err := llama.Free(ctx); err != nil {
				t.Errorf("free context: %v", err)
			}
		})

		return ctx
	}

	// Hold Kronk's configuration constant so only the native contexts can
	// account for a change in the persistent snapshot fingerprint.
	m := &Model{}
	if _, err := m.imcStorageCompatibility(t.Context()); err == nil {
		t.Fatal("accepted a missing target context")
	}
	fingerprint := func() [32]byte {
		t.Helper()
		id, err := m.imcStorageCompatibility(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	m.lctx = newContext(10_000)
	want := fingerprint()
	m.lctx = newContext(10_000)
	if got := fingerprint(); got != want {
		t.Errorf("equivalent context: got %x, want %x", got, want)
	}
	other := newContext(20_000)
	target := m.lctx
	m.lctx = other
	if got := fingerprint(); got == want {
		t.Errorf("different target RoPE base: got unchanged fingerprint %x", got)
	}

	m.lctx = target
	draft := &draftCore{lctx: other}
	m.draft = &mtpDrafter{mtpAdapter{c: draft}}
	paired := fingerprint()
	draft.lctx = newContext(10_000)
	if got := fingerprint(); got == paired {
		t.Errorf("different draft RoPE base: got unchanged fingerprint %x", got)
	}
	draft.lctx = 0
	if _, err := m.imcStorageCompatibility(t.Context()); err == nil {
		t.Fatal("accepted a missing independent draft context")
	}
}

// installedTestModel resolves an installed fixture unless an explicit path is
// supplied. Missing fixtures fail in CI and remain optional for local runs.
func installedTestModel(t *testing.T, env, name string) string {
	t.Helper()
	if file := os.Getenv(env); file != "" {
		return file
	}
	pattern := filepath.Join(defaults.BaseDir(""), "models", "*", "*", name)
	files, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		if os.Getenv("CI") == "true" {
			t.Fatalf("required model %s not installed", name)
		}
		t.Skipf("model %s not installed", name)
	}
	return files[0]
}
