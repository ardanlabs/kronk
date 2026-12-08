package models

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/tools/downloader"
)

func TestFullPathNotFound(t *testing.T) {
	var m Models

	_, err := m.FullPath("provider/missing")
	if !errors.Is(err, ErrModelNotFound) {
		t.Fatalf("FullPath: got %v, want %v", err, ErrModelNotFound)
	}
}

// =============================================================================
// fake getter — hermetic stand-in for downloader.Download. Mirrors the
// fakeHF pattern from catalog_test.go: in-memory, records every call,
// returns content from a pre-populated map.

// fakeGetter is a hermetic replacement for downloader.Download. It writes
// matching content to dest, generating sha pointer files dynamically from
// the underlying model bytes when the URL is a "/raw/" URL. The fake honors
// the ?filename= query parameter that withDestFilename appends.
type fakeGetter struct {
	// contents maps the URL path (e.g. "/Qwen/Qwen3-8B-GGUF/resolve/main/Qwen3-8B-Q8_0.gguf")
	// to the raw body bytes for the file at that resolve URL. The sha
	// pointer for the matching /raw/ URL is computed on the fly.
	contents map[string][]byte

	// failOnURLSubstr maps a URL substring to an error. The first match
	// (deterministic by Go map iteration is OK here — tests register at
	// most one fail rule) wins, allowing tests to simulate partial /
	// network failures on specific shards.
	failOnURLSubstr map[string]error

	// truncateBytes maps a URL substring to a byte count; when the URL
	// matches, only the first N bytes of the body are written. Used to
	// simulate an interrupted download for resume tests.
	truncateBytes map[string]int

	mu    sync.Mutex
	calls []string
}

func (f *fakeGetter) download(_ context.Context, src string, dest string, progress downloader.ProgressFunc, _ int64) (bool, error) {
	f.mu.Lock()
	f.calls = append(f.calls, src)
	f.mu.Unlock()

	for sub, err := range f.failOnURLSubstr {
		if strings.Contains(src, sub) {
			return false, err
		}
	}

	u, err := url.Parse(src)
	if err != nil {
		return false, fmt.Errorf("fake-getter: parse %q: %w", src, err)
	}

	// Destination filename — ?filename= query param wins over URL basename.
	name := u.Query().Get("filename")
	if name == "" {
		name = path.Base(u.Path)
	}

	// /raw/ URLs return a generated sha pointer for the matching /resolve/
	// URL's body. /resolve/ URLs return the body directly.
	var body []byte
	switch {
	case strings.Contains(u.Path, "/raw/"):
		resolveKey := strings.Replace(u.Path, "/raw/", "/resolve/", 1)
		modelBody, ok := f.contents[resolveKey]
		if !ok {
			return false, fmt.Errorf("fake-getter: no content registered for %s", resolveKey)
		}
		body = makeShaPointer(modelBody)

	case strings.Contains(u.Path, "/resolve/"):
		modelBody, ok := f.contents[u.Path]
		if !ok {
			return false, fmt.Errorf("fake-getter: no content registered for %s", u.Path)
		}
		body = modelBody

	default:
		return false, fmt.Errorf("fake-getter: unrecognized URL shape %q", u.Path)
	}

	if n, ok := f.truncateBytes[src]; ok && n < len(body) {
		body = body[:n]
	}

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return false, fmt.Errorf("fake-getter: mkdir %s: %w", dest, err)
	}

	if err := os.WriteFile(filepath.Join(dest, name), body, 0o644); err != nil {
		return false, fmt.Errorf("fake-getter: write %s: %w", name, err)
	}

	if progress != nil {
		progress(src, int64(len(body)), int64(len(body)), 12.5, true)
	}

	return true, nil
}

func TestDownloadDraftURLsWithProgress(t *testing.T) {
	modelURL := "https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf"
	body := []byte("model-body")
	g := &fakeGetter{
		contents: map[string][]byte{
			"/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf": body,
		},
	}
	withFakeGetter(t, g)

	m := newTestModels(t)

	var messages []string
	log := func(ctx context.Context, msg string, args ...any) {
		messages = append(messages, msg)
	}
	var got []DownloadProgress
	_, err := m.DownloadDraftURLsWithProgress(context.Background(), log, []string{modelURL}, "", CatalogDraft{}, func(progress DownloadProgress) {
		got = append(got, progress)
	})
	if err != nil {
		t.Fatalf("DownloadDraftURLsWithProgress: %v", err)
	}

	logs := strings.Join(messages, "\n")
	if !strings.Contains(logs, "verifying SHA-256 for Qwen3-0.6B-Q8_0.gguf") ||
		!strings.Contains(logs, "SHA-256 verified for Qwen3-0.6B-Q8_0.gguf in ") {
		t.Errorf("logs: got %q, want verification start and success with duration", logs)
	}

	if len(got) != 1 {
		t.Fatalf("progress events: got %d, want 1", len(got))
	}

	progress := got[0]
	if !strings.Contains(progress.Src, "Qwen3-0.6B-Q8_0.gguf") {
		t.Errorf("Src: got %q, want model filename", progress.Src)
	}
	if progress.CurrentBytes != int64(len(body)) {
		t.Errorf("CurrentBytes: got %d, want %d", progress.CurrentBytes, len(body))
	}
	if progress.TotalBytes != int64(len(body)) {
		t.Errorf("TotalBytes: got %d, want %d", progress.TotalBytes, len(body))
	}
	if progress.MBPerSec != 12.5 {
		t.Errorf("MBPerSec: got %f, want 12.5", progress.MBPerSec)
	}
	if !progress.Complete {
		t.Error("Complete: got false, want true")
	}
}

