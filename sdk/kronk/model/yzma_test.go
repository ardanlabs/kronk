package model

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

func loadYzmaBindings(t testing.TB) {
	t.Helper()
	path := libs.Path(os.Getenv("KRONK_TEST_LIB_PATH"))
	if err := llama.Load(path); err != nil {
		t.Fatal(err)
	}
	if err := mtmd.Load(path); err != nil {
		t.Fatal(err)
	}
	if err := llama.Init(); err != nil {
		t.Fatal(err)
	}
	if err := InitYzmaWorkarounds(path); err != nil {
		t.Fatal(err)
	}
}

func TestYzmaWideNextN(t *testing.T) {
	file := os.Getenv("KRONK_TEST_QWEN4EXP")
	if file == "" {
		t.Skip("set KRONK_TEST_QWEN4EXP to a Qwen4Exp GGUF with multiple residual streams")
	}
	loadYzmaBindings(t)
	params := llama.ModelDefaultParams()
	// The metadata-only pass cannot use mmap-backed Metal buffers.
	params.LoadMode = llama.LoadModeNone
	params.NoAlloc = 1
	mdl, err := llama.ModelLoadFromFile(file, params)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := llama.ModelFree(mdl); err != nil {
			t.Error(err)
		}
	}()
	raw, _ := llama.ModelMetaValStr(mdl, "qwen4exp.hyper_connection.count")
	streams, err := strconv.Atoi(raw)
	if err != nil || streams < 2 {
		t.Fatalf("expected multiple residual streams, got %q", raw)
	}
	width := llama.ModelNEmbd(mdl)
	if got := llama.ModelNEmbdOut(mdl); got != width {
		t.Errorf("ordinary output width: got %d, want %d", got, width)
	}
	if got, want := llama.ModelNEmbdNextN(mdl), width*int32(streams); got != want {
		t.Errorf("NextN width: got %d, want %d", got, want)
	}
}

func TestYzmaBatchRows(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	m := newSequenceTestModel(t, installedTestModel(t, "KRONK_TEST_MODEL", "Qwen3-0.6B-Q8_0.gguf"))
	batch, err := newExtendedBatch(m.lctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := batch.free(); err != nil {
			t.Error(err)
		}
	})
	add := func(seq llama.SeqId, token llama.Token, pos llama.Pos) {
		t.Helper()
		if _, err := batch.addToken(token, pos, []llama.SeqId{seq}, extendedBatchOutputLogits); err != nil {
			t.Fatal(err)
		}
	}

	// Preserve native errors and reuse the batch after a partial render.
	add(1, 42, 0)
	add(llama.SeqId(llama.NSeqMax(m.lctx)), 43, 1)
	if err := batch.render(); !errors.Is(err, llama.ErrBatchExtInvalidSeqID) {
		t.Fatalf("out-of-range sequence: got %v, want ErrBatchExtInvalidSeqID", err)
	}
	batch.clear()
	add(0, llama.Token(llama.VocabNTokens(m.vocab)), 0)
	if err := batch.render(); !errors.Is(err, llama.ErrBatchExtInvalidToken) {
		t.Fatalf("out-of-range token: got %v, want ErrBatchExtInvalidToken", err)
	}

	batch.clear()
	add(1, 42, 0)
	add(1, 43, 1)
	add(0, 44, 0)
	if rc, err := batch.process(llama.ProcessTypeDecode); err != nil || rc != 0 {
		t.Fatalf("decode: got %d, %v, want 0, nil", rc, err)
	}
	if err := llama.Synchronize(m.lctx); err != nil {
		t.Fatal(err)
	}
	for seq, want := range []llama.Pos{0, 1} {
		if got, err := llama.MemorySeqPosMax(m.mem, llama.SeqId(seq)); err != nil || got != want {
			t.Errorf("sequence %d: got position %d, %v, want %d, nil", seq, got, err, want)
		}
	}
}

