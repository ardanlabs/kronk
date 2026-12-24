package models

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

func blockDraftTestNetwork(t *testing.T) {
	t.Helper()
	previous := http.DefaultTransport
	transport := &http.Transport{DialContext: func(_ context.Context, _, address string) (net.Conn, error) {
		t.Errorf("unexpected real network connection to %s", address)
		return nil, errors.New("test network blocked")
	}}
	http.DefaultTransport = transport
	t.Cleanup(func() { transport.CloseIdleConnections(); http.DefaultTransport = previous })
}

func TestCompanionDiscoveryAndDownload(t *testing.T) {
	blockDraftTestNetwork(t)
	t.Setenv("KRONK_SKIP_NETWORK_CHECK", "true")
	for _, tt := range []struct {
		name       string
		source     string
		modelID    string
		directory  string
		companions []string
		method     DraftMethod
		original   string
	}{
		{
			name: "same directory", companions: []string{"dspark-Inkling-2-Mini-Q8_0.gguf"},
			method: DraftMethodDSpark, original: "dspark-Inkling-2-Mini-Q8_0.gguf",
		},
		{
			name: "nested mainline format", directory: "Mainline_Support/",
			companions: []string{"dspark-Inkling-2-Mini-Q8_0.gguf", "Mainline_Support/dspark-Inkling-2-Mini-Q8_0.gguf_file"},
			method:     DraftMethodDSpark, original: "Mainline_Support/dspark-Inkling-2-Mini-Q8_0.gguf_file",
		},
		{
			name: "tag excludes drafter and prefers Q8", source: "target/repo:IQ4_NL",
			companions: []string{"dspark-Inkling-2-Mini-IQ4_NL.gguf", "dspark-Inkling-2-Mini-Q8_0.gguf", "dspark-Inkling-2-Mini-BF16.gguf"},
			method:     DraftMethodDSpark, original: "dspark-Inkling-2-Mini-Q8_0.gguf",
		},
		{
			name: "different family", companions: []string{"dspark-Other-Model-Q8_0.gguf"},
		},
		{
			name: "different directory", companions: []string{"dspark/dspark-Inkling-2-Mini-Q8_0.gguf"},
		},
		{
			name: "existing MTP preference", companions: []string{"dspark-Inkling-2-Mini-Q8_0.gguf", "mtp-Inkling-2-Mini-Q8_0.gguf"},
			method: DraftMethodMTP, original: "mtp-Inkling-2-Mini-Q8_0.gguf",
		},
		{
			name: "explicit drafter is standalone", modelID: "dspark-Inkling-2-Mini-Q8_0",
		},
		{
			name: "DFlash2 same directory", companions: []string{"dflash2-Inkling-2-Mini-BF16.gguf"},
			method: DraftMethodDFlash2, original: "dflash2-Inkling-2-Mini-BF16.gguf",
		},
		{
			name: "DFlash2 tagged selection", source: "target/repo:IQ4_NL",
			companions: []string{"dflash2-Inkling-2-Mini-IQ4_NL.gguf", "dflash2-Inkling-2-Mini-Q8_0.gguf"},
			method:     DraftMethodDFlash2, original: "dflash2-Inkling-2-Mini-Q8_0.gguf",
		},
		{
			name: "DFlash2 nested format", directory: "nested/",
			companions: []string{"dflash2-Inkling-2-Mini-Q8_0.gguf", "nested/dflash2-Inkling-2-Mini-BF16.gguf_file"},
			method:     DraftMethodDFlash2, original: "nested/dflash2-Inkling-2-Mini-BF16.gguf_file",
		},
		{
			name: "DFlash2 different family", companions: []string{"dflash2-Other-Model-BF16.gguf"},
		},
		{
			name: "DFlash2 different directory", companions: []string{"nested/dflash2-Inkling-2-Mini-BF16.gguf"},
		},
		{
			name: "Muse Glimmer 1.5 prefers nested DFlash2 Q8", modelID: "Muse-Glimmer-1.5-30B-Q8_0",
			companions: []string{
				"dflash-Muse-Glimmer-1.5-30B-Q4_K_M.gguf",
				"dflash/dflash-Muse-Glimmer-1.5-30B-BF16.gguf",
				"dflash/dflash-Muse-Glimmer-1.5-30B-Q8_0.gguf",
			},
			method: DraftMethodDFlash2, original: "dflash/dflash-Muse-Glimmer-1.5-30B-Q8_0.gguf",
		},
		{
			name: "Muse Glimmer 1.5 tag excludes draft", modelID: "Muse-Glimmer-1.5-30B-Q8_0", source: "target/repo:Q8_0",
			companions: []string{"dflash/dflash-Muse-Glimmer-1.5-30B-Q8_0.gguf"},
			method:     DraftMethodDFlash2, original: "dflash/dflash-Muse-Glimmer-1.5-30B-Q8_0.gguf",
		},
		{
			name: "Muse excludes unrelated directories and earlier DFlash", modelID: "Muse-Glimmer-1.5-30B-Q8_0",
			companions: []string{"other/dflash-Muse-Glimmer-1.5-30B-Q8_0.gguf", "dflash/dflash-Muse-Glimmer-30B-Q8_0.gguf"},
		},
		{
			name: "original Muse DFlash is not DFlash2", modelID: "Muse-Glimmer-30B-Q8_0",
			companions: []string{"dflash-Muse-Glimmer-30B-Q4_K_M.gguf"},
		},
		{
			name:       "DFlash2 before DSpark even when DSpark has Q8",
			companions: []string{"dspark-Inkling-2-Mini-Q8_0.gguf", "dflash2-Inkling-2-Mini-BF16.gguf"},
			method:     DraftMethodDFlash2, original: "dflash2-Inkling-2-Mini-BF16.gguf",
		},
		{
			name:       "DFlash2 preserves MTP preference",
			companions: []string{"dspark-Inkling-2-Mini-Q8_0.gguf", "dflash2-Inkling-2-Mini-BF16.gguf", "mtp-Inkling-2-Mini-Q8_0.gguf"},
			method:     DraftMethodMTP, original: "mtp-Inkling-2-Mini-Q8_0.gguf",
		},
		{
			name: "explicit DFlash2 is standalone", modelID: "dflash2-Inkling-2-Mini-BF16",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			modelID := "Inkling-2-Mini-IQ4_NL"
			if tt.modelID != "" {
				modelID = tt.modelID
			}
			source := "target/" + modelID
			if tt.source != "" {
				source = tt.source
			}
			target := tt.directory + modelID + ".gguf"
			siblings := append(append([]string{}, tt.companions...), target)
			modelFile := filepath.Join(t.TempDir(), "model.gguf")
			writeCatalogTestGGUF(t, modelFile, nil)
			body, err := os.ReadFile(modelFile)
			if err != nil {
				t.Fatal(err)
			}
			contents := map[string][]byte{"/target/repo/resolve/main/" + target: body}
			if tt.original != "" {
				contents["/target/repo/resolve/main/"+tt.original] = []byte("tiny discovered draft")
			}
			withFakeGetter(t, &fakeGetter{contents: contents})
			m := newTestModels(t)
			if err := m.CacheGGUFHeadFromFile("target", "repo", modelID, modelFile); err != nil {
				t.Fatal(err)
			}
			r := NewResolverWithClient(m, filepath.Join(m.BasePath(), "catalog", "catalog.yaml"), &fakeHF{
				search: map[string][]string{"target|" + stripQuantSuffix(modelID): {"target/repo"}},
				metas:  map[string][]string{"target/repo": siblings},
			})
			res, err := r.Resolve(t.Context(), source)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Files) != 1 || res.Files[0] != target || res.Draft.Method != tt.method || res.Draft.Original != tt.original {
				t.Fatalf("resolution: got %+v, want target %q, method %s, source %q", res, target, tt.method, tt.original)
			}
			if tt.original == "" {
				if res.Draft != (CatalogDraft{}) || res.DownloadDraft != "" {
					t.Fatalf("unexpected companion: %+v", res)
				}
				return
			}
			wantName := tt.method.String() + "-" + modelID + ".gguf"
			if res.Draft.File != wantName || res.DownloadDraft != "https://huggingface.co/target/repo/resolve/main/"+tt.original {
				t.Fatalf("companion source/naming: %+v", res)
			}
			mp, err := m.Download(t.Context(), testLog, res.CanonicalID)
			if err != nil {
				t.Fatal(err)
			}
			wantPath := filepath.Join(m.Path(), "target", "repo", wantName)
			if mp.DraftFile != wantPath || (mp.MTPFile != "") != (tt.method == DraftMethodMTP) {
				t.Fatalf("installed draft: got %+v, want %q with MTP only for mtp", mp, wantPath)
			}
			data, err := os.ReadFile(wantPath)
			if err != nil || string(data) != "tiny discovered draft" {
				t.Fatalf("draft content: got %q, %v", data, err)
			}
			entry, ok, err := m.CatalogEntry(res.CanonicalID)
			if err != nil || !ok || entry.Draft.Method != tt.method || entry.Draft.Original != tt.original || !entry.DraftChecked {
				t.Fatalf("persisted draft: got %+v, %t, %v", entry, ok, err)
			}
		})
	}
}