func TestDownloadSourceForms(t *testing.T) {
	file := filepath.Join(t.TempDir(), "model.gguf")
	writeCatalogTestGGUF(t, file, nil)
	modelBody, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	modelBody = append(modelBody, []byte("old weights")...)
	projBody := []byte("matching F16 projection")
	for _, source := range []string{
		"test/model-Q8_0",
		"test/test-repo/weights/model-Q8_0",
		"test/test-repo/weights/model-Q8_0.gguf",
		"hf.co/test/test-repo/weights/model-Q8_0.gguf",
		"huggingface.co/test/test-repo/weights/model-Q8_0.gguf",
		"https://huggingface.co/test/test-repo/resolve/main/weights/model-Q8_0.gguf",
	} {
		t.Run(source, func(t *testing.T) {
			g := &fakeGetter{contents: map[string][]byte{
				"/test/test-repo/resolve/main/weights/model-Q8_0.gguf": modelBody,
				"/test/test-repo/resolve/main/mmproj-F16.gguf":         projBody,
			}}
			withFakeGetter(t, g)
			m := newTestModels(t)
			r := NewResolver(m, filepath.Join(m.BasePath(), "catalog", "catalog.yaml"))
			if err := r.Save(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{
				"test/model-Q8_0": {
					Provider: "test", Family: "test-repo", Revision: "main",
					Files:  []string{"weights/model-Q8_0.gguf"},
					MMProj: "mmproj-model-Q8_0.gguf", MMProjOrig: "mmproj-F16.gguf", DraftChecked: true,
				},
			}}); err != nil {
				t.Fatal(err)
			}
			mp, err := m.Download(t.Context(), testLog, source)
			if err != nil {
				t.Fatalf("Download: %v", err)
			}
			if len(mp.ModelFiles) != 1 || mp.ProjFile == "" {
				t.Fatalf("Download: got models=%v projection=%q, want one model and its projection", mp.ModelFiles, mp.ProjFile)
			}
			for _, artifact := range []struct {
				file string
				want []byte
			}{{mp.ModelFiles[0], modelBody}, {mp.ProjFile, projBody}} {
				got, err := os.ReadFile(artifact.file)
				if err != nil || !bytes.Equal(got, artifact.want) {
					t.Errorf("downloaded %s: got %d bytes, err=%v, want matching artifact", artifact.file, len(got), err)
				}
			}

			// Same-size upstream changes must not be mistaken for complete
			// local files by either the index or the HTTP downloader.
			updatedModel := append(bytes.Clone(modelBody[:len(modelBody)-len("old weights")]), []byte("new weights")...)
			updatedProj := bytes.Repeat([]byte("p"), len(projBody))
			g.contents["/test/test-repo/resolve/main/weights/model-Q8_0.gguf"] = updatedModel
			g.contents["/test/test-repo/resolve/main/mmproj-F16.gguf"] = updatedProj
			before := len(g.calls)
			if _, err := m.Download(t.Context(), testLog, source); err != nil {
				t.Fatalf("repeat Download: %v", err)
			}
			if len(g.calls) != before {
				t.Errorf("default pull contacted upstream: %v", g.calls[before:])
			}
			for _, artifact := range []struct {
				file string
				want []byte
			}{{mp.ModelFiles[0], modelBody}, {mp.ProjFile, projBody}} {
				got, err := os.ReadFile(artifact.file)
				if err != nil || !bytes.Equal(got, artifact.want) {
					t.Errorf("default pull changed %s: got %q, %v", artifact.file, got, err)
				}
			}
			if _, err := m.DownloadWithProgress(t.Context(), testLog, source, nil, DownloadOptions{Update: true}); err != nil {
				t.Fatalf("updated Download: %v", err)
			}
			for _, artifact := range []struct {
				file string
				want []byte
			}{{mp.ModelFiles[0], updatedModel}, {mp.ProjFile, updatedProj}} {
				got, err := os.ReadFile(artifact.file)
				if err != nil || !bytes.Equal(got, artifact.want) {
					t.Errorf("updated %s: got %d bytes, err=%v, want updated artifact", artifact.file, len(got), err)
				}
			}
		})
	}
}

