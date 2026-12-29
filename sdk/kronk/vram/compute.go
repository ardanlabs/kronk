package vram

import (
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

// ComputeMemory separates shared execution workspace from the runtime allowance
// and safety margin. These are per native context, not fixed per-slot costs;
// Calculate reports the combined breakdown for all configured compute contexts.
type ComputeMemory struct {
	WorkspaceGPU        int64 // Architecture-specific scratch plus activation storage.
	WorkspaceCPU        int64 // Host scratch that coexists with GPU workspace.
	RuntimeAllowanceGPU int64 // Fixed backend/bookkeeping allowance per context.
	MarginGPU           int64 // Architecture's safety margin for GPU compute memory.
	MarginCPU           int64 // Architecture's safety margin for host workspace.
}

// GPUBytes returns the GPU compute reservation, including allowance and margin.
func (m ComputeMemory) GPUBytes() int64 {
	return m.WorkspaceGPU + m.RuntimeAllowanceGPU + m.MarginGPU
}

// CPUBytes returns the host compute reservation, including margin.
func (m ComputeMemory) CPUBytes() int64 {
	return m.WorkspaceCPU + m.MarginCPU
}

// EstimateComputeBuffer estimates GPU compute storage, including the selected
// architecture's margin. Architecture-specific paths also estimate host storage;
// Calculate includes that storage in system and unified-memory totals.
func EstimateComputeBuffer(input Input) int64 {
	return estimateComputeMemory(input).GPUBytes()
}

func estimateComputeMemory(input Input) ComputeMemory {
	memory := selectMemoryPolicy(input).compute(input)
	gpu, cpu := unifiedAttentionWorkspace(input)
	if gpu != 0 || cpu != 0 {
		memory.WorkspaceGPU += gpu
		memory.WorkspaceCPU += cpu
		memory.MarginGPU = (memory.WorkspaceGPU + memory.RuntimeAllowanceGPU) / 10
		memory.MarginCPU = memory.WorkspaceCPU / 10
	}
	return memory
}

// memoryPolicy keeps architecture selection consistent across compute, persistent
// state, and per-device cache sizing. A nil deviceCache uses proportional sizing.
type memoryPolicy struct {
	compute     func(Input) ComputeMemory
	cache       func(Input) gguf.KVCache
	deviceCache func(Input, []float64) []int64
}

func selectMemoryPolicy(input Input) memoryPolicy {
	policy := memoryPolicy{
		compute: genericComputeMemory,
		cache:   genericCache,
	}

	switch {
	case input.dspark.BlockSize > 0:
		policy.compute = dsparkComputeMemory
	case input.dflash2.BlockSize > 0:
		policy.compute = dflash2ComputeMemory
	case input.ComputeKind == modelprofile.ComputeChatterboxTurboBackbone:
		policy.compute = chatterboxTurboBackboneMemory
	case input.ComputeKind == modelprofile.ComputeChatterboxTurboDecoder:
		policy.compute = chatterboxTurboDecoderMemory
		policy.cache = noPersistentCache
	case input.ComputeKind == modelprofile.ComputeQwen3TTSBackbone:
		policy.compute = qwen3TTSBackboneMemory
	case input.ComputeKind == modelprofile.ComputeQwen3TTSDecoder:
		policy.compute = qwen3TTSDecoderMemory
		policy.cache = noPersistentCache
	case input.ComputeKind == modelprofile.ComputeKokoroBackbone:
		policy.compute = kokoroBackboneMemory
		policy.cache = noPersistentCache
	case input.ComputeKind == modelprofile.ComputeKokoroDecoder:
		policy.compute = kokoroDecoderMemory
		policy.cache = noPersistentCache
	case input.ComputeKind == modelprofile.ComputeTinyVocaBackbone:
		policy.compute = tinyVocaBackboneMemory
		policy.cache = noPersistentCache
	case input.ComputeKind == modelprofile.ComputeTinyVocaDecoder:
		policy.compute = tinyVocaDecoderMemory
		policy.cache = noPersistentCache
	case input.ComputeKind == modelprofile.ComputeDeepSeek41:
		policy.compute = deepseek41ComputeMemory
		policy.cache = deepseek41Cache
		policy.deviceCache = layerDeviceCache
	case len(input.LayerReuse) > 0:
		policy.cache = glmLoopCache
		policy.deviceCache = layerDeviceCache
	case input.ComputeKind == modelprofile.ComputeGemma4:
		policy.compute = gemma4ComputeMemory
	case input.ComputeKind == modelprofile.ComputeQwen35:
		policy.compute = qwen35ComputeMemory
	case input.ComputeKind == modelprofile.ComputeGPTOSS:
		policy.compute = gptossComputeMemory
	case input.ComputeKind == modelprofile.ComputeSpark:
		policy.compute = sparkComputeMemory
	case input.ComputeKind == modelprofile.ComputeMistral3:
		policy.compute = mistral3ComputeMemory
	case input.ComputeKind == modelprofile.ComputeLFM2:
		policy.compute = lfm2ComputeMemory
	case input.ComputeKind == modelprofile.ComputeGLM4MoE:
		policy.compute = glm4moeComputeMemory
	case input.ComputeKind == modelprofile.ComputeGemma3:
		policy.compute = gemma3ComputeMemory
	case input.ComputeKind == modelprofile.ComputeLlama:
		policy.compute = llamaComputeMemory
	case input.ComputeKind == modelprofile.ComputeClef:
		policy.compute = clefComputeMemory
		policy.cache = noPersistentCache
	case input.ComputeKind == modelprofile.ComputeClefOmni:
		policy.compute = clefOmniComputeMemory
		policy.cache = noPersistentCache
	case input.ComputeKind == modelprofile.ComputeModernBERT:
		policy.compute = modernbertComputeMemory
		policy.cache = noPersistentCache
	case input.ComputeKind == modelprofile.ComputeLFM3:
		policy.compute = lfm3ComputeMemory
	case input.ComputeKind == modelprofile.ComputeKimiK3:
		policy.cache = kimiCache
	case input.KVCacheOffload && !input.MTPContext && (input.Architecture == "kimi-k31" || isDSA(input.Architecture)):
		policy.cache = dsaCache
	case input.ComputeKind == modelprofile.ComputeInkling:
		policy.compute = inklingComputeMemory
		policy.cache = inklingCache
	case input.ComputeKind == modelprofile.ComputeNemoChonk:
		policy.compute = nemoChonkComputeMemory
	case input.ComputeKind == modelprofile.ComputeIndexed || input.IndexerKeyLength > 0:
		policy.compute = qwen4expComputeMemory
	}

	if input.NoPersistentCache {
		policy.cache = noPersistentCache
		policy.deviceCache = nil
	}

	return policy
}