func TestGenericDraftDownloadAndRestore(t *testing.T) {
	blockDraftTestNetwork(t)
	t.Setenv("KRONK_SKIP_NETWORK_CHECK", "true")
	for _, method := range []DraftMethod{DraftMethodDSpark, DraftMethodDFlash2, DraftMethodConventional, DraftMethodMTP} {
		t.Run(method.String(), func(t *testing.T) {
			modelFile := filepath.Join(t.TempDir(), "model.gguf")
			writeCatalogTestGGUF(t, modelFile, nil)
			body, err := os.ReadFile(modelFile)
			if err != nil {
				t.Fatal(err)
			}
			g := &fakeGetter{contents: map[string][]byte{
				"/target/repo/resolve/main/model-Q4.gguf":                body,
				"/another/drafts/resolve/revision/nested/head.gguf_file": []byte("tiny draft"),
				"/target/repo/resolve/main/mmproj.gguf":                  []byte("tiny projection"),
			}}
			withFakeGetter(t, g)
			m := newTestModels(t)
			draft := CatalogDraft{Method: method, File: "custom-installed.gguf", Original: "nested/head.gguf_file",
				URL: "https://huggingface.co/another/drafts/resolve/revision/nested/head.gguf_file", Size: 10}
			r := NewResolver(m, filepath.Join(m.BasePath(), "catalog", "catalog.yaml"))
			entry := CatalogEntry{Provider: "target", Family: "repo", Revision: "main", Files: []string{"model-Q4.gguf"}, Draft: draft, DraftChecked: true}
			if err := r.Save(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{"target/model-Q4": entry}}); err != nil {
				t.Fatal(err)
			}
			mp, err := m.Download(t.Context(), testLog, "target/model-Q4")
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(m.Path(), "target", "repo", draft.File)
			if mp.DraftFile != want || (mp.MTPFile != "") != (method == DraftMethodMTP) {
				t.Fatalf("installed draft: got %+v, want %q with MTP only for mtp", mp, want)
			}
			indexed, err := m.FullPath("target/model-Q4")
			if err != nil || indexed.DraftFile != want || indexed.MTPFile != mp.MTPFile {
				t.Fatalf("index: got %+v, %v", indexed, err)
			}
			files, err := m.Files()
			if err != nil || len(files) != 1 {
				t.Fatalf("draft indexed as standalone model: got %+v, %v", files, err)
			}
			inventory, err := m.IntegrityFor("target/model-Q4")
			if err != nil || !inventory.Verified || len(inventory.Artifacts) != 2 {
				t.Fatalf("integrity: got %+v, %v", inventory, err)
			}
			res, err := m.ResolveSource(t.Context(), "target/model-Q4")
			if err != nil || res.LocalDraft != want || res.DownloadDraft != draft.URL || res.VerifyLocal() != nil {
				t.Fatalf("resolution: got %+v, %v", res, err)
			}
			if err := os.Remove(want); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(artifactDigestPath(want)); err != nil {
				t.Fatal(err)
			}
			if err := m.BuildIndex(testLog, true); err != nil {
				t.Fatal(err)
			}
			missing, err := m.FullPath("target/model-Q4")
			if err != nil || missing.Validated {
				t.Fatalf("missing draft remained validated: got %+v, %v", missing, err)
			}
			previousNetwork := hasNetworkFn
			hasNetworkFn = func() bool { return false }
			_, offlineErr := m.Download(t.Context(), testLog, "target/model-Q4")
			hasNetworkFn = previousNetwork
			if offlineErr == nil {
				t.Fatal("offline download accepted a missing draft")
			}
			if _, err := m.Download(t.Context(), testLog, "target/model-Q4"); err != nil {
				t.Fatalf("restore missing companion: %v", err)
			}
			if err := checkModelStrict(t.Context(), testLog, want); err != nil {
				t.Fatal(err)
			}
			// The projection override uses the public generic API and must not
			// reinterpret a DSpark/DFlash2/conventional companion as MTP.
			mp, err = m.DownloadDraftURLsWithProgress(t.Context(), testLog,
				[]string{"https://huggingface.co/target/repo/resolve/main/model-Q4.gguf"},
				"https://huggingface.co/target/repo/resolve/main/mmproj.gguf", draft, nil)
			if err != nil || mp.DraftFile != want || (mp.MTPFile != "") != (method == DraftMethodMTP) {
				t.Fatalf("projection override: got %+v, %v", mp, err)
			}
			cat, err := r.Load()
			if err != nil || cat.Models["target/model-Q4"].Draft != draft {
				t.Fatalf("metadata refresh changed draft: got %+v, %v", cat.Models["target/model-Q4"].Draft, err)
			}
			if err := m.Remove(mp, testLog); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{want, artifactDigestPath(want), artifactVerificationPath(want)} {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("Remove left %q: %v", path, err)
				}
			}
		})
	}
}