func TestDownloadRenamedModel(t *testing.T) {
	const source = "unsloth/mtp-Qwen3.6-35B-A3B-UD-Q2_K_XL"
	const repo = "Qwen3.6-35B-A3B-MTP-GGUF"
	const upstream = "Qwen3.6-35B-A3B-UD-Q2_K_XL.gguf"
	const key = "/unsloth/" + repo + "/resolve/main/" + upstream
	old, updated := []byte("old model weights"), []byte("new model weights")
	g := &fakeGetter{contents: map[string][]byte{key: old}}
	withFakeGetter(t, g)
	m := newTestModels(t)
	r := NewResolver(m, filepath.Join(m.BasePath(), "catalog", "catalog.yaml"))
	entry := CatalogEntry{Provider: "unsloth", Family: repo, Revision: "main", Files: []string{upstream}, DraftChecked: true}
	if err := r.Save(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{source: entry}}); err != nil {
		t.Fatal(err)
	}
	mp, err := m.Download(t.Context(), testLog, source)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(mp.ModelFiles[0]) != "mtp-"+upstream {
		t.Fatalf("installed name: got %s, want mtp-%s", mp.ModelFiles[0], upstream)
	}
	g.contents[key] = updated
	before := len(g.calls)
	// Even a cached URL based on the local filename must not prevent reuse.
	entry.Files = []string{"mtp-" + upstream}
	if err := r.Save(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{source: entry}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Download(t.Context(), testLog, source); err != nil {
		t.Fatalf("repeat pull: %v", err)
	}
	if got, err := os.ReadFile(mp.ModelFiles[0]); err != nil || !bytes.Equal(got, old) {
		t.Errorf("default pull: got %q, %v, want original weights", got, err)
	}
	if len(g.calls) != before {
		t.Errorf("default pull contacted upstream: %v", g.calls[before:])
	}
	// With the upstream source recorded, explicit updates retain the local name.
	entry.Files = []string{upstream}
	if err := r.Save(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{source: entry}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DownloadWithProgress(t.Context(), testLog, source, nil, DownloadOptions{Update: true}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got, err := os.ReadFile(mp.ModelFiles[0]); err != nil || !bytes.Equal(got, updated) {
		t.Errorf("update: got %q, %v, want new weights", got, err)
	}
}

func TestLogDownloadProgressContainsNoTerminalControls(t *testing.T) {
	var got string
	log := func(_ context.Context, msg string, _ ...any) {
		got = msg
	}

	logDownloadProgress(context.Background(), log)(DownloadProgress{
		Src:          "model.gguf",
		CurrentBytes: 1_234_567,
		TotalBytes:   9_876_543,
		MBPerSec:     12.34,
	})

	want := "download-model: Downloading model.gguf... 1 MB of 9 MB (12.34 MB/s)"
	if got != want {
		t.Errorf("message: got %q, want %q", got, want)
	}
	if strings.ContainsAny(got, "\r\x1b") {
		t.Errorf("message contains terminal controls: %q", got)
	}
}

// makeShaPointer builds a HuggingFace-format sha pointer file containing
// the oid sha256 and size lines for the supplied body. Mirrors the format
// CheckModel parses in sdk/kronk/model/check.go.
func makeShaPointer(body []byte) []byte {
	h := sha256.Sum256(body)
	return fmt.Appendf(nil,
		"version https://git-lfs.github.com/spec/v1\noid sha256:%x\nsize %d\n",
		h, len(body),
	)
}

// withFakeGetter swaps the package-level downloadFn / hasNetworkFn for
// the duration of the test, registering a Cleanup to restore them.
func withFakeGetter(t *testing.T, g *fakeGetter) {
	t.Helper()

	prevD := downloadFn
	prevN := hasNetworkFn

	downloadFn = g.download
	hasNetworkFn = func() bool { return true }

	t.Cleanup(func() {
		downloadFn = prevD
		hasNetworkFn = prevN
	})
}

// newTestModels constructs a Models with basePath under t.TempDir().
func newTestModels(t *testing.T) *Models {
	t.Helper()

	m, err := NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatalf("NewWithPaths: %v", err)
	}

	return m
}

var testLog applog.Logger = func(context.Context, string, ...any) {}

// =============================================================================
// downloadSplits / downloadModel coverage

func TestDownloadSplits_BareModel(t *testing.T) {
	body := []byte("body-bytes-for-Qwen3-0.6B-Q8_0\n")
	g := &fakeGetter{
		contents: map[string][]byte{
			"/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf": body,
		},
	}
	withFakeGetter(t, g)

	m := newTestModels(t)

	mp, err := m.downloadSplits(
		context.Background(), testLog,
		[]string{"https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf"},
		"",
		"",
		nil,
		false,
	)
	if err != nil {
		t.Fatalf("downloadSplits: %v", err)
	}

	if !mp.Downloaded {
		t.Error("Downloaded = false, want true")
	}
	if len(mp.ModelFiles) != 1 {
		t.Fatalf("ModelFiles = %v, want 1 entry", mp.ModelFiles)
	}
	if filepath.Base(mp.ModelFiles[0]) != "Qwen3-0.6B-Q8_0.gguf" {
		t.Errorf("ModelFiles[0] basename = %q", filepath.Base(mp.ModelFiles[0]))
	}
	if mp.ProjFile != "" {
		t.Errorf("ProjFile = %q, want empty", mp.ProjFile)
	}

	// Sha + model files should both be on disk.
	wantModel := filepath.Join(m.modelsPath, "Qwen", "Qwen3-0.6B-GGUF", "Qwen3-0.6B-Q8_0.gguf")
	if _, err := os.Stat(wantModel); err != nil {
		t.Errorf("model file missing: %v", err)
	}
	wantSha := filepath.Join(m.modelsPath, "Qwen", "Qwen3-0.6B-GGUF", "sha", "Qwen3-0.6B-Q8_0.gguf")
	if _, err := os.Stat(wantSha); err != nil {
		t.Errorf("sha file missing: %v", err)
	}
}

func TestDownloadSplits_WithProjection(t *testing.T) {
	body := []byte("model-body-bytes\n")
	proj := []byte("proj-body-bytes\n")

	g := &fakeGetter{
		contents: map[string][]byte{
			"/Qwen/Qwen3-VL-GGUF/resolve/main/Qwen3-VL-Q8_0.gguf": body,
			"/Qwen/Qwen3-VL-GGUF/resolve/main/mmproj-F16.gguf":    proj,
		},
	}
	withFakeGetter(t, g)

	m := newTestModels(t)

	mp, err := m.downloadSplits(
		context.Background(), testLog,
		[]string{"https://huggingface.co/Qwen/Qwen3-VL-GGUF/resolve/main/Qwen3-VL-Q8_0.gguf"},
		"https://huggingface.co/Qwen/Qwen3-VL-GGUF/resolve/main/mmproj-F16.gguf",
		"",
		nil,
		false,
	)
	if err != nil {
		t.Fatalf("downloadSplits: %v", err)
	}

	if filepath.Base(mp.ProjFile) != "mmproj-Qwen3-VL-Q8_0.gguf" {
		t.Errorf("ProjFile basename = %q, want mmproj-Qwen3-VL-Q8_0.gguf (renamed from upstream mmproj-F16)", filepath.Base(mp.ProjFile))
	}
	if _, err := os.Stat(mp.ProjFile); err != nil {
		t.Errorf("renamed proj file missing: %v", err)
	}
}

func TestDownloadSplits_WithMTPCompanion(t *testing.T) {
	body := []byte("model-body-bytes\n")
	mtp := []byte("mtp-drafter-bytes\n")

	g := &fakeGetter{
		contents: map[string][]byte{
			"/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf": body,
			"/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/mtp-gemma-4-26B-A4B-it.gguf":        mtp,
		},
	}
	withFakeGetter(t, g)

	m := newTestModels(t)

	mp, err := m.downloadSplits(
		context.Background(), testLog,
		[]string{"https://huggingface.co/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf"},
		"",
		"https://huggingface.co/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/mtp-gemma-4-26B-A4B-it.gguf",
		nil,
		false,
	)
	if err != nil {
		t.Fatalf("downloadSplits: %v", err)
	}

	// The MTP drafter is re-keyed to the main model id on disk.
	if filepath.Base(mp.MTPFile) != "mtp-gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf" {
		t.Errorf("MTPFile basename = %q, want mtp-gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf (renamed from upstream mtp-gemma-4-26B-A4B-it)", filepath.Base(mp.MTPFile))
	}
	if _, err := os.Stat(mp.MTPFile); err != nil {
		t.Errorf("renamed mtp file missing: %v", err)
	}

	// The companion must round-trip through the index onto the model's Path.
	fp, err := m.FullPath("unsloth/gemma-4-26B-A4B-it-UD-Q8_K_XL")
	if err != nil {
		t.Fatalf("FullPath: %v", err)
	}
	if filepath.Base(fp.MTPFile) != "mtp-gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf" {
		t.Errorf("indexed MTPFile basename = %q, want mtp-gemma-4-26B-A4B-it-UD-Q8_K_XL.gguf", filepath.Base(fp.MTPFile))
	}
	if len(fp.ModelFiles) != 1 {
		t.Errorf("indexed ModelFiles = %v, want 1 (mtp companion must not be a standalone model)", fp.ModelFiles)
	}
}

func TestDownloadSplits_MultiShard(t *testing.T) {
	shard1 := []byte("shard-1-body-bytes\n")
	shard2 := []byte("shard-2-body-bytes\n")

	g := &fakeGetter{
		contents: map[string][]byte{
			"/unsloth/Llama-3.3-70B-Instruct-GGUF/resolve/main/Llama-3.3-70B-Instruct-Q8_0-00001-of-00002.gguf": shard1,
			"/unsloth/Llama-3.3-70B-Instruct-GGUF/resolve/main/Llama-3.3-70B-Instruct-Q8_0-00002-of-00002.gguf": shard2,
		},
	}
	withFakeGetter(t, g)

	m := newTestModels(t)

	urls := []string{
		"https://huggingface.co/unsloth/Llama-3.3-70B-Instruct-GGUF/resolve/main/Llama-3.3-70B-Instruct-Q8_0-00001-of-00002.gguf",
		"https://huggingface.co/unsloth/Llama-3.3-70B-Instruct-GGUF/resolve/main/Llama-3.3-70B-Instruct-Q8_0-00002-of-00002.gguf",
	}

	mp, err := m.downloadSplits(context.Background(), testLog, urls, "", "", nil, false)
	if err != nil {
		t.Fatalf("downloadSplits: %v", err)
	}

	if len(mp.ModelFiles) != 2 {
		t.Fatalf("ModelFiles = %v, want 2 shards", mp.ModelFiles)
	}

	wantBases := []string{
		"Llama-3.3-70B-Instruct-Q8_0-00001-of-00002.gguf",
		"Llama-3.3-70B-Instruct-Q8_0-00002-of-00002.gguf",
	}
	var gotBases []string
	for _, f := range mp.ModelFiles {
		gotBases = append(gotBases, filepath.Base(f))
	}
	if !reflect.DeepEqual(gotBases, wantBases) {
		t.Errorf("ModelFiles bases = %v, want %v", gotBases, wantBases)
	}

	updated := []byte("shard-2-NEW--bytes\n")
	g.contents[strings.TrimPrefix(urls[1], "https://huggingface.co")] = updated
	callsBefore := len(g.calls)
	if _, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, urls, "", CatalogDraft{}, nil, DownloadOptions{Update: true}); err != nil {
		t.Fatalf("update split model: %v", err)
	}
	for i, want := range [][]byte{shard1, updated} {
		got, err := os.ReadFile(mp.ModelFiles[i])
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("shard %d: got %q, %v, want %q", i, got, err, want)
		}
	}
	for _, call := range g.calls[callsBefore:] {
		if strings.Contains(call, "/resolve/") && strings.Contains(call, "00001-of-00002") {
			t.Errorf("unchanged first shard downloaded again: %s", call)
		}
	}
}

