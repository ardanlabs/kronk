// Package datasets provides dataset management and preparation-run operations to callers.
// Jobs own execution; store owns immutable files. This package owns their application-facing composition.
package datasets

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
	"uuid"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/datasets/store"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation"
	optimization "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/moxiedb"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/uploads"
)

// Config supplies the stores and services the datasets service borrows.
// Job and DB are optional: without Job, runs are unavailable; without DB,
// datasets are read and written as files only.
type Config struct {
	Files *store.Store
	Job   *training.Job
	DB    *moxiedb.DB
	// Uploads names each run's source document.
	Uploads *uploads.Store
	// Namespace selects catalog rows. It defaults to the job's namespace, or
	// "default" when execution is disabled.
	Namespace string
}

// Service connects the host's dataset store and optional application job.
// Dataset management remains available when execution is disabled.
type Service struct {
	files     *store.Store
	job       *training.Job
	db        *moxiedb.DB
	uploads   *uploads.Store
	namespace string
	names     sync.Map // Immutable dataset and upload IDs to display names.
}

// New borrows initialized stores and an optional job; it creates no storage or workers.
func New(cfg Config) *Service {
	namespace := cfg.Namespace
	if namespace == "" && cfg.Job != nil {
		namespace = cfg.Job.Namespace()
	}
	return &Service{files: cfg.Files, job: cfg.Job, db: cfg.DB, uploads: cfg.Uploads, namespace: cmp.Or(namespace, "default")}
}

// PreparationInstructions returns dataset guidance or the built-in default.
// An empty ID loads the original prompt for a new dataset form.
func (s *Service) PreparationInstructions(ctx context.Context, id string) (string, error) {
	if id == "" {
		return preparation.DefaultInstructions, nil
	}
	if !store.ValidID(id) {
		return "", fmt.Errorf("%w: invalid dataset ID", tmprl.ErrInvalidArgument)
	}
	if s.db == nil {
		return "", training.ErrUnavailable
	}
	instructions, err := s.db.DatasetInstructions(ctx, id)
	if err != nil {
		return "", catalogError(err)
	}
	return cmp.Or(instructions, preparation.DefaultInstructions), nil
}

// SavePreparationInstructions saves dataset guidance for future submissions.
// Submitted runs keep their own instruction copy.
func (s *Service) SavePreparationInstructions(ctx context.Context, id, instructions string) (string, error) {
	if !store.ValidID(id) {
		return "", fmt.Errorf("%w: invalid dataset ID", tmprl.ErrInvalidArgument)
	}
	if s.db == nil {
		return "", training.ErrUnavailable
	}
	instructions = strings.TrimSpace(instructions)
	if !utf8.ValidString(instructions) || utf8.RuneCountInString(instructions) > 2000 {
		return "", fmt.Errorf("%w: preparation instructions must not exceed 2000 characters", tmprl.ErrInvalidArgument)
	}
	instructions = cmp.Or(instructions, preparation.DefaultInstructions)
	if err := s.db.SaveDatasetInstructions(ctx, id, instructions); err != nil {
		return "", catalogError(err)
	}
	return instructions, nil
}

// Create allocates a new dataset even if another dataset has the same name.
func (s *Service) Create(ctx context.Context, name string) (store.Dataset, error) {
	return s.CreateWithRequestID(ctx, name, "")
}

// CreateWithRequestID lets a caller repeat a create whose response was lost.
func (s *Service) CreateWithRequestID(ctx context.Context, name, requestID string) (store.Dataset, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return store.Dataset{}, fmt.Errorf("%w: dataset name must contain 1–200 bytes", tmprl.ErrInvalidArgument)
	}
	key := rand.Text()
	if requestID != "" {
		parsed, err := uuid.Parse(requestID)
		if err != nil || parsed == uuid.Nil() {
			return store.Dataset{}, fmt.Errorf("%w: invalid dataset request ID", tmprl.ErrInvalidArgument)
		}
		key = parsed.String()
	}
	id, operation := "dataset-"+key, "create-initial/"+key
	if s.db == nil {
		return s.files.CreateOperation(ctx, id, name, operation, inputDigest(name))
	}
	return s.publish(ctx, moxiedb.Publication{ID: operation, DatasetID: id, Kind: "create", InputDigest: inputDigest(name)}, func(ctx context.Context) (store.Dataset, error) {
		return s.files.CreateOperation(ctx, id, name, operation, inputDigest(name))
	})
}

func (s *Service) Remove(ctx context.Context, id string, version int, documentID string) (store.Dataset, error) {
	if s.db == nil {
		return s.files.Remove(ctx, id, version, documentID)
	}
	operation := "remove/" + rand.Text()
	digest := inputDigest([]any{id, version, documentID})
	return s.publish(ctx, moxiedb.Publication{ID: operation, DatasetID: id, Kind: "remove", BaseVersion: version, InputDigest: digest}, func(ctx context.Context) (store.Dataset, error) {
		next, err := s.db.NextVersion(ctx, id)
		if err != nil {
			return store.Dataset{}, err
		}
		return s.files.RemoveOperation(ctx, id, version, documentID, operation, digest, next)
	})
}

