package vram

import (
	"cmp"
	"fmt"
	"math"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
)

// FromBytes computes the VRAM requirements directly from already-fetched
// GGUF header bytes (typically the first gguf.HeaderFetchSize bytes from
// the catalog cache or a local file). totalSize is the on-disk size of
// all model files combined.
func FromBytes(data []byte, totalSize int64, cfg Config) (Result, error) {
	metadata, tensors, err := gguf.ParseHeaderAndTensors(data, totalSize)
	if err != nil {
		return Result{}, fmt.Errorf("from-bytes: %w", err)
	}

	return buildFromMetadata(metadata, [][]gguf.TensorInfo{tensors}, totalSize, cfg)
}

// ProjectorFromBytes estimates a configured projector from its GGUF header.
// An unrecognized artifact contributes its file size, never a language model's
// KV cache or activation workspace. Malformed GGUF headers still return errors.
func ProjectorFromBytes(data []byte, totalSize int64, cfg Config) (Result, error) {
	metadata, tensors, err := gguf.ParseHeaderAndTensors(data, totalSize)
	if err != nil {
		return Result{}, fmt.Errorf("projector-from-bytes: %w", err)
	}
	profile := arch.ResolveWithTensors(metadata, tensors)
	if profile.Role != modelprofile.RoleVisionEncoder {
		return Result{
			Input:     Input{ModelSizeBytes: totalSize},
			TotalVRAM: totalSize, ModelWeightsGPU: totalSize,
		}, nil
	}
	return projectorResult(profile, metadata, tensors, totalSize, cfg)
}

// buildFromMetadata resolves architecture-specific facts once for both local
// and remote inputs. Model profiles own architecture rules; Calculate owns math.
func buildFromMetadata(metadata map[string]string, shards [][]gguf.TensorInfo, modelSizeBytes int64, cfg Config) (Result, error) {
	var tensors []gguf.TensorInfo
	for _, shard := range shards {
		tensors = append(tensors, shard...)
	}

	profile := arch.ResolveWithTensors(metadata, tensors)
	if profile.Role == modelprofile.RoleVisionEncoder {
		return projectorResult(profile, metadata, tensors, modelSizeBytes, cfg)
	}
	if err := profile.ValidateForVRAM(); err != nil {
		return Result{}, fmt.Errorf("build-from-metadata: %w", err)
	}

	cfg, err := normalizeSpeechConfig(profile, cfg)
	if err != nil {
		return Result{}, err
	}

	if cfg.KVCacheOffload && !cfg.MTPContext {
		PrepareKVCacheOffload(&profile, metadata)
	}
	input := inputFromProfile(profile, shards, tensors, modelSizeBytes, cfg)
	if err := configureArchitectureInput(&input, profile, metadata, tensors); err != nil {
		return Result{}, fmt.Errorf("build-from-metadata: %w", err)
	}

	return Calculate(input), nil
}

