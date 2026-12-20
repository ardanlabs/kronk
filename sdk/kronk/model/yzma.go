// DO NOT DELETE THIS FILE when InitYzmaWorkarounds is empty.

package model

import (
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/loader"
	"github.com/hybridgroup/yzma/pkg/mtmd"
	"github.com/jupiterrider/ffi"
)

// Temporary bindings for b13548. An unset Cif means the loaded library does
// not expose the operation. In particular, zero and false are valid results.
var (
	// https://github.com/hybridgroup/yzma/issues/577
	modelNEmbdNextNFunc ffi.Fun

	// https://github.com/hybridgroup/yzma/issues/580
	modelNDevicesFunc              ffi.Fun
	modelGetDeviceFunc             ffi.Fun
	modelLazySizeFunc              ffi.Fun
	getMemoryAvailableFunc         ffi.Fun
	modelMoeCacheBorrowNTokensFunc ffi.Fun
	getMoeCacheBorrowSizeFunc      ffi.Fun
	getComputeShareableFunc        ffi.Fun
	usesKVRowsFunc                 ffi.Fun
	setEmbeddingsLayerInpAttnFunc  ffi.Fun

	// https://github.com/hybridgroup/yzma/issues/579
	mtmdBatchClearFunc             ffi.Fun
	mtmdBatchTransferOutputFunc    ffi.Fun
	mtmdHelperDecodeBatchChunkFunc ffi.Fun
)

// InitYzmaWorkarounds borrows the libraries already loaded by llama.Load and
// mtmd.Load. Only the temporary lookup handles are closed here.
func InitYzmaWorkarounds(path string) error {
	path = loader.ResolvePath(path)
	lib, err := loader.Open(loader.GetLibraryFilename(path, "llama"))
	if err != nil {
		return fmt.Errorf("open llama for temporary bindings: %w", err)
	}

	ptr, i32 := &ffi.TypePointer, &ffi.TypeSint32
	modelNEmbdNextNFunc = prepYzma(lib, &ffi.TypeSint32, []*ffi.Type{ptr}, "llama_model_n_embd_nextn")

	// llama-ext.h exports C++ symbols under the Itanium or MSVC ABI.
	modelNDevicesFunc = prepYzma(lib, i32, []*ffi.Type{ptr}, "llama_model_n_devices",
		"_Z21llama_model_n_devicesPK11llama_model", "?llama_model_n_devices@@YAHPEBUllama_model@@@Z")
	modelGetDeviceFunc = prepYzma(lib, ptr, []*ffi.Type{ptr, i32}, "llama_model_get_device",
		"_Z22llama_model_get_devicePK11llama_modeli", "?llama_model_get_device@@YAPEAUggml_backend_device@@PEBUllama_model@@H@Z")
	modelLazySizeFunc = prepYzma(lib, &ffi.TypeUint64, []*ffi.Type{ptr}, "llama_model_lazy_size",
		"_Z21llama_model_lazy_sizePK11llama_model", "?llama_model_lazy_size@@YA_KPEBUllama_model@@@Z")
	getMemoryAvailableFunc = prepYzma(lib, &ffi.TypeUint64, nil, "llama_get_memory_available",
		"_Z26llama_get_memory_availablev", "?llama_get_memory_available@@YA_KXZ")
	modelMoeCacheBorrowNTokensFunc = prepYzma(lib, &ffi.TypeUint32, []*ffi.Type{ptr, ptr}, "llama_model_moe_cache_borrow_n_tokens",
		"_Z37llama_model_moe_cache_borrow_n_tokensPK11llama_modelP19ggml_backend_device",
		"?llama_model_moe_cache_borrow_n_tokens@@YAIPEBUllama_model@@PEAUggml_backend_device@@@Z")
	getMoeCacheBorrowSizeFunc = prepYzma(lib, &ffi.TypeUint64, []*ffi.Type{ptr, ptr}, "llama_get_moe_cache_borrow_size",
		"_Z31llama_get_moe_cache_borrow_sizePK13llama_contextP19ggml_backend_device",
		"?llama_get_moe_cache_borrow_size@@YA_KPEBUllama_context@@PEAUggml_backend_device@@@Z")
	getComputeShareableFunc = prepYzma(lib, &ffi.TypeUint8, []*ffi.Type{ptr}, "llama_get_compute_shareable",
		"_Z27llama_get_compute_shareablePK13llama_context", "?llama_get_compute_shareable@@YA_NPEBUllama_context@@@Z")
	usesKVRowsFunc = prepYzma(lib, &ffi.TypeUint8, []*ffi.Type{ptr}, "llama_uses_kv_rows",
		"_Z18llama_uses_kv_rowsPK13llama_context", "?llama_uses_kv_rows@@YA_NPEBUllama_context@@@Z")
	setEmbeddingsLayerInpAttnFunc = prepYzma(lib, &ffi.TypeUint8, []*ffi.Type{ptr, &ffi.TypeUint8}, "llama_set_embeddings_layer_inp_attn",
		"_Z35llama_set_embeddings_layer_inp_attnP13llama_contextb", "?llama_set_embeddings_layer_inp_attn@@YA_NPEAUllama_context@@_N@Z")
	if err := lib.Close(); err != nil {
		return fmt.Errorf("close llama lookup handle: %w", err)
	}

	media, err := loader.Open(loader.GetLibraryFilename(path, "mtmd"))
	if err != nil {
		return fmt.Errorf("open mtmd for temporary bindings: %w", err)
	}
	mtmdBatchClearFunc = prepYzma(media, &ffi.TypeVoid, []*ffi.Type{ptr}, "mtmd_batch_clear")
	mtmdBatchTransferOutputFunc = prepYzma(media, i32, []*ffi.Type{ptr, ptr, ptr, i32, i32, i32, i32}, "mtmd_batch_transfer_output")
	mtmdHelperDecodeBatchChunkFunc = prepYzma(media, i32, []*ffi.Type{ptr, ptr, ptr, ptr, i32, i32, i32, ptr, ptr, ptr}, "mtmd_helper_decode_batch_chunk")
	if err := media.Close(); err != nil {
		return fmt.Errorf("close mtmd lookup handle: %w", err)
	}
	return nil
}

