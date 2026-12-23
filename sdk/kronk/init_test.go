package kronk

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/tools/backend"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/hybridgroup/yzma/pkg/loader"
)

func TestInitDeviceReadiness(t *testing.T) {
	path, err := filepath.Abs(libs.Path(""))
	if err != nil {
		t.Fatal(err)
	}

	// Native bindings are process-global and cannot be reset between tests.
	partial := os.Getenv("KRONK_TEST_INIT_RETRY")
	if partial == "" {
		partial = librariesWithoutMTMD(t, path)
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestInitDeviceReadiness$", "-test.v")
		cmd.Env = append(os.Environ(), "KRONK_TEST_INIT_RETRY="+partial)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("init retry: %v\n%s", err, out)
		}
		return
	}

	// Omit mtmd so llama.Load succeeds but Init must still be retried.
	err = Init(WithLibPath(partial))
	backend.NativeInit.Lock()
	loaded := backend.NativeInit.LlamaLoaded
	backend.NativeInit.Unlock()
	if err == nil || !loaded {
		t.Fatalf("partial Init: got loaded=%t, err=%v, want failure after llama.Load", loaded, err)
	}
	if Initialized() || devices.Ready() || len(devices.List().Devices) != 0 {
		t.Fatal("failed Init exposed incomplete bindings to device readers")
	}

	started := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		close(started)
		for {
			select {
			case <-stop:
				return
			default:
				devices.List(devices.WithIncludeMemory(false))
			}
		}
	}()
	<-started
	err = Init(WithLibPath(path))
	close(stop)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if !Initialized() || !devices.Ready() || len(devices.List().Devices) == 0 {
		t.Fatal("successful retry did not publish backend devices")
	}
}

func librariesWithoutMTMD(t *testing.T, path string) string {
	t.Helper()
	for _, name := range []string{"llama", "mtmd"} {
		if _, err := os.Stat(loader.GetLibraryFilename(path, name)); os.IsNotExist(err) {
			t.Skipf("%s library not installed", name)
		} else if err != nil {
			t.Fatal(err)
		}
	}
	files, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	partial := t.TempDir()
	for _, file := range files {
		if file.IsDir() || strings.Contains(file.Name(), "mtmd") {
			continue
		}
		if err := os.Symlink(filepath.Join(path, file.Name()), filepath.Join(partial, file.Name())); err != nil {
			t.Skipf("cannot link native libraries: %v", err)
		}
	}
	return partial
}
