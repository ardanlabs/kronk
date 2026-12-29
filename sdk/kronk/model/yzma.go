// DO NOT DELETE THIS FILE when InitYzmaWorkarounds is empty.

package model

import (
	"fmt"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/loader"
	"github.com/jupiterrider/ffi"
)

// Temporary until https://github.com/hybridgroup/yzma/issues/594.
var modelMoECacheHostExpertsSizeFunc ffi.Fun

// Temporary until https://github.com/hybridgroup/yzma/issues/595.
var batchExtAddTokenAddr, batchExtSetPosAddr uintptr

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

	// Both symbols are required by llama.Load. Only use the fast path if
	// we can resolve the pair from the same handle.
	add, addErr := lib.Get("llama_batch_ext_add_token")
	pos, posErr := lib.Get("llama_batch_ext_set_pos")
	batchExtAddTokenAddr, batchExtSetPosAddr = 0, 0
	if addErr == nil && posErr == nil {
		batchExtAddTokenAddr, batchExtSetPosAddr = add, pos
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

// Reuse the argument vector across both calls. Passing individual arguments
// to SyscallN allocates a new vector for every token and every position.
type batchRowArgs struct {
	args [3]uintptr
	pos  *[4]llama.Pos
	pin  runtime.Pinner
}

func (b *extendedBatch) nativeAddToken(seq llama.SeqId, token llama.Token) (int32, error) {
	if b.row.pos == nil {
		return llama.BatchExtAddToken(b.native, seq, token)
	}

	b.row.args = [3]uintptr{uintptr(b.native), uintptr(seq), uintptr(token)}
	result, _, _ := purego.SyscallN(batchExtAddTokenAddr, b.row.args[:]...)
	idx := int32(result)
	// Match yzma's addResult, including the native index on rejection.
	switch {
	case idx >= 0:
		return idx, nil
	case idx == -1:
		return idx, llama.ErrBatchFull
	case idx == -2:
		return idx, llama.ErrBatchExtInvalidToken
	case idx == -3:
		return idx, llama.ErrBatchExtInvalidSeqID
	default:
		return idx, fmt.Errorf("%w: code %d", llama.ErrBatchExtRejected, idx)
	}
}

func (b *extendedBatch) nativeSetPos(idx int32, positions []llama.Pos) error {
	if b.row.pos == nil || len(positions) == 0 || len(positions) > len(b.row.pos) {
		return llama.BatchExtSetPos(b.native, idx, positions...)
	}

	// The native entry determines how many M-RoPE coordinates it reads.
	// Don't let a shorter row inherit coordinates from the previous row.
	clear(b.row.pos[:])
	copy(b.row.pos[:], positions)
	b.row.args = [3]uintptr{uintptr(b.native), uintptr(idx), uintptr(unsafe.Pointer(b.row.pos))}
	result, _, _ := purego.SyscallN(batchExtSetPosAddr, b.row.args[:]...)
	runtime.KeepAlive(b)
	if uint8(result) == 0 {
		return fmt.Errorf("%w: set position at index %d", llama.ErrBatchExtRejected, idx)
	}
	return nil
}