func TestGenericDraftSummary(t *testing.T) {
	for _, method := range []DraftMethod{{}, DraftMethodMTP, DraftMethodDSpark, DraftMethodDFlash2, DraftMethodConventional} {
		t.Run(method.String(), func(t *testing.T) {
			entry := CatalogEntry{Provider: "target", Family: "repo", Files: []string{"model.gguf"}, FileSizes: []int64{100}}
			if !method.IsZero() {
				entry.Draft = CatalogDraft{Method: method, File: "head.gguf", URL: "https://huggingface.co/other/repo/resolve/main/head.gguf_file", Size: 20}
			}
			summary := NewSummary("target/model", entry, nil, nil)
			files := NewFiles(entry)
			if summary.HasDraft != !method.IsZero() || summary.HasMTP != (method == DraftMethodMTP) || summary.Draft != entry.Draft ||
				summary.Capabilities.Draft != method || summary.Capabilities.MTP != (method == DraftMethodMTP) ||
				summary.TotalSizeBytes != 100+entry.Draft.Size || files.Draft.URL != entry.Draft.URL || (files.MTP.URL != "") != (method == DraftMethodMTP) {
				t.Fatalf("summary/files: got %+v, %+v", summary, files)
			}
			data, err := json.Marshal(summary)
			if err != nil || strings.Contains(string(data), `"draft":`) != !method.IsZero() {
				t.Fatalf("draft omission: got %s, %v", data, err)
			}
		})
	}
}

