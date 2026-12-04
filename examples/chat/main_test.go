package main

import (
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestStartupDiagnosticLog(t *testing.T) {
	home := t.TempDir()
	homeVar := "HOME"
	if runtime.GOOS == "windows" {
		homeVar = "USERPROFILE"
	}
	if runtime.GOOS == "plan9" {
		homeVar = "home"
	}
	t.Setenv(homeVar, home)
	t.Setenv("LD_LIBRARY_PATH", os.Getenv("LD_LIBRARY_PATH"))

	start := func(directory string, extra ...string) {
		t.Helper()
		oldFlags, oldArgs := flag.CommandLine, os.Args
		defer func() { flag.CommandLine, os.Args = oldFlags, oldArgs }()
		flag.CommandLine = flag.NewFlagSet("chat", flag.ContinueOnError)
		os.Args = append([]string{"chat", "-workspace", home, "-lib-path", filepath.Join(home, "missing-libs"), "-model", filepath.Join(home, "missing.gguf")}, extra...)
		if directory != "" {
			os.Args = append(os.Args, "-directory", directory)
		}
		// The missing library and model paths stop startup before inference.
		if err := run(); err == nil {
			t.Fatal("startup succeeded with missing libraries and model")
		}
	}

	readLog := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	defaultLog := filepath.Join(home, ".kronk", "examples", "chat.log")
	start("")
	initial := readLog(defaultLog)
	first, second := filepath.Join(home, "first"), filepath.Join(home, "second")
	start(first)
	start(second)
	if got := readLog(defaultLog); got != initial {
		t.Error("custom snapshot directories changed the default chat log")
	}
	for _, directory := range []string{first, second} {
		path := filepath.Join(directory, "diagnostics.log")
		if got := readLog(path); !strings.Contains(got, "chat-start") || !strings.Contains(got, "storage="+strconv.Quote(directory)) {
			t.Errorf("log %s is missing its startup diagnostics: %s", path, got)
		}
	}

	explicit := filepath.Join(home, "explicit.log")
	start(first, "-log", explicit)
	start(first, "-log", explicit)
	if got := readLog(explicit); strings.Count(got, "chat-start") != 1 {
		t.Errorf("explicit log should contain one run: %s", got)
	}
}
