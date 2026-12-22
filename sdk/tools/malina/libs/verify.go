package libs

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/ardanlabs/malina/pkg/download"
)

var (
	// ErrInvalidDigest means a pinned manifest digest is malformed.
	ErrInvalidDigest = download.ErrInvalidDigest

	// ErrInvalidVersion means a pinned digest does not name an exact release.
	ErrInvalidVersion = download.ErrInvalidVersion
)

// VerifyReport describes the files checked in an installed
// stable-diffusion.cpp bundle.
type VerifyReport = download.VerifyReport

// CheckCompatibility rejects recorded releases other than the pinned runtime
// before loading native code. Builds without either marker are user-managed.
// Use Verify to check file contents as well.
func CheckCompatibility(path string) error {
	tag, err := readVersionFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	release, digest, err := download.ParsePinnedVersion(defaultVersion)
	if err != nil {
		return err
	}
	if tag.Version != "" && tag.Version != defaultVersion && tag.Version != release {
		return fmt.Errorf("installed stable-diffusion.cpp %q, require %q", tag.Version, defaultVersion)
	}

	record, err := download.ReadInstallRecord(path)
	if errors.Is(err, os.ErrNotExist) && tag.Version == "" {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading Malina install record: %w", err)
	}
	if record.Tag != release || record.ManifestHash != digest {
		return fmt.Errorf("installed stable-diffusion.cpp %q does not match %q", record.Tag, defaultVersion)
	}
	return nil
}

// Verify checks the selected library bundle against Malina's embedded file
// digests. An empty version uses the release recorded during installation. A
// version may include the embedded manifest digest in the form
// VERSION@sha256:DIGEST.
func (lib *Libs) Verify(ctx context.Context, version string) (*VerifyReport, error) {
	report, err := download.VerifyInstall(ctx, lib.path, version)
	if err != nil {
		return nil, fmt.Errorf("verify: %w", err)
	}

	return report, nil
}

func (lib *Libs) validateDownload(ctx context.Context, tag VersionTag) error {
	version := tag.Version
	if lib.version != "" {
		version = lib.version
	}

	report, err := lib.Verify(ctx, version)
	if err != nil {
		return fmt.Errorf("download: validate libraries: %w", err)
	}
	if !report.OK() {
		return fmt.Errorf("download: validate libraries: %d changed and %d missing files", report.Changed, report.Missing)
	}

	return nil
}
