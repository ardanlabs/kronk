// DO NOT DELETE THIS FILE when InitYzmaWorkarounds is empty.

package model

import (
	"fmt"
	"unsafe"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/loader"
	"github.com/jupiterrider/ffi"
)

// Temporary binding until yzma exposes llama_model_n_layer_swa.
var modelNLayerSWAFunc ffi.Fun

// InitYzmaWorkarounds initializes Kronk-specific Yzma compatibility code.
// Call after llama.Load; the binding borrows that library's lifetime.
func InitYzmaWorkarounds(path string) error {
	lib, err := loader.Open(loader.GetLibraryFilename(loader.ResolvePath(path), "llama"))
	if err != nil {
		return fmt.Errorf("load SWA layer binding: %w", err)
	}

	fn, prepErr := lib.Prep("llama_model_n_layer_swa", &ffi.TypeSint32, &ffi.TypePointer)
	if err := lib.Close(); err != nil {
		return fmt.Errorf("close SWA layer binding handle: %w", err)
	}

	modelNLayerSWAFunc = ffi.Fun{}
	if prepErr == nil {
		modelNLayerSWAFunc = fn
	}
	// Older user-managed libraries can lack this optional diagnostic accessor.
	return nil
}

// modelNLayerSWA returns the effective SWA layer count, excluding NextN layers.
// Availability is separate from the valid zero count of a full-attention model.
// This does not replace ModelNSWA, which returns a window size in tokens.
func modelNLayerSWA(model llama.Model) (int32, bool) {
	if modelNLayerSWAFunc.Cif == nil || model == 0 {
		return 0, false
	}

	var result ffi.Arg
	modelNLayerSWAFunc.Call(unsafe.Pointer(&result), unsafe.Pointer(&model))
	return int32(result), true
}
