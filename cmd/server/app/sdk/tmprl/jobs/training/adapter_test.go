package training

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	datasetstore "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/datasets/store"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/extract"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/uploads"
	"github.com/gofrs/flock"
	"go.yaml.in/yaml/v3"
)

func adapterConfigFixture(t *testing.T, config string) (string, string, string) {
	t.Helper()
	// Keep every setup test isolated from the serving model configuration.
	root := t.TempDir()
	configPath := filepath.Join(root, "model_config.yaml")
	source := filepath.Join(root, "job-adapter.gguf")
	if err := os.WriteFile(configPath, []byte(config), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("verified adapter artifact"), 0o600); err != nil {
		t.Fatal(err)
	}
	return configPath, source, filepath.Join(root, "fine tuning: # 'quoted' \"storage\"", "adapters")
}

func TestDatasetOutputCopiesKeepCheckpointsAndConfineReads(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	files, err := datasetstore.New(datasetstore.Config{Root: filepath.Join(root, "preparation-datasets"), GroupedDirectories: true})
	if err != nil {
		t.Fatal(err)
	}
	dataset, err := files.Create(ctx, "Harbor guide")
	if err != nil {
		t.Fatal(err)
	}
	j := &Job{cfg: Config{Datasets: files, StorageRoot: root}}
	request := Request{SavedDataset: &SavedDataset{ID: dataset.ID, Version: 1}}
	workspace := filepath.Join(root, storageDirectory, "run-one", "steps", "training")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(workspace, "preview"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"steps.json", "result.json", "train.json", "adapter.gguf", "evaluation.json", "candidate.json", "candidate.gguf", "dataset-report.json", "preview/preview-report.json", "preview/steps.json"} {
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	source, err := os.OpenRoot(workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if err := j.retainOutputs(ctx, request, "run-one", "training", source); err != nil {
		t.Fatal(err)
	}
	grouped := filepath.Join(files.Path(), dataset.StorageDirectory, "runs", "run-one", "training")
	for _, name := range []string{"candidate.json", "candidate.gguf", "dataset-report.json", "preview/preview-report.json"} {
		if body, err := os.ReadFile(filepath.Join(grouped, name)); err != nil || string(body) != name {
			t.Fatalf("missing grouped output: %s %v", body, err)
		}
	}
	if _, err := os.Stat(filepath.Join(grouped, "preview", "steps.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("nested checkpoint copied: %v", err)
	}
	for _, name := range []string{"steps.json", "result.json", "train.json"} {
		if _, err := os.Stat(filepath.Join(grouped, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("checkpoint/receipt copied: %s %v", name, err)
		}
		if body, err := os.ReadFile(filepath.Join(workspace, name)); err != nil || string(body) != name {
			t.Fatalf("checkpoint changed: %s %v", body, err)
		}
	}
	if err := os.Remove(filepath.Join(workspace, "adapter.gguf")); err != nil {
		t.Fatal(err)
	}
	file, err := j.openRunFile(ctx, tmprl.Execution{RunID: "run-one"}, request, "training", "adapter.gguf")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	// A different run cannot borrow run-one's artifacts through a symlink.
	if err := os.Symlink("run-one", filepath.Join(files.Path(), dataset.StorageDirectory, "runs", "run-two")); err != nil {
		t.Fatal(err)
	}
	if _, err := j.openRunFile(ctx, tmprl.Execution{RunID: "run-two"}, request, "training", "adapter.gguf"); err == nil {
		t.Fatal("cross-run symlink accepted")
	}
	if _, err := j.openRunFile(ctx, tmprl.Execution{RunID: "../run-one"}, request, "training", "adapter.gguf"); !errors.Is(err, tmprl.ErrInvalidArgument) {
		t.Fatalf("unsafe run: %v", err)
	}
	// Match the browser flow: upload before selecting/creating the destination,
	// then associate it at preparation without changing its immutable identity.
	uploadStore, err := uploads.New(uploads.Config{Root: filepath.Join(root, "uploads"), DatasetRoot: files.Path(), Directory: files.StorageDirectory})
	if err != nil {
		t.Fatal(err)
	}
	upload, err := uploadStore.Put(ctx, uploads.Input{Name: "harbor.txt"}, strings.NewReader("The harbor opens at dawn and closes at dusk. Boats must register at the office before departure."))
	if err != nil {
		t.Fatal(err)
	}
	j.cfg.Uploads = uploadStore
	prepPath := filepath.Join(root, storageDirectory, "prep-run", "steps", "preparation")
	if err := os.MkdirAll(prepPath, 0o700); err != nil {
		t.Fatal(err)
	}
	prepRoot, err := os.OpenRoot(prepPath)
	if err != nil {
		t.Fatal(err)
	}
	defer prepRoot.Close()
	prepRequest := Request{Prepare: &preparation.PreparationRequest{DatasetID: upload.ID, TargetDatasetID: dataset.ID, BaseVersion: 1, Goal: preparation.GoalQuestionAnswer}}
	_, err = j.prepare(extract.Step{}).Execute(ctx, tmprl.StepContext[Request, Artifacts]{Workspace: prepRoot, Request: tmprl.StepRequest[Request, Artifacts]{Execution: tmprl.Execution{RunID: "prep-run"}, Request: prepRequest}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(files.Path(), dataset.StorageDirectory, "uploads", upload.ID, "source.txt")); err != nil {
		t.Fatalf("staged upload not associated: %v", err)
	}
	if got, err := uploadStore.Get(ctx, upload.ID); err != nil || got != upload {
		t.Fatalf("upload identity changed: %+v %v", got, err)
	}
	if err := uploadStore.Associate(ctx, upload.ID, dataset.ID); err != nil {
		t.Fatalf("association not idempotent: %v", err)
	}
	if _, err := os.Stat(filepath.Join(files.Path(), dataset.StorageDirectory, "runs", "prep-run", "preparation", "extraction.json")); err != nil {
		t.Fatalf("extraction not grouped: %v", err)
	}
	if _, err := os.Stat(filepath.Join(prepPath, "steps.json")); err != nil {
		t.Fatalf("original checkpoint missing: %v", err)
	}
}

func readAdapterConfig(t *testing.T, path string) (map[string]any, []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc, data
}

func selectedAdapterPath(t *testing.T, config, model string) string {
	t.Helper()
	doc, _ := readAdapterConfig(t, config)
	entry := doc["models"].(map[string]any)[model].(map[string]any)
	adapters := entry["adapters"].([]any)
	if len(adapters) != 1 {
		t.Fatalf("want one adapter, got %v", adapters)
	}
	adapter := adapters[0].(map[string]any)
	if len(adapter) != 2 || adapter["scale"] != 1 {
		t.Fatalf("want path and scale 1 only, got %v", adapter)
	}
	return adapter["path"].(string)
}

func assertNoAdapterTemps(t *testing.T, config, storage string) {
	t.Helper()
	for _, directory := range []string{filepath.Dir(config), storage} {
		entries, err := os.ReadDir(directory)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".adapter-") {
				t.Errorf("temporary file remains: %s", entry.Name())
			}
		}
	}
}

func TestConfigureAdapterPreservesConfigAndOwnsCopy(t *testing.T) {
	const config = `# server configuration
version: 2 # current version
kms:
  future-setting: { enabled: true } # keep server setting
future-extension: !future { key: value }
models:
  'org/model: #1':
    context-window: 8192 # keep context
    future-model-option: [one, two]
    adapters: # old adapters heading
      # old adapter note
      - id: org/previous # old adapter inline
        scale: 0.5
  other:
    adapters: [{path: /already/there.gguf, scale: 0.25}]
bucky-models: {tiny: {nseq-max: 2}}
malina-models: {image: {concurrency: 3}}
`
	path, source, storage := adapterConfigFixture(t, config)
	before, _ := readAdapterConfig(t, path)
	if err := configureAdapter(t.Context(), path, "org/model: #1", source, storage); err != nil {
		t.Fatal(err)
	}
	after, encoded := readAdapterConfig(t, path)
	before["models"].(map[string]any)["org/model: #1"].(map[string]any)["adapters"] = after["models"].(map[string]any)["org/model: #1"].(map[string]any)["adapters"]
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("unrelated fields changed:\nbefore: %#v\nafter: %#v", before, after)
	}
	for _, comment := range []string{"# server configuration", "# current version", "# keep server setting", "# keep context", "# old adapters heading", "# old adapter note", "# old adapter inline", "!future"} {
		if !bytes.Contains(encoded, []byte(comment)) {
			t.Errorf("lost %q in:\n%s", comment, encoded)
		}
	}
	selected := selectedAdapterPath(t, path, "org/model: #1")
	storage, err := filepath.EvalSymlinks(storage)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(storage, fmt.Sprintf("%x.gguf", sha256.Sum256([]byte("verified adapter artifact"))))
	if !filepath.IsAbs(selected) || selected != want || selected == source {
		t.Fatalf("bad durable path: got %q want %q", selected, want)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("config mode: %v %v", info, err)
	}
	durableInfo, err := os.Stat(selected)
	if err != nil || durableInfo.Mode().Perm() != 0o444 {
		t.Fatalf("durable mode: %v %v", durableInfo, err)
	}
	if err := configureAdapter(t.Context(), path, "org/model: #1", source, storage); err != nil {
		t.Fatal(err)
	}
	repeatedInfo, _ := os.Stat(path)
	_, repeated := readAdapterConfig(t, path)
	if !bytes.Equal(encoded, repeated) || !os.SameFile(info, repeatedInfo) || !info.ModTime().Equal(repeatedInfo.ModTime()) {
		t.Fatalf("repeat setup is not idempotent:\nfirst:\n%s\nsecond:\n%s", encoded, repeated)
	}
	if err := os.WriteFile(source, []byte("job artifact changed after setup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(selected)
	if err != nil || string(data) != "verified adapter artifact" {
		t.Fatalf("copy depends on source: %q %v", data, err)
	}
	assertNoAdapterTemps(t, path, storage)
}

func TestConfigureAdapterRollbackPreservesExistingCopy(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses filesystem permissions")
	}
	path, source, storage := adapterConfigFixture(t, "version: 2\nmodels: {}\n")
	if err := configureAdapter(t.Context(), path, "base", source, storage); err != nil {
		t.Fatal(err)
	}
	selected := selectedAdapterPath(t, path, "base")
	// A different config reuses the same immutable content, but cannot commit.
	second := filepath.Join(t.TempDir(), "second.yaml")
	if err := os.WriteFile(second, []byte("version: 2\nmodels: {}\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(second), 0o700) })
	if err := os.Chmod(filepath.Dir(second), 0o500); err != nil {
		t.Fatal(err)
	}
	if err := configureAdapter(t.Context(), second, "other", source, storage); err == nil {
		t.Fatal("expected config replacement failure")
	}
	data, err := os.ReadFile(selected)
	if err != nil || string(data) != "verified adapter artifact" {
		t.Fatalf("rollback removed or altered an existing adapter: %q %v", data, err)
	}
	if selectedAdapterPath(t, path, "base") != selected {
		t.Fatal("rollback changed original config")
	}
	assertNoAdapterTemps(t, second, storage)
}

func TestConfigureAdapterAddsSameModelID(t *testing.T) {
	for _, config := range []string{"version: 1\n", "version: 2\nmodels: {}\n", "version: 2\nmodels:\n", "version: 2\nmodels:\n  base:\n"} {
		t.Run(strings.ReplaceAll(config, "\n", "/"), func(t *testing.T) {
			path, source, storage := adapterConfigFixture(t, config)
			if err := configureAdapter(t.Context(), path, "base", source, storage); err != nil {
				t.Fatal(err)
			}
			_ = selectedAdapterPath(t, path, "base")
			doc, _ := readAdapterConfig(t, path)
			if len(doc["models"].(map[string]any)) != 1 {
				t.Fatal("created a different model ID")
			}
		})
	}
}

func TestConfigureAdapterRejectsUnsafeConfig(t *testing.T) {
	for name, config := range map[string]string{
		"empty": "", "malformed": "version: [\n", "sequence": "[one, two]\n",
		"unknown version": "version: 3\nmodels: {}\n", "missing version": "models: {}\n",
		"quoted version": "version: '2'\nmodels: {}\n", "models sequence": "version: 2\nmodels: []\n",
		"model sequence":            "version: 2\nmodels: {base: []}\n",
		"duplicate root":            "version: 2\nversion: 1\nmodels: {}\n",
		"duplicate model":           "version: 2\nmodels: {base: {}, base: {}}\n",
		"duplicate setting":         "version: 2\nmodels: {base: {adapters: [], adapters: []}}\n",
		"multiple documents":        "version: 2\nmodels: {}\n---\nversion: 2\nmodels: {}\n",
		"invalid trailing document": "version: 2\nmodels: {}\n---\n[\n",
		"model alias":               "version: 2\nmodels:\n  base: &shared {context-window: 42}\n  other: *shared\n",
		"target alias":              "version: 2\nmodels:\n  other: &shared {context-window: 42}\n  base: *shared\n",
		"adapter alias":             "version: 2\nmodels:\n  base: {adapters: &shared [{path: /old}]}\n  other: {adapters: *shared}\n",
		"models alias":              "version: 2\nfuture: &shared {base: {}}\nmodels: *shared\n",
		"merge":                     "version: 2\nmodels:\n  base: &shared {context-window: 42}\n  other: {<<: *shared}\n",
		"inline merge":              "version: 2\nmodels: {base: {<<: {context-window: 42}}}\n",
	} {
		t.Run(name, func(t *testing.T) {
			path, source, storage := adapterConfigFixture(t, config)
			if err := configureAdapter(t.Context(), path, "base", source, storage); err == nil {
				t.Fatal("accepted unsafe config")
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != config {
				t.Fatalf("config changed on failure: %q %v", data, err)
			}
			if _, err := os.Stat(storage); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("created storage for rejected config: %v", err)
			}
			assertNoAdapterTemps(t, path, storage)
		})
	}
}

func TestConfigureAdapterFilesystemFailures(t *testing.T) {
	for _, failure := range []string{"missing config", "missing source", "empty source", "directory source", "symlink source", "symlink config", "storage file", "unreadable config", "unreadable source", "unwritable storage", "unwritable config directory"} {
		t.Run(failure, func(t *testing.T) {
			const original = "version: 2\nmodels: {}\n"
			path, source, storage := adapterConfigFixture(t, original)
			chmod := func(name string, mode os.FileMode) {
				t.Helper()
				info, err := os.Stat(name)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(name, info.Mode().Perm()) })
				if err := os.Chmod(name, mode); err != nil {
					t.Fatal(err)
				}
			}
			switch failure {
			case "missing config":
				path += ".missing"
			case "missing source":
				source += ".missing"
			case "empty source":
				if err := os.Truncate(source, 0); err != nil {
					t.Fatal(err)
				}
			case "directory source":
				source = filepath.Dir(source)
			case "symlink source", "symlink config":
				target := &source
				if failure == "symlink config" {
					target = &path
				}
				link := *target + ".link"
				if err := os.Symlink(*target, link); err != nil {
					t.Fatal(err)
				}
				*target = link
			case "storage file":
				storage = source
			case "unreadable config":
				chmod(path, 0)
			case "unreadable source":
				chmod(source, 0)
			case "unwritable storage":
				if err := os.MkdirAll(storage, 0o700); err != nil {
					t.Fatal(err)
				}
				chmod(storage, 0o500)
			case "unwritable config directory":
				// Permit lock acquisition but not creation of a replacement file.
				if err := os.WriteFile(path+".lock", nil, 0o600); err != nil {
					t.Fatal(err)
				}
				storage = filepath.Join(t.TempDir(), "storage")
				chmod(filepath.Dir(path), 0o500)
			}
			if os.Geteuid() == 0 && strings.HasPrefix(failure, "un") {
				t.Skip("root bypasses filesystem permissions")
			}
			if err := configureAdapter(t.Context(), path, "base", source, storage); err == nil {
				t.Fatal("expected filesystem error")
			}
			if failure != "missing config" && failure != "unreadable config" {
				data, err := os.ReadFile(path)
				if err != nil || string(data) != original {
					t.Fatalf("config changed on failure: %q %v", data, err)
				}
			}
			if failure == "unwritable config directory" {
				files, _ := filepath.Glob(filepath.Join(storage, "*.gguf"))
				if len(files) != 0 {
					t.Fatalf("published adapter not rolled back: %v", files)
				}
			}
			if failure != "storage file" {
				assertNoAdapterTemps(t, path, storage)
			}
		})
	}
}

func TestConfigureAdapterCancellation(t *testing.T) {
	for _, stage := range []string{"before setup", "config lock", "storage lock"} {
		t.Run(stage, func(t *testing.T) {
			const original = "version: 2\nmodels: {}\n"
			path, source, storage := adapterConfigFixture(t, original)
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			switch stage {
			case "before setup":
				cancel()
			case "config lock", "storage lock":
				lockPath := path + ".lock"
				if stage == "storage lock" {
					if err := os.MkdirAll(storage, 0o700); err != nil {
						t.Fatal(err)
					}
					lockPath = filepath.Join(storage, ".adapter.lock")
				}
				lock := flock.New(lockPath)
				defer lock.Close()
				if err := lock.Lock(); err != nil {
					t.Fatal(err)
				}
			}
			err := configureAdapter(ctx, path, "base", source, storage)
			if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("want context error, got %v", err)
			}
			data, _ := os.ReadFile(path)
			if string(data) != original {
				t.Fatalf("canceled setup changed config: %s", data)
			}
			assertNoAdapterTemps(t, path, storage)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	reader := adapterContextReader{ctx, strings.NewReader("adapter")}
	if _, err := reader.Read(make([]byte, 32)); !errors.Is(err, context.Canceled) {
		t.Fatalf("copy reader ignores cancellation: %v", err)
	}
}

func TestConfigureAdapterConcurrentSelections(t *testing.T) {
	path, source, storage := adapterConfigFixture(t, "version: 2\nmodels: {}\n")
	const count = 12
	results := make(chan error, count)
	for i := range count {
		go func() {
			results <- configureAdapter(t.Context(), path, fmt.Sprintf("base-%d", i), source, storage)
		}()
	}
	for range count {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	for i := range count {
		_ = selectedAdapterPath(t, path, fmt.Sprintf("base-%d", i))
	}
	files, _ := filepath.Glob(filepath.Join(storage, "*.gguf"))
	if len(files) != 1 {
		t.Fatalf("same content duplicated: %v", files)
	}
	assertNoAdapterTemps(t, path, storage)
	// Selecting different artifacts for the same ID must leave exactly one whole
	// adapter, while the previously selected immutable artifact remains intact.
	for i := range count {
		input := filepath.Join(filepath.Dir(source), fmt.Sprintf("job-%d.gguf", i))
		if err := os.WriteFile(input, []byte(fmt.Sprintf("adapter-%d", i)), 0o600); err != nil {
			t.Fatal(err)
		}
		go func() { results <- configureAdapter(t.Context(), path, "base-0", input, storage) }()
	}
	for range count {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	selected := selectedAdapterPath(t, path, "base-0")
	data, err := os.ReadFile(selected)
	if err != nil || !strings.HasPrefix(string(data), "adapter-") {
		t.Fatalf("partial selection: %q %v", data, err)
	}
	if _, err := os.Stat(files[0]); err != nil {
		t.Fatalf("previous immutable adapter removed: %v", err)
	}
	assertNoAdapterTemps(t, path, storage)
}

func TestConfigureAdapterRejectsTamperedDurableFile(t *testing.T) {
	for _, mode := range []string{"corrupt", "writable", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			path, source, storage := adapterConfigFixture(t, "version: 2\nmodels: {}\n")
			if err := configureAdapter(t.Context(), path, "base", source, storage); err != nil {
				t.Fatal(err)
			}
			selected := selectedAdapterPath(t, path, "base")
			_, before := readAdapterConfig(t, path)
			switch mode {
			case "corrupt":
				if err := os.Remove(selected); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(selected, []byte("bad data"), 0o444); err != nil {
					t.Fatal(err)
				}
			case "writable":
				if err := os.Chmod(selected, 0o644); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Remove(selected); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(source, selected); err != nil {
					t.Fatal(err)
				}
			}
			if err := configureAdapter(t.Context(), path, "base", source, storage); err == nil {
				t.Fatal("trusted tampered durable adapter")
			}
			_, after := readAdapterConfig(t, path)
			if !bytes.Equal(before, after) {
				t.Fatal("config changed on failure")
			}
			assertNoAdapterTemps(t, path, storage)
		})
	}
}

func TestConfigureAdapterDetectsExternalWriterAndRollsBack(t *testing.T) {
	path, source, storage := adapterConfigFixture(t, "version: 2\nmodels: {}\n")
	if err := os.MkdirAll(storage, 0o700); err != nil {
		t.Fatal(err)
	}
	storageLock := flock.New(filepath.Join(storage, ".adapter.lock"))
	defer storageLock.Close()
	if err := storageLock.Lock(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- configureAdapter(ctx, path, "base", source, storage) }()
	// Wait until setup has acquired the config lock; it cannot commit while
	// storage is held. Simulate an editor that does not honor the sidecar lock.
	probe := flock.New(path + ".lock")
	defer probe.Close()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		ok, err := probe.TryLock()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		if err := probe.Unlock(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("setup did not acquire config lock")
		}
	}
	// Instead of timing the read boundary, an external atomic replacement guarantees
	// either the new config is read (and preserved) or the conflict is detected.
	const external = "version: 2\nmodels: {}\nexternal-option: preserved\n"
	replacement := path + ".external"
	if err := os.WriteFile(replacement, []byte(external), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if err := storageLock.Unlock(); err != nil {
		t.Fatal(err)
	}
	err := <-result
	doc, _ := readAdapterConfig(t, path)
	if doc["external-option"] != "preserved" {
		t.Fatal("external writer's change lost")
	}
	if err != nil && !strings.Contains(err.Error(), "changed during adapter setup") {
		t.Fatalf("unexpected error: %v", err)
	}
	if err != nil {
		files, _ := filepath.Glob(filepath.Join(storage, "*.gguf"))
		if len(files) != 0 {
			t.Fatalf("new adapter leaked after conflict: %v", files)
		}
	}
	assertNoAdapterTemps(t, path, storage)
}
