// Package store owns reusable dataset files and immutable versions without job coordination.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/uploads"
)

var (
	ErrDatasetNotFound = errors.New("preparation dataset not found")
	ErrDatasetConflict = errors.New("preparation dataset changed; refresh before editing")
)

// These conflicts carry their own reason; errors.Is also matches ErrDatasetConflict.
var (
	ErrDocumentExists error = datasetConflict("this document and page range are already in this dataset; choose a different document, page range, or destination")
	ErrQuestionsExist error = datasetConflict("every prepared record repeats a question already in this dataset")
)

type datasetConflict string

func (e datasetConflict) Error() string { return string(e) }

func (datasetConflict) Is(target error) bool { return target == ErrDatasetConflict }

// Dataset describes one immutable version of a reusable preparation dataset.
type Dataset struct {
	ID               string     `json:"id"`
	StorageDirectory string     `json:"storage_directory,omitzero"`
	Name             string     `json:"name"`
	Version          int        `json:"version"`
	RecordCount      int        `json:"record_count"`
	TrainingReady    bool       `json:"training_ready"`
	InitialVersion   bool       `json:"initial_version,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	Versions         []int      `json:"versions"`
	Documents        []Document `json:"documents"`
	// Counts derived from the records on read; snapshots do not store them.
	TrainingRecords     int `json:"-"`
	ValidationQuestions int `json:"-"`
	ValidationNeeded    int `json:"-"`
	TestQuestions       int `json:"-"`
	TestNeeded          int `json:"-"`
}

// count fills the derived counts. Only datasets with fact identities hold
// evaluation questions, so other datasets need none.
func (d *Dataset) count(records []training.Record) {
	d.TrainingRecords, d.ValidationQuestions, d.TestQuestions = 0, 0, 0
	facts := true
	for _, r := range records {
		facts = facts && r.FactID != ""
		switch {
		case r.ValidationPrompt:
			d.ValidationQuestions++
		case r.IndependentPrompt:
			d.TestQuestions++
		default:
			d.TrainingRecords++
		}
	}
	d.ValidationNeeded, d.TestNeeded = 0, 0
	if facts && len(records) > 0 {
		d.ValidationNeeded, d.TestNeeded = training.EvaluationNeeds(d.TrainingRecords)
	}
}

// Document identifies a prepared contribution, not the original upload.
type Document struct {
	ID              string `json:"id"`
	PublicationID   string `json:"publication_id,omitempty"` // Defaults to ID for the first document.
	Name            string `json:"name"`
	RecordCount     int    `json:"record_count"`
	PageStart       int    `json:"page_start"`
	PageEnd         int    `json:"page_end"`
	TrainingRecords int    `json:"-"` // Derived on read; RecordCount retains physical-row integrity metadata.
}

// Addition binds verified records to an idempotent preparation run.
type Addition struct {
	PublicationID string
	Source        uploads.File
	PageStart     int
	PageEnd       int
	Records       []training.Record
	// Omit for legacy single-source publication digests.
	AdditionalSources []DocumentSource `json:",omitempty"`
	ExtendDocumentID  string           `json:",omitempty"`
	// Form defaults are not part of the publication digest for existing jobs.
	Model string `json:"-"`
	Goal  string `json:"-"`
}

// DocumentSource identifies a separate upload and its selected pages in one preparation.
type DocumentSource struct {
	Source    uploads.File
	PageStart int
	PageEnd   int
}

type datasetContribution struct {
	Document Document          `json:"document"`
	SHA256   string            `json:"sha256"`
	Model    string            `json:"model,omitempty"`
	Goal     string            `json:"goal,omitempty"`
	Records  []training.Record `json:"records"`
}

type datasetSnapshot struct {
	Dataset           Dataset               `json:"dataset"`
	Contributions     []datasetContribution `json:"contributions"`
	Operation         string                `json:"operation"`
	Digest            string                `json:"digest"`
	ReplacesSHA256    string                `json:"replaces_sha256,omitempty"`
	CreationOperation string                `json:"creation_operation,omitempty"`
	CreationDigest    string                `json:"creation_digest,omitempty"`
}

// DeleteVersions physically removes only the explicitly selected snapshots.
// Other snapshots are never rewritten. The caller journals the operation and
// holds WithLock through catalog updates.
// An empty, metadata-only base allows already admitted preparation to publish
// after the last usable snapshot has been removed. It is not an available version.
func (s *Store) DeleteVersions(ctx context.Context, id string, versions []int) error {
	if !ValidID(id) || slices.ContainsFunc(versions, func(v int) bool { return v < 1 }) {
		return fmt.Errorf("%w: invalid deletion identity", tmprl.ErrInvalidArgument)
	}
	return s.WithLock(ctx, func(ctx context.Context) error {
		directory, err := s.directory(ctx, id)
		if errors.Is(err, ErrDatasetNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		root, err := os.OpenRoot(s.root)
		if err != nil {
			return err
		}
		defer root.Close()
		dir, err := root.Open(directory)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer dir.Close()
		for _, version := range versions {
			snapshot, err := s.read(ctx, id, version)
			if errors.Is(err, ErrDatasetNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			// Persist only identity/name/timestamps, never the deleted records.
			base := datasetSnapshot{Dataset: Dataset{ID: id, StorageDirectory: snapshot.Dataset.StorageDirectory, Name: snapshot.Dataset.Name, Version: version, CreatedAt: snapshot.Dataset.CreatedAt, UpdatedAt: snapshot.Dataset.UpdatedAt}}
			if err := tmprl.WriteJSON(root, filepath.Join(directory, ".base.json"), base); err != nil {
				return err
			}
			if err := root.Remove(filepath.Join(directory, strconv.Itoa(version)+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return dir.Sync()
	})
}

// Store persists immutable snapshots outside individual job workspaces.
// Atomic exclusive links serialize publishers, including different processes.
type Store struct {
	root    string
	grouped bool
}

// Config supplies the directory that holds dataset snapshots.
type Config struct {
	Root string
	// GroupedDirectories allocates name-and-UTC-time directories for new datasets.
	// Existing datasets always retain their original paths.
	GroupedDirectories bool
}

// New creates the dataset directory when it does not exist.
func New(cfg Config) (*Store, error) {
	if strings.TrimSpace(cfg.Root) == "" {
		return nil, fmt.Errorf("%w: dataset storage root is required", tmprl.ErrInvalidArgument)
	}
	absolute, err := filepath.Abs(cfg.Root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return nil, err
	}
	return &Store{root: absolute, grouped: cfg.GroupedDirectories}, nil
}

func (s *Store) Create(ctx context.Context, name string) (Dataset, error) {
	return s.CreateOperation(ctx, "dataset-"+rand.Text(), name, "", "")
}

// CreateOperation recovers a creation using its allocated dataset and operation IDs.
func (s *Store) CreateOperation(ctx context.Context, id, name, operation, digest string) (Dataset, error) {
	return s.write(ctx, func(ctx context.Context) (Dataset, error) { return s.create(ctx, id, name, operation, digest) })
}

// write runs one publication under the store lock and refreshes the index. A caller
// that already holds the lock refreshes the index itself, after its catalog commit.
func (s *Store) write(ctx context.Context, publish func(context.Context) (Dataset, error)) (Dataset, error) {
	maintainIndex := ctx.Value(lockKey{}) != s.root
	var dataset Dataset
	err := s.WithLock(ctx, func(ctx context.Context) error {
		var err error
		dataset, err = publish(ctx)
		if err == nil && maintainIndex {
			err = s.BuildIndex(ctx)
		}
		return err
	})
	return dataset, err
}

func (s *Store) create(ctx context.Context, id, name, operation, digest string) (Dataset, error) {
	name = strings.TrimSpace(name)
	if !ValidID(id) || name == "" || len(name) > 200 {
		return Dataset{}, fmt.Errorf("%w: dataset name must contain 1–200 bytes", tmprl.ErrInvalidArgument)
	}
	if previous, err := s.read(ctx, id, 1); err == nil {
		if operation != "" && previous.Operation == operation && previous.Digest == digest {
			return previous.Dataset, nil
		}
		if strings.HasPrefix(operation, "create-initial/") && previous.CreationOperation == operation && previous.CreationDigest == digest {
			return previous.Dataset, nil
		}
		return Dataset{}, ErrDatasetConflict
	} else if !errors.Is(err, ErrDatasetNotFound) {
		return Dataset{}, err
	}
	now := time.Now().UTC()
	dataset := Dataset{ID: id, Name: name, Version: 1, InitialVersion: strings.HasPrefix(operation, "create-initial/"), CreatedAt: now, UpdatedAt: now, Versions: []int{1}, Documents: []Document{}}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return Dataset{}, err
	}
	defer root.Close()
	directory := dataset.ID
	if s.grouped {
		previousDirectory, err := s.StorageDirectory(ctx, id)
		switch {
		case err == nil:
			if previousDirectory == "" {
				return Dataset{}, ErrDatasetConflict
			}
			data, err := root.ReadFile(filepath.Join(previousDirectory, ".base.json"))
			if err != nil {
				return Dataset{}, err
			}
			var base datasetSnapshot
			if err := json.Unmarshal(data, &base); err != nil {
				return Dataset{}, err
			}
			if operation == "" || base.Operation != operation || base.Digest != digest {
				return Dataset{}, ErrDatasetConflict
			}
			return base.Dataset, s.publish(ctx, base)
		case !errors.Is(err, ErrDatasetNotFound):
			return Dataset{}, err
		}
		stem := strings.Trim(strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
				return r
			}
			return '-'
		}, name), "-")
		if stem == "" {
			stem = "Dataset"
		}
		stem += "-" + now.Format("2006-01-02-15:04:05")
		for suffix := 1; ; suffix++ {
			directory = stem
			if suffix > 1 {
				directory += "-" + strconv.Itoa(suffix)
			}
			if err := root.Mkdir(directory, 0o700); errors.Is(err, os.ErrExist) {
				continue
			} else if err != nil {
				return Dataset{}, err
			}
			break
		}
		dataset.StorageDirectory = directory
		if err := tmprl.WriteJSON(root, filepath.Join(directory, ".base.json"), datasetSnapshot{Dataset: dataset, Operation: operation, Digest: digest}); err != nil {
			return Dataset{}, err
		}
	}
	if err := root.Mkdir(directory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return Dataset{}, err
	}
	return dataset, s.publish(ctx, datasetSnapshot{Dataset: dataset, Operation: operation, Digest: digest})
}

func (s *Store) List(ctx context.Context) ([]Dataset, error) {
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	directory, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer directory.Close()
	entries, err := directory.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	datasets := []Dataset{}
	for _, entry := range entries {
		if ValidID(entry.Name()) && entry.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("dataset directory must not be a symbolic link: %s", entry.Name())
		}
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		if !ValidID(id) {
			data, err := root.ReadFile(filepath.Join(id, ".base.json"))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			var base datasetSnapshot
			if err := json.Unmarshal(data, &base); err != nil || !ValidID(base.Dataset.ID) || base.Dataset.StorageDirectory != id {
				return nil, fmt.Errorf("invalid dataset directory identity: %s", id)
			}
			id = base.Dataset.ID
		}
		dataset, err := s.Get(ctx, id, 0)
		if errors.Is(err, ErrDatasetNotFound) {
			continue // A creator has not published its first snapshot yet.
		}
		if err != nil {
			return nil, err
		}
		datasets = append(datasets, dataset)
	}
	slices.SortFunc(datasets, func(a, b Dataset) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return datasets, nil
}

// Get opens latest when version is zero, or an exact historical snapshot.
func (s *Store) Get(ctx context.Context, id string, version int) (Dataset, error) {
	snapshot, err := s.read(ctx, id, version)
	return snapshot.Dataset, err
}

// Records returns a copy decoded from the requested immutable snapshot.
func (s *Store) Records(ctx context.Context, id string, version int) ([]training.Record, error) {
	snapshot, err := s.read(ctx, id, version)
	if err != nil {
		return nil, err
	}
	return snapshot.records(), nil
}

// Add publishes only this document's verified contribution. Concurrent additions
// merge against the latest version; removed documents are never resurrected.
func (s *Store) Add(ctx context.Context, id string, baseVersion int, addition Addition) (Dataset, error) {
	return s.AddAt(ctx, id, baseVersion, addition, 0)
}

// AddAt publishes at a catalog-reserved version, above any deleted versions.
// A zero nextVersion retains the file-only allocation behavior.
func (s *Store) AddAt(ctx context.Context, id string, baseVersion int, addition Addition, nextVersion int) (Dataset, error) {
	return s.write(ctx, func(ctx context.Context) (Dataset, error) { return s.add(ctx, id, baseVersion, addition, nextVersion) })
}

func (s *Store) add(ctx context.Context, id string, baseVersion int, addition Addition, nextVersion int) (Dataset, error) {
	if addition.PublicationID == "" || addition.Source.ID == "" || addition.Source.Name == "" || baseVersion < 1 || len(addition.Records) == 0 {
		return Dataset{}, fmt.Errorf("%w: prepared document, records, and base version are required", tmprl.ErrInvalidArgument)
	}
	if addition.ExtendDocumentID != "" && len(addition.AdditionalSources) != 0 {
		return Dataset{}, fmt.Errorf("%w: extending a document requires one source", tmprl.ErrInvalidArgument)
	}
	sources := append([]DocumentSource{{Source: addition.Source, PageStart: addition.PageStart, PageEnd: addition.PageEnd}}, addition.AdditionalSources...)
	positions := make(map[string]int, len(sources))
	for i, src := range sources {
		if src.Source.ID == "" || src.Source.Name == "" || !validSHA(src.Source.SHA256) || !((src.PageStart == 0 && src.PageEnd == 0) || (src.PageStart > 0 && src.PageEnd >= src.PageStart)) {
			return Dataset{}, fmt.Errorf("%w: valid source SHA-256 and paired page bounds are required", tmprl.ErrInvalidArgument)
		}
		if _, exists := positions[src.Source.ID]; exists {
			return Dataset{}, ErrDocumentExists
		}
		positions[src.Source.ID] = i
	}
	for _, record := range addition.Records {
		if _, ok := positions[record.SourceDocument]; !ok {
			return Dataset{}, fmt.Errorf("%w: record belongs to a different source document", tmprl.ErrInvalidArgument)
		}
	}
	if err := training.ValidateRecords(addition.Records); err != nil {
		return Dataset{}, fmt.Errorf("%w: %s", tmprl.ErrInvalidArgument, err)
	}
	data, err := json.Marshal(addition)
	if err != nil {
		return Dataset{}, err
	}
	hash := sha256.Sum256(data)
	digest, operation := hex.EncodeToString(hash[:]), "add/"+addition.PublicationID
	for range 10 {
		snapshot, err := s.read(ctx, id, 0)
		if errors.Is(err, ErrDatasetNotFound) && nextVersion > baseVersion {
			directory, readErr := s.directory(ctx, id)
			if readErr != nil {
				return Dataset{}, readErr
			}
			root, readErr := os.OpenRoot(s.root)
			if readErr != nil {
				return Dataset{}, readErr
			}
			file, readErr := root.Open(filepath.Join(directory, ".base.json"))
			if readErr == nil {
				readErr = json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&snapshot)
				file.Close()
			}
			root.Close()
			if readErr != nil || snapshot.Dataset.ID != id || len(snapshot.Contributions) != 0 {
				return Dataset{}, ErrDatasetNotFound
			}
			err = nil
		}
		if err != nil {
			return Dataset{}, err
		}
		for _, version := range snapshot.Dataset.Versions {
			previous, err := s.read(ctx, id, version)
			if err != nil {
				return Dataset{}, err
			}
			if previous.Operation == operation {
				if previous.Digest != digest {
					return Dataset{}, fmt.Errorf("%w: publication input changed", ErrDatasetConflict)
				}
				return previous.Dataset, nil
			}
		}
		if baseVersion > snapshot.Dataset.Version && nextVersion <= baseVersion {
			return Dataset{}, ErrDatasetConflict
		}
		if addition.ExtendDocumentID != "" && baseVersion != snapshot.Dataset.Version {
			return Dataset{}, ErrDatasetConflict
		}
		// Count only records that survive the combined dataset's question and
		// evaluation-fact rules. Existing contributions remain unchanged.
		initialSHA := ""
		creationOperation, creationDigest := "", ""
		if snapshot.Dataset.InitialVersion {
			if baseVersion != 1 || snapshot.Dataset.Version != 1 || len(snapshot.Contributions) != 0 || !strings.HasPrefix(snapshot.Operation, "create-initial/") || (nextVersion != 0 && nextVersion != 1) {
				return Dataset{}, ErrDatasetConflict
			}
			initial, err := s.Inspect(ctx, id, 1)
			if err != nil {
				return Dataset{}, err
			}
			initialSHA = initial.SHA256
			creationOperation, creationDigest = snapshot.Operation, snapshot.Digest
		}
		records := training.ContributionRecords(snapshot.records(), addition.Records)
		if len(records) == 0 || addition.ExtendDocumentID != "" && training.TrainingRecordCount(records) == 0 {
			return Dataset{}, ErrQuestionsExist
		}
		grouped := make([][]training.Record, len(sources))
		for _, record := range records {
			i := positions[record.SourceDocument]
			grouped[i] = append(grouped[i], record)
		}
		for i, src := range sources {
			index := slices.IndexFunc(snapshot.Contributions, func(c datasetContribution) bool {
				return sameSource(c.SHA256, c.Document, src.Source.SHA256, src.PageStart, src.PageEnd)
			})
			switch {
			case addition.ExtendDocumentID != "":
				if index < 0 || snapshot.Contributions[index].Document.ID != addition.ExtendDocumentID {
					return Dataset{}, ErrDatasetConflict
				}
			case index >= 0:
				return Dataset{}, ErrDocumentExists
			default:
				doc := Document{ID: addition.PublicationID, Name: src.Source.Name, PageStart: src.PageStart, PageEnd: src.PageEnd}
				if i > 0 {
					doc.PublicationID = addition.PublicationID
					doc.ID += "-" + strconv.Itoa(i)
				}
				if slices.ContainsFunc(snapshot.Contributions, func(c datasetContribution) bool { return c.Document.ID == doc.ID }) {
					return Dataset{}, ErrDatasetConflict
				}
				index = len(snapshot.Contributions)
				snapshot.Contributions = append(snapshot.Contributions, datasetContribution{Document: doc, SHA256: src.Source.SHA256})
			}
			if len(sources) > 1 && training.TrainingRecordCount(grouped[i]) == 0 {
				return Dataset{}, fmt.Errorf("%w: document %d contributed no new training records; no documents were saved", ErrDatasetConflict, i+1)
			}
			c := &snapshot.Contributions[index]
			c.Model, c.Goal = addition.Model, addition.Goal
			c.Records = append(c.Records, grouped[i]...)
			c.Document.RecordCount = len(c.Records)
			c.Document.TrainingRecords = training.TrainingRecordCount(c.Records)
		}
		if err := training.ValidateRecords(snapshot.records()); err != nil {
			return Dataset{}, fmt.Errorf("%w: combined dataset: %s", ErrDatasetConflict, err)
		}
		switch {
		case initialSHA != "":
			snapshot.Dataset.Version = 0
			snapshot.Dataset.Versions = nil
		case nextVersion > 0:
			if nextVersion <= snapshot.Dataset.Version {
				return Dataset{}, ErrDatasetConflict
			}
			snapshot.Dataset.Version = nextVersion - 1
		}
		snapshot.advance(operation, digest)
		snapshot.ReplacesSHA256 = initialSHA
		snapshot.CreationOperation, snapshot.CreationDigest = creationOperation, creationDigest
		if err := s.publish(ctx, snapshot); errors.Is(err, ErrDatasetConflict) {
			continue
		} else if err != nil {
			return Dataset{}, err
		}
		return snapshot.Dataset, nil
	}
	return Dataset{}, ErrDatasetConflict
}

// Remove excludes a contribution without touching uploads, historical versions,
// or trained adapters. The base version prevents stale destructive edits.
func (s *Store) Remove(ctx context.Context, id string, version int, documentID string) (Dataset, error) {
	return s.RemoveOperation(ctx, id, version, documentID, "remove/"+documentID, "", 0)
}

// RemoveOperation records the exact operation identity for publication recovery.
func (s *Store) RemoveOperation(ctx context.Context, id string, version int, documentID, operation, digest string, nextVersion int) (Dataset, error) {
	return s.write(ctx, func(ctx context.Context) (Dataset, error) {
		return s.remove(ctx, id, version, documentID, operation, digest, nextVersion)
	})
}

func (s *Store) remove(ctx context.Context, id string, version int, documentID, operation, digest string, nextVersion int) (Dataset, error) {
	snapshot, err := s.read(ctx, id, 0)
	if err != nil {
		return Dataset{}, err
	}
	if version < 1 || version != snapshot.Dataset.Version {
		return Dataset{}, ErrDatasetConflict
	}
	index := slices.IndexFunc(snapshot.Contributions, func(c datasetContribution) bool { return c.Document.ID == documentID })
	if index < 0 {
		return Dataset{}, ErrDatasetNotFound
	}
	snapshot.Contributions = slices.Delete(snapshot.Contributions, index, index+1)
	if nextVersion > 0 {
		if nextVersion <= snapshot.Dataset.Version {
			return Dataset{}, ErrDatasetConflict
		}
		snapshot.Dataset.Version = nextVersion - 1
	}
	snapshot.advance(operation, digest)
	return snapshot.Dataset, s.publish(ctx, snapshot)
}

func sameSource(sha string, document Document, source string, pageStart, pageEnd int) bool {
	return sha == source && document.PageStart == pageStart && document.PageEnd == pageEnd
}

// records combines the contributions. An evaluation question can reword a record
// from another document, so questions whose supporting training knowledge was
// removed or skipped are dropped. Distinct questions may share a fact.
func (snapshot datasetSnapshot) records() []training.Record {
	trained := make(map[string]bool)
	for _, contribution := range snapshot.Contributions {
		for _, r := range contribution.Records {
			if !r.ValidationPrompt && !r.IndependentPrompt {
				trained[r.FactID] = true
			}
		}
	}
	records := []training.Record{}
	for _, contribution := range snapshot.Contributions {
		for _, r := range contribution.Records {
			if (r.ValidationPrompt || r.IndependentPrompt) && !trained[r.FactID] {
				continue
			}
			records = append(records, r)
		}
	}
	return records
}

func (snapshot *datasetSnapshot) advance(operation, digest string) {
	snapshot.Dataset.InitialVersion = false
	snapshot.ReplacesSHA256 = ""
	snapshot.CreationOperation, snapshot.CreationDigest = "", ""
	snapshot.Dataset.Version++
	snapshot.Dataset.UpdatedAt = time.Now().UTC()
	snapshot.Dataset.Versions = append(snapshot.Dataset.Versions, snapshot.Dataset.Version)
	snapshot.Dataset.Documents = []Document{}
	for _, contribution := range snapshot.Contributions {
		snapshot.Dataset.Documents = append(snapshot.Dataset.Documents, contribution.Document)
	}
	records := snapshot.records()
	snapshot.Dataset.count(records)
	snapshot.Dataset.RecordCount = len(records)
	snapshot.Dataset.TrainingReady = training.TrainingReadiness(records) == nil
	snapshot.Operation, snapshot.Digest = operation, digest
}

func (s *Store) read(ctx context.Context, id string, version int) (datasetSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return datasetSnapshot{}, err
	}
	if !ValidID(id) || version < 0 {
		return datasetSnapshot{}, fmt.Errorf("%w: invalid dataset identity or version", tmprl.ErrInvalidArgument)
	}
	directory, err := s.directory(ctx, id)
	if err != nil {
		return datasetSnapshot{}, err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return datasetSnapshot{}, err
	}
	defer root.Close()
	dir, err := root.Open(directory)
	if errors.Is(err, os.ErrNotExist) {
		return datasetSnapshot{}, ErrDatasetNotFound
	}
	if err != nil {
		return datasetSnapshot{}, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return datasetSnapshot{}, err
	}
	versions := []int{}
	for _, entry := range entries {
		if number, err := strconv.Atoi(strings.TrimSuffix(entry.Name(), ".json")); err == nil && number > 0 && strings.HasSuffix(entry.Name(), ".json") {
			versions = append(versions, number)
		}
	}
	if len(versions) == 0 {
		return datasetSnapshot{}, ErrDatasetNotFound
	}
	slices.Sort(versions)
	if version == 0 {
		version = versions[len(versions)-1]
	}
	file, err := root.Open(filepath.Join(directory, strconv.Itoa(version)+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return datasetSnapshot{}, ErrDatasetNotFound
	}
	if err != nil {
		return datasetSnapshot{}, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return datasetSnapshot{}, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > 100<<20 {
		return datasetSnapshot{}, fmt.Errorf("dataset snapshot must be a regular file no larger than 100 MiB")
	}
	var snapshot datasetSnapshot
	decoder := json.NewDecoder(io.LimitReader(file, (100<<20)+1))
	if err := decoder.Decode(&snapshot); err != nil {
		return datasetSnapshot{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return datasetSnapshot{}, fmt.Errorf("dataset snapshot has trailing or oversized content")
	}
	if snapshot.Dataset.ID != id || snapshot.Dataset.Version != version ||
		snapshot.Dataset.StorageDirectory == "" && directory != id ||
		snapshot.Dataset.StorageDirectory != "" && snapshot.Dataset.StorageDirectory != directory {
		return datasetSnapshot{}, fmt.Errorf("dataset snapshot identity mismatch")
	}
	snapshot.Dataset.Versions = versions
	for i := range snapshot.Contributions {
		contribution := &snapshot.Contributions[i]
		contribution.Document.TrainingRecords = training.TrainingRecordCount(contribution.Records)
		if i < len(snapshot.Dataset.Documents) {
			snapshot.Dataset.Documents[i].TrainingRecords = contribution.Document.TrainingRecords
		}
	}
	// The count and readiness follow the current dataset rules, not the rules a
	// version was saved under.
	records := snapshot.records()
	snapshot.Dataset.count(records)
	snapshot.Dataset.RecordCount = len(records)
	snapshot.Dataset.TrainingReady = len(records) > 0 && training.TrainingReadiness(records) == nil
	return snapshot, nil
}

func (s *Store) publish(ctx context.Context, snapshot datasetSnapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path := snapshot.Dataset.StorageDirectory
	if path == "" {
		path = snapshot.Dataset.ID
	}
	if !filepath.IsLocal(path) || filepath.Base(path) != path || strings.ContainsAny(path, "\\\x00") {
		return fmt.Errorf("%w: invalid dataset storage directory", tmprl.ErrInvalidArgument)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	if len(data) > 100<<20 {
		return fmt.Errorf("%w: dataset version exceeds 100 MiB", tmprl.ErrInvalidArgument)
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	staging := filepath.Join(path, ".pending-"+rand.Text())
	file, err := root.OpenFile(staging, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(staging)
	_, writeErr := file.Write(data)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	target := filepath.Join(path, strconv.Itoa(snapshot.Dataset.Version)+".json")
	switch {
	case snapshot.ReplacesSHA256 != "":
		if snapshot.Dataset.Version != 1 || snapshot.Dataset.InitialVersion || !validSHA(snapshot.ReplacesSHA256) {
			return ErrDatasetConflict
		}
		current, err := root.ReadFile(target)
		if err != nil {
			return err
		}
		hash := sha256.Sum256(current)
		var previous datasetSnapshot
		if hex.EncodeToString(hash[:]) != snapshot.ReplacesSHA256 || json.Unmarshal(current, &previous) != nil || !previous.Dataset.InitialVersion || previous.Dataset.ID != snapshot.Dataset.ID || previous.Dataset.Version != 1 || len(previous.Contributions) != 0 || !strings.HasPrefix(previous.Operation, "create-initial/") {
			return ErrDatasetConflict
		}
		if err := root.Rename(staging, target); err != nil {
			return err
		}
	default:
		err = root.Link(staging, target)
		if errors.Is(err, os.ErrExist) {
			return ErrDatasetConflict
		}
		if err != nil {
			return err
		}
	}
	dir, err := root.Open(path)
	if err != nil {
		return err
	}
	err = errors.Join(dir.Sync(), dir.Close())
	if err != nil {
		return err
	}
	// Persist a newly created dataset directory before a caller commits SQL.
	directory, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

// ValidID checks the dataset identity format accepted by storage and preparation.
func ValidID(id string) bool {
	if !strings.HasPrefix(id, "dataset-") || len(id) < 9 || len(id) > 128 {
		return false
	}
	for _, char := range id {
		if char != '-' && (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') {
			return false
		}
	}
	return true
}

// StorageDirectory returns the grouped directory relative to Path, or empty for
// legacy datasets. It never infers a path from an untrusted display name.
func (s *Store) StorageDirectory(ctx context.Context, id string) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("%w: invalid dataset identity", tmprl.ErrInvalidArgument)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	legacy, err := root.Lstat(id)
	if err == nil {
		if !legacy.IsDir() || legacy.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("invalid legacy dataset directory")
		}
		return "", nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	dir, err := root.Open(".")
	if err != nil {
		return "", err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return "", err
	}
	found := ""
	for _, entry := range entries {
		if !entry.IsDir() || ValidID(entry.Name()) {
			continue
		}
		data, err := root.ReadFile(filepath.Join(entry.Name(), ".base.json"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		var base datasetSnapshot
		if err := json.Unmarshal(data, &base); err != nil {
			return "", err
		}
		if base.Dataset.ID != id {
			continue
		}
		if base.Dataset.StorageDirectory != entry.Name() || found != "" {
			return "", fmt.Errorf("%w: dataset directory identity mismatch", ErrDatasetConflict)
		}
		found = entry.Name()
	}
	if found == "" {
		return "", ErrDatasetNotFound
	}
	return found, nil
}

func (s *Store) directory(ctx context.Context, id string) (string, error) {
	directory, err := s.StorageDirectory(ctx, id)
	if directory == "" {
		directory = id
	}
	return directory, err
}