func TestPinnedRefreshPreservesGenericDraft(t *testing.T) {
	for _, method := range []DraftMethod{DraftMethodDSpark, DraftMethodDFlash2} {
		t.Run(method.String(), func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "catalog.yaml")
			draft := CatalogDraft{Method: method, File: "custom.gguf", Original: "nested/head.gguf_file", URL: "https://huggingface.co/other/drafts/resolve/main/nested/head.gguf_file", Size: 20}
			r := newTestResolver(nil, file, &fakeHF{metas: map[string][]string{"target/repo": {"model-Q4.gguf", "mtp-model.gguf"}}})
			if err := r.Save(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{"target/model-Q4": {
				Provider: "target", Family: "repo", Revision: "main", Files: []string{"model-Q4.gguf"}, Draft: draft, DraftChecked: false,
			}}}); err != nil {
				t.Fatal(err)
			}
			res, err := r.resolvePinned(t.Context(), "target", "repo", "model-Q4", true)
			if err != nil || res.Draft != draft || res.DraftChecked || res.DownloadDraft != draft.URL {
				t.Fatalf("fresh resolution: got %+v, %v", res, err)
			}
			cat, err := r.Load()
			if err != nil || cat.Models["target/model-Q4"].Draft != draft || cat.Models["target/model-Q4"].DraftChecked {
				t.Fatalf("fresh persisted entry: got %+v, %v", cat, err)
			}
		})
	}
}

