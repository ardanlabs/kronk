package models

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/ardanlabs/kronk/sdk/tools/defaults"
)

// GGUFHead returns the first gguf.HeaderFetchSize bytes of the catalog
// entry's primary model file. Lookup order:
//
//  1. The catalog GGUF cache at
//     <basePath>/catalog/gguf_cache/<provider>/<family>/<modelID>.gguf.
//  2. The local model file under <modelsPath>/<provider>/<family>/<file>
//     when the model is already downloaded.
//  3. An HTTP Range request to HuggingFace.
//
// On cache miss the bytes are written through to the catalog GGUF cache
// so the next call is a fast cache hit. Callers parse the bytes using
// the GGUF binary format (see sdk/kronk/gguf.ParseMetadata).
func (m *Models) GGUFHead(ctx context.Context, entry CatalogEntry) ([]byte, error) {
	if len(entry.Files) == 0 {
		return nil, fmt.Errorf("gguf-head: catalog entry has no files")
	}

	modelID := catalogModelID(entry.Family, entry.Files[0])

	cacheFile, err := ggufCacheFile(m.basePath, entry.Provider, entry.Family, modelID)
	if err != nil {
		return nil, fmt.Errorf("gguf-head: cache path: %w", err)
	}

	if data, err := gguf.ReadHeaderBytes(cacheFile); err == nil && gguf.IsValidHeaderBytes(data) {
		return data, nil
	}

	// Try the local file before the network.
	localFile := filepath.Join(m.modelsPath, entry.Provider, entry.Family, diskName(entry.Family, entry.Files[0]))
	if data, err := gguf.ReadHeaderBytes(localFile); err == nil && gguf.IsValidHeaderBytes(data) {
		_ = gguf.WriteHeaderBytes(cacheFile, data)
		return data, nil
	}

	if !hasNetwork() {
		return nil, fmt.Errorf("gguf-head: no cache, no local file, no network for %s/%s", entry.Provider, entry.Family)
	}

	url := buildDownloadURL(entry.Provider, entry.Family, entry.Revision, entry.Files[0])

	data, _, err := gguf.FetchHeaderBytes(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("gguf-head: fetch %s: %w", url, err)
	}

	_ = gguf.WriteHeaderBytes(cacheFile, data)

	return data, nil
}

// CacheGGUFHeadFromFile copies the first gguf.HeaderFetchSize bytes of
// localFile into the catalog GGUF cache for the given canonical id.
// Used by Download to populate the cache opportunistically after a
// successful download. Best-effort — errors are returned but callers
// typically log and continue.
func (m *Models) CacheGGUFHeadFromFile(provider, family, modelID, localFile string) error {
	cacheFile, err := ggufCacheFile(m.basePath, provider, family, modelID)
	if err != nil {
		return fmt.Errorf("cache-gguf-head: %w", err)
	}

	data, err := gguf.ReadHeaderBytes(localFile)
	if err != nil || !gguf.IsValidHeaderBytes(data) {
		return fmt.Errorf("cache-gguf-head: read %s", localFile)
	}

	if err := gguf.WriteHeaderBytes(cacheFile, data); err != nil {
		return fmt.Errorf("cache-gguf-head: write %s: %w", cacheFile, err)
	}

	return nil
}

// RemoveGGUFHeadCache deletes the catalog GGUF cache file for the given
// canonical id. Called when an entry is removed from the catalog.
func (m *Models) RemoveGGUFHeadCache(provider, family, modelID string) error {
	cacheFile, err := ggufCacheFile(m.basePath, provider, family, modelID)
	if err != nil {
		return fmt.Errorf("remove-gguf-head-cache: %w", err)
	}

	if err := os.Remove(cacheFile); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove-gguf-head-cache: %w", err)
	}

	// Best-effort cleanup of empty parent directories.
	familyDir := filepath.Dir(cacheFile)
	os.Remove(familyDir)
	os.Remove(filepath.Dir(familyDir))

	return nil
}

// =============================================================================

// embeddedMTP confirms a supported head from metadata and its projection
// tensor, not just a retained nextn_predict_layers key. Only headers are read;
// the projection can live in a later shard. An inconclusive probe returns an
// error so discovery can retain the companion rather than assume it is absent.
func (m *Models) embeddedMTP(ctx context.Context, entry CatalogEntry) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	data, err := m.GGUFHead(ctx, entry)
	if err != nil {
		return false, err
	}
	metadata, err := gguf.ParseMetadata(data)
	if err != nil {
		return false, err
	}
	profile := arch.Resolve(metadata)
	nextN := profile.Speculation.NextNPredictLayers
	if nextN <= 0 || !modelprofile.MTPEnabled(profile.Speculation.MTPArchitecture) {
		return false, nil
	}
	blocks := profile.Dimensions.BlockCount
	if blocks < nextN {
		return false, fmt.Errorf("MTP layer count %d exceeds block count %d", nextN, blocks)
	}
	head := fmt.Sprintf("blk.%d.nextn.eh_proj.weight", blocks-nextN)
	for i, file := range entry.Files {
		if i > 0 {
			local := filepath.Join(m.modelsPath, entry.Provider, entry.Family, diskName(entry.Family, file))
			data, err = gguf.ReadHeaderBytes(local)
			if errors.Is(err, os.ErrNotExist) {
				data, _, err = gguf.FetchHeaderBytes(ctx, buildDownloadURL(entry.Provider, entry.Family, entry.Revision, file))
			}
			if err != nil {
				return false, err
			}
		}
		_, tensors, err := gguf.ParseHeaderAndTensors(data, 0)
		if err != nil {
			return false, err
		}
		for _, tensor := range tensors {
			if tensor.Name == head {
				return true, nil
			}
		}
	}
	return false, nil
}

// ggufCacheFile returns the absolute path to the cache file for a single
// catalog entry. Creates parent directories on demand. The cache lives at
// <basePath>/catalog/gguf_cache/<provider>/<family>/<modelID>.gguf.
func ggufCacheFile(basePath, provider, family, modelID string) (string, error) {
	familyDir := filepath.Join(defaults.BaseDir(basePath), "catalog", "gguf_cache", provider, family)
	if err := os.MkdirAll(familyDir, 0755); err != nil {
		return "", fmt.Errorf("gguf-cache-file: mkdir: %w", err)
	}

	return filepath.Join(familyDir, modelID+".gguf"), nil
}
