// DO NOT DELETE THIS FILE when InitYzmaWorkarounds is empty.

package model

import (
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/loader"
	"github.com/jupiterrider/ffi"
)

// Temporary until https://github.com/hybridgroup/yzma/issues/590.
var modelNLayerOffloadFunc ffi.Fun

// InitYzmaWorkarounds borrows the library held open by llama.Load and
// closes only the temporary lookup handle.
func InitYzmaWorkarounds(path string) error {
	lib, err := loader.Open(loader.GetLibraryFilename(loader.ResolvePath(path), "llama"))
	if err != nil {
		return fmt.Errorf("open llama for temporary bindings: %w", err)
	}

	// llama-ext.h can export C++ symbols under the Itanium or MSVC ABI.
	modelNLayerOffloadFunc = ffi.Fun{}
	for _, name := range []string{
		"llama_model_n_layer_offload",
		"_Z27llama_model_n_layer_offloadPK11llama_model",
		"?llama_model_n_layer_offload@@YAIPEBUllama_model@@@Z",
	} {
		if fn, err := lib.Prep(name, &ffi.TypeUint32, &ffi.TypePointer); err == nil {
			modelNLayerOffloadFunc = fn
			break
		}
	}

	if err := lib.Close(); err != nil {
		return fmt.Errorf("close llama lookup handle: %w", err)
	}
	return nil
}

// modelNLayerOffload counts weight layers considered for placement, including
// NextN but excluding reused layers and the output layer. It does not measure
// GPU residency. Older libraries omit this optional accessor.
func modelNLayerOffload(model llama.Model) (uint32, bool) {
	if model == 0 || modelNLayerOffloadFunc.Cif == nil {
		return 0, false
	}
	var result ffi.Arg
	modelNLayerOffloadFunc.Call(&result, &model)
	return uint32(result), true
}
