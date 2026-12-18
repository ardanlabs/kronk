package model

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// Objects represent the different types of data that is being processed.
const (
	ObjectChatUnknown   = "chat.unknown"
	ObjectChatText      = "chat.completion.chunk"
	ObjectChatTextFinal = "chat.completion"
	ObjectChatMedia     = "chat.media"
)

// Roles represent the different roles that can be used in a chat.
const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleSystem    = "system"
	RoleTool      = "tool"
)

// FinishReasons represent the different reasons a response can be finished.
const (
	FinishReasonStop   = "stop"
	FinishReasonLength = "length"
	FinishReasonTool   = "tool_calls"
	FinishReasonError  = "error"
)

// =============================================================================

// ModelInfo represents the model's card information.
type ModelInfo struct {
	ID                 string
	HasProjection      bool
	Desc               string
	Size               uint64
	FileType           int32
	Quantization       string
	VRAMTotal          int64
	SlotMemory         int64
	NSWA               int32  // Effective SWA window in tokens; zero means the model does not use SWA.
	Type               string // Dense or MoE feed-forward parameter activation; independent of sequence processing.
	SequenceProcessing string // Attention-only, Recurrent, Hybrid, or Unknown topology.
	Architecture       string // GGUF architecture identifier.
	IsEmbedModel       bool
	IsRerankModel      bool
	IsDecisionModel    bool
	IsSpeechModel      bool
	Metadata           map[string]string
	Template           Template
	decisionProtocol   DecisionProtocol
	profile            modelprofile.Profile
}

func (mi ModelInfo) String() string {
	var flags []string

	if mi.HasProjection {
		flags = append(flags, "projection")
	}
	if mi.IsEmbedModel {
		flags = append(flags, "embed")
	}
	if mi.IsRerankModel {
		flags = append(flags, "rerank")
	}
	if mi.IsDecisionModel {
		flags = append(flags, "decision:"+mi.decisionProtocol.String())
	}
	if mi.IsSpeechModel {
		flags = append(flags, "speech")
	}

	flagStr := "none"
	if len(flags) > 0 {
		flagStr = strings.Join(flags, ", ")
	}

	sizeGB := float64(mi.Size) / (1000 * 1000 * 1000)

	return fmt.Sprintf("\nID[%s]\nDesc[%s]\nSize[%.2fGB]\nFileType[%d]\nQuantization[%s]\nNSWA[%d]\nTemplate[%s]\nType[%s]\nSequenceProcessing[%s]\nArchitecture[%s]\nFlags[%s]\n", mi.ID, mi.Desc, sizeGB, mi.FileType, mi.Quantization, mi.NSWA, mi.Template.FileName, mi.Type, mi.SequenceProcessing, mi.Architecture, flagStr)
}

func toModelInfo(cfg Config, model llama.Model) (ModelInfo, error) {
	desc := llama.ModelDesc(model)
	size := llama.ModelSize(model)
	fileType := llama.ModelFtype(model)
	count := llama.ModelMetaCount(model)
	metadata := make(map[string]string)

	for i := range count {
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					return
				}
			}()

			key, ok := llama.ModelMetaKeyByIndex(model, i)
			if !ok {
				return
			}

			value, ok := llama.ModelMetaValStrByIndex(model, i)
			if !ok {
				return
			}

			metadata[key] = value
		}()
	}

	// llama_model_meta_* deliberately omits GGUF arrays. Adapters declare
	// whether their profile needs topology facts restored from the file. An
	// otherwise generic, untemplated language model also needs file metadata to
	// distinguish dedicated speech from ordinary generation using general.tags.
	modelID := modelIDFromFiles(cfg.ModelFiles)
	profile := arch.ResolveForModel(metadata, modelID)

	needsTags := profile.Role == modelprofile.RoleLanguage && profile.Purpose == modelprofile.PurposeGeneration &&
		profile.Decision.Type == "" && !profile.HasChatTemplate && metadata["general.tags"] == ""

	if profile.RequiresFileMetadata || needsTags {
		data, err := gguf.ReadHeaderBytes(cfg.ModelFiles[0])
		if err != nil {
			return ModelInfo{}, fmt.Errorf("read %s metadata: %w", profile.Architecture, err)
		}

		fileMetadata, err := gguf.ParseMetadata(data)

		if err != nil {
			return ModelInfo{}, fmt.Errorf("parse %s metadata: %w", profile.Architecture, err)
		}

		for key, value := range fileMetadata {
			if key == "general.tags" || strings.HasPrefix(key, profile.Architecture+".") {
				if _, exists := metadata[key]; !exists {
					metadata[key] = value
				}
			}
		}

		profile = arch.ResolveForModel(metadata, modelID)
	}

	if cfg.ProjFile != "" {
		data, err := gguf.ReadHeaderBytes(cfg.ProjFile)
		if err != nil {
			return ModelInfo{}, fmt.Errorf("read projector metadata: %w", err)
		}
		projector, err := gguf.ParseMetadata(data)
		if err != nil {
			return ModelInfo{}, fmt.Errorf("parse projector metadata: %w", err)
		}
		profile = arch.ResolveBundle(metadata, projector, modelID)
	}

	if llama.ModelIsHybrid(model) {
		profile.MemorySemantics = modelprofile.MemoryRecurrent
	}
	decisionProtocol := detectDecisionProtocol(cfg.DecisionProtocol, profile)

	return ModelInfo{
		ID:                 modelID,
		HasProjection:      cfg.ProjFile != "",
		Desc:               desc,
		Size:               size,
		FileType:           int32(fileType),
		Quantization:       llama.FtypeName(fileType),
		NSWA:               llama.ModelNSWA(model),
		Type:               profile.ParameterActivation(),
		SequenceProcessing: profile.SequenceProcessing,
		Architecture:       profile.Architecture,
		IsEmbedModel:       decisionProtocol.IsZero() && profile.Purpose == modelprofile.PurposeEmbedding,
		IsRerankModel:      decisionProtocol.IsZero() && profile.Purpose == modelprofile.PurposeRerank,
		IsDecisionModel:    !decisionProtocol.IsZero(),
		IsSpeechModel:      decisionProtocol.IsZero() && profile.Purpose == modelprofile.PurposeSpeech,
		Metadata:           metadata,
		decisionProtocol:   decisionProtocol,
		profile:            profile,
	}, nil
}

