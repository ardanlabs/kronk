package vram

import (
	"fmt"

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

// buildFromMetadata resolves architecture-specific facts once for both local
// and remote inputs. Model profiles own architecture rules; Calculate owns math.
func buildFromMetadata(metadata map[string]string, shards [][]gguf.TensorInfo, modelSizeBytes int64, cfg Config) (Result, error) {
	var tensors []gguf.TensorInfo
	for _, shard := range shards {
		tensors = append(tensors, shard...)
	}

	profile := arch.ResolveWithTensors(metadata, tensors)
	if err := profile.ValidateForVRAM(); err != nil {
		return Result{}, fmt.Errorf("build-from-metadata: %w", err)
	}

	if profile.Role == modelprofile.RoleVisionEncoder {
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
		return Result{
			Input:            Input{ModelSizeBytes: modelSizeBytes},
			TotalVRAM:        modelSizeBytes + compute,
			ModelWeightsGPU:  modelSizeBytes,
			ComputeBufferEst: compute,
		}, nil
	}

	if profile.Purpose == modelprofile.PurposeSpeech || profile.ComputeKind == modelprofile.ComputeChatterboxTurboBackbone {
		if profile.ComputeKind != modelprofile.ComputeChatterboxTurboBackbone && profile.ComputeKind != modelprofile.ComputeQwen3TTSBackbone && profile.ComputeKind != modelprofile.ComputeKokoroBackbone && profile.ComputeKind != modelprofile.ComputeTinyVocaBackbone {
			return Result{}, fmt.Errorf("build-from-metadata: unsupported speech backbone allocation family")
		}
		switch profile.ComputeKind {
		case modelprofile.ComputeKokoroBackbone:
			// Kokoro's duration predictor, not the autoregressive frame cap,
			// determines waveform length. Keep the speech marker for planners.
			cfg.Speech = &SpeechConfig{}
		case modelprofile.ComputeTinyVocaBackbone:
			if err := tinyVocaSpeechLimits(cfg.Speech); err != nil {
				return Result{}, err
			}
			cfg.Speech = &SpeechConfig{MaxFrames: 512}
		default:
			frames, err := speechFrames(cfg.Speech)
			if err != nil {
				return Result{}, err
			}
			cfg.Speech = &SpeechConfig{MaxFrames: frames}
		}
		if cfg.ContextWindow <= 0 {
			cfg.ContextWindow = 2048
		}
		if cfg.NUBatch <= 0 {
			cfg.NUBatch = 512
		}
		if cfg.Slots <= 0 {
			cfg.Slots = 1
		}
		if cfg.BytesPerElement <= 0 {
			cfg.BytesPerElement = BytesPerElementF16
		}
	}

	if profile.ComputeKind != modelprofile.ComputeChatterboxTurboBackbone && profile.ComputeKind != modelprofile.ComputeQwen3TTSBackbone && profile.ComputeKind != modelprofile.ComputeKokoroBackbone && profile.ComputeKind != modelprofile.ComputeTinyVocaBackbone {
		cfg.Speech = nil
	}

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
	embeddedMTP := att.NextNPredictLayers > 0 && modelprofile.MTPEnabled(profile.Speculation.MTPArchitecture)
	if recurrentStateCopies == 1 && embeddedMTP {
		recurrentStateCopies = max(cfg.EmbeddedMTPStateCopies, 1)
	}
	computeContexts := max(cfg.ComputeContexts, 1)
	if computeContexts == 1 && embeddedMTP && cfg.EmbeddedMTPStateCopies > 1 {
		computeContexts = 2
	}
	outputRows := cfg.OutputRows
	if outputRows <= 0 && profile.Purpose == modelprofile.PurposeGeneration {
		switch profile.ComputeKind {
		case modelprofile.ComputeQwen35, modelprofile.ComputeGPTOSS,
			modelprofile.ComputeMistral3, modelprofile.ComputeLFM2,
			modelprofile.ComputeGLM4MoE, modelprofile.ComputeGemma3, modelprofile.ComputeLlama,
			modelprofile.ComputeDeepSeek41:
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
			if (tensor.Name == "token_embd.weight" || tensor.Name == "output.weight") && len(tensor.Dims) == 2 {
				vocabularySize = max(vocabularySize, tensor.Dims[1])
			}
		}
	}

	var speechEmbeddingBytes int64
	if profile.ComputeKind == modelprofile.ComputeQwen3TTSBackbone {
		vocabularySize = 0
		for _, tensor := range tensors {
			if tensor.Name == "token_embd.weight" && len(tensor.Dims) == 2 && tensor.Dims[0] == embeddingLength {
				// Qwen's table combines text and codec vocabularies; its
				// output projection has fewer rows than this helper cache.
				vocabularySize = tensor.Dims[1]
				if tensor.GGMLType != 0 {
					speechEmbeddingBytes = tensor.Bytes
				}
			}
		}
	}
	if cfg.Speech != nil && (vocabularySize <= 0 || embeddingLength <= 0) {
		return Result{}, fmt.Errorf("build-from-metadata: speech requires vocabulary and embedding dimensions")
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
		speechEmbeddingBytes:        speechEmbeddingBytes,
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
		SWAFull:                     cfg.SWAFull,
		VTransposed:                 cfg.VTransposed,
	}

	if profile.ComputeKind == modelprofile.ComputeKokoroBackbone {
		input.NoPersistentCache = true
		input.kokoroFFNLength = profile.Dimensions.FeedForwardLength
	}

	if profile.ComputeKind == modelprofile.ComputeTinyVocaBackbone {
		input.NoPersistentCache = true
		input.tinyVocaFFNLength = profile.Dimensions.FeedForwardLength
	}

	if profile.ComputeKind == modelprofile.ComputeClefOmni {
		// The Qwen3VL MoE loader accepts per-layer expert widths and
		// otherwise divides the aggregate FFN width by experts used.
		widths, _ := gguf.ParseInt64OrArray(metadata, profile.Architecture+".expert_feed_forward_length")
		for _, width := range widths {
			input.clefOmniExpertFFNLength = max(input.clefOmniExpertFFNLength, width)
		}
		if input.clefOmniExpertFFNLength <= 0 && moeInfo.ExpertUsedCount > 0 {
			input.clefOmniExpertFFNLength = profile.Dimensions.FeedForwardLength / moeInfo.ExpertUsedCount
		}
	}

	if profile.Architecture == "lfm3" {
		execution := modelprofile.DecisionContractFor(profile.Decision.Type).Execution
		if execution.Batch == modelprofile.DecisionBatchWholePrompt && execution.SingleSequence {
			// Keep this estimate scoped to LFM3. The execution contract
			// requires one whole-context batch and one final readout.
			input.NUBatch = cfg.ContextWindow
			input.Slots = 1
			input.OutputRows = 1
		}
	}

	if err := configureDSpark(&input, metadata, tensors); err != nil {
		return Result{}, fmt.Errorf("build-from-metadata: %w", err)
	}

	return Calculate(input), nil
}
