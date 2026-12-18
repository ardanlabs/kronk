package toolapp

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ardanlabs/kronk/sdk/tools/backend"
	buckylibs "github.com/ardanlabs/kronk/sdk/tools/bucky/libs"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	malinalibs "github.com/ardanlabs/kronk/sdk/tools/malina/libs"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

// LibIntegrityFile describes the verification state of one installed library
// file.
type LibIntegrityFile struct {
	Name          string `json:"name"`
	State         string `json:"state"`
	Kind          string `json:"kind,omitempty"`
	Size          *int64 `json:"size,omitempty"`
	SHA256        string `json:"sha256,omitempty"`
	SymlinkTarget string `json:"symlink_target,omitempty"`
}

// LibIntegrityResponse provides verification results for the selected
// llama.cpp bundle.
type LibIntegrityResponse struct {
	Object                string             `json:"object"`
	Backend               string             `json:"backend"`
	Version               string             `json:"version"`
	Arch                  string             `json:"arch"`
	OS                    string             `json:"os"`
	Processor             string             `json:"processor"`
	Verified              bool               `json:"verified"`
	VerifiedAt            *time.Time         `json:"verified_at,omitempty"`
	BundleManifestVersion string             `json:"bundle_manifest_version,omitempty"`
	BundleDigest          string             `json:"bundle_digest,omitempty"`
	ManifestAuthenticated bool               `json:"manifest_authenticated,omitempty"`
	Source                string             `json:"source,omitempty"`
	Files                 []LibIntegrityFile `json:"files"`
	Changed               int                `json:"changed"`
	Missing               int                `json:"missing"`
	Unexpected            int                `json:"unexpected"`
}

