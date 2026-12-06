package libs

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestListInstallsLocalBasePath(t *testing.T) {
	t.Setenv("KRONK_BASE_PATH", t.TempDir())
	t.Setenv("KRONK_BUCKY_LIB_PATH", "")
	t.Setenv("KRONK_ARCH", "amd64")
	t.Setenv("KRONK_OS", "linux")
	t.Setenv("KRONK_PROCESSOR", "cpu")

	basePath := t.TempDir()
	bundle := filepath.Join(basePath, "bucky-libraries", "linux", "amd64", "cpu")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	const version = "fixture-version"
	const metadata = `{"version":"` + version + `","arch":"amd64","os":"linux","processor":"cpu"}`
	if err := os.WriteFile(filepath.Join(bundle, "version.json"), []byte(metadata), 0o644); err != nil {
		t.Fatal(err)
	}

	root := &cobra.Command{Use: "kronk"}
	root.PersistentFlags().String("base-path", "", "")
	bucky := &cobra.Command{Use: "bucky"}
	root.AddCommand(bucky)
	bucky.AddCommand(Cmd)
	t.Cleanup(func() {
		bucky.RemoveCommand(Cmd)
		for _, name := range []string{"local", "list-installs"} {
			flag := Cmd.Flags().Lookup(name)
			flag.Value.Set(flag.DefValue)
			flag.Changed = false
		}
	})
	root.SetArgs([]string{"bucky", "libs", "--local", "--list-installs", "--base-path", basePath})

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	stdout := os.Stdout
	os.Stdout = writer
	t.Cleanup(func() { os.Stdout = stdout })
	err = root.ExecuteContext(t.Context())
	writer.Close()
	if err != nil {
		t.Fatal(err)
	}

	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(output), version) {
		t.Fatalf("listed installs = %q, want version %q from --base-path", output, version)
	}
}