func prepYzma(lib ffi.Lib, ret *ffi.Type, args []*ffi.Type, names ...string) ffi.Fun {
	for _, name := range names {
		if fn, err := lib.Prep(name, ret, args...); err == nil {
			return fn
		}
	}
	return ffi.Fun{}
}

// A missing width must stop MTP before a native row copy. Ordinary output
// width can be smaller than the hidden state on hyper-connection models.
func modelNEmbdNextN(model llama.Model) int32 {
	if model == 0 || modelNEmbdNextNFunc.Cif == nil {
		return 0
	}
	var result ffi.Arg
	modelNEmbdNextNFunc.Call(&result, &model)
	return int32(result)
}

// Only query devices selected by this model, not every registered backend.
func modelDevices(model llama.Model) ([]llama.GGMLBackendDevice, bool) {
	if model == 0 || modelNDevicesFunc.Cif == nil || modelGetDeviceFunc.Cif == nil {
		return nil, false
	}
	var count ffi.Arg
	modelNDevicesFunc.Call(&count, &model)
	devices := make([]llama.GGMLBackendDevice, 0, int32(count))
	for i := range int32(count) {
		var dev llama.GGMLBackendDevice
		modelGetDeviceFunc.Call(&dev, &model, &i)
		if dev != 0 {
			devices = append(devices, dev)
		}
	}
	return devices, true
}

func modelLazySize(model llama.Model) (uint64, bool) {
	if model == 0 || modelLazySizeFunc.Cif == nil {
		return 0, false
	}
	var size uint64
	modelLazySizeFunc.Call(&size, &model)
	return size, true
}

func getMemoryAvailable() (uint64, bool) {
	if getMemoryAvailableFunc.Cif == nil {
		return 0, false
	}
	var size uint64
	getMemoryAvailableFunc.Call(&size)
	return size, true
}

func modelMoeCacheBorrowNTokens(model llama.Model, dev llama.GGMLBackendDevice) (uint32, bool) {
	if model == 0 || dev == 0 || modelMoeCacheBorrowNTokensFunc.Cif == nil {
		return 0, false
	}
	var result ffi.Arg
	modelMoeCacheBorrowNTokensFunc.Call(&result, &model, &dev)
	return uint32(result), true
}

func getMoeCacheBorrowSize(ctx llama.Context, dev llama.GGMLBackendDevice) (uint64, bool) {
	if ctx == 0 || dev == 0 || getMoeCacheBorrowSizeFunc.Cif == nil {
		return 0, false
	}
	var size uint64
	getMoeCacheBorrowSizeFunc.Call(&size, &ctx, &dev)
	return size, true
}

func getComputeShareable(ctx llama.Context) (bool, bool) {
	if ctx == 0 || getComputeShareableFunc.Cif == nil {
		return false, false
	}
	var result ffi.Arg
	getComputeShareableFunc.Call(&result, &ctx)
	return byte(result) != 0, true
}

func usesKVRows(ctx llama.Context) (bool, bool) {
	if ctx == 0 || usesKVRowsFunc.Cif == nil {
		return false, false
	}
	var result ffi.Arg
	usesKVRowsFunc.Call(&result, &ctx)
	return byte(result) != 0, true
}

func setEmbeddingsLayerInpAttn(ctx llama.Context, enabled bool) (bool, bool) {
	if ctx == 0 || setEmbeddingsLayerInpAttnFunc.Cif == nil {
		return false, false
	}
	var result ffi.Arg
	setEmbeddingsLayerInpAttnFunc.Call(&result, &ctx, &enabled)
	return byte(result) != 0, true
}

// Clearing invalidates any borrowed output from the batch.
func mtmdBatchClear(batch mtmd.Batch) bool {
	if batch == 0 || mtmdBatchClearFunc.Cif == nil {
		return false
	}
	mtmdBatchClearFunc.Call(nil, &batch)
	return true
}

// pos is the start of the entire chunk, even when offset is nonzero.
// A negative result leaves dst unchanged.
func mtmdBatchTransferOutput(batch mtmd.Batch, chunk mtmd.InputChunk, dst llama.BatchExt, seq llama.SeqId, pos llama.Pos, offset, count int32) int32 {
	if batch == 0 || chunk == 0 || dst == 0 || mtmdBatchTransferOutputFunc.Cif == nil {
		return -1
	}
	var result ffi.Arg
	mtmdBatchTransferOutputFunc.Call(&result, &batch, &chunk, &dst, &seq, &pos, &offset, &count)
	return int32(result)
}

// callback is an optional native post-decode range callback. The caller owns
// the callback and user data for the duration of this synchronous call.
func mtmdHelperDecodeBatchChunk(ctx mtmd.Context, lctx llama.Context, chunk mtmd.InputChunk, batch mtmd.Batch, past llama.Pos, seq llama.SeqId, size int32, next *llama.Pos, callback, userData uintptr) int32 {
	if ctx == 0 || lctx == 0 || chunk == 0 || batch == 0 || size <= 0 || next == nil || mtmdHelperDecodeBatchChunkFunc.Cif == nil {
		return -1
	}
	var result ffi.Arg
	mtmdHelperDecodeBatchChunkFunc.Call(&result, &ctx, &lctx, &chunk, &batch, &past, &seq, &size, &next, &callback, &userData)
	return int32(result)
}