func detectDecisionProtocol(configured DecisionProtocol, profile modelprofile.Profile) DecisionProtocol {
	if !configured.IsZero() {
		return configured
	}

	protocol, err := ParseDecisionProtocol(profile.Decision.Type)
	if err != nil {
		return DecisionProtocol{}
	}
	return protocol
}

var splitPattern = regexp.MustCompile(`-\d+-of-\d+$`)

// quantSuffixPattern matches a trailing GGUF quantization tag preceded by '.'
// or '-'. It covers the common formats shipped by community quantizers:
//
//   - Standard k-quants:   .Q8_0  -Q4_K_M  -Q4_K_S  .Q5_K_M  .Q6_K
//   - Block k-quants:      .Q4_0_4_4  .Q4_0_4_8  .Q4_0_8_8
//   - i-quants:            .IQ4_NL  .IQ3_XXS  -IQ2_M
//   - Unsloth dynamic:     -UD-Q8_K_XL  -UD-Q4_K_XL
//   - Float variants:      .f16  .f32  -bf16
//
// The body of a Q/IQ tag is followed by zero or more "_<digits-or-letters>"
// segments (Q8, Q8_0, Q4_K, Q4_K_M, Q4_0_4_4, IQ4_NL, ...). The pattern is
// anchored at end-of-string so it only strips the trailing suffix, leaving
// everything else intact (model family, parameter count, role tags).
var quantSuffixPattern = regexp.MustCompile(`(?i)[.\-](UD-)?(Q\d+(_[0-9A-Z]+)*|IQ\d+(_[0-9A-Z]+)*|bf16|f16|f32)$`)

// stripQuantSuffix returns modelID with a single trailing quantization suffix
// removed when present. It is used by the template auto-discovery resolver so
// "Qwopus3.5-4B-Coder.Q8_0" can be matched against a "Qwopus3.5-4B-Coder.jinja"
// template that applies to every quant of the same base model.
func stripQuantSuffix(modelID string) string {
	return quantSuffixPattern.ReplaceAllString(modelID, "")
}

func modelIDFromFiles(modelFiles []string) string {
	switch len(modelFiles) {
	case 1:
		return strings.TrimSuffix(filepath.Base(modelFiles[0]), path.Ext(modelFiles[0]))

	default:
		name := strings.TrimSuffix(filepath.Base(modelFiles[0]), filepath.Ext(modelFiles[0]))
		return splitPattern.ReplaceAllString(name, "")
	}
}

// =============================================================================

// EmbedData represents the data associated with an embedding call.
type EmbedData struct {
	Object    string    `json:"object"`
	Index     int       `json:"index"`
	Embedding []float32 `json:"embedding"`
}

// EmbedUsage provides token usage information for embeddings.
type EmbedUsage struct {
	PromptTokens int `json:"prompt_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// EmbedReponse represents the output for an embedding call.
type EmbedReponse struct {
	Object  string      `json:"object"`
	Created int64       `json:"created"`
	Model   string      `json:"model"`
	Data    []EmbedData `json:"data"`
	Usage   EmbedUsage  `json:"usage"`
}

// =============================================================================

// RerankResult represents a single document's reranking result.
type RerankResult struct {
	Index          int     `json:"index"`
	RelevanceScore float32 `json:"relevance_score"`
	Document       string  `json:"document,omitempty"`
}

// RerankUsage provides token usage information for reranking.
type RerankUsage struct {
	PromptTokens int `json:"prompt_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// RerankResponse represents the output for a reranking call.
type RerankResponse struct {
	Object  string         `json:"object"`
	Created int64          `json:"created"`
	Model   string         `json:"model"`
	Data    []RerankResult `json:"data"`
	Usage   RerankUsage    `json:"usage"`
}

// =============================================================================

// TokenizeResponse represents the output for a tokenize call.
type TokenizeResponse struct {
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Tokens  int    `json:"tokens"`
}

// =============================================================================

// Template provides the template file name.
type Template struct {
	FileName string
	Script   string
}
