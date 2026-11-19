package pool

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/pool/engine"
	"github.com/ardanlabs/kronk/sdk/pool/engine/loader"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/models"
	"go.yaml.in/yaml/v2"
)

func TestCustomModelID(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		want    string
		wantErr string
	}{
		{name: "accuracy", key: "owner/model/custom/accuracy", want: "owner/model"},
		{name: "efficiency profile", key: "owner/model/profile/custom/efficiency", want: "owner/model/profile"},
		{name: "preparation", key: "owner/model/custom/preparation", want: "owner/model"},
		{name: "playground", key: "owner/model/playground/session", want: "owner/model"},
		{name: "playground profile", key: "owner/model/profile/playground/session", want: "owner/model/profile"},
		{name: "playground model", key: "owner/playground/profile/playground/session", want: "owner/playground/profile"},
		{name: "training", key: "owner/model/training/run", want: "owner/model"},
		{name: "training profile", key: "owner/model/profile/training/session", want: "owner/model/profile"},
		{name: "training nested suffix", key: "owner/model/training/run/session", want: "owner/model"},
		{name: "training model name", key: "owner/training/training/run", want: "owner/training"},
		{name: "training suffix resembling playground", key: "owner/model/training/run/playground/session", want: "owner/model"},
		{name: "playground suffix resembling training", key: "owner/model/playground/session/training/run", want: "owner/model"},
		{name: "training suffix resembling workload", key: "owner/model/training/run/custom/accuracy", want: "owner/model"},
		{name: "training empty suffix", key: "owner/model/training/", wantErr: "invalid key"},
		{name: "training profile empty suffix", key: "owner/model/profile/training/", wantErr: "invalid key"},
		{name: "training missing suffix", key: "owner/model/training", wantErr: "collides"},
		{name: "training invalid model", key: "model/training/run", wantErr: "collides"},
		{name: "training invalid canonical id", key: "owner/model/profile/extra/training/run", wantErr: "invalid model id"},
		{name: "catalog collision", key: "owner/model/accuracy", wantErr: "collides"},
		{name: "unknown workload", key: "owner/model/custom/unknown", wantErr: "invalid key"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := customModelID(tt.key)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("customModelID: got %q, %v, want error containing %q", got, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("customModelID: %v", err)
			}
			if got != tt.want {
				t.Errorf("customModelID: got %q, want %q", got, tt.want)
			}
		})
	}
}

// statusLoader publishes metadata-only handles without loading native models.
type statusLoader struct{}

func (statusLoader) Plan(_ context.Context, req loader.LoadRequest) (resman.PlanRequest, error) {
	return resman.PlanRequest{Key: req.Key, RAMBytes: 1}, nil
}

func (statusLoader) Load(context.Context, loader.LoadRequest) (*kronk.Kronk, error) {
	return new(kronk.Kronk), nil
}

func (statusLoader) Display(*kronk.Kronk, string) loader.Display {
	return loader.Display{}
}

func TestModelStatusCustomResidency(t *testing.T) {
	mdls, err := models.NewWithPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(mdls.Path(), "owner", "family", "model.gguf")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("model"), 0644); err != nil {
		t.Fatal(err)
	}
	writeIndex := func(file string) {
		t.Helper()
		index, err := yaml.Marshal(map[string]models.Path{"owner/model": {ModelFiles: []string{file}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mdls.Path(), ".index.yaml"), index, 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeIndex(path)
	rm, err := resman.New(resman.Config{Snapshot: resman.Snapshot{RAMBytes: 1024}, BudgetPercent: 100, HeadroomBytes: -1})
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{"owner/model/custom/accuracy", "owner/model/custom/efficiency", "owner/model/profile/playground/session"}
	core, err := engine.New(engine.Config{Log: func(context.Context, string, ...any) {}, Resman: rm, MaxItems: len(keys)}, statusLoader{})
	if err != nil {
		t.Fatal(err)
	}
	p := Pool{engine: core, models: mdls, llama: new(Llama), resman: rm}
	for _, key := range keys {
		if _, err := p.AquireCustom(t.Context(), key, model.Config{}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(wantSize int64, wantError bool) {
		t.Helper()
		details, err := p.ModelStatus()
		if (err != nil) != wantError {
			t.Fatalf("ModelStatus: got error %v, want error %v", err, wantError)
		}
		if _, ok := errors.AsType[*os.PathError](err); wantError && !ok {
			t.Errorf("ModelStatus: got %v, want wrapped stat error", err)
		}
		byID := make(map[string]ModelDetail)
		for _, detail := range details {
			byID[detail.ID] = detail
		}
		if len(details) != len(keys) {
			t.Errorf("got %d details, want %d", len(details), len(keys))
		}
		for _, key := range keys {
			d := byID[key]
			if d.Status != ModelStatusLoaded || d.OwnedBy != "owner" || d.Slots < 1 || d.Size != wantSize {
				t.Errorf("%q: got %+v, want loaded owner with size %d", key, d, wantSize)
			}
		}
	}
	check(5, false)
	writeIndex(path + ".missing")
	check(0, false)
	writeIndex(path + "\x00") // Invalid path forces a stat error even as root.
	check(0, true)
}
