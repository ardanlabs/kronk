// Package modelprofile defines normalized model capabilities shared by runtime
// and tooling. Architecture adapters in modelprofile/arch populate these facts.
package modelprofile

import (
	"errors"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
)

// Dimensions contains normalized model dimensions used by runtime and tooling
// consumers.
type Dimensions struct {
	BlockCount            int64
	ContextLength         int64
	EmbeddingLength       int64
	OutputEmbeddingLength int64 // Hidden-state width exposed to an MTP context.
	FeedForwardLength     int64
	VocabularySize        int64
	HeadCount             int64
	HeadCountKV           int64
	KeyLength             int64
	ValueLength           int64
}

// Speculation contains normalized MTP metadata.
type Speculation struct {
	NextNPredictLayers int64
	MTPArchitecture    MTPArchitecture
	SharedKVCompanion  bool
	OwnKVCompanion     bool
}

// SupportsEmbeddedMTP reports whether the target metadata identifies an
// enabled embedded head. The loader still verifies the required tensors.
func (s Speculation) SupportsEmbeddedMTP() bool {
	return s.NextNPredictLayers > 0 && MTPEnabled(s.MTPArchitecture.Embedded())
}

// Modalities contains modalities declared by model metadata. Image support
// still depends on the presence of a projection artifact.
type Modalities struct {
	Audio bool
	Video bool
}

// BatchCapabilities contains model-level batch composition capabilities.
type BatchCapabilities struct {
	InputMixing BatchInputMixing
}

// IMCRollback describes validated text checkpoint support. CompanionMTPOnly
// restricts the draft backend when speculation is active, not target-only use.
type IMCRollback struct {
	Enabled          bool
	CompanionMTPOnly bool
}

// ResidentRecovery describes qualified Metal reasoning checkpoints. Zero
// disables capture. With MTP, the draft must own its KV and match the artifact.
type ResidentRecovery struct {
	MinReasoningTokens int
	CompanionMTP       bool
}

// Profile is the normalized view of one model artifact.
type Profile struct {
	Architecture           string
	SequenceProcessing     string
	Role                   Role
	Purpose                Purpose
	MemorySemantics        MemorySemantics
	NoPersistentCache      bool // Attention and recurrent state are batch-local, not retained in a native memory module.
	ComputeKind            ComputeKind
	Dimensions             Dimensions
	Decision               Decision
	Attention              gguf.AttentionFacts
	MoE                    gguf.MoEInfo
	Rope                   gguf.RopeFacts
	Speculation            Speculation
	Modalities             Modalities
	Batch                  BatchCapabilities
	IMCRollback            IMCRollback
	ResidentRecovery       ResidentRecovery
	FileType               int64
	HasChatTemplate        bool
	MediaGenerationSuffix  string // Trailing text to leave for generation when building a media cache prefix.
	RequiresFileMetadata   bool
	SupportsTensorParallel bool
	TiedOutputFallback     bool
	LazyRowsPerToken       int64
	PLEConvKernel          int64 // Active target PLE convolution width; zero means no PLE workspace.
	Warnings               []string

	// PreferredPhysicalBatchSize is the architecture's AutoTune starting size.
	// Zero retains the runtime default; explicit requests and native floors win.
	PreferredPhysicalBatchSize int64

	issues []error
}

// AddIssue retains a resolution error for operation-specific validation.
func AddIssue(profile *Profile, err error) {
	profile.issues = append(profile.issues, err)
}

// ParameterActivation reports feed-forward parameter activation independently
// of sequence processing and runtime memory semantics.
func (p Profile) ParameterActivation() string {
	if p.MoE.IsMoE {
		return "MoE"
	}
	return "Dense"
}

// ValidateForVRAM verifies the facts required to calculate language-model
// memory. Vision encoders do not allocate a language-model KV cache.
func (p Profile) ValidateForVRAM() error {
	if err := errors.Join(p.issues...); err != nil {
		return err
	}
	if p.Architecture == "" {
		return fmt.Errorf("unable to detect model architecture")
	}
	if p.Role == RoleVisionEncoder {
		return nil
	}
	if p.Dimensions.BlockCount <= 0 {
		return fmt.Errorf("invalid or missing block_count")
	}
	headCountKV := p.Dimensions.HeadCountKV
	if p.Attention.FullHeadCountKV > 0 {
		headCountKV = p.Attention.FullHeadCountKV
	}
	if headCountKV <= 0 {
		return fmt.Errorf("invalid or missing head_count_kv and head_count fallback")
	}
	keyLength := p.Dimensions.KeyLength
	if p.Attention.FullKeyLength > 0 {
		keyLength = p.Attention.FullKeyLength
	}
	valueLength := p.Dimensions.ValueLength
	if p.Attention.FullValueLength > 0 {
		valueLength = p.Attention.FullValueLength
	}
	if keyLength <= 0 || valueLength <= 0 {
		return fmt.Errorf("invalid or missing key/value length metadata")
	}
	return nil
}

// ValidateForAnalysis verifies the facts required by model analysis.
func (p Profile) ValidateForAnalysis() error {
	if err := errors.Join(p.issues...); err != nil {
		return err
	}
	if p.Architecture == "" {
		return fmt.Errorf("unable to detect architecture")
	}
	if p.Dimensions.BlockCount <= 0 {
		return fmt.Errorf("invalid or missing block_count")
	}
	return nil
}