// Add uses the same stable preparation identity as the job's publication adapter.
func (s *Service) Add(ctx context.Context, id string, version int, addition store.Addition) (store.Dataset, error) {
	if s.db == nil {
		return s.files.Add(ctx, id, version, addition)
	}
	operation := "add/" + addition.PublicationID
	var saved store.Dataset
	err := s.files.WithLock(ctx, func(ctx context.Context) error {
		if err := s.reconcile(ctx, operation); err != nil {
			return err
		}
		pending, err := s.db.PendingPublications(ctx)
		if err != nil {
			return err
		}
		for _, p := range pending {
			if p.DatasetID == id && p.ID != operation {
				return fmt.Errorf("%w: another dataset publication requires reconciliation", store.ErrDatasetConflict)
			}
		}
		latest, err := s.files.Get(ctx, id, 0)
		if err != nil && !errors.Is(err, store.ErrDatasetNotFound) {
			return err
		}
		publication, next, err := s.db.PlanAddition(ctx, id, version, operation, inputDigest(addition), latest.InitialVersion)
		if err != nil {
			return err
		}
		saved, err = s.publish(ctx, publication, func(ctx context.Context) (store.Dataset, error) {
			if publication.State == "committed" {
				return s.Get(ctx, id, publication.TargetVersion)
			}
			return s.files.AddAt(ctx, id, version, addition, next)
		})
		return err
	})
	return saved, catalogError(err)
}

func (s *Service) publish(ctx context.Context, publication moxiedb.Publication, write func(context.Context) (store.Dataset, error)) (store.Dataset, error) {
	var saved store.Dataset
	err := s.files.WithLock(ctx, func(ctx context.Context) error {
		if err := s.reconcile(ctx, publication.ID); err != nil {
			return err
		}
		if err := s.db.BeginPublication(ctx, publication); err != nil {
			return err
		}
		var err error
		saved, err = write(ctx)
		if err != nil {
			if errors.Is(err, tmprl.ErrInvalidArgument) || errors.Is(err, store.ErrDatasetConflict) || errors.Is(err, store.ErrDatasetNotFound) {
				return errors.Join(err, s.db.MarkPublication(ctx, publication.ID, "conflict", "invalid_or_stale_input"))
			}
			return err
		}
		info, err := s.files.Inspect(ctx, saved.ID, saved.Version)
		if err != nil {
			return err
		}
		if err := s.commitInfo(ctx, info, publication.ID); err != nil {
			return err
		}
		if err := s.files.BuildIndex(ctx); err != nil {
			return fmt.Errorf("dataset %s version %d is saved; index refresh failed: %w", saved.ID, saved.Version, err)
		}
		return nil
	})
	return saved, catalogError(err)
}

func (s *Service) Get(ctx context.Context, id string, version int) (store.Dataset, error) {
	if s.db == nil {
		return s.files.Get(ctx, id, version)
	}
	var result store.Dataset
	err := s.files.WithLock(ctx, func(ctx context.Context) error {
		v, err := s.db.GetVersion(ctx, id, version)
		if err != nil {
			return err
		}
		info, err := s.files.Lookup(ctx, id, v.Version)
		if err != nil {
			return err
		}
		if err := s.verifyVersion(ctx, v, info); err != nil {
			return err
		}
		versions, err := s.db.ListVersions(ctx, id)
		if err != nil {
			return err
		}
		info.Dataset.Versions = make([]int, 0, len(versions))
		for _, version := range versions {
			info.Dataset.Versions = append(info.Dataset.Versions, version.Version)
		}
		slices.Sort(info.Dataset.Versions)
		result = info.Dataset
		return nil
	})
	return result, catalogError(err)
}

func (s *Service) List(ctx context.Context) ([]store.Dataset, error) {
	if s.db == nil {
		return s.files.List(ctx)
	}
	rows, err := s.db.ListDatasets(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]store.Dataset, 0, len(rows))
	for _, row := range rows {
		dataset, err := s.Get(ctx, row.ID, row.CurrentVersion)
		if err != nil {
			return nil, err
		}
		result = append(result, dataset)
	}
	return result, nil
}

func (s *Service) Records(ctx context.Context, id string, version int) ([]optimization.Record, error) {
	dataset, err := s.Get(ctx, id, version)
	if err != nil {
		return nil, err
	}
	return s.files.Records(ctx, id, dataset.Version)
}

func inputDigest(value any) string {
	data, _ := json.Marshal(value)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func catalogError(err error) error {
	switch {
	case errors.Is(err, moxiedb.ErrNotFound):
		return fmt.Errorf("%w: %w", store.ErrDatasetNotFound, err)
	case errors.Is(err, moxiedb.ErrConflict):
		return fmt.Errorf("%w: %w", store.ErrDatasetConflict, err)
	default:
		return err
	}
}
