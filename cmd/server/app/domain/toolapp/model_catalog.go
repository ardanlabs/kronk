package toolapp

import (
	"encoding/json"

	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// CombinationResponse describes a single supported (architecture, operating
// system, processor) triple that the upstream llama.cpp build matrix
// publishes. It mirrors libs.Combination so the BUI can populate bundle
// download selectors without needing a copy of the upstream constants.
type CombinationResponse struct {
	Arch      string `json:"arch"`
	OS        string `json:"os"`
	Processor string `json:"processor"`
}

// CombinationsResponse is the list of supported combinations returned by the
// /v1/libs/combinations endpoint.
type CombinationsResponse struct {
	Combinations []CombinationResponse `json:"combinations"`
}

// Encode implements the encoder interface.
func (app CombinationsResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toAppCombinations(in []libs.Combination) CombinationsResponse {
	out := CombinationsResponse{
		Combinations: make([]CombinationResponse, len(in)),
	}

	for i, c := range in {
		out.Combinations[i] = CombinationResponse{Arch: c.Arch, OS: c.OS, Processor: c.Processor}
	}

	return out
}

// BundleTagResponse describes a single installed library bundle.
type BundleTagResponse struct {
	Version   string `json:"version"`
	Arch      string `json:"arch"`
	OS        string `json:"os"`
	Processor string `json:"processor"`
}

// BundleListResponse is the list of installed bundles returned by the
// /v1/libs/installs endpoint.
type BundleListResponse struct {
	Bundles []BundleTagResponse `json:"bundles"`
}

// Encode implements the encoder interface.
func (app BundleListResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toAppBundleList(in []libs.VersionTag) BundleListResponse {
	out := BundleListResponse{Bundles: make([]BundleTagResponse, len(in))}

	for i, t := range in {
		out.Bundles[i] = BundleTagResponse{
			Version:   t.Version,
			Arch:      t.Arch,
			OS:        t.OS,
			Processor: t.Processor,
		}
	}

	return out
}

// BundleActionResponse is returned by mutating bundle endpoints (remove)
// to confirm which bundle was acted upon.
type BundleActionResponse struct {
	Status    string `json:"status"`
	Arch      string `json:"arch"`
	OS        string `json:"os"`
	Processor string `json:"processor"`
}

// Encode implements the encoder interface.
func (app BundleActionResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

// CatalogListResponse wraps a slice of catalog summaries with an Encode
// method so the listCatalog handler can return it as a web.Encoder.
type CatalogListResponse []models.CatalogSummary

// Encode implements web.Encoder.
func (r CatalogListResponse) Encode() ([]byte, string, error) {
	data, err := json.MarshalIndent(r, "", "  ")
	return data, "application/json", err
}

// CatalogDetailResponse wraps a catalog detail with an Encode method so
// the showCatalog handler can return it as a web.Encoder. Vram is computed
// from the same GGUF head bytes used to populate the detail and embedded
// here so the catalog detail screen does not need a second round trip.
type CatalogDetailResponse struct {
	models.CatalogDetail
	Vram           *VRAMResponse `json:"vram,omitempty"`
	SWAFullDefault bool          `json:"swa_full_default"`
	Summary        *ModelSummary `json:"summary,omitempty"`
}

// Encode implements web.Encoder for the detail payload.
func (d CatalogDetailResponse) Encode() ([]byte, string, error) {
	data, err := json.MarshalIndent(d, "", "  ")
	return data, "application/json", err
}

// RemoveResponse is the JSON response for DELETE /v1/catalog/{id}.
type RemoveResponse struct {
	Status string `json:"status"`
	ID     string `json:"id"`
}

// Encode implements web.Encoder.
func (r RemoveResponse) Encode() ([]byte, string, error) {
	data, err := json.MarshalIndent(r, "", "  ")
	return data, "application/json", err
}

// ReconcileResponse is the JSON response for POST /v1/catalog/reconcile.
type ReconcileResponse struct {
	Status string `json:"status"`
}

// Encode implements web.Encoder.
func (r ReconcileResponse) Encode() ([]byte, string, error) {
	data, err := json.MarshalIndent(r, "", "  ")
	return data, "application/json", err
}

// LookupRequest is the body for POST /v1/catalog/lookup. The input may be
// a HuggingFace URL ("https://huggingface.co/owner/repo[/resolve/...]") or
// a shorthand ("owner/repo" or "owner/repo:tag").
type LookupRequest struct {
	Input string `json:"input"`
}

// Decode implements the decoder interface.
func (app *LookupRequest) Decode(data []byte) error {
	return json.Unmarshal(data, app)
}

// LookupResponse is the JSON response for POST /v1/catalog/lookup. It lists
// the GGUF files available in the resolved HuggingFace repository so the
// VRAM calculator UI can let the user pick a specific shard or quant.
type LookupResponse struct {
	RepoFiles []HFRepoFile `json:"repo_files"`
}

// Encode implements web.Encoder.
func (r LookupResponse) Encode() ([]byte, string, error) {
	data, err := json.MarshalIndent(r, "", "  ")
	return data, "application/json", err
}

// ResolveRequest is the body for POST /v1/catalog/resolve. The source may be a
// full HuggingFace URL or a canonical id ("provider/family"). The resolver
// maps either form to the canonical download URLs without initiating a
// download.
type ResolveRequest struct {
	Source string `json:"source"`
}

// Decode implements the decoder interface.
func (app *ResolveRequest) Decode(data []byte) error {
	return json.Unmarshal(data, app)
}

// ResolveResponse is the JSON response for POST /v1/catalog/resolve. It
// describes what Download would fetch for the given source: canonical id,
// fully qualified download URL(s) (multiple entries for split models),
// the companion projection URL when applicable, and flags reporting
// whether the result came from the catalog cache or local disk. When
// Installed is true, every model file (and the projection when present)
// is already on disk.
//
// When the input only identifies a repository (e.g. "owner/repo" or a
// HuggingFace tree/repo URL with no filename), the resolver is not run
// and RepoFiles instead lists every GGUF in the repo so the caller can
// present a picker. In that case CanonicalID, DownloadURLs, etc. are
// empty and only Provider and Family are set.
type ResolveResponse struct {
	CanonicalID   string              `json:"canonical_id"`
	Provider      string              `json:"provider"`
	Family        string              `json:"family"`
	Revision      string              `json:"revision"`
	DownloadURLs  []string            `json:"download_urls"`
	DownloadProj  string              `json:"download_proj,omitempty"`
	Draft         models.CatalogDraft `json:"draft,omitzero"`
	DownloadDraft string              `json:"download_draft,omitempty"`
	DownloadMTP   string              `json:"download_mtp,omitempty"`
	FromCache     bool                `json:"from_cache"`
	FromLocal     bool                `json:"from_local"`
	Installed     bool                `json:"installed"`
	RepoFiles     []HFRepoFile        `json:"repo_files,omitempty"`
}

// Encode implements web.Encoder.
func (r ResolveResponse) Encode() ([]byte, string, error) {
	data, err := json.MarshalIndent(r, "", "  ")
	return data, "application/json", err
}
