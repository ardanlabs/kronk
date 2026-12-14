// Package models provides support for tooling around model management.
package models

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"go.yaml.in/yaml/v2"
)

var (
	localFolder = "models"
	indexFile   = ".index.yaml"
)

// Models manages the model system.
type Models struct {
	basePath   string
	modelsPath string
	biMutex    sync.Mutex
}

// New constructs the models system using defaults paths.
func New() (*Models, error) {
	return NewWithPaths("")
}

// NewWithPaths constructs the models system, If the basePath is empty, the
// default location is used.
func NewWithPaths(basePath string) (*Models, error) {
	basePath = defaults.BaseDir(basePath)

	modelPath := filepath.Join(basePath, localFolder)

	if err := os.MkdirAll(modelPath, 0755); err != nil {
		return nil, fmt.Errorf("creating models directory: %w", err)
	}

	m := Models{
		basePath:   basePath,
		modelsPath: modelPath,
	}

	return &m, nil
}

// Path returns the location of the models path.
func (m *Models) Path() string {
	return m.modelsPath
}

// BasePath returns the kronk base directory the system was constructed with.
func (m *Models) BasePath() string {
	return m.basePath
}

// IndexSummary counts distinct files checked during a rebuild.
type IndexSummary struct {
	Verified   int `json:"verified"`
	Failed     int `json:"failed"`
	Unverified int `json:"unverified"`
}

// RebuildIndex checks available checksums, rebuilds the index and reconciles
// the catalog. Individual file failures are reported in the summary.
func (m *Models) RebuildIndex(ctx context.Context, log applog.Logger) (IndexSummary, error) {
	var summary IndexSummary
	if err := m.buildIndex(ctx, log, &summary); err != nil {
		return IndexSummary{}, fmt.Errorf("build-index: %w", err)
	}
	if err := m.ReconcileCatalog(ctx, log); err != nil {
		return IndexSummary{}, fmt.Errorf("reconcile-catalog: %w", err)
	}
	return summary, nil
}

// BuildIndex builds the model index, optionally checking available SHA256 digests.
func (m *Models) BuildIndex(log applog.Logger, checkSHA bool) error {
	var summary *IndexSummary
	if checkSHA {
		summary = new(IndexSummary)
	}
	return m.buildIndex(context.Background(), log, summary)
}