// projectorResult separates decoder-specific constructors from ordinary vision
// projectors, which do not use language-model context normalization.
func projectorResult(profile modelprofile.Profile, metadata map[string]string, tensors []gguf.TensorInfo, modelSizeBytes int64, cfg Config) (Result, error) {
	if err := profile.ValidateForVRAM(); err != nil {
		return Result{}, fmt.Errorf("build-from-metadata: %w", err)
	}
	if metadata["clip.has_gen_audio_encoder"] == "true" {
		switch profile.ComputeKind {
		case modelprofile.ComputeChatterboxTurboDecoder:
			return chatterboxTurboDecoderResult(tensors, modelSizeBytes, cfg)
		case modelprofile.ComputeQwen3TTSDecoder:
			return qwen3TTSDecoderResult(tensors, modelSizeBytes, cfg)
		case modelprofile.ComputeKokoroDecoder:
			return kokoroDecoderResult(tensors, modelSizeBytes, cfg)
		case modelprofile.ComputeTinyVocaDecoder:
			return tinyVocaDecoderResult(metadata, tensors, modelSizeBytes, cfg)
		default:
			return Result{}, fmt.Errorf("build-from-metadata: unsupported speech decoder allocation family")
		}
	}
	// A projector also reserves a compute arena. Retain the common
	// small-model floor; image-dependent peaks remain approximate.
	compute := EstimateComputeBuffer(Input{ModelSizeBytes: modelSizeBytes})
	if cfg.GPULayers != -1 {
		// MTMD reserves a separate F32 output buffer for the metadata
		// context and each concurrent media request. Batch-capable graphs
		// reserve at least the native default of 1024 output tokens.
		width := projectorBatchWidth(metadata, tensors)
		slots := max(cfg.Slots, 1)
		if width > 0 {
			if width > math.MaxInt32 || slots >= (math.MaxInt64-modelSizeBytes-compute)/(4*1024*width) {
				return Result{}, fmt.Errorf("projector output reservation too large: width %d, slots %d", width, slots)
			}
			compute += 4 * 1024 * width * (slots + 1)
		}
	}
	return Result{
		Input:            Input{ModelSizeBytes: modelSizeBytes},
		TotalVRAM:        modelSizeBytes + compute,
		ModelWeightsGPU:  modelSizeBytes,
		ComputeBufferEst: compute,
	}, nil
}

// projectorBatchWidth follows b13548's support_batch and n_mmproj_embd.
func projectorBatchWidth(metadata map[string]string, tensors []gguf.TensorInfo) int64 {
	var name string
	switch cmp.Or(metadata["clip.projector_type"], metadata["clip.vision.projector_type"]) {
	case "gemma4v":
		name = "mm.input_projection.weight"
	case "internvl":
		name = "mm.model.mlp.3.weight"
	case "deepseekocr", "deepseekocr2":
		name = "mm.model.fc.weight"
	default:
		return 0
	}
	for _, tensor := range tensors {
		if tensor.Name == name && tensor.FitsRank(2) {
			return tensor.Dims[1]
		}
	}
	return 0
}

func tensorsByName(tensors []gguf.TensorInfo) map[string]gguf.TensorInfo {
	byName := make(map[string]gguf.TensorInfo, len(tensors))
	for _, tensor := range tensors {
		byName[tensor.Name] = tensor
	}
	return byName
}

// For estimates that infer the operation from its weights, use the smallest
// rank consistent with the stored axes. Known operations use FitsRank instead
// because a single output channel can be a required dimension.
func inferredRank(tensor gguf.TensorInfo) int {
	rank := len(tensor.Dims)
	for rank > 1 && tensor.Dims[rank-1] == 1 {
		rank--
	}
	return rank
}

