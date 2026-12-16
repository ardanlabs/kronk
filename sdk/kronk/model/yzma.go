// DO NOT DELETE THIS FILE when InitYzmaWorkarounds is empty.

package model

import (
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/loader"
	"github.com/jupiterrider/ffi"
)

// Temporary binding until https://github.com/hybridgroup/yzma/issues/569 lands.
var stateSeqCompatIDFunc ffi.Fun

// InitYzmaWorkarounds initializes Kronk-specific Yzma compatibility code.
// Call after llama.Load; the binding borrows that library's lifetime.
func InitYzmaWorkarounds(path string) error {
	lib, err := loader.Open(loader.GetLibraryFilename(loader.ResolvePath(path), "llama"))
	if err != nil {
		return fmt.Errorf("open llama for sequence compatibility binding: %w", err)
	}

	// llama-ext.h can export C++ names under the Itanium or MSVC ABI.
	stateSeqCompatIDFunc = ffi.Fun{}
	for _, name := range []string{
		"llama_state_seq_compat_id",
		"_Z25llama_state_seq_compat_idPK13llama_context",
		"?llama_state_seq_compat_id@@YA_KPEBUllama_context@@@Z",
	} {
		if fn, err := lib.Prep(name, &ffi.TypeUint64, &ffi.TypePointer); err == nil {
			stateSeqCompatIDFunc = fn
			break
		}
	}

	if err := lib.Close(); err != nil {
		return fmt.Errorf("close sequence compatibility binding handle: %w", err)
	}
	return nil
}

// stateSeqCompatID reports the native sequence state layout and RoPE fingerprint
// when the library exposes it. It does not identify the model weights.
func stateSeqCompatID(ctx llama.Context) (uint64, bool) {
	if ctx == 0 || stateSeqCompatIDFunc.Cif == nil {
		return 0, false
	}

	var id uint64
	stateSeqCompatIDFunc.Call(&id, &ctx)
	return id, true
}