func TestDraftMTPCompatibilityMetadata(t *testing.T) {
	dspark := CatalogEntry{
		Draft:     CatalogDraft{Method: DraftMethodDSpark, File: "draft.gguf"},
		MTPSource: MTPSourceCompanion, Capabilities: CatalogCapabilities{MTP: true},
	}
	summary := NewSummary("owner/model", dspark, nil, nil)
	if summary.HasMTP || !summary.MTPSource.IsZero() || summary.Capabilities.MTP {
		t.Fatalf("DSpark advertised as MTP: %+v", summary)
	}
	embedded := CatalogEntry{MTPSource: MTPSourceEmbedded, Capabilities: CatalogCapabilities{MTP: true}}
	summary = NewSummary("owner/embedded", embedded, nil, nil)
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if !summary.Capabilities.MTP || summary.Capabilities.Draft != DraftMethodMTP || summary.MTPSource != MTPSourceEmbedded || summary.HasDraft || fields["draft"] != nil {
		t.Fatalf("embedded MTP advertised as a companion: %+v, %s, %v", summary, data, err)
	}
}

func TestInstalledCompanionSelectionPaths(t *testing.T) {
	for _, tt := range []struct {
		name, file string
		method     DraftMethod
		dflash2    bool
	}{
		{name: "uncataloged DSpark", file: "dspark-Inkling-2-Mini-Q8_0.gguf"},
		{name: "uncataloged DFlash2", file: "dflash2-Inkling-2-Mini-Q8_0.gguf", dflash2: true},
		{name: "MTP with DSpark", method: DraftMethodMTP, file: "dspark-Inkling-2-Mini-Q8_0.gguf"},
		{name: "cataloged DSpark", method: DraftMethodDSpark, file: "custom-companion.gguf"},
		{name: "cataloged DFlash2", method: DraftMethodDFlash2, file: "custom-companion.gguf", dflash2: true},
		{name: "catalog beats prefix", method: DraftMethodDFlash2, file: "dspark-Inkling-2-Mini-Q8_0.gguf", dflash2: true},
		{name: "conventional", method: DraftMethodConventional, file: "dspark-Inkling-2-Mini-Q8_0.gguf"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			method := tt.method
			m := newTestModels(t)
			const id = "owner/Inkling-2-Mini-Q8_0"
			dir := filepath.Join(m.Path(), "owner", "repo")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, "Inkling-2-Mini-Q8_0.gguf")
			mtp := filepath.Join(dir, "mtp-Inkling-2-Mini-Q8_0.gguf")
			companion := filepath.Join(dir, tt.file)
			if err := os.WriteFile(target, mtpTestHeader(t, 0), 0600); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{mtp, companion} {
				writeCatalogTestGGUF(t, file, nil)
			}
			if method == DraftMethodDFlash2 && tt.file == "custom-companion.gguf" {
				// Catalog selection wins even with both algorithms installed.
				writeCatalogTestGGUF(t, filepath.Join(dir, "dspark-Inkling-2-Mini-Q8_0.gguf"), nil)
			}
			if !method.IsZero() {
				file := filepath.Base(companion)
				if method == DraftMethodMTP {
					file = filepath.Base(mtp)
				}
				r := NewResolver(m, filepath.Join(m.BasePath(), "catalog", "catalog.yaml"))
				if err := r.Save(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{id: {
					Provider: "owner", Family: "repo", Files: []string{filepath.Base(target)},
					Draft: CatalogDraft{Method: method, File: file}, DraftChecked: true,
				}}}); err != nil {
					t.Fatal(err)
				}
			}
			if err := m.BuildIndex(testLog, false); err != nil {
				t.Fatal(err)
			}
			mp, err := m.FullPath(id)
			if err != nil || len(mp.ModelFiles) != 1 || mp.ModelFiles[0] != target || mp.DraftFile != companion {
				t.Fatalf("installed paths = %+v, %v", mp, err)
			}
			wantMTP := mtp
			if method == DraftMethodConventional {
				wantMTP = ""
			}
			if mp.MTPFile != wantMTP {
				t.Errorf("MTPFile = %q, want %q", mp.MTPFile, wantMTP)
			}
			files, err := m.Files()
			if err != nil || len(files) != 1 {
				t.Fatalf("companions became standalone models: %+v, %v", files, err)
			}
			for _, mode := range []model.SpeculationMode{model.SpeculationAuto, model.SpeculationDSpark, model.SpeculationDFlash2, model.SpeculationMTP} {
				cfg, err := m.KronkResolvedConfig(id, map[string]ModelConfig{id: {Speculation: mode, PtrNGpuLayers: new(-1)}})
				want := companion
				switch {
				case mode == model.SpeculationMTP, mode == model.SpeculationAuto:
					want = wantMTP
				case method == DraftMethodConventional:
					want = ""
				case mode == model.SpeculationDSpark && tt.dflash2, mode == model.SpeculationDFlash2 && !tt.dflash2:
					want = ""
					if mode == model.SpeculationDSpark && tt.file == "custom-companion.gguf" {
						want = filepath.Join(dir, "dspark-Inkling-2-Mini-Q8_0.gguf")
					}
				}
				if want == "" && (mode == model.SpeculationDSpark || mode == model.SpeculationDFlash2) {
					if !errors.Is(err, ErrModelNotFound) {
						t.Errorf("missing %s companion: got %v, want ErrModelNotFound", mode, err)
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				if cfg.DrafterFile != want || cfg.SpeculationMode() != mode {
					t.Errorf("runtime config: DrafterFile=%q mode=%s, want %q mode=%s", cfg.DrafterFile, cfg.SpeculationMode(), want, mode)
				}
				info, err := ModelInfoFromPath(id, cfg.ModelFiles, cfg.ProjFile, cfg.DrafterFile)
				if err != nil || info.HasMTP {
					t.Errorf("metadata-only companion without an MTP head: HasMTP=%t, err=%v", info.HasMTP, err)
				}
			}
		})
	}
}