// inputFromProfile keeps the shared profile/config translation and capacity
// normalization together. Family-specific preparation follows this mapping.
func inputFromProfile(profile modelprofile.Profile, shards [][]gguf.TensorInfo, tensors []gguf.TensorInfo, modelSizeBytes int64, cfg Config) Input {
	blockCount := profile.Dimensions.BlockCount
	headCountKV := profile.Dimensions.HeadCountKV
	keyLength := profile.Dimensions.KeyLength
	valueLength := profile.Dimensions.ValueLength
	embeddingLength := profile.Dimensions.EmbeddingLength
	moeInfo := profile.MoE
	var moePtr *gguf.MoEInfo
	if moeInfo.IsMoE {
		moePtr = &moeInfo
	}

	var weights *gguf.WeightBreakdown
	if len(tensors) > 0 {
		wb := gguf.CategorizeWeights(tensors, blockCount)
		weights = &wb
	}

	att := profile.Attention
	if att.FullHeadCountKV > 0 {
		headCountKV = att.FullHeadCountKV
	}
	if att.FullKeyLength > 0 {
		keyLength = att.FullKeyLength
	}
	if att.FullValueLength > 0 {
		valueLength = att.FullValueLength
	}
	recurrentStateCopies := max(cfg.RecurrentStateCopies, 1)
	// Embedded NextN weights alone do not imply a loaded draft context.
	// Use the same runtime activation gate as model loading and planning.
	embeddedMTP := profile.Speculation.SupportsEmbeddedMTP()
	if recurrentStateCopies == 1 && embeddedMTP {
		recurrentStateCopies = max(cfg.EmbeddedMTPStateCopies, 1)
	}
	computeContexts := max(cfg.ComputeContexts, 1)
	if computeContexts == 1 && embeddedMTP && cfg.EmbeddedMTPStateCopies > 1 {
		computeContexts = 2
	}
	outputRows := cfg.OutputRows
	// Kev's Qwen3.5 graph reserves the vocabulary projection for every
	// embedding row. Leave the full-batch estimate in place for that graph.
	fullBatch := profile.ComputeKind == modelprofile.ComputeQwen35 && modelprofile.DecisionContractFor(profile.Decision.Type).Execution.AllTokenOutputs
	if outputRows <= 0 && profile.Purpose == modelprofile.PurposeGeneration && !fullBatch {
		switch profile.ComputeKind {
		case modelprofile.ComputeQwen35, modelprofile.ComputeGPTOSS,
			modelprofile.ComputeMistral3, modelprofile.ComputeLFM2,
			modelprofile.ComputeGLM4MoE, modelprofile.ComputeGemma3, modelprofile.ComputeLlama,
			modelprofile.ComputeDeepSeek41, modelprofile.ComputeNemoChonk:
			// Generation caps logits at one current row plus NDraft rows
			// per slot, matching current/rollback copies from callers.
			// Own-KV MTP emits only one row per slot.
			outputRows = max(cfg.Slots, 1) * recurrentStateCopies
			if cfg.MTPContext {
				outputRows = max(cfg.Slots, 1)
			}
		}
	}
	vocabularySize := profile.Dimensions.VocabularySize
	if vocabularySize <= 0 {
		// GGUF commonly omits vocab_size. Tensor dimensions retain the
		// exact count even when token strings contain spaces or delimiters.
		for _, tensor := range tensors {
			if (tensor.Name == "token_embd.weight" || tensor.Name == "output.weight") && tensor.FitsRank(2) {
				vocabularySize = max(vocabularySize, tensor.Dims[1])
			}
		}
	}

	input := Input{
		WeightLoading:               cfg.WeightLoading,
		LazyTable:                   LazyTableForShards(profile, shards),
		Architecture:                profile.Architecture,
		NoPersistentCache:           profile.NoPersistentCache,
		ComputeBackend:              cfg.ComputeBackend,
		ComputeKind:                 profile.ComputeKind,
		VocabularySize:              vocabularySize,
		ModelSizeBytes:              modelSizeBytes,
		ContextWindow:               cfg.ContextWindow,
		BlockCount:                  blockCount,
		HeadCount:                   profile.Dimensions.HeadCount,
		HeadCountKV:                 headCountKV,
		KeyLength:                   keyLength,
		ValueLength:                 valueLength,
		SWAHeadCountKV:              att.SWAHeadCountKV,
		SWAKeyLength:                att.SWAKeyLength,
		SWAValueLength:              att.SWAValueLength,
		HeadCountKVByLayer:          att.HeadCountKV,
		BytesPerElement:             cfg.BytesPerElement,
		TypeK:                       cfg.TypeK,
		TypeV:                       cfg.TypeV,
		Slots:                       cfg.Slots,
		SlidingWindow:               att.SlidingWindow,
		SlidingWindowLayers:         att.SlidingWindowLayers,
		SharedKVLayers:              att.SharedKVLayers,
		SWAPattern:                  att.SWAPattern,
		RecurrentPattern:            att.RecurrentPattern,
		NextNPredictLayers:          att.NextNPredictLayers,
		MTPContext:                  cfg.MTPContext,
		IndexerKeyLength:            att.IndexerKeyLength,
		IndexerCompression:          att.IndexerCompression,
		IndexerTopK:                 att.IndexerTopK,
		CompressRatios:              att.CompressRatios,
		KVSources:                   att.KVSources,
		IndexerSources:              att.IndexerSources,
		CandidateSourceLayer:        att.CandidateSourceLayer,
		CandidateTopKBlocks:         att.CandidateTopKBlocks,
		CandidateBlockSize:          att.CandidateBlockSize,
		HyperConnections:            att.HyperConnections,
		QueryRank:                   att.QueryRank,
		OutputRank:                  att.OutputRank,
		OutputGroups:                att.OutputGroups,
		IndexerHeads:                att.IndexerHeads,
		LayerEmbeddingLength:        att.LayerEmbeddingLength,
		LayerEmbeddingRows:          att.LayerEmbeddingRows,
		PLEConvKernel:               profile.PLEConvKernel,
		RecurrentStateBytes:         att.RecurrentStateBytes,
		RecurrentStateCopies:        recurrentStateCopies,
		RecurrentStateBytesByLayer:  att.RecurrentStateBytesByLayer,
		RecurrentReplayBytesByLayer: att.RecurrentReplayBytesByLayer,
		NBatch:                      cfg.NBatch,
		NUBatch:                     cfg.NUBatch,
		Speech:                      cfg.Speech,
		OutputRows:                  outputRows,
		KVUnified:                   cfg.KVUnified,
		EmbeddingLength:             embeddingLength,
		OutputEmbeddingLength:       profile.Dimensions.OutputEmbeddingLength,
		ComputeContexts:             computeContexts,
		MoE:                         moePtr,
		Weights:                     weights,
		TiedOutputFallback:          profile.TiedOutputFallback,
		GPULayers:                   cfg.GPULayers,
		ExpertLayersOnGPU:           cfg.ExpertLayersOnGPU,
		MoECacheSize:                cfg.MoECacheSize,
		KVCacheOnCPU:                cfg.KVCacheOnCPU,
		KVCacheOffload:              cfg.KVCacheOffload,
		SWAFull:                     cfg.SWAFull,
		VTransposed:                 cfg.VTransposed,
	}
	input.ApplyDecisionBatch(modelprofile.DecisionContractFor(profile.Decision.Type).Execution)
	return input
}