func (m *Models) buildIndex(ctx context.Context, log applog.Logger, summary *IndexSummary) error {
	currentIndex := m.loadIndex()

	m.biMutex.Lock()
	defer m.biMutex.Unlock()

	if err := m.removeEmptyDirs(); err != nil {
		return fmt.Errorf("remove-empty-dirs: %w", err)
	}

	entries, err := os.ReadDir(m.modelsPath)
	if err != nil {
		return fmt.Errorf("list-models: reading models directory: %w", err)
	}

	index := make(map[string]Path)
	checked := make(map[string]bool)
	cat, err := NewResolver(m, filepath.Join(m.basePath, "catalog", "catalog.yaml")).Load()
	if err != nil {
		return fmt.Errorf("build-index: catalog: %w", err)
	}
	draftPaths := make(map[string]bool)
	for _, entry := range cat.Models {
		if entry.Draft.File != "" {
			draftPaths[filepath.Join(m.modelsPath, entry.Provider, entry.Family, entry.Draft.File)] = true
		}
	}

	for _, orgEntry := range entries {
		if !orgEntry.IsDir() {
			continue
		}

		org := orgEntry.Name()

		modelEntries, err := os.ReadDir(fmt.Sprintf("%s/%s", m.modelsPath, org))
		if err != nil {
			continue
		}

		for _, modelEntry := range modelEntries {
			if !modelEntry.IsDir() {
				continue
			}

			modelFamily := modelEntry.Name()

			fileEntries, err := os.ReadDir(fmt.Sprintf("%s/%s/%s", m.modelsPath, org, modelFamily))
			if err != nil {
				continue
			}

			modelfiles := make(map[string][]string)
			projFiles := make(map[string]string)
			mtpFiles := make(map[string]string)

			// dedicatedMTPRepo: a "*-MTP-GGUF" family directory holds
			// standalone MTP models, so its "mtp-" files must NOT be
			// treated as companions. Co-located "mtp-" files in any other
			// family directory are drafter companions of a main model.
			dedicatedMTPRepo := repoMatchesRenameRule(modelFamily)

			var pendingMTP []string
			var pendingDrafts []string

			for _, fileEntry := range fileEntries {
				if fileEntry.IsDir() {
					continue
				}

				name := fileEntry.Name()

				if name == ".DS_Store" {
					continue
				}

				if strings.HasPrefix(name, "mmproj") {
					modelID := extractModelID(name[7:])
					projFiles[modelID] = filepath.Join(m.modelsPath, org, modelFamily, fileEntry.Name())
					continue
				}

				filePath := filepath.Join(m.modelsPath, org, modelFamily, fileEntry.Name())
				if !prefixedDraftMethod(name).IsZero() && strings.HasSuffix(strings.ToLower(name), ".gguf") {
					pendingDrafts = append(pendingDrafts, filePath)
					continue
				}
				if draftPaths[filePath] {
					continue
				}

				if !dedicatedMTPRepo && modelIDCarriesRenameMarker(extractModelID(name)) {
					pendingMTP = append(pendingMTP, filePath)
					continue
				}

				modelID := extractModelID(fileEntry.Name())
				modelfiles[modelID] = append(modelfiles[modelID], filePath)
			}

			// Attach each pending "mtp-" file to its matching main model as
			// a companion. An unmatched file (or one in a directory with no
			// main model) is kept as a standalone model so user-downloaded
			// files are never silently hidden.
			for _, mtpPath := range pendingMTP {
				if matchID, ok := matchMTPToModel(mtpPath, modelfiles); ok {
					mtpFiles[matchID] = mtpPath
					continue
				}

				modelID := extractModelID(filepath.Base(mtpPath))
				modelfiles[modelID] = append(modelfiles[modelID], mtpPath)
			}

			for _, draftPath := range pendingDrafts {
				matched := draftPaths[draftPath]
				for _, files := range modelfiles {
					if pickPrefixedCompanion([]string{draftPath}, modelFamily, files).File != "" {
						matched = true
						break
					}
				}
				if !matched {
					id := extractModelID(filepath.Base(draftPath))
					modelfiles[id] = append(modelfiles[id], draftPath)
				}
			}

			for modelID, files := range modelfiles {
				indexKey := canonicalID(org, modelID)
				prev := currentIndex[indexKey]
				isValidated := prev.Validated

				slices.Sort(files)

				// Collect current file sizes and invalidate validation
				// if any size changed (e.g. file was copied/replaced).
				sizes := make([]int64, len(files))
				for i, file := range files {
					if info, err := os.Stat(file); err == nil {
						sizes[i] = info.Size()
					}
				}

				if isValidated && !fileSizesMatch(prev.FileSizes, sizes) {
					isValidated = false
				}

				mp := Path{
					ModelFiles: files,
					Downloaded: true,
					FileSizes:  sizes,
				}

				if projFile, exists := projFiles[modelID]; exists {
					mp.ProjFile = projFile
				}

				if mtpFile, exists := mtpFiles[modelID]; exists {
					mp.MTPFile = mtpFile
					mp.DraftFile = mtpFile
				}
				entry := cat.Models[indexKey]
				if entry.Draft.File != "" {
					mp.DraftFile = filepath.Join(m.modelsPath, org, modelFamily, entry.Draft.File)
					if entry.Draft.isMTP() {
						mp.MTPFile = mp.DraftFile
					}
					if entry.Draft.Method != DraftMethodDSpark && entry.Draft.Method != DraftMethodDFlash2 && !entry.Draft.isMTP() {
						mp.MTPFile = ""
					}
				}
				// Retain MTP alongside the selected DSpark/DFlash2 companion.
				// Catalog identity wins; uncataloged discovery preserves DSpark
				// preference before DFlash2, as in the runtime resolver.
				if entry.Draft.File == "" || entry.Draft.isMTP() {
					if draft := pickPrefixedCompanion(pendingDrafts, modelFamily, files); draft.File != "" {
						mp.DraftFile = draft.Original
					}
				}
				switch {
				case summary != nil:
					isValidated = summary.checkFiles(ctx, log, checked, mp)
				case isValidated:
					for _, file := range []string{mp.DraftFile, mp.MTPFile} {
						if file == "" {
							continue
						}
						if _, err := os.Stat(file); err != nil || checkModel(file, false) != nil {
							isValidated = false
						}
					}
				}

				mp.Validated = isValidated
				mp.TokenizerFingerprint = tokenizerFingerprintFromFile(files[0])

				index[indexKey] = mp
			}
		}
	}

	indexData, err := yaml.Marshal(&index)
	if err != nil {
		return fmt.Errorf("marshal index: %w", err)
	}

	indexPath := filepath.Join(m.modelsPath, indexFile)
	if err := writeIndexFile(indexPath, indexData); err != nil {
		return fmt.Errorf("write index file: %w", err)
	}

	return nil
}

// A companion can appear under multiple roles or models. Count it once,
// but apply a failed check to every model that depends on it.
func (s *IndexSummary) checkFiles(ctx context.Context, log applog.Logger, checked map[string]bool, mp Path) bool {
	valid := true
	for _, file := range append(mp.ModelFiles, mp.ProjFile, mp.DraftFile, mp.MTPFile) {
		if file == "" {
			continue
		}
		if ok, seen := checked[file]; seen {
			valid = valid && ok
			continue
		}

		log(ctx, "running check", "file", filepath.Base(file))
		hasDigest, err := checkModelFile(ctx, applog.DiscardLogger, file, true)
		if !hasDigest && err == nil {
			_, err = os.Stat(file)
		}
		checked[file] = err == nil
		switch {
		case err != nil:
			log(ctx, "running check", "file", filepath.Base(file), "ERROR", err)
			s.Failed++
			valid = false
		case hasDigest:
			s.Verified++
		default:
			s.Unverified++
		}
	}
	return valid
}

