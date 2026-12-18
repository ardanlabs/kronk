package toolapp

import (
	"encoding/json"
	"fmt"

	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// PullRequest represents the input for the pull command. ModelURL
// accepts a direct HuggingFace URL, an owner/repo/file.gguf path, or a
// canonical catalog id (e.g. "unsloth/Qwen3-8B-Q8_0").
//
// DownloadServer, when set, redirects the pull to a peer Kronk server
// on the local network ("host:port"). The peer must be running with the
// download endpoint enabled. Useful in classroom/workshop settings
// where Internet access is slow or unreliable.
type PullRequest struct {
	ModelURL       string              `json:"model_url"`
	ProjURL        string              `json:"proj_url"`
	Draft          models.CatalogDraft `json:"draft,omitzero"`
	DownloadServer string              `json:"download_server"`
	Update         bool                `json:"update,omitempty"`
}

// Decode implements the decoder interface.
func (app *PullRequest) Decode(data []byte) error {
	return json.Unmarshal(data, app)
}

// Validate checks that a generic draft override has a method and URL.
func (app *PullRequest) Validate() error {
	if app.Draft != (models.CatalogDraft{}) {
		if app.Draft.Method.IsZero() || app.Draft.URL == "" {
			return fmt.Errorf("draft.method and draft.url are required for a draft override")
		}
	}
	return nil
}

// PullMeta contains metadata about a model download.
type PullMeta struct {
	ModelURL  string              `json:"model_url,omitempty"`
	ProjURL   string              `json:"proj_url,omitempty"`
	Draft     models.CatalogDraft `json:"draft,omitzero"`
	ModelID   string              `json:"model_id,omitempty"`
	FileIndex int                 `json:"file_index,omitempty"`
	FileTotal int                 `json:"file_total,omitempty"`
}

// PullProgress contains structured progress data for a file download.
type PullProgress struct {
	Src          string  `json:"src,omitempty"`
	CurrentBytes int64   `json:"current_bytes,omitempty"`
	TotalBytes   int64   `json:"total_bytes,omitempty"`
	MBPerSec     float64 `json:"mb_per_sec,omitempty"`
	Complete     bool    `json:"complete,omitempty"`
}

// PullResponse returns information about a model being downloaded.
type PullResponse struct {
	Status     string        `json:"status"`
	ModelFiles []string      `json:"model_files,omitempty"`
	ProjFile   string        `json:"proj_file,omitempty"`
	DraftFile  string        `json:"draft_file,omitempty"`
	Downloaded bool          `json:"downloaded,omitempty"`
	Meta       *PullMeta     `json:"meta,omitempty"`
	Progress   *PullProgress `json:"progress,omitempty"`
}

// Encode implements the encoder interface.
func (app PullResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toAppPull(status string, mp models.Path) string {
	pr := PullResponse{
		Status:     status,
		ModelFiles: mp.ModelFiles,
		ProjFile:   mp.ProjFile,
		DraftFile:  mp.DraftFile,
		Downloaded: mp.Downloaded,
	}

	d, err := json.Marshal(pr)
	if err != nil {
		return fmt.Sprintf("data: {\"Status\":%q}\n\n", err.Error())
	}

	return fmt.Sprintf("data: %s\n\n", string(d))
}

func toAppPullResponse(pr PullResponse) string {
	d, err := json.Marshal(pr)
	if err != nil {
		return fmt.Sprintf("data: {\"status\":%q}\n\n", err.Error())
	}
	return fmt.Sprintf("data: %s\n\n", string(d))
}

// =============================================================================

// HFRepoFile represents a GGUF file in a HuggingFace repository.
type HFRepoFile struct {
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	SizeStr  string `json:"size_str"`
}