// ApplyDecisionBatch sizes the shared attention mask for multi-sequence,
// non-causal prompts. Each batch can attend over the entire unified cache.
func (input *Input) ApplyDecisionBatch(execution modelprofile.DecisionExecution) {
	if execution.Batch != modelprofile.DecisionBatchWholePrompt || !execution.NonCausal || execution.SingleSequence {
		return
	}
	input.NBatch, input.NUBatch = input.ContextWindow, input.ContextWindow
	input.KVUnified = true
	input.OutputRows = max(modelprofile.DecisionMaxLogitOutputs, input.Slots)
}

// configureArchitectureInput wires estimator-owned preparation without another
// architecture registry. Companion checks remain ordered and independent.
func configureArchitectureInput(input *Input, profile modelprofile.Profile, metadata map[string]string, tensors []gguf.TensorInfo) error {
	switch profile.ComputeKind {
	case modelprofile.ComputeQwen3TTSBackbone:
		configureQwen3TTS(input, tensors)
	case modelprofile.ComputeKokoroBackbone:
		configureKokoro(input, profile)
	case modelprofile.ComputeTinyVocaBackbone:
		configureTinyVoca(input, profile)
	case modelprofile.ComputeClefOmni:
		configureClefOmni(input, profile, metadata)
	case modelprofile.ComputeNemoChonk:
		if err := configureNemoChonk(input, profile, metadata); err != nil {
			return err
		}
	}
	if input.Speech != nil && (input.VocabularySize <= 0 || input.EmbeddingLength <= 0) {
		return fmt.Errorf("speech requires vocabulary and embedding dimensions")
	}
	configureLFM3(input, profile)
	if input.Architecture == "dflash" {
		if err := gguf.ValidateDFlashFeatureTap(metadata); err != nil {
			return err
		}
	}
	if err := configureDSpark(input, metadata, tensors); err != nil {
		return err
	}
	return configureDFlash2(input, metadata, tensors)
}