func TestInstalledCompanionAlternatives(t *testing.T) {
	for _, method := range []DraftMethod{{}, DraftMethodDFlash2, DraftMethodDSpark} {
		t.Run("catalog="+method.String(), func(t *testing.T) {
			m := newTestModels(t)
			const id = "owner/Inkling-2-Mini-UD-Q8_K_XL"
			dir := filepath.Join(m.Path(), "owner", "repo")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, "Inkling-2-Mini-UD-Q8_K_XL.gguf")
			dspark := filepath.Join(dir, "dspark-Inkling-2-Mini-UD-Q8_K_XL.gguf")
			dflash2 := filepath.Join(dir, "dflash2-Inkling-2-Mini-UD-Q8_K_XL.gguf")
			if err := os.WriteFile(target, mtpTestHeader(t, 0), 0600); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{dspark, dflash2} {
				writeCatalogTestGGUF(t, file, nil)
			}
			selected := dflash2
			if method == DraftMethodDSpark {
				selected = dspark
			}
			var draft CatalogDraft
			if !method.IsZero() {
				draft = CatalogDraft{Method: method, File: filepath.Base(selected)}
			}
			r := NewResolver(m, filepath.Join(m.BasePath(), "catalog", "catalog.yaml"))
			if err := r.Save(Catalog{Version: catalogVersion, Models: map[string]CatalogEntry{id: {
				Provider: "owner", Family: "repo", Files: []string{filepath.Base(target)},
				Draft: draft, DraftChecked: true,
			}}}); err != nil {
				t.Fatal(err)
			}
			if err := m.BuildIndex(testLog, false); err != nil {
				t.Fatal(err)
			}
			for _, tt := range []struct {
				mode model.SpeculationMode
				want string
			}{
				{model.SpeculationAuto, selected},
				{model.SpeculationDSpark, dspark},
				{model.SpeculationDFlash2, dflash2},
				{model.SpeculationDisabled, ""},
			} {
				// Profiles must not change catalog identity or the auto default.
				profile := id + "/" + tt.mode.String()
				cfg, err := m.KronkResolvedConfigWithBudget(profile, map[string]ModelConfig{profile: {Speculation: tt.mode, PtrNGpuLayers: new(-1)}}, AutoTuneBudget{SystemRAMBytes: 8 << 30})
				if err != nil || cfg.DrafterFile != tt.want || len(cfg.ModelFiles) != 1 || cfg.ModelFiles[0] != target {
					t.Fatalf("%s: got paths %+v, error %v, want companion %q", tt.mode, cfg, err, tt.want)
				}
			}
			mp, err := m.FullPath(id)
			if err != nil || mp.DraftFile != selected {
				t.Fatalf("auto default changed: got %+v, %v", mp, err)
			}
			if err := os.Remove(dspark); err != nil {
				t.Fatal(err)
			}
			// Another family and a nested companion cannot satisfy this request.
			writeCatalogTestGGUF(t, filepath.Join(dir, "dspark-Other-Model-Q8_0.gguf"), nil)
			nested := filepath.Join(dir, "nested")
			if err := os.MkdirAll(nested, 0755); err != nil {
				t.Fatal(err)
			}
			writeCatalogTestGGUF(t, filepath.Join(nested, filepath.Base(dspark)), nil)
			if _, err := m.KronkResolvedConfig(id, map[string]ModelConfig{id: {Speculation: model.SpeculationDSpark}}); !errors.Is(err, ErrModelNotFound) {
				t.Fatalf("missing DSpark: got %v, want ErrModelNotFound", err)
			}
		})
	}
}

