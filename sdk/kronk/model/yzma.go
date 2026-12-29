// DO NOT DELETE THIS FILE when InitYzmaWorkarounds is empty.

package model

import (
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/loader"
	"github.com/jupiterrider/ffi"
)

// Temporary until https://github.com/hybridgroup/yzma/issues/594.
var modelMoECacheHostExpertsSizeFunc ffi.Fun

// InitYzmaWorkarounds borrows the library held open by llama.Load and
// closes only the temporary lookup handle.
func InitYzmaWorkarounds(path string) error {
	lib, err := loader.Open(loader.GetLibraryFilename(loader.ResolvePath(path), "llama"))
	if err != nil {
		return fmt.Errorf("open llama for temporary bindings: %w", err)
	}

	// llama-ext.h can export C++ symbols under the Itanium or MSVC ABI.
	modelMoECacheHostExpertsSizeFunc = ffi.Fun{}
	for _, name := range []string{
		"llama_model_moe_cache_host_experts_size",
		"_Z39llama_model_moe_cache_host_experts_sizePK11llama_model",
		"?llama_model_moe_cache_host_experts_size@@YA_KPEBUllama_model@@@Z",
	} {
		if fn, err := lib.Prep(name, &ffi.TypeUint64, &ffi.TypePointer); err == nil {
			modelMoECacheHostExpertsSizeFunc = fn
			break
		}
	}

	if err := lib.Close(); err != nil {
		return fmt.Errorf("close llama lookup handle: %w", err)
	}
	return nil
}

// modelMoECacheHostExpertsSize reports eligible expert bytes, not cache usage.
// A dense model returns zero; older libraries omit the accessor.
func modelMoECacheHostExpertsSize(model llama.Model) (uint64, bool) {
	if model == 0 || modelMoECacheHostExpertsSizeFunc.Cif == nil {
		return 0, false
	}
	var size uint64
	modelMoECacheHostExpertsSizeFunc.Call(&size, &model)
	return size, true
}
