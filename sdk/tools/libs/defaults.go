package libs

import (
	"os"
	"path/filepath"

	"github.com/ardanlabs/kronk/sdk/tools/defaults"
)

// Path returns the directory the runtime should load llama.cpp libraries
// from. Resolution mirrors the rules used by New (see WithLibPath):
//
//  1. A non-empty override or KRONK_LIB_PATH is returned as-is.
//  2. With neither set, the path is the per-triple install directory under the
//     libraries root: <root>/<os>/<arch>/<processor>/.
func Path(override string) string {
	if override == "" {
		override = os.Getenv("KRONK_LIB_PATH")
	}

	lib, err := New(WithLibPath(override))
	if err != nil {
		// Resolution failed (very rare — only for unparseable env values).
		// Fall back to the configured root so callers see a clear "library not
		// found" error rather than a confusing path-resolution failure.
		if override != "" {
			return override
		}
		if v := os.Getenv("KRONK_LIB_PATH"); v != "" {
			return v
		}
		return filepath.Join(defaults.BaseDir(""), localFolder)
	}
	return lib.LibsPath()
}
