package models

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
)

// ModelInfo represents the model's card information.
type ModelInfo struct {
	ID             string
	HasProjection  bool
	HasMTP         bool
	Desc           string
	Size           uint64
	FileType       int64
	Quantization   string
	IsEmbedModel   bool
	IsRerankModel  bool
	IsSpeechModel  bool
	Metadata       map[string]string
	Weights        *gguf.WeightBreakdown `json:"-"` // Optional tensor accounting for local analysis.
	vocabularySize int64                 // Output rows recovered from tensors when GGUF omits vocab_size.
	lazyTable      vram.LazyTable        // Eligible table and shard isolation recovered from local descriptors.
	hasDFlash      bool                  // DFlash2 or DSpark candidate; proposal depth is resolved at load time.
}

// =============================================================================

// ModelInformation reads a GGUF model file and extracts model information.
// The first gguf.HeaderFetchSize bytes are read into memory and parsed via
// the shared sdk/kronk/gguf reader so the SDK and tools side stay in sync
// on metadata semantics (notably ARRAY-typed values).
func (m *Models) ModelInformation(modelID string) (ModelInfo, error) {
	path, err := m.FullPath(modelID)
	if err != nil {
		return ModelInfo{}, fmt.Errorf("failed to retrieve path modelID[%s] file: %w", modelID, err)
	}

	info, _, err := m.modelInfoForConfig(modelID, path, ModelConfig{})
	return info, err
}

func (m *Models) modelInfoForConfig(modelID string, fp Path, cfg ModelConfig) (ModelInfo, Path, error) {
	draft, err := m.resolveDrafterFile(modelID, fp, cfg)
	if err != nil {
		return ModelInfo{}, Path{}, err
	}
	fp.DraftFile = draft
	// Probe only selected MTP metadata. DFlash2 and DSpark have their own
	// compatibility checks and auto fallback; their selection alone is enough
	// to keep the conservative logits estimate.
	if fp.MTPFile != draft {
		fp.MTPFile = ""
	}
	info, err := ModelInfoFromPath(modelID, fp.ModelFiles, fp.ProjFile, fp.MTPFile)
	if err != nil {
		return ModelInfo{}, Path{}, err
	}
	if draft != "" && fp.MTPFile == "" {
		info.hasDFlash = true
	}
	return info, fp, nil
}

// ModelInfoFromPath builds ModelInfo directly from on-disk model file paths,
// without requiring a catalog/basePath. It backs ModelInformation and lets
// callers that already hold raw file paths (e.g. SDK auto-tune via kronk.New)
// run the analysis. id supplies fallback identity hints and the ID field;
// when empty it is derived from the first model file name.
func ModelInfoFromPath(id string, modelFiles []string, projFile string, drafterFile string) (ModelInfo, error) {
	if len(modelFiles) == 0 {
		return ModelInfo{}, fmt.Errorf("model-info-from-path: no model files provided")
	}

	if id == "" {
		base := filepath.Base(modelFiles[0])
		id = strings.TrimSuffix(base, filepath.Ext(base))
	}

	var totalSize uint64
	for _, mf := range modelFiles {
		info, err := os.Stat(mf)
		if err != nil {
			return ModelInfo{}, fmt.Errorf("failed to stat file: %w", err)
		}
		totalSize += uint64(info.Size())
	}

	data, err := gguf.ReadHeaderBytes(modelFiles[0])
	if err != nil {
		return ModelInfo{}, err
	}

	metadata, err := gguf.ParseMetadata(data)
	if err != nil {
		return ModelInfo{}, fmt.Errorf("model-information: %w", err)
	}

	var hasMTP, hasDFlash bool
	if drafterFile != "" {
		data, err := gguf.ReadHeaderBytes(drafterFile)
		if err != nil {
			return ModelInfo{}, fmt.Errorf("model-information: read drafter: %w", err)
		}
		drafter, err := gguf.ParseMetadata(data)
		if err != nil {
			return ModelInfo{}, fmt.Errorf("model-information: parse drafter: %w", err)
		}
		profile := arch.Resolve(drafter)
		hasDFlash = profile.Architecture == "dflash"
		speculation := profile.Speculation
		hasMTP = speculation.SharedKVCompanion || speculation.NextNPredictLayers > 0 && speculation.MTPArchitecture != modelprofile.MTPArchitectureNone
	}
	result := ModelInfoFromMetadata(id, metadata, totalSize, projFile != "", hasMTP)
	result.hasDFlash = hasDFlash

	if projFile != "" {
		data, err := gguf.ReadHeaderBytes(projFile)
		if err != nil {
			return ModelInfo{}, fmt.Errorf("model-information: read projector: %w", err)
		}
		projector, err := gguf.ParseMetadata(data)
		if err != nil {
			return ModelInfo{}, fmt.Errorf("model-information: parse projector: %w", err)
		}
		result.IsSpeechModel = arch.ResolveBundle(metadata, projector, id).Purpose == modelprofile.PurposeSpeech
	}

	var tensors []gguf.TensorInfo
	var shards [][]gguf.TensorInfo

	for _, mf := range modelFiles {
		data, err := gguf.ReadHeaderBytes(mf)
		if err != nil {
			return ModelInfo{}, fmt.Errorf("model-information: %w", err)
		}

		_, shardTensors, err := gguf.ParseHeaderAndTensors(data, int64(totalSize))
		if err != nil {
			// Metadata-only analysis remains available when the fetched
			// header does not contain the complete tensor table.
			return result, nil
		}

		tensors = append(tensors, shardTensors...)
		shards = append(shards, shardTensors)
	}

	profile := arch.Resolve(metadata)
	result.lazyTable = vram.LazyTableForShards(profile, shards)
	blockCount := profile.Dimensions.BlockCount
	if len(tensors) > 0 && blockCount > 0 {
		wb := gguf.CategorizeWeights(tensors, blockCount)
		result.Weights = &wb
	}
	for _, tensor := range tensors {
		if (tensor.Name == "token_embd.weight" || tensor.Name == "output.weight") && tensor.FitsRank(2) {
			result.vocabularySize = max(result.vocabularySize, tensor.Dims[1])
		}
	}

	return result, nil
}