// matchMTPToModel finds the main-model key in modelfiles that the MTP
// drafter at mtpPath belongs to. It first looks for an exact model-id
// match (the canonical companion name "mtp-<modelID>.gguf" re-keys to one
// specific model), then falls back to a family match (model id minus quant
// suffix) so an upstream-named companion like "mtp-gemma-4-26B-A4B-it.gguf"
// still attaches when only one quant of the family is installed.
func matchMTPToModel(mtpPath string, modelfiles map[string][]string) (string, bool) {
	id := trimMTPPrefix(extractModelID(filepath.Base(mtpPath)))

	for mid := range modelfiles {
		if strings.EqualFold(mid, id) {
			return mid, true
		}
	}

	fam := stripQuantSuffix(id)

	var best string
	for mid := range modelfiles {
		if strings.EqualFold(stripQuantSuffix(mid), fam) {
			if best == "" || mid < best {
				best = mid
			}
		}
	}

	return best, best != ""
}

// MarkValidated sets Validated=true for the specified model in the index,
// without performing a full rebuild. The download flow already verifies SHAs
// for each file via checkModel, so the entry can be trusted as soon as
// the index has been (re)built. Returns an error if the model is not present
// in the index or the index cannot be written.
func (m *Models) MarkValidated(modelID string) error {
	m.biMutex.Lock()
	defer m.biMutex.Unlock()

	indexPath := filepath.Join(m.modelsPath, indexFile)

	data, err := os.ReadFile(indexPath)
	if err != nil {
		return fmt.Errorf("mark-validated: read index: %w", err)
	}

	var index map[string]Path
	if err := yaml.Unmarshal(data, &index); err != nil {
		return fmt.Errorf("mark-validated: unmarshal index: %w", err)
	}

	key, mp, exists := lookupIndex(index, modelID)
	if !exists {
		return fmt.Errorf("mark-validated: model %q not found in index", modelID)
	}

	if mp.Validated {
		return nil
	}

	mp.Validated = true
	index[key] = mp

	out, err := yaml.Marshal(&index)
	if err != nil {
		return fmt.Errorf("mark-validated: marshal index: %w", err)
	}

	if err := writeIndexFile(indexPath, out); err != nil {
		return fmt.Errorf("mark-validated: write index: %w", err)
	}

	return nil
}

// ModelAnalysis reads a GGUF model file and produces an analysis with
// recommended runtime settings based on the model's architecture and
// the available system hardware.
func (m *Models) ModelAnalysis(modelID string) (Analysis, error) {
	return m.ModelAnalysisWithConfig(modelID, ModelConfig{})
}

// ModelAnalysisWithConfig reads a GGUF model file and produces an analysis
// while treating explicitly configured sizing values as fixed constraints.
func (m *Models) ModelAnalysisWithConfig(modelID string, constraints ModelConfig) (Analysis, error) {
	info, err := m.ModelInformation(modelID)
	if err != nil {
		return Analysis{}, fmt.Errorf("model-analysis: %w", err)
	}

	devs := devices.List()

	return AnalyzeWithConfig(info, devs, constraints)
}

// =============================================================================

func writeIndexFile(indexPath string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(indexPath), filepath.Base(indexPath)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod temp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp: %w", err)
	}
	if err := os.Rename(tmpPath, indexPath); err != nil {
		return fmt.Errorf("rename temp: %w", err)
	}

	return nil
}

// =============================================================================

func (m *Models) removeEmptyDirs() error {
	var dirs []string

	err := filepath.WalkDir(m.modelsPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() && path != m.modelsPath {
			dirs = append(dirs, path)
		}

		return nil
	})

	if err != nil {
		return fmt.Errorf("walking directory tree: %w", err)
	}

	for _, dir := range slices.Backward(dirs) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}

		if isDirEffectivelyEmpty(entries) {
			// Remove any .DS_Store before removing directory
			dsStore := filepath.Join(dir, ".DS_Store")
			os.Remove(dsStore)
			os.Remove(dir)
		}
	}

	return nil
}

// fileSizesMatch returns true if both slices have the same non-zero length and
// values. Missing previous sizes cannot establish that files are unchanged.
func fileSizesMatch(prev, cur []int64) bool {
	if len(prev) == 0 {
		return false
	}

	if len(prev) != len(cur) {
		return false
	}

	for i := range prev {
		if prev[i] != cur[i] {
			return false
		}
	}

	return true
}

// isDirEffectivelyEmpty returns true if directory only contains ignorable files like .DS_Store
func isDirEffectivelyEmpty(entries []os.DirEntry) bool {
	for _, e := range entries {
		if e.Name() != ".DS_Store" {
			return false
		}
	}

	return true
}