func TestYzmaBatchBindings(t *testing.T) {
	proj := os.Getenv("KRONK_TEST_MMPROJ")
	if proj == "" {
		t.Skip("set KRONK_TEST_MMPROJ and KRONK_TEST_MODEL to a matching Qwen3.5 vision pair")
	}
	loadYzmaBindings(t)
	file := installedTestModel(t, "KRONK_TEST_MODEL", "Qwen3.5-0.8B-Q8_0.gguf")
	mdl, err := llama.ModelLoadFromFile(file, llama.ModelDefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := llama.ModelFree(mdl); err != nil {
			t.Error(err)
		}
	}()
	params := llama.ContextDefaultParams()
	params.NCtx, params.NBatch, params.NUbatch = 512, 512, 512
	ctx, err := llama.InitFromModel(mdl, params)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := llama.Free(ctx); err != nil {
			t.Error(err)
		}
	}()
	if got, want := llama.ModelNEmbdNextN(mdl), llama.ModelNEmbd(mdl); got != want {
		t.Errorf("NextN width: got %d, want %d", got, want)
	}
	count, err := llama.ModelNDevices(mdl)
	if err != nil {
		t.Fatal(err)
	}
	for i := range count {
		if dev, err := llama.ModelGetDevice(mdl, i); err != nil || dev == 0 {
			t.Errorf("model device %d: got %v, %v, want a valid device", i, dev, err)
		}
	}
	dev := llama.GGMLBackendDeviceGet(0)
	if _, err := llama.ModelLazySize(mdl); err != nil {
		t.Error(err)
	}
	if _, err := llama.GetMemoryAvailable(); err != nil {
		t.Error(err)
	}
	if n, err := llama.ModelMoECacheBorrowNTokens(mdl, dev); err != nil || n != 0 {
		t.Errorf("dense model borrowing threshold: got %d, %v, want 0, nil", n, err)
	}
	if n, err := llama.GetMoECacheBorrowSize(ctx, dev); err != nil || n != 0 {
		t.Errorf("dense model borrowed bytes: got %d, %v, want 0, nil", n, err)
	}
	if _, err := llama.GetComputeShareable(ctx); err != nil {
		t.Error(err)
	}
	if _, err := llama.UsesKVRows(ctx); err != nil {
		t.Error(err)
	}
	if enabled, err := llama.SetEmbeddingsLayerInpAttn(ctx, true); err != nil || enabled {
		t.Errorf("Qwen3.5 attention tap: got %t, %v, want false, nil", enabled, err)
	}

	media, err := mtmd.InitFromFile(proj, mdl, mtmd.ContextParamsDefault())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := mtmd.Free(media); err != nil {
			t.Error(err)
		}
	}()
	bitmap := mtmd.BitmapInit(128, 128, make([]byte, 128*128*3))
	defer mtmd.BitmapFree(bitmap)
	chunks := mtmd.InputChunksInit()
	defer mtmd.InputChunksFree(chunks)
	if rc := mtmd.TokenizeFromParts(media, chunks, []*mtmd.InputPart{mtmd.NewInputBitmapPart(bitmap)}, false); rc != 0 {
		t.Fatalf("tokenize image: %d", rc)
	}
	var image mtmd.InputChunk
	for i := range mtmd.InputChunksSize(chunks) {
		chunk := mtmd.InputChunksGet(chunks, i)
		if mtmd.InputChunkGetType(chunk) == mtmd.InputChunkTypeImage {
			image = chunk
			break
		}
	}
	if image == 0 || mtmd.InputChunkGetNTokens(image) < 3 {
		t.Fatal("expected at least three image tokens")
	}
	batch, err := mtmd.BatchInit(media)
	if err != nil {
		t.Fatal(err)
	}
	defer mtmd.BatchFree(batch)
	if rc := mtmd.BatchAddChunk(batch, image); rc != mtmd.BatchAddSuccess {
		t.Fatalf("add image: %d", rc)
	}
	if err := mtmd.BatchEncode(batch); err != nil {
		t.Fatal(err)
	}
	dst, err := llama.BatchExtInit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := llama.BatchExtFree(dst); err != nil {
			t.Error(err)
		}
	}()
	if got, err := mtmd.BatchTransferOutput(batch, image, dst, 0, 7, 0, 2); err != nil || got != 0 {
		t.Fatalf("first transfer: got %d, %v, want 0, nil", got, err)
	}
	if _, err := mtmd.BatchTransferOutput(batch, image, dst, 0, 7, int32(mtmd.InputChunkGetNTokens(image)), 1); err == nil {
		t.Fatal("out-of-range transfer succeeded")
	}
	if got, err := mtmd.BatchTransferOutput(batch, image, dst, 0, 7, 2, 1); err != nil || got != 2 {
		t.Fatalf("second transfer: got %d, %v, want 2, nil", got, err)
	}
	var next llama.Pos
	if rc := mtmd.HelperDecodeBatchChunk(media, ctx, image, batch, 0, 0, 512, &next, nil); rc != 0 || next != mtmd.InputChunkGetNPos(image) {
		t.Fatalf("decode image: status %d, next %d, want 0, %d", rc, next, mtmd.InputChunkGetNPos(image))
	}
	if err := mtmd.BatchClear(batch); err != nil {
		t.Fatal(err)
	}
	if mtmd.BatchAddChunk(batch, image) != mtmd.BatchAddSuccess {
		t.Fatal("could not reuse the cleared batch")
	}

	t.Run("mixed media transfer", func(t *testing.T) {
		m := Model{model: mdl, lctx: ctx}
		mem, err := llama.GetMemory(ctx)
		if err != nil {
			t.Fatal(err)
		}
		stage := func(projection *encodedMedia, direct bool) *extendedBatch {
			t.Helper()
			b, err := newExtendedBatch(ctx)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := b.free(); err != nil {
					t.Error(err)
				}
			})
			seq := []llama.SeqId{0}
			if _, err := b.addToken(42, 0, seq, extendedBatchOutputNone); err != nil {
				t.Fatal(err)
			}
			// Use a short suffix so treating the offset as the base position
			// changes the logits.
			end := int(projection.nTokens)
			if err := projection.stage(b, end-2, end, seq, extendedBatchOutputLogits); err != nil {
				t.Fatal(err)
			}
			if b.len() != 3 || b.outputFreeText() || (b.mediaRows == 2) != direct {
				t.Fatalf("direct=%t: got %d rows, %d transferred, text-only=%t", direct, b.len(), b.mediaRows, b.outputFreeText())
			}
			return b
		}
		decode := func(b *extendedBatch) []float32 {
			t.Helper()
			if err := llama.MemoryClear(mem, true); err != nil {
				t.Fatal(err)
			}
			if rc, err := b.process(llama.ProcessTypeDecode); err != nil || rc != 0 {
				t.Fatalf("decode mixed batch: status %d, error %v", rc, err)
			}
			logits, err := llama.GetLogitsIth(ctx, 2, int(llama.VocabNTokens(llama.ModelGetVocab(mdl))))
			if err != nil {
				t.Fatal(err)
			}
			return slices.Clone(logits)
		}
		// Both paths consume the same projection. Neither may borrow its
		// memory across the return from staging to the scheduler.
		direct, copied := func() (*extendedBatch, *extendedBatch) {
			projection, err := m.encodeMedia(media, image, 1)
			if err != nil {
				t.Fatal(err)
			}
			defer projection.close()
			direct := stage(projection, true)
			projection.direct = false
			return direct, stage(projection, false)
		}()
		want := decode(copied)
		if got := decode(direct); len(got) == 0 || !slices.Equal(got, want) {
			t.Fatal("direct media logits differ from copied rows")
		}
		if err := direct.truncate(1); err != nil || !direct.outputFreeText() || direct.len() != 1 {
			t.Fatalf("rollback: got %d rows, text-only=%t, error %v", direct.len(), direct.outputFreeText(), err)
		}
	})
}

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
func installedTestModel(t testing.TB, env, name string) string {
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