// ModelInfoFromMetadata builds ModelInfo from an already-parsed GGUF header.
// This lets callers run model analysis without loading the model or rereading
// header bytes they already hold.
func ModelInfoFromMetadata(id string, metadata map[string]string, size uint64, hasProjection bool, hasMTP bool) ModelInfo {
	profile := arch.ResolveForModel(metadata, id)
	fileType, err := gguf.ParseInt64(metadata, "general.file_type")
	quantization := ""
	if err == nil {
		quantization = gguf.FileTypeName(fileType)
	}

	return ModelInfo{
		ID:            id,
		HasProjection: hasProjection,
		HasMTP:        hasMTP,
		Desc:          metadata["general.name"],
		Size:          size,
		FileType:      fileType,
		Quantization:  quantization,
		IsEmbedModel:  profile.Purpose == modelprofile.PurposeEmbedding,
		IsRerankModel: profile.Purpose == modelprofile.PurposeRerank,
		IsSpeechModel: profile.Purpose == modelprofile.PurposeSpeech,
		Metadata:      metadata,
	}
}

// TokenizerFingerprint reads a model's GGUF file and extracts a fingerprint
// string that identifies the tokenizer. Models sharing the same fingerprint
// use compatible tokenizers and can be paired for speculative decoding.
// The fingerprint format is "<tokenizer_model>:<tokenizer_pre>".
func (m *Models) TokenizerFingerprint(modelID string) string {
	path, err := m.FullPath(modelID)
	if err != nil || len(path.ModelFiles) == 0 {
		return ""
	}

	return tokenizerFingerprintFromFile(path.ModelFiles[0])
}

// tokenizerFingerprintFromFile reads a GGUF file and extracts a fingerprint
// string that identifies the tokenizer. The fingerprint format is
// "<tokenizer_model>:<tokenizer_pre>".
func tokenizerFingerprintFromFile(filePath string) string {
	data, err := gguf.ReadHeaderBytes(filePath)
	if err != nil {
		return ""
	}

	metadata, err := gguf.ParseMetadata(data)
	if err != nil {
		return ""
	}

	tokenizerModel := metadata["tokenizer.ggml.model"]
	tokenizerPre := metadata["tokenizer.ggml.pre"]

	if tokenizerModel == "" {
		return ""
	}

	return tokenizerModel + ":" + tokenizerPre
}
