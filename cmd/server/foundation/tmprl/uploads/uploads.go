// Package uploads stores immutable job inputs in confined local storage.
package uploads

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
	"strings"
	"time"
)

// ErrNotFound identifies a missing upload.
var ErrNotFound = errors.New("upload not found")

// ErrInvalidArgument identifies invalid arguments or persisted data.
var ErrInvalidArgument = errors.New("invalid upload argument")

// Config specifies the storage root and maximum size of each upload.
type Config struct {
	Root         string
	MaximumBytes int64
	// DatasetRoot and Directory enable grouped storage. Directory returns a
	// single relative directory, or empty to preserve a legacy dataset's layout.
	DatasetRoot string
	Directory   func(context.Context, string) (string, error)
}

// Input identifies the filename of an uploaded source.
type Input struct {
	Name      string `json:"name"`
	DatasetID string `json:"dataset_id,omitzero"`
}

// File identifies an immutable upload whose contents remain in managed storage.
type File struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Format    string    `json:"format"`
	SizeBytes int64     `json:"size_bytes"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
}

// Store owns uploaded files and their confined local storage.
type Store struct {
	cfg Config
}

// New constructs a store with a required root and a limit of at most 100 MiB.
// A zero MaximumBytes selects the default limit of 100 MiB.
func New(cfg Config) (*Store, error) {
	if strings.TrimSpace(cfg.Root) == "" {
		return nil, fmt.Errorf("%w: root is required", ErrInvalidArgument)
	}
	root, err := filepath.Abs(cfg.Root)
	if err != nil {
		return nil, fmt.Errorf("resolving upload root: %w", err)
	}
	cfg.Root = root
	if cfg.MaximumBytes == 0 {
		cfg.MaximumBytes = 100 << 20
	}
	if cfg.MaximumBytes < 1 || cfg.MaximumBytes > 100<<20 {
		return nil, fmt.Errorf("%w: limit must be 1–104857600 bytes", ErrInvalidArgument)
	}
	s := Store{cfg: cfg}
	return &s, nil
}

// MaximumBytes returns the maximum accepted source size.
func (s *Store) MaximumBytes() int64 { return s.cfg.MaximumBytes }

// Put stages and atomically publishes an upload without interpreting its contents.
// The caller owns reader. Cancellation is checked between reads; it cannot
// interrupt a reader blocked inside Read.
func (s *Store) Put(ctx context.Context, input Input, reader io.Reader) (result File, err error) {
	if reader == nil {
		return File{}, fmt.Errorf("%w: source reader is required", ErrInvalidArgument)
	}
	name := strings.TrimSpace(input.Name)
	if !validName(name) {
		return File{}, fmt.Errorf("%w: name must be a filename, not a path", ErrInvalidArgument)
	}
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	if err := os.MkdirAll(s.cfg.Root, 0o700); err != nil {
		return File{}, fmt.Errorf("creating upload root: %w", err)
	}
	root, err := s.writeRoot(ctx, input.DatasetID)
	if err != nil {
		return File{}, fmt.Errorf("opening upload root: %w", err)
	}
	defer root.Close()
	if err := root.MkdirAll("uploads", 0o700); err != nil {
		return File{}, fmt.Errorf("creating uploads directory: %w", err)
	}
	staging := filepath.Join("uploads", ".upload-"+rand.Text())
	if err := root.Mkdir(staging, 0o700); err != nil {
		return File{}, fmt.Errorf("creating upload staging: %w", err)
	}
	defer func() {
		err = errors.Join(err, root.RemoveAll(staging))
	}()
	format := strings.ToLower(filepath.Ext(name))
	source, err := root.OpenFile(filepath.Join(staging, "source"+format), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return File{}, fmt.Errorf("creating upload source: %w", err)
	}
	hash := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(source, hash), io.LimitReader(contextReader{ctx: ctx, reader: reader}, s.cfg.MaximumBytes+1))
	if err := errors.Join(copyErr, source.Close()); err != nil {
		return File{}, fmt.Errorf("writing upload source: %w", err)
	}
	if size == 0 || size > s.cfg.MaximumBytes {
		return File{}, fmt.Errorf("%w: source must contain 1–%d bytes", ErrInvalidArgument, s.cfg.MaximumBytes)
	}
	file := File{ID: "upload-" + rand.Text(), Name: name, Format: format, SizeBytes: size, SHA256: hex.EncodeToString(hash.Sum(nil)), CreatedAt: time.Now().UTC()}
	metadata, err := root.OpenFile(filepath.Join(staging, "metadata.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return File{}, fmt.Errorf("creating upload metadata: %w", err)
	}
	if err := errors.Join(json.NewEncoder(metadata).Encode(file), metadata.Close()); err != nil {
		return File{}, fmt.Errorf("writing upload metadata: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return File{}, err
	}
	if err := root.Rename(staging, filepath.Join("uploads", file.ID)); err != nil {
		return File{}, fmt.Errorf("publishing upload: %w", err)
	}
	return file, nil
}

// Get verifies the stored source integrity before returning its metadata.
func (s *Store) Get(ctx context.Context, id string) (File, error) {
	file, source, err := s.open(ctx, id)
	if err != nil {
		return File{}, err
	}
	if err := source.Close(); err != nil {
		return File{}, fmt.Errorf("closing upload source: %w", err)
	}
	return file, nil
}

// Open verifies stored integrity and returns the same source descriptor rewound
// to its beginning. The caller must close it. External writes after verification
// are not prevented; the storage root must be managed exclusively by the store.
func (s *Store) Open(ctx context.Context, id string) (io.ReadCloser, error) {
	_, source, err := s.open(ctx, id)
	if err != nil {
		return nil, err
	}
	return source, nil
}

// Associate retains an immutable copy when a staged upload gains a destination.
// IDs, metadata, original files and checkpoint inputs are never changed. A store
// without grouped storage configured retains its legacy behavior.
func (s *Store) Associate(ctx context.Context, id, datasetID string) (err error) {
	if datasetID == "" || s.cfg.Directory == nil {
		return nil
	}
	file, source, err := s.open(ctx, id)
	if err != nil {
		return err
	}
	defer source.Close()
	root, err := s.writeRoot(ctx, datasetID)
	if err != nil {
		return err
	}
	defer root.Close()
	path := filepath.Join("uploads", id)
	if _, err := root.Lstat(path); err == nil {
		// Verify this exact copy, not whichever layout discovery chooses.
		stored, existing, err := s.openRoot(ctx, id, root)
		if existing != nil {
			err = errors.Join(err, existing.Close())
		}
		if err != nil || stored != file {
			return errors.Join(fmt.Errorf("%w: associated upload changed", ErrInvalidArgument), err)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := root.MkdirAll("uploads", 0o700); err != nil {
		return err
	}
	staging := filepath.Join("uploads", ".associate-"+rand.Text())
	if err := root.Mkdir(staging, 0o700); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.RemoveAll(staging)) }()
	target, err := root.OpenFile(filepath.Join(staging, "source"+file.Format), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(target, contextReader{ctx: ctx, reader: source})
	if err := errors.Join(copyErr, target.Sync(), target.Close()); err != nil {
		return err
	}
	metadata, err := json.Marshal(file)
	if err != nil {
		return err
	}
	if err := root.WriteFile(filepath.Join(staging, "metadata.json"), metadata, 0o600); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := root.Rename(staging, path); err != nil {
		return err
	}
	return nil
}

// =============================================================================

func (s *Store) open(ctx context.Context, id string) (file File, source *os.File, err error) {
	if !validID(id) {
		return File{}, nil, fmt.Errorf("%w: invalid upload ID", ErrInvalidArgument)
	}
	if err := ctx.Err(); err != nil {
		return File{}, nil, err
	}
	root, err := s.readRoot(id)
	if err != nil {
		return File{}, nil, storageError(err)
	}
	defer root.Close()
	return s.openRoot(ctx, id, root)
}

func (s *Store) openRoot(ctx context.Context, id string, root *os.Root) (file File, source *os.File, err error) {
	metadata, err := root.Open(filepath.Join("uploads", id, "metadata.json"))
	if err != nil {
		return File{}, nil, storageError(err)
	}
	decodeErr := json.NewDecoder(io.LimitReader(metadata, 4096)).Decode(&file)
	closeErr := metadata.Close()
	if decodeErr != nil {
		return File{}, nil, errors.Join(fmt.Errorf("%w: invalid upload metadata: %w", ErrInvalidArgument, decodeErr), closeErr)
	}
	if closeErr != nil {
		return File{}, nil, fmt.Errorf("closing upload metadata: %w", closeErr)
	}
	if file.ID != id || !validName(file.Name) || file.Format != strings.ToLower(filepath.Ext(file.Name)) || strings.ContainsAny(file.Format, "/\\\x00") || file.SizeBytes < 1 || file.SizeBytes > s.cfg.MaximumBytes || file.CreatedAt.IsZero() {
		return File{}, nil, fmt.Errorf("%w: invalid persisted upload metadata", ErrInvalidArgument)
	}
	source, err = root.Open(filepath.Join("uploads", id, "source"+file.Format))
	if err != nil {
		return File{}, nil, storageError(err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, source.Close())
			source = nil
		}
	}()
	info, err := source.Stat()
	if err != nil {
		return File{}, source, fmt.Errorf("checking upload source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return File{}, source, fmt.Errorf("%w: source is not a regular file", ErrInvalidArgument)
	}
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(contextReader{ctx: ctx, reader: source}, s.cfg.MaximumBytes+1))
	if err != nil {
		return File{}, source, fmt.Errorf("verifying upload source: %w", err)
	}
	if size != file.SizeBytes || hex.EncodeToString(hash.Sum(nil)) != file.SHA256 {
		return File{}, source, fmt.Errorf("%w: upload source integrity check failed", ErrInvalidArgument)
	}
	if err := ctx.Err(); err != nil {
		return File{}, source, err
	}
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return File{}, source, fmt.Errorf("rewinding upload source: %w", err)
	}
	return file, source, nil
}

func storageError(err error) error {
	if errors.Is(err, ErrInvalidArgument) {
		return err
	}
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	return fmt.Errorf("opening upload storage: %w", err)
}

func (s *Store) writeRoot(ctx context.Context, datasetID string) (*os.Root, error) {
	if datasetID == "" {
		return os.OpenRoot(s.cfg.Root)
	}
	if s.cfg.Directory == nil || s.cfg.DatasetRoot == "" {
		return nil, fmt.Errorf("%w: dataset uploads are unavailable", ErrInvalidArgument)
	}
	directory, err := s.cfg.Directory(ctx, datasetID)
	if err != nil {
		return nil, err
	}
	if directory == "" {
		return os.OpenRoot(s.cfg.Root)
	}
	if !validName(directory) || !filepath.IsLocal(directory) {
		return nil, fmt.Errorf("%w: invalid dataset directory", ErrInvalidArgument)
	}
	root, err := os.OpenRoot(s.cfg.DatasetRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	stat, err := root.Lstat(directory)
	if err != nil {
		return nil, err
	}
	if !stat.IsDir() || stat.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: invalid dataset directory", ErrInvalidArgument)
	}
	return root.OpenRoot(directory)
}

// readRoot discovers immutable upload IDs without trusting persisted paths or
// changing old upload locations. Associated copies must retain identical metadata;
// a conflicting identity is corruption, not a fallback to a different source.
func (s *Store) readRoot(id string) (_ *os.Root, err error) {
	var found *os.Root
	defer func() {
		if err != nil && found != nil {
			found.Close()
		}
	}()
	legacy, err := os.OpenRoot(s.cfg.Root)
	if err == nil {
		if _, err = legacy.Lstat(filepath.Join("uploads", id)); err == nil {
			found = legacy
		} else {
			legacy.Close()
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.cfg.DatasetRoot == "" {
		if found == nil {
			return nil, os.ErrNotExist
		}
		return found, nil
	}
	root, err := os.OpenRoot(s.cfg.DatasetRoot)
	if errors.Is(err, os.ErrNotExist) && found != nil {
		return found, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		candidate, err := root.OpenRoot(entry.Name())
		if err != nil {
			return nil, err
		}
		stat, err := candidate.Lstat(filepath.Join("uploads", id))
		if errors.Is(err, os.ErrNotExist) {
			candidate.Close()
			continue
		}
		if err != nil || !stat.IsDir() || stat.Mode()&os.ModeSymlink != 0 {
			candidate.Close()
			return nil, errors.Join(fmt.Errorf("%w: conflicting or invalid upload directory", ErrInvalidArgument), err)
		}
		if found != nil {
			read := func(root *os.Root) (File, error) {
				metadata, err := root.Open(filepath.Join("uploads", id, "metadata.json"))
				if err != nil {
					return File{}, err
				}
				defer metadata.Close()
				var file File
				err = json.NewDecoder(io.LimitReader(metadata, 4096)).Decode(&file)
				return file, err
			}
			previous, previousErr := read(found)
			current, currentErr := read(candidate)
			candidate.Close()
			if previousErr != nil || currentErr != nil || previous != current || previous.ID != id {
				return nil, errors.Join(fmt.Errorf("%w: conflicting upload identities", ErrInvalidArgument), previousErr, currentErr)
			}
			continue
		}
		found = candidate
	}
	if found == nil {
		return nil, os.ErrNotExist
	}
	return found, nil
}

func validName(name string) bool {
	return name != "" && len(name) <= 255 && !strings.ContainsAny(name, "/\\\x00") && name != "." && name != ".."
}

func validID(id string) bool {
	if !strings.HasPrefix(id, "upload-") || len(id) != 33 {
		return false
	}
	for _, r := range id[7:] {
		if !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7') {
			return false
		}
	}
	return true
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