func TestURLOnlyDraftOverride(t *testing.T) {
	blockDraftTestNetwork(t)
	for _, method := range []DraftMethod{DraftMethodMTP, DraftMethodDSpark, DraftMethodDFlash2, DraftMethodConventional} {
		t.Run(method.String(), func(t *testing.T) {
			g := &fakeGetter{contents: map[string][]byte{
				"/target/repo/resolve/main/model-Q4.gguf":       []byte("tiny model"),
				"/other/drafts/resolve/pinned/nested/head.gguf": []byte("tiny head"),
			}}
			withFakeGetter(t, g)
			m := newTestModels(t)
			urls := []string{"https://huggingface.co/target/repo/resolve/main/model-Q4.gguf"}
			const draftURL = "https://huggingface.co/other/drafts/resolve/pinned/nested/head.gguf"
			mp, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, urls, "", CatalogDraft{Method: method, URL: draftURL}, nil)
			wantFile := method.String() + "-model-Q4.gguf"
			if err != nil || filepath.Base(mp.DraftFile) != wantFile {
				t.Fatalf("draft override: got %+v, %v, want %s", mp, err, wantFile)
			}
			if (method == DraftMethodMTP && mp.MTPFile != mp.DraftFile) || (method != DraftMethodMTP && mp.MTPFile != "") {
				t.Fatalf("runtime MTP file: got %+v for %s", mp, method)
			}
			cat, err := m.Catalog()
			if err != nil {
				t.Fatal(err)
			}
			draft := cat.Models["target/model-Q4"].Draft
			if draft.Method != method || draft.File != wantFile || draft.Original != "nested/head.gguf" || draft.URL != draftURL {
				t.Fatalf("draft override persisted: got %+v", draft)
			}
		})
	}
}

func TestDraftOverridesRetainBothCompanions(t *testing.T) {
	blockDraftTestNetwork(t)
	g := &fakeGetter{contents: map[string][]byte{
		"/target/repo/resolve/main/Inkling-2-Mini-UD-Q8_K_XL.gguf": mtpTestHeader(t, 0),
		"/other/drafts/resolve/main/spark.gguf":                    []byte("spark head"),
		"/other/drafts/resolve/main/flash.gguf":                    []byte("flash head"),
	}}
	withFakeGetter(t, g)
	m := newTestModels(t)
	urls := []string{"https://huggingface.co/target/repo/resolve/main/Inkling-2-Mini-UD-Q8_K_XL.gguf"}
	for _, tt := range []struct {
		method DraftMethod
		file   string
	}{
		{DraftMethodDSpark, "spark.gguf"},
		{DraftMethodDFlash2, "flash.gguf"},
	} {
		_, err := m.DownloadDraftURLsWithProgress(t.Context(), testLog, urls, "", CatalogDraft{
			Method: tt.method, URL: "https://huggingface.co/other/drafts/resolve/main/" + tt.file,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	const id = "target/Inkling-2-Mini-UD-Q8_K_XL"
	for _, mode := range []model.SpeculationMode{model.SpeculationDSpark, model.SpeculationDFlash2, model.SpeculationAuto} {
		cfg, err := m.KronkResolvedConfig(id, map[string]ModelConfig{id: {Speculation: mode, PtrNGpuLayers: new(-1)}})
		if err != nil {
			t.Fatal(err)
		}
		want := "flash head"
		if mode == model.SpeculationDSpark {
			want = "spark head"
		}
		data, err := os.ReadFile(cfg.DrafterFile)
		if err != nil || string(data) != want {
			t.Errorf("%s installed companion: got %q, %v, want %q", mode, data, err, want)
		}
	}
	cat, err := m.Catalog()
	if err != nil || cat.Models[id].Draft.Method != DraftMethodDFlash2 {
		t.Fatalf("catalog default: got %+v, %v, want DFlash2", cat.Models[id].Draft, err)
	}
}