// Encode implements the encoder interface.
func (app LibIntegrityResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toAppLibIntegrity(report *libs.VerifyReport, lib *libs.Libs, manifest backend.BundleManifest, verifiedAt *time.Time) LibIntegrityResponse {
	response := LibIntegrityResponse{
		Object:                "lib_integrity",
		Backend:               backend.KindLlama,
		Version:               report.Tag,
		Arch:                  lib.Arch(),
		OS:                    lib.OS(),
		Processor:             lib.Processor(),
		Verified:              report.OK(),
		VerifiedAt:            verifiedAt,
		BundleManifestVersion: manifest.Version,
		BundleDigest:          manifest.Digest,
		ManifestAuthenticated: report.ManifestAuthenticated,
		Files:                 make([]LibIntegrityFile, 0, len(report.Files)),
		Changed:               report.Changed,
		Missing:               report.Missing,
		Unexpected:            report.Unexpected,
	}

	for _, file := range report.Files {
		response.Files = append(response.Files, LibIntegrityFile{
			Name:  file.Name,
			State: file.State.String(),
		})
	}

	addBundleFileEvidence(&response, manifest)
	return response
}

func toAppBuckyLibIntegrity(report *buckylibs.VerifyReport, lib *buckylibs.Libs, manifest backend.BundleManifest, verifiedAt *time.Time) LibIntegrityResponse {
	response := LibIntegrityResponse{
		Object:                "lib_integrity",
		Backend:               backend.KindWhisper,
		Version:               report.Tag,
		Arch:                  lib.Arch(),
		OS:                    lib.OS(),
		Processor:             lib.Processor(),
		Verified:              report.OK(),
		VerifiedAt:            verifiedAt,
		BundleManifestVersion: manifest.Version,
		BundleDigest:          manifest.Digest,
		ManifestAuthenticated: report.ManifestAuthenticated,
		Source:                report.Source,
		Files:                 make([]LibIntegrityFile, 0, len(report.Files)),
		Changed:               report.Changed,
		Missing:               report.Missing,
		Unexpected:            report.Unexpected,
	}

	for _, file := range report.Files {
		response.Files = append(response.Files, LibIntegrityFile{
			Name:  file.Name,
			State: file.State.String(),
		})
	}

	addBundleFileEvidence(&response, manifest)
	return response
}

func toAppMalinaLibIntegrity(report *malinalibs.VerifyReport, lib *malinalibs.Libs, manifest backend.BundleManifest, verifiedAt *time.Time) LibIntegrityResponse {
	response := LibIntegrityResponse{
		Object:                "lib_integrity",
		Backend:               backend.KindStableDiffusion,
		Version:               report.Tag,
		Arch:                  lib.Arch(),
		OS:                    lib.OS(),
		Processor:             lib.Processor(),
		Verified:              report.OK(),
		VerifiedAt:            verifiedAt,
		BundleManifestVersion: manifest.Version,
		BundleDigest:          manifest.Digest,
		ManifestAuthenticated: report.ManifestAuthenticated,
		Source:                report.Source,
		Files:                 make([]LibIntegrityFile, 0, len(report.Files)),
		Changed:               report.Changed,
		Missing:               report.Missing,
		Unexpected:            report.Unexpected,
	}

	for _, file := range report.Files {
		response.Files = append(response.Files, LibIntegrityFile{
			Name:  file.Name,
			State: file.State.String(),
		})
	}

	addBundleFileEvidence(&response, manifest)
	return response
}

func buildRuntimeBundleManifest(ctx context.Context, path string, names []string, verified bool) (backend.BundleManifest, *time.Time, error) {
	if !verified {
		return backend.BundleManifest{}, nil, nil
	}

	manifest, err := backend.BuildBundleManifest(ctx, path, names)
	if err != nil {
		return backend.BundleManifest{}, nil, err
	}
	verifiedAt := time.Now().UTC()

	return manifest, &verifiedAt, nil
}

func addBundleFileEvidence(response *LibIntegrityResponse, manifest backend.BundleManifest) {
	files := make(map[string]backend.BundleFile, len(manifest.Files))
	for _, file := range manifest.Files {
		files[file.Name] = file
	}

	for i := range response.Files {
		file, exists := files[response.Files[i].Name]
		if !exists {
			continue
		}
		response.Files[i].Kind = file.Kind
		response.Files[i].SHA256 = file.SHA256
		response.Files[i].SymlinkTarget = file.SymlinkTarget
		if file.Kind == "file" {
			response.Files[i].Size = &file.Size
		}
	}
}

// =============================================================================

// ModelIntegrityArtifact provides integrity evidence for one physical model
// artifact.
type ModelIntegrityArtifact struct {
	Role       models.IntegrityRole   `json:"role"`
	Filename   string                 `json:"filename"`
	Digest     string                 `json:"digest,omitempty"`
	Size       int64                  `json:"size"`
	Status     models.IntegrityStatus `json:"status"`
	Verified   bool                   `json:"verified"`
	VerifiedAt *time.Time             `json:"verified_at,omitempty"`
	Reason     models.IntegrityReason `json:"reason,omitzero"`
}

// ModelIntegrityDetail provides integrity information for one indexed model.
type ModelIntegrityDetail struct {
	ID          string                   `json:"id"`
	OwnedBy     string                   `json:"owned_by"`
	ModelFamily string                   `json:"model_family"`
	Status      models.IntegrityStatus   `json:"status"`
	Verified    bool                     `json:"verified"`
	Artifacts   []ModelIntegrityArtifact `json:"artifacts"`
}

// Encode implements the encoder interface.
func (app ModelIntegrityDetail) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

// ModelIntegrityResponse contains the integrity inventory for locally
// installed models.
type ModelIntegrityResponse struct {
	Object string                 `json:"object"`
	Data   []ModelIntegrityDetail `json:"data"`
}

// Encode implements the encoder interface.
func (app ModelIntegrityResponse) Encode() ([]byte, string, error) {
	data, err := json.Marshal(app)
	return data, "application/json", err
}

func toModelIntegrity(modelIntegrity []models.IntegrityModel) ModelIntegrityResponse {
	response := ModelIntegrityResponse{
		Object: "model_integrity.list",
		Data:   make([]ModelIntegrityDetail, 0, len(modelIntegrity)),
	}

	for _, integrity := range modelIntegrity {
		response.Data = append(response.Data, toModelIntegrityDetail(integrity))
	}

	return response
}

func toModelIntegrityDetail(integrity models.IntegrityModel) ModelIntegrityDetail {
	detail := ModelIntegrityDetail{
		ID:          integrity.ID,
		OwnedBy:     integrity.OwnedBy,
		ModelFamily: integrity.ModelFamily,
		Status:      integrity.Status,
		Verified:    integrity.Verified,
		Artifacts:   make([]ModelIntegrityArtifact, 0, len(integrity.Artifacts)),
	}

	for _, artifact := range integrity.Artifacts {
		appArtifact := ModelIntegrityArtifact{
			Role:     artifact.Role,
			Filename: artifact.Filename,
			Digest:   artifact.Digest,
			Size:     artifact.Size,
			Status:   artifact.Status,
			Verified: artifact.Verified,
			Reason:   artifact.Reason,
		}
		if !artifact.VerifiedAt.IsZero() {
			appArtifact.VerifiedAt = &artifact.VerifiedAt
		}

		detail.Artifacts = append(detail.Artifacts, appArtifact)
	}

	return detail
}
