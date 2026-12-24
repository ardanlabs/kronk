package defaults

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestJinjaRefresh(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "model.jinja")
	if err := os.WriteFile(target, []byte("original template"), 0600); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	if err := writeJinjaFile(target, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(reader); err != nil || string(got) != "original template" {
		t.Errorf("existing reader: got %q, %v, want original template", got, err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "new" {
		t.Errorf("new reader: got %q, %v, want new", got, err)
	}

	// A directory blocks the rename after the temporary file has been written.
	blocked := filepath.Join(dir, "blocked.jinja")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeJinjaFile(blocked, []byte("unpublished")); err == nil {
		t.Fatal("expected failure replacing a directory")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Errorf("after failed refresh: got %v, %v, want no temporary files", entries, err)
	}
}
