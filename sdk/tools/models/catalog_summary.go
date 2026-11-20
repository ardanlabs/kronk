package models

import (
	"fmt"
	"strconv"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/hf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
)

// CatalogFile is one downloadable model, projection, or draft artifact.
type CatalogFile struct {
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

// CatalogFiles groups model files and optional projection and draft artifacts.
// MTP is a compatibility view of Draft only for the MTP method.
type CatalogFiles struct {
	Model []CatalogFile `json:"model"`
	Proj  CatalogFile   `json:"proj"`
	MTP   CatalogFile   `json:"mtp"`
	Draft CatalogFile   `json:"draft"`
}

// CatalogCapabilities describes what the model can do, derived from GGUF
// metadata, its identifier, and companion files.
type CatalogCapabilities struct {
	Endpoint  string      `json:"endpoint"             yaml:"endpoint,omitempty"`
	Images    bool        `json:"images"               yaml:"images,omitempty"`
	Audio     bool        `json:"audio"                yaml:"audio,omitempty"`
	Video     bool        `json:"video"                yaml:"video,omitempty"`
	Streaming bool        `json:"streaming"            yaml:"streaming,omitempty"`
	Reasoning bool        `json:"reasoning"            yaml:"reasoning,omitempty"`
	Tooling   bool        `json:"tooling"              yaml:"tooling,omitempty"`
	Embedding bool        `json:"embedding"            yaml:"embedding,omitempty"`
	Rerank    bool        `json:"rerank"               yaml:"rerank,omitempty"`
	Decision  bool        `json:"decision"             yaml:"decision,omitempty"`
	Draft     DraftMethod `json:"draft,omitzero" yaml:"draft,omitempty"`
	// MTP is the HTTP compatibility view of embedded or companion MTP.
	MTP bool `json:"mtp"                  yaml:"-"`
}

// WithDraft includes a catalog-declared drafting method in the capabilities.
// A companion method takes precedence over embedded MTP for Draft; MTP still
// reports embedded MTP independently for existing HTTP clients.
func (c CatalogCapabilities) WithDraft(method DraftMethod) CatalogCapabilities {
	if !method.IsZero() {
		c.Draft = method
	}
	if c.Draft.IsZero() && c.MTP {
		c.Draft = DraftMethodMTP
	}
	c.MTP = c.MTP || c.Draft == DraftMethodMTP
	return c
}

// CatalogSummary is the cheap per-entry payload. It only consults
// catalog.yaml and the local model index — no GGUF reads. ModelType and
// Capabilities are read from the persisted catalog entry (populated when
// the entry was added/refreshed) so the list page can filter by them
// without paying GGUF I/O on every call.
type CatalogSummary struct {
	ID                 string              `json:"id"`
	OwnedBy            string              `json:"owned_by"`
	ModelFamily        string              `json:"model_family"`
	Revision           string              `json:"revision"`
	WebPage            string              `json:"web_page"`
	TotalSize          string              `json:"total_size"`
	TotalSizeBytes     int64               `json:"total_size_bytes"`
	HasProjection      bool                `json:"has_projection"`
	HasMTP             bool                `json:"has_mtp"`
	Draft              CatalogDraft        `json:"draft,omitzero"`
	HasDraft           bool                `json:"has_draft"`
	MTPSource          MTPSource           `json:"mtp_source,omitzero"`
	Downloaded         bool                `json:"downloaded"`
	Validated          bool                `json:"validated"`
	ModelType          string              `json:"model_type,omitempty"`
	Architecture       string              `json:"architecture,omitempty"`
	SequenceProcessing string              `json:"sequence_processing,omitempty"`
	Capabilities       CatalogCapabilities `json:"capabilities,omitzero"`
}

// CatalogDetail is the full per-entry payload, layering GGUF-derived
// metadata on top of the summary. ModelType and Capabilities live on the
// embedded CatalogSummary so list and detail share a single source. The
// GGUF bytes come from the catalog cache when present, the downloaded
// file when not, or HF Range otherwise.
type CatalogDetail struct {
	CatalogSummary
	GGUFArch       string            `json:"gguf_arch"`
	Parameters     string            `json:"parameters"`
	ParameterCount int64             `json:"parameter_count"`
	Template       string            `json:"template"`
	Files          CatalogFiles      `json:"files"`
	ModelMetadata  map[string]string `json:"model_metadata,omitempty"`
}

// IndexState returns two maps from the local model index keyed by canonical
// id: downloaded[id] is true when the model is present on disk; validated[id]
// is true when integrity checks have passed.
func (m *Models) IndexState() (downloaded, validated map[string]bool) {
	downloaded = map[string]bool{}
	validated = map[string]bool{}

	files, err := m.Files()
	if err != nil {
		return
	}

	for _, mf := range files {
		canonical := mf.OwnedBy + "/" + mf.ID
		downloaded[canonical] = true
		validated[canonical] = mf.Validated
	}

	return
}

// NewSummary builds a CatalogSummary from a catalog entry plus the local
// index state.
func NewSummary(canonical string, entry CatalogEntry, downloaded, validated map[string]bool) CatalogSummary {
	// A companion-specific compatibility flag cannot describe another method.
	if entry.MTPSource == MTPSourceCompanion && !entry.Draft.isMTP() {
		entry.MTPSource = MTPSource{}
		entry.Capabilities.MTP = false
	}
	entry.Capabilities = entry.Capabilities.WithDraft(entry.Draft.Method)
	totalBytes := entry.MMProjSize + entry.Draft.Size
	for _, n := range entry.FileSizes {
		totalBytes += n
	}

	return CatalogSummary{
		ID:                 canonical,
		OwnedBy:            entry.Provider,
		ModelFamily:        entry.Family,
		Revision:           entry.Revision,
		WebPage:            webPage(entry.Provider, entry.Family),
		TotalSize:          FormatBytes(totalBytes),
		TotalSizeBytes:     totalBytes,
		HasProjection:      entry.MMProj != "",
		HasMTP:             entry.Draft.isMTP(),
		Draft:              entry.Draft,
		HasDraft:           entry.Draft.File != "",
		MTPSource:          entry.MTPSource,
		Downloaded:         downloaded[canonical],
		Validated:          validated[canonical],
		ModelType:          entry.ModelType,
		Architecture:       entry.Architecture,
		SequenceProcessing: entry.SequenceProcessing,
		Capabilities:       entry.Capabilities,
	}
}

// NewFiles builds the URL+size structure used by the detail payload.
func NewFiles(entry CatalogEntry) CatalogFiles {
	out := CatalogFiles{
		Model: make([]CatalogFile, len(entry.Files)),
	}

	for i, f := range entry.Files {
		var size int64
		if i < len(entry.FileSizes) {
			size = entry.FileSizes[i]
		}

		out.Model[i] = CatalogFile{
			URL:  hf.BuildURL(entry.Provider, entry.Family, entry.Revision, f),
			Size: size,
		}
	}

	if entry.MMProj != "" {
		// The projection URL is built from the HuggingFace source name
		// (MMProjOrig). Pre-MMProjOrig entries leave the URL empty until
		// the resolver self-heals on the next online Resolve.
		var projURL string
		if entry.MMProjOrig != "" {
			projURL = hf.BuildURL(entry.Provider, entry.Family, entry.Revision, entry.MMProjOrig)
		}
		out.Proj = CatalogFile{
			URL:  projURL,
			Size: entry.MMProjSize,
		}
	}

	if entry.Draft.File != "" {
		draftURL := entry.Draft.URL
		if draftURL == "" && entry.Draft.Original != "" {
			draftURL = hf.BuildURL(entry.Provider, entry.Family, entry.Revision, entry.Draft.Original)
		}
		out.Draft = CatalogFile{
			URL:  draftURL,
			Size: entry.Draft.Size,
		}
		if entry.Draft.isMTP() {
			out.MTP = out.Draft
		}
	}

	return out
}

// =============================================================================

// webPage synthesizes the canonical HF model URL.
func webPage(provider, family string) string {
	return fmt.Sprintf("https://huggingface.co/%s/%s", provider, family)
}

// FormatBytes renders a byte count using binary units ("1.23 GiB",
// "456 MiB", etc.). Returns "" for non-positive input.
func FormatBytes(n int64) string {
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)

	switch {
	case n <= 0:
		return ""
	case n >= gib:
		return fmt.Sprintf("%.2f GiB", float64(n)/float64(gib))
	case n >= mib:
		return fmt.Sprintf("%.0f MiB", float64(n)/float64(mib))
	case n >= kib:
		return fmt.Sprintf("%.0f KiB", float64(n)/float64(kib))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// FormatParameterCount turns a raw count into "8B", "300M" style. Returns
// "" for zero/unknown.
func FormatParameterCount(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.0fM", float64(n)/1e6)
	default:
		return strconv.FormatInt(n, 10)
	}
}

// TemplateName returns "tokenizer.chat_template" when present, indicating
// the model carries an embedded chat template; otherwise "".
func TemplateName(metadata map[string]string) string {
	if gguf.HasChatTemplate(metadata) {
		return "tokenizer.chat_template"
	}
	return ""
}

// CapabilitiesFor derives a coarse capability set from GGUF metadata and
// projection presence. Architecture-specific interpretation is owned by the
// normalized GGUF profile resolver.
func CapabilitiesFor(metadata map[string]string, hasProjection bool) CatalogCapabilities {
	return CapabilitiesForModel(metadata, hasProjection, "")
}

// CapabilitiesForModel derives capabilities using GGUF metadata and the model
// identifier. Current decision models carry a standardized decision type;
// published model names remain as a fallback for older GGUFs.
func CapabilitiesForModel(metadata map[string]string, hasProjection bool, modelID string) CatalogCapabilities {
	return CapabilitiesForBundle(metadata, nil, hasProjection, modelID)
}

// CapabilitiesForBundle derives capabilities from the backbone and optional
// projector metadata, distinguishing chat bundles from dedicated speech models.
func CapabilitiesForBundle(metadata, projector map[string]string, hasProjection bool, modelID string) CatalogCapabilities {
	profile := arch.ResolveBundle(metadata, projector, modelID)
	caps := CatalogCapabilities{
		Streaming: true,
	}

	switch {
	case profile.Decision.Type != "":
		caps.Endpoint = "decision"
		caps.Decision = true
		caps.Streaming = false
	case profile.Purpose == modelprofile.PurposeEmbedding:
		caps.Endpoint = "embeddings"
		caps.Embedding = true
		caps.Streaming = false
	case profile.Purpose == modelprofile.PurposeRerank:
		caps.Endpoint = "rerank"
		caps.Rerank = true
		caps.Streaming = false
	case profile.Purpose == modelprofile.PurposeSpeech:
		caps.Endpoint = "speech"
		caps.Streaming = false
	default:
		caps.Endpoint = "chat_completion"
		caps.Tooling = profile.HasChatTemplate
		caps.Reasoning = profile.HasChatTemplate
	}

	if hasProjection && profile.Purpose != modelprofile.PurposeSpeech {
		caps.Images = true
		caps.Audio = profile.Modalities.Audio
		caps.Video = profile.Modalities.Video
	}

	caps.MTP = hasEmbeddedMTP(profile)

	return caps.WithDraft(DraftMethod{})
}

func hasEmbeddedMTP(profile modelprofile.Profile) bool {
	// Partial catalog headers can omit the architecture. When it is known,
	// a NextN count alone does not establish a usable runtime.
	if profile.Architecture == "" {
		return profile.Speculation.NextNPredictLayers > 0
	}
	return profile.Speculation.SupportsEmbeddedMTP()
}

// MTPSourceFor reports how a model supplies its MTP drafter. A companion
// drafter takes precedence because runtime model selection prefers it when
// both companion and embedded implementations are available.
func MTPSourceFor(metadata map[string]string, hasCompanion bool) MTPSource {
	if hasCompanion {
		return MTPSourceCompanion
	}
	if hasEmbeddedMTP(arch.Resolve(metadata)) {
		return MTPSourceEmbedded
	}

	return MTPSource{}
}

// ParameterCount extracts the model's parameter count from GGUF metadata.
// Returns 0 when the metadata value is missing or unparseable.
func ParameterCount(metadata map[string]string) int64 {
	return gguf.ParameterCount(metadata)
}

// ParametersLabel returns a human-readable parameter count for the model,
// preferring "general.parameter_count" when present and falling back to
// "general.size_label" (e.g. "0.6B", "20B") which most modern GGUFs ship
// instead of the numeric count. Returns "" when neither is available.
func ParametersLabel(metadata map[string]string) string {
	if n := ParameterCount(metadata); n > 0 {
		return FormatParameterCount(n)
	}
	return gguf.SizeLabel(metadata)
}