func TestDownloadSplits_IndexHit_ChecksUpstream(t *testing.T) {
	body := []byte("body-for-index-hit\n")
	g := &fakeGetter{
		contents: map[string][]byte{
			"/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf": body,
		},
	}
	withFakeGetter(t, g)

	m := newTestModels(t)

	url := "https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf"

	if _, err := m.downloadSplits(context.Background(), testLog, []string{url}, "", "", nil, false); err != nil {
		t.Fatalf("first downloadSplits: %v", err)
	}

	callsBefore := len(g.calls)

	// An unchanged installed model still fetches its tiny pointer, but
	// must not transfer the model body again.
	if _, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, []string{url}, "", CatalogDraft{}, nil, DownloadOptions{Update: true}); err != nil {
		t.Fatalf("second downloadSplits: %v", err)
	}

	if calls := g.calls[callsBefore:]; len(calls) != 1 || !strings.Contains(calls[0], "/raw/main/") {
		t.Errorf("unchanged pull requests: got %v, want only the upstream pointer", calls)
	}
}

func TestDownloadUpdatePreservesInstalledFileOnFailure(t *testing.T) {
	const source = "https://huggingface.co/test/repo/resolve/main/model-Q8_0.gguf"
	const key = "/test/repo/resolve/main/model-Q8_0.gguf"
	old := []byte("original model weights")
	updated := []byte("replaced model weights")
	g := &fakeGetter{contents: map[string][]byte{key: old}}
	withFakeGetter(t, g)
	m := newTestModels(t)
	mp, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, []string{source}, "", CatalogDraft{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	file := mp.ModelFiles[0]
	pointer, err := os.ReadFile(artifactDigestPath(file))
	if err != nil {
		t.Fatal(err)
	}
	g.contents[key] = updated
	for _, failure := range []string{"network", "integrity"} {
		t.Run(failure, func(t *testing.T) {
			switch failure {
			case "network":
				g.failOnURLSubstr = map[string]error{"/resolve/": errors.New("transfer failed")}
			case "integrity":
				g.failOnURLSubstr = nil
				g.truncateBytes = map[string]int{source: 5}
			}
			if _, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, []string{source}, "", CatalogDraft{}, nil, DownloadOptions{Update: true}); err == nil {
				t.Fatal("failed update: got nil, want an error")
			}
			for _, artifact := range []struct {
				file string
				want []byte
			}{{file, old}, {artifactDigestPath(file), pointer}} {
				got, err := os.ReadFile(artifact.file)
				if err != nil || !bytes.Equal(got, artifact.want) {
					t.Errorf("failed update changed %s: got %q, %v, want %q", artifact.file, got, err, artifact.want)
				}
			}
		})
	}
	g.failOnURLSubstr, g.truncateBytes = nil, nil
	if _, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, []string{source}, "", CatalogDraft{}, nil, DownloadOptions{Update: true}); err != nil {
		t.Fatalf("retry update: %v", err)
	}
	got, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(got, updated) {
		t.Errorf("retried update: got %q, %v, want %q", got, err, updated)
	}
}

func TestDownloadPinnedRevisionDoesNotFollowMain(t *testing.T) {
	const revision = "0123456789abcdef0123456789abcdef01234567"
	const key = "/test/repo/resolve/" + revision + "/model-Q8_0.gguf"
	const mainKey = "/test/repo/resolve/main/model-Q8_0.gguf"
	pinned := []byte("pinned weights")
	g := &fakeGetter{contents: map[string][]byte{key: pinned, mainKey: pinned}}
	withFakeGetter(t, g)
	m := newTestModels(t)
	urls := []string{"https://huggingface.co" + key}
	mp, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, urls, "", CatalogDraft{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	g.contents[mainKey] = []byte("newest weights")
	before := len(g.calls)
	if _, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, urls, "", CatalogDraft{}, nil, DownloadOptions{Update: true}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(mp.ModelFiles[0])
	if err != nil || !bytes.Equal(got, pinned) {
		t.Errorf("pinned model: got %q, %v, want %q", got, err, pinned)
	}
	for _, call := range g.calls[before:] {
		if strings.Contains(call, "/main/") || strings.Contains(call, "/resolve/") {
			t.Errorf("pinned pull fetched unrequested content: %s", call)
		}
	}
}

func TestDownloadSplits_IndexStale_FileDeleted(t *testing.T) {
	body := []byte("body-for-stale-test\n")
	g := &fakeGetter{
		contents: map[string][]byte{
			"/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf": body,
		},
	}
	withFakeGetter(t, g)

	m := newTestModels(t)

	url := "https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf"

	mp, err := m.downloadSplits(context.Background(), testLog, []string{url}, "", "", nil, false)
	if err != nil {
		t.Fatalf("first downloadSplits: %v", err)
	}

	// Delete the model file from disk — index still says validated.
	if err := os.Remove(mp.ModelFiles[0]); err != nil {
		t.Fatalf("rm model: %v", err)
	}

	callsBefore := len(g.calls)

	if _, err := m.downloadSplits(context.Background(), testLog, []string{url}, "", "", nil, false); err != nil {
		t.Fatalf("second downloadSplits: %v", err)
	}

	if len(g.calls) == callsBefore {
		t.Error("expected re-download after on-disk file removed; got no new fake-getter calls")
	}
}

func TestDownloadProjectionAfterNetworkProbeFailure(t *testing.T) {
	blockDraftTestNetwork(t)
	t.Setenv("KRONK_SKIP_NETWORK_CHECK", "true")

	file := filepath.Join(t.TempDir(), "model.gguf")
	writeCatalogTestGGUF(t, file, nil)
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const modelURL = "https://huggingface.co/provider/family/resolve/main/model-Q8_0.gguf"
	const projURL = "https://huggingface.co/provider/family/resolve/main/mmproj-F16.gguf"
	projection := []byte("projection bytes")
	g := &fakeGetter{contents: map[string][]byte{
		"/provider/family/resolve/main/model-Q8_0.gguf": body,
		"/provider/family/resolve/main/mmproj-F16.gguf": projection,
	}}
	withFakeGetter(t, g)
	var modelDownloaded bool
	hasNetworkFn = func() bool { return !modelDownloaded }
	downloadFn = func(ctx context.Context, src, dest string, progress downloader.ProgressFunc, interval int64) (bool, error) {
		downloaded, err := g.download(ctx, src, dest, progress, interval)
		if strings.HasPrefix(src, modelURL) {
			modelDownloaded = true
		}
		return downloaded, err
	}

	m := newTestModels(t)
	mp, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, []string{modelURL}, projURL, CatalogDraft{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(mp.ProjFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, projection) {
		t.Fatalf("projection: got %q, want %q", got, projection)
	}
	if err := checkModelStrict(t.Context(), testLog, mp.ProjFile); err != nil {
		t.Fatalf("projection integrity: %v", err)
	}
}

func TestDownload_MissingCompanion_ReDownloads(t *testing.T) {
	// Fail on any real HTTP connection, even in best-effort enrichment paths
	// whose errors would otherwise be logged and swallowed.
	previousTransport := http.DefaultTransport
	http.DefaultTransport = &http.Transport{
		DialContext: func(_ context.Context, _ string, addr string) (net.Conn, error) {
			t.Errorf("unexpected network connection to %s", addr)
			return nil, errors.New("network disabled in test")
		},
	}
	t.Cleanup(func() { http.DefaultTransport = previousTransport })

	t.Setenv("KRONK_SKIP_NETWORK_CHECK", "true")

	// Enrichment reads the model's local GGUF header. Invalid placeholder
	// bytes would trigger its remote-header fallback despite the fake getter.
	file := filepath.Join(t.TempDir(), "model.gguf")
	writeCatalogTestGGUF(t, file, nil)
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	g := &fakeGetter{
		contents: map[string][]byte{
			"/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/gemma-4-26B-A4B-it-UD-Q4_K_M.gguf": body,
			"/unsloth/gemma-4-26B-A4B-it-GGUF/resolve/main/mmproj-F16.gguf":                   []byte("proj-body-bytes\n"),
			"/ggml-org/gemma-4-26B-A4B-it-GGUF/resolve/main/mtp-gemma-4-26B-A4B-it.gguf":      []byte("mtp-drafter-bytes\n"),
		},
	}
	withFakeGetter(t, g)

	m := newTestModels(t)

	// Seed the resolver catalog so Download resolves from cache without an
	// HF round-trip. The entry carries the source projection name and an
	// explicit cross-repository MTP URL, so no repair search is needed.
	catalogDir := filepath.Join(m.BasePath(), "catalog")
	if err := os.MkdirAll(catalogDir, 0o755); err != nil {
		t.Fatalf("mkdir catalog: %v", err)
	}
	mustWriteFile(t, filepath.Join(catalogDir, "catalog.yaml"), `version: 3
models:
  unsloth/gemma-4-26B-A4B-it-UD-Q4_K_M:
    provider: unsloth
    family: gemma-4-26B-A4B-it-GGUF
    revision: main
    files:
      - gemma-4-26B-A4B-it-UD-Q4_K_M.gguf
    mmproj: mmproj-gemma-4-26B-A4B-it-UD-Q4_K_M.gguf
    mmproj_orig: mmproj-F16.gguf
    draft:
      method: mtp
      file: mtp-gemma-4-26B-A4B-it-UD-Q4_K_M.gguf
      original: mtp-gemma-4-26B-A4B-it.gguf
      url: https://huggingface.co/ggml-org/gemma-4-26B-A4B-it-GGUF/resolve/main/mtp-gemma-4-26B-A4B-it.gguf
    draft_checked: true
`)

	canonical := "unsloth/gemma-4-26B-A4B-it-UD-Q4_K_M"

	// First pull installs the model body, projection, and MTP drafter.
	mp, err := m.Download(context.Background(), testLog, canonical)
	if err != nil {
		t.Fatalf("first Download: %v", err)
	}
	if mp.ProjFile == "" || mp.MTPFile == "" {
		t.Fatalf("first Download did not install companions: proj=%q mtp=%q", mp.ProjFile, mp.MTPFile)
	}
	for _, f := range []string{mp.ModelFiles[0], mp.ProjFile, mp.MTPFile} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("expected %s on disk after first pull: %v", filepath.Base(f), err)
		}
	}

	// Regression: the user deletes only the companion files; the model body
	// stays. A second pull must NOT short-circuit on "already installed" —
	// it has to notice the catalog-tracked companions are gone and re-fetch.
	if err := os.Remove(mp.ProjFile); err != nil {
		t.Fatalf("rm proj: %v", err)
	}
	if err := os.Remove(mp.MTPFile); err != nil {
		t.Fatalf("rm mtp: %v", err)
	}
	if err := os.Remove(artifactDigestPath(mp.ProjFile)); err != nil {
		t.Fatalf("rm proj sha: %v", err)
	}
	if err := os.Remove(artifactDigestPath(mp.MTPFile)); err != nil {
		t.Fatalf("rm mtp sha: %v", err)
	}

	callsBefore := len(g.calls)

	mp2, err := m.Download(context.Background(), testLog, canonical)
	if err != nil {
		t.Fatalf("second Download: %v", err)
	}

	if len(g.calls) == callsBefore {
		t.Fatal("expected re-download of missing companions; got no new fake-getter calls")
	}

	if _, err := os.Stat(mp2.ProjFile); err != nil {
		t.Errorf("projection not restored after re-download: %v", err)
	}
	if _, err := os.Stat(mp2.MTPFile); err != nil {
		t.Errorf("mtp drafter not restored after re-download: %v", err)
	}

	catalog := loadResolved(t, filepath.Join(catalogDir, "catalog.yaml"))
	if got := catalog.Models[canonical].Draft.URL; got != "https://huggingface.co/ggml-org/gemma-4-26B-A4B-it-GGUF/resolve/main/mtp-gemma-4-26B-A4B-it.gguf" {
		t.Errorf("MTPURL = %q, want cross-repository companion URL preserved", got)
	}
}

// =============================================================================
// pull — oversized destination handling

// TestPullBody_RemovesOversizedDestination covers the one state the getter
// cannot recover from: a body longer than its sha pointer's size, which the
// getter returns untouched, so it fails its size check until pull clears it.
func TestPullBody_RemovesOversizedDestination(t *testing.T) {
	body := []byte("body-bytes-for-Qwen3-0.6B-Q8_0\n")
	rawURL := "https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf"

	m := newTestModels(t)

	loc, err := newLocator(rawURL)
	if err != nil {
		t.Fatalf("newLocator: %v", err)
	}

	destFile := loc.ModelPath(m)
	shaFile := filepath.Join(filepath.Dir(destFile), "sha", filepath.Base(destFile))

	if err := os.MkdirAll(filepath.Dir(shaFile), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(shaFile, makeShaPointer(body), 0o644); err != nil {
		t.Fatalf("write sha pointer: %v", err)
	}

	// Two writers appending into one destination: the pointer says len(body),
	// the file holds twice that.
	if err := os.WriteFile(destFile, append(append([]byte(nil), body...), body...), 0o644); err != nil {
		t.Fatalf("write oversized body: %v", err)
	}

	var sawDestination bool

	prevD, prevN := downloadFn, hasNetworkFn
	downloadFn = func(ctx context.Context, src string, dest string, p downloader.ProgressFunc, interval int64) (bool, error) {
		_, err := os.Stat(destFile)
		sawDestination = err == nil

		return true, nil
	}
	hasNetworkFn = func() bool { return true }

	t.Cleanup(func() {
		downloadFn = prevD
		hasNetworkFn = prevN
	})

	if _, _, err := m.pull(context.Background(), loc, pullBody, nil); err != nil {
		t.Fatalf("pull: %v", err)
	}

	if sawDestination {
		t.Error("oversized body survived into the download; want it removed so the pull refetches from scratch")
	}
}

func TestNewLocatorRejectsModelDirectoryTraversal(t *testing.T) {
	tests := []string{
		"https://huggingface.co/../../resolve/main/model.gguf",
		"https://huggingface.co/%2e%2e/%2e%2e/resolve/main/model.gguf",
	}

	for _, rawURL := range tests {
		t.Run(rawURL, func(t *testing.T) {
			if _, err := newLocator(rawURL); err == nil {
				t.Fatalf("newLocator(%q): expected invalid model directory error", rawURL)
			}
		})
	}

	const mirrorURL = "http://kronk-peer.local/download/owner/repo/resolve/main/model.gguf"
	if _, err := newLocator(mirrorURL); err != nil {
		t.Fatalf("newLocator(%q): %v", mirrorURL, err)
	}
}

// TestRemoveOversizedBody_KeepsEverythingElse pins the states that survive: a
// short file is what resume is for, and no readable pointer means no size.
func TestRemoveOversizedBody_KeepsEverythingElse(t *testing.T) {
	body := []byte("body-bytes-for-Qwen3-0.6B-Q8_0\n")

	tests := []struct {
		name    string
		content []byte
		pointer []byte
		want    bool // file still on disk after the call
	}{
		{"short", body[:10], makeShaPointer(body), true},
		{"exact", body, makeShaPointer(body), true},
		{"oversized", append(append([]byte(nil), body...), 'x'), makeShaPointer(body), false},
		{"no pointer", append(append([]byte(nil), body...), 'x'), nil, true},
		{"garbled pointer", append(append([]byte(nil), body...), 'x'), []byte("not a pointer\n"), true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			destFile := filepath.Join(dir, "Qwen3-0.6B-Q8_0.gguf")
			shaFile := filepath.Join(dir, "sha", filepath.Base(destFile))

			if err := os.MkdirAll(filepath.Dir(shaFile), 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if test.pointer != nil {
				if err := os.WriteFile(shaFile, test.pointer, 0o644); err != nil {
					t.Fatalf("write sha pointer: %v", err)
				}
			}
			if err := os.WriteFile(destFile, test.content, 0o644); err != nil {
				t.Fatalf("write body: %v", err)
			}

			if err := removeOversizedBody(destFile, shaFile); err != nil {
				t.Fatalf("removeOversizedBody: %v", err)
			}

			_, err := os.Stat(destFile)
			if got := err == nil; got != test.want {
				t.Errorf("body on disk = %v, want %v", got, test.want)
			}
		})
	}

	// An absent destination is the cold-pull case and must not be an error.
	absent := filepath.Join(t.TempDir(), "absent.gguf")
	if err := removeOversizedBody(absent, artifactDigestPath(absent)); err != nil {
		t.Errorf("removeOversizedBody on a missing file: %v", err)
	}
}

// TestDownloadSplits_OversizedCompanionLeftover is the companion half of the
// same brick: an oversized upstream-named leftover is handed back untouched
// and, unless cleared, renamed over the canonical name to fail its sha check.
func TestDownloadSplits_OversizedCompanionLeftover(t *testing.T) {
	body := []byte("body-bytes-for-Qwen3-VL-Q8_0\n")
	proj := []byte("proj-bytes-for-Qwen3-VL-Q8_0\n")

	g := &fakeGetter{
		contents: map[string][]byte{
			"/Qwen/Qwen3-VL-GGUF/resolve/main/Qwen3-VL-Q8_0.gguf": body,
			"/Qwen/Qwen3-VL-GGUF/resolve/main/mmproj-F16.gguf":    proj,
		},
	}
	withFakeGetter(t, g)

	m := newTestModels(t)
	dir := filepath.Join(m.modelsPath, "Qwen", "Qwen3-VL-GGUF")
	leftover := filepath.Join(dir, "mmproj-F16.gguf")

	if err := os.MkdirAll(filepath.Join(dir, "sha"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(leftover, append(append([]byte(nil), proj...), proj...), 0o644); err != nil {
		t.Fatalf("write oversized leftover: %v", err)
	}

	// The state a killed run leaves: the pointer reached its canonical name,
	// the body did not, so the leftover is measurable against that pointer.
	canonicalSha := filepath.Join(dir, "sha", "mmproj-Qwen3-VL-Q8_0.gguf")
	if err := os.WriteFile(canonicalSha, makeShaPointer(proj), 0o644); err != nil {
		t.Fatalf("write canonical sha pointer: %v", err)
	}

	// The fake getter always writes; go-getter does not. Stand in for it on
	// the one URL that matters: an at-or-past-length destination is left be.
	pull := downloadFn
	downloadFn = func(ctx context.Context, src string, dest string, p downloader.ProgressFunc, interval int64) (bool, error) {
		if strings.Contains(src, "mmproj-F16.gguf") && !strings.Contains(src, "/raw/") {
			if fi, err := os.Stat(leftover); err == nil && fi.Size() >= int64(len(proj)) {
				return false, nil
			}
		}

		return pull(ctx, src, dest, p, interval)
	}

	mp, err := m.downloadSplits(
		context.Background(), testLog,
		[]string{"https://huggingface.co/Qwen/Qwen3-VL-GGUF/resolve/main/Qwen3-VL-Q8_0.gguf"},
		"https://huggingface.co/Qwen/Qwen3-VL-GGUF/resolve/main/mmproj-F16.gguf",
		"",
		nil,
		false,
	)
	if err != nil {
		t.Fatalf("downloadSplits: %v", err)
	}

	got, err := os.ReadFile(mp.ProjFile)
	if err != nil {
		t.Fatalf("read proj file: %v", err)
	}
	if !bytes.Equal(got, proj) {
		t.Errorf("proj file = %q, want %q", got, proj)
	}
}

// =============================================================================
// adopt-or-download decisions — unverifiable is not verified

// TestDownloadCompanion_ReuseByURLNameRequiresPointer covers the reuse
// shortcut in tryReuseCompanionFromURLName: the pointer beside an
// upstream-named leftover is copied only if one exists, so an unverifiable
// leftover must not be adopted — while a verifiable one still short-circuits.
func TestDownloadCompanion_ReuseByURLNameRequiresPointer(t *testing.T) {
	proj := []byte("proj-bytes-for-Qwen3-VL-Q8_0\n")

	const (
		projURL  = "https://huggingface.co/Qwen/Qwen3-VL-GGUF/resolve/main/mmproj-F16.gguf"
		projPath = "/Qwen/Qwen3-VL-GGUF/resolve/main/mmproj-F16.gguf"
	)

	tests := []struct {
		name         string
		leftover     []byte
		pointer      []byte // written beside the leftover under its upstream name; nil = none
		wantBodyPull bool
	}{
		{
			name:         "no pointer to verify against",
			leftover:     bytes.Repeat([]byte("x"), 2*len(proj)),
			pointer:      nil,
			wantBodyPull: true,
		},
		{
			name:         "pointer describes different bytes",
			leftover:     bytes.Repeat([]byte("x"), len(proj)),
			pointer:      makeShaPointer([]byte("a different companion\n")),
			wantBodyPull: true,
		},
		{
			name:         "verifiable leftover is reused",
			leftover:     proj,
			pointer:      makeShaPointer(proj),
			wantBodyPull: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := &fakeGetter{contents: map[string][]byte{projPath: proj}}
			withFakeGetter(t, g)

			m := newTestModels(t)
			dir := filepath.Join(m.modelsPath, "Qwen", "Qwen3-VL-GGUF")
			if err := os.MkdirAll(filepath.Join(dir, "sha"), 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}

			// The state a killed pull leaves: the companion under its
			// upstream name, with or without a pointer beside it.
			if err := os.WriteFile(filepath.Join(dir, "mmproj-F16.gguf"), test.leftover, 0o644); err != nil {
				t.Fatalf("write leftover: %v", err)
			}
			if test.pointer != nil {
				if err := os.WriteFile(filepath.Join(dir, "sha", "mmproj-F16.gguf"), test.pointer, 0o644); err != nil {
					t.Fatalf("write leftover pointer: %v", err)
				}
			}

			loc, err := newLocator(projURL)
			if err != nil {
				t.Fatalf("newLocator: %v", err)
			}

			got, fetched, err := m.downloadCompanion(context.Background(), testLog, loc, filepath.Join(dir, "Qwen3-VL-Q8_0.gguf"), companionProj, nil, false)
			if err != nil {
				t.Fatalf("downloadCompanion: %v", err)
			}

			if filepath.Base(got) != "mmproj-Qwen3-VL-Q8_0.gguf" {
				t.Errorf("companion path = %q, want mmproj-Qwen3-VL-Q8_0.gguf", filepath.Base(got))
			}
			if fetched != test.wantBodyPull {
				t.Errorf("fetched = %v, want %v", fetched, test.wantBodyPull)
			}

			var bodyPulls int
			for _, call := range g.calls {
				if strings.Contains(call, "mmproj-F16.gguf") && !strings.Contains(call, "/raw/") {
					bodyPulls++
				}
			}
			if (bodyPulls > 0) != test.wantBodyPull {
				t.Errorf("body pulls = %d, want any = %v (calls: %v)", bodyPulls, test.wantBodyPull, g.calls)
			}

			// Whatever route was taken, the installed companion must be the
			// upstream file, never the unverifiable leftover.
			content, err := os.ReadFile(got)
			if err != nil {
				t.Fatalf("read companion: %v", err)
			}
			if !bytes.Equal(content, proj) {
				t.Errorf("companion content = %q, want %q", content, proj)
			}
		})
	}
}

// TestDownloadModelFile_UnverifiableBodyIsNotAdopted pins the same rule for
// the model body: the getter leaves a complete-looking destination untouched,
// so with no pointer on disk to check it against the pull must fail — there
// is no reuse shortcut to fall through to here.
func TestDownloadModelFile_UnverifiableBodyIsNotAdopted(t *testing.T) {
	body := []byte("body-bytes-for-Qwen3-0.6B-Q8_0\n")
	leftover := bytes.Repeat([]byte("x"), len(body))

	const (
		modelURL  = "https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf"
		modelPath = "/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf"
	)

	g := &fakeGetter{contents: map[string][]byte{modelPath: body}}
	withFakeGetter(t, g)

	m := newTestModels(t)
	dir := filepath.Join(m.modelsPath, "Qwen", "Qwen3-0.6B-GGUF")
	destFile := filepath.Join(dir, "Qwen3-0.6B-Q8_0.gguf")

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(destFile, leftover, 0o644); err != nil {
		t.Fatalf("write leftover body: %v", err)
	}

	// Stand in for the getter's "nothing to transfer" on both artifacts: no
	// pointer reaches disk, and the body already there is left as found.
	pull := downloadFn
	downloadFn = func(ctx context.Context, src string, dest string, p downloader.ProgressFunc, interval int64) (bool, error) {
		if strings.Contains(src, "/raw/") {
			return false, nil
		}
		if _, err := os.Stat(destFile); err == nil {
			return false, nil
		}

		return pull(ctx, src, dest, p, interval)
	}
	t.Cleanup(func() { downloadFn = pull })

	if _, err := m.downloadSplits(context.Background(), testLog, []string{modelURL}, "", "", nil, false); err == nil {
		t.Fatal("downloadSplits: got nil, want a failure — nothing on disk could verify the model body")
	}

	if _, mp, found := lookupIndex(m.loadIndex(), canonicalID("Qwen", "Qwen3-0.6B-Q8_0")); found && mp.Validated {
		t.Error("model marked validated even though nothing verified the body on disk")
	}
}

// TestDownloadCompanion_ReuseBySHAStillShortCircuits guards the two reuse
// decisions in tryReuseCompanionFromSHA: a matching pointer is at the
// canonical path either already (in-place adopt) or by the copy before the
// check (cross-id), so going strict may not cost a body download here.
func TestDownloadCompanion_ReuseBySHAStillShortCircuits(t *testing.T) {
	proj := []byte("proj-bytes-shared-across-quants\n")

	const (
		projURL  = "https://huggingface.co/Qwen/Qwen3-VL-GGUF/resolve/main/mmproj-F16.gguf"
		projPath = "/Qwen/Qwen3-VL-GGUF/resolve/main/mmproj-F16.gguf"
	)

	tests := []struct {
		name         string
		existingName string
	}{
		{"cross-id copy", "mmproj-Qwen3-VL-Q4_K_M.gguf"},
		{"adopt in place", "mmproj-Qwen3-VL-Q8_0.gguf"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g := &fakeGetter{contents: map[string][]byte{projPath: proj}}
			withFakeGetter(t, g)

			m := newTestModels(t)
			dir := filepath.Join(m.modelsPath, "Qwen", "Qwen3-VL-GGUF")
			if err := os.MkdirAll(filepath.Join(dir, "sha"), 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}

			// The identical companion, already installed and verifiable,
			// under another quant's id or under this one's.
			if err := os.WriteFile(filepath.Join(dir, test.existingName), proj, 0o644); err != nil {
				t.Fatalf("write existing companion: %v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, "sha", test.existingName), makeShaPointer(proj), 0o644); err != nil {
				t.Fatalf("write existing pointer: %v", err)
			}

			loc, err := newLocator(projURL)
			if err != nil {
				t.Fatalf("newLocator: %v", err)
			}

			got, fetched, err := m.downloadCompanion(context.Background(), testLog, loc, filepath.Join(dir, "Qwen3-VL-Q8_0.gguf"), companionProj, nil, false)
			if err != nil {
				t.Fatalf("downloadCompanion: %v", err)
			}

			if fetched {
				t.Error("fetched = true, want false — the companion on disk matches the upstream pointer")
			}
			for _, call := range g.calls {
				if strings.Contains(call, "mmproj-F16.gguf") && !strings.Contains(call, "/raw/") {
					t.Errorf("companion body was pulled despite a verifiable local match (calls: %v)", g.calls)
				}
			}

			content, err := os.ReadFile(got)
			if err != nil {
				t.Fatalf("read companion: %v", err)
			}
			if !bytes.Equal(content, proj) {
				t.Errorf("companion content = %q, want %q", content, proj)
			}
			if _, err := os.Stat(filepath.Join(dir, "sha", "mmproj-Qwen3-VL-Q8_0.gguf")); err != nil {
				t.Errorf("canonical sha pointer missing after reuse: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "sha", "mmproj-F16.gguf")); err == nil {
				t.Error("upstream-named sha pointer left behind after a verified reuse")
			}
		})
	}
}

func TestTryReuseCompanionFromURLNameAdoptsDestinationInPlace(t *testing.T) {
	body := []byte("projection")
	m := newTestModels(t)
	dir := filepath.Join(m.modelsPath, "provider", "family")
	if err := os.MkdirAll(filepath.Join(dir, "sha"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	const rawURL = "https://huggingface.co/provider/family/resolve/main/mmproj-model.gguf"
	loc, err := newLocator(rawURL)
	if err != nil {
		t.Fatalf("newLocator: %v", err)
	}
	dest := filepath.Join(dir, "mmproj-model.gguf")
	if err := os.WriteFile(dest, body, 0o644); err != nil {
		t.Fatalf("WriteFile companion: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sha", filepath.Base(dest)), makeShaPointer(body), 0o644); err != nil {
		t.Fatalf("WriteFile pointer: %v", err)
	}

	got, hit, err := m.tryReuseCompanionFromURLName(t.Context(), testLog, companionProj, loc, dest)
	if err != nil {
		t.Fatalf("tryReuseCompanionFromURLName: %v", err)
	}
	if !hit || got != dest {
		t.Fatalf("reuse result: got path %q hit %t, want path %q hit true", got, hit, dest)
	}
	content, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("ReadFile companion: %v", err)
	}
	if !bytes.Equal(content, body) {
		t.Errorf("companion: got %q, want %q", content, body)
	}
}

func TestSHAPointerDownloadsUseRequestContext(t *testing.T) {
	const rawURL = "https://huggingface.co/provider/family/resolve/main/model.gguf"
	loc, err := newLocator(rawURL)
	if err != nil {
		t.Fatalf("newLocator: %v", err)
	}

	prevD, prevN := downloadFn, hasNetworkFn
	hasNetworkFn = func() bool { return true }
	downloadFn = func(ctx context.Context, _ string, _ string, _ downloader.ProgressFunc, _ int64) (bool, error) {
		return false, ctx.Err()
	}
	t.Cleanup(func() {
		downloadFn = prevD
		hasNetworkFn = prevN
	})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m := newTestModels(t)

	if _, _, err := m.downloadModelFile(ctx, testLog, loc, nil, false); !errors.Is(err, context.Canceled) {
		t.Errorf("downloadModelFile: got %v, want context.Canceled", err)
	}
	modelFile := filepath.Join(m.modelsPath, "provider", "family", "model.gguf")
	if _, _, err := m.downloadCompanion(ctx, testLog, loc, modelFile, companionProj, nil, false); !errors.Is(err, context.Canceled) {
		t.Errorf("downloadCompanion: got %v, want context.Canceled", err)
	}
}
