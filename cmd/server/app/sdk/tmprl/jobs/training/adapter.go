package training

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/sdk/tools/modelconfig"
	"github.com/gofrs/flock"
	"go.yaml.in/yaml/v3"
)

// UseAdapter saves the run's adapter in durable storage and updates the existing
// model's configuration. The serving pool remains unchanged until restart.
func (j *Job) UseAdapter(ctx context.Context, e tmprl.Execution) error {
	modelID, file, err := j.configurationAdapter(ctx, e)
	if err != nil {
		return err
	}
	defer file.Close()
	return configureAdapter(ctx, j.cfg.ModelConfigFile, modelID, file.Name(), filepath.Join(j.cfg.StorageRoot, "adapters"))
}

// AdapterConfigured reads the file used at startup, not the running pool. A true
// result means this run's adapter alone is configured at scale 1, not loaded.
func (j *Job) AdapterConfigured(ctx context.Context, e tmprl.Execution) (bool, error) {
	modelID, file, err := j.configurationAdapter(ctx, e)
	if err != nil {
		return false, err
	}
	defer file.Close()
	doc, err := modelconfig.Load(j.cfg.ModelConfigFile)
	if err != nil {
		return false, err
	}
	adapters := doc.Models[modelID].Adapters
	if len(adapters) != 1 || adapters[0].PtrScale != nil && *adapters[0].PtrScale != 1 {
		return false, nil
	}
	directory, err := filepath.EvalSymlinks(filepath.Join(j.cfg.StorageRoot, "adapters"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	directory, err = filepath.Abs(directory)
	if err != nil {
		return false, err
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, adapterContextReader{ctx, file}); err != nil {
		return false, err
	}
	expected := filepath.Join(directory, fmt.Sprintf("%x.gguf", digest.Sum(nil)))
	configured, err := filepath.Abs(adapters[0].Path)
	if err != nil {
		return false, err
	}
	if configured != expected {
		return false, nil
	}
	info, err := os.Lstat(expected)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular() && info.Size() > 0, ctx.Err()
}

func (j *Job) configurationAdapter(ctx context.Context, e tmprl.Execution) (string, *os.File, error) {
	state, err := j.artifactState(ctx, e)
	if err != nil {
		return "", nil, err
	}
	if !state.AdapterAvailable || state.Request.PreparationOnly {
		return "", nil, fmt.Errorf("%w: a saved training adapter is required", tmprl.ErrInvalidArgument)
	}
	if _, ok := j.cfg.Models[state.Request.Model]; !ok {
		return "", nil, fmt.Errorf("%w: the training model is no longer approved", tmprl.ErrInvalidArgument)
	}
	if j.cfg.ModelConfigFile == "" {
		return "", nil, fmt.Errorf("%w: a model configuration file is required", tmprl.ErrInvalidArgument)
	}
	file, err := j.openArtifact(ctx, e, true)
	return state.Request.Model, file, err
}

// configureAdapter prepares the next server start; it does not change a running
// pool. sourcePath must be a verified job artifact, never a browser-supplied path.
// Writers must share the sidecar locks. Uncoordinated external edits are checked
// immediately before replacement, but cannot be made transactional with rename.
func configureAdapter(ctx context.Context, configPath, modelID, sourcePath, adapterDirectory string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if configPath == "" || modelID == "" || sourcePath == "" || adapterDirectory == "" {
		return errors.New("adapter setup requires config, model ID, source and storage paths")
	}
	// Resolve the parent so relative paths and symlinked directories use one lock.
	parent, err := filepath.EvalSymlinks(filepath.Dir(configPath))
	if err != nil {
		return fmt.Errorf("resolve config directory: %w", err)
	}
	configPath, err = filepath.Abs(filepath.Join(parent, filepath.Base(configPath)))
	if err != nil {
		return err
	}
	lock := flock.New(configPath + ".lock")
	defer lock.Close()
	if ok, err := lock.TryLockContext(ctx, 20*time.Millisecond); err != nil || !ok {
		return fmt.Errorf("lock model config: %w", adapterConfigLockError(ctx, err))
	}
	info, err := os.Lstat(configPath)
	if err != nil {
		return fmt.Errorf("stat model config: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("model config must be a regular file, not a symlink")
	}
	original, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("read model config: %w", err)
	}
	var doc yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(original))
	if err := decoder.Decode(&doc); err != nil {
		return fmt.Errorf("decode model config: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("model config must contain exactly one YAML document")
	}
	if err := validateAdapterConfigNode(&doc); err != nil {
		return err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return errors.New("model config must be a mapping")
	}
	root := doc.Content[0]
	version := adapterConfigValue(root, "version")
	if version == nil || version.Tag != "!!int" || (version.Value != "1" && version.Value != "2") {
		return errors.New("adapter setup supports model config versions 1 and 2 only")
	}
	models, err := adapterConfigMapping(root, "models")
	if err != nil {
		return err
	}
	entry, err := adapterConfigMapping(models, modelID)
	if err != nil {
		return err
	}
	// Validate before creating storage or copying a potentially large artifact.
	if err := os.MkdirAll(adapterDirectory, 0o700); err != nil {
		return fmt.Errorf("create adapter storage: %w", err)
	}
	adapterDirectory, err = filepath.EvalSymlinks(adapterDirectory)
	if err != nil {
		return err
	}
	adapterDirectory, err = filepath.Abs(adapterDirectory)
	if err != nil {
		return err
	}
	// Also serialize publication/rollback for different configs sharing storage.
	storageLock := flock.New(filepath.Join(adapterDirectory, ".adapter.lock"))
	defer storageLock.Close()
	if ok, err := storageLock.TryLockContext(ctx, 20*time.Millisecond); err != nil || !ok {
		return fmt.Errorf("lock adapter storage: %w", adapterConfigLockError(ctx, err))
	}
	path, created, err := copyConfiguredAdapter(ctx, sourcePath, adapterDirectory)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if created && !committed {
			_ = os.Remove(path)
		}
	}()
	adapters := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{
		{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "path"},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: path, Style: yaml.DoubleQuotedStyle},
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "scale"},
			{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"},
		}},
	}}
	previous := adapterConfigValue(entry, "adapters")
	if previous != nil {
		// Keep even comments on the replaced list's old elements.
		adapters.HeadComment = adapterConfigComments(previous)
		*previous = *adapters
	}
	if previous == nil {
		entry.Content = append(entry.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "adapters"}, adapters)
	}
	var encoded bytes.Buffer
	encoder := yaml.NewEncoder(&encoded)
	encoder.SetIndent(2)
	if err := encoder.Encode(&doc); err != nil {
		return fmt.Errorf("encode model config: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(configPath), ".adapter-config-*")
	if err != nil {
		return fmt.Errorf("create config replacement: %w", err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := tmp.Write(encoded.Bytes()); err != nil {
		return err
	}
	if err := tmp.Chmod(info.Mode()); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	currentInfo, err := os.Lstat(configPath)
	if err != nil {
		return err
	}
	current, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	if !os.SameFile(info, currentInfo) || !bytes.Equal(original, current) || info.Mode() != currentInfo.Mode() {
		return errors.New("model config changed during adapter setup; retry")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Avoid replacing an already-configured file, including its modification time.
	if bytes.Equal(original, encoded.Bytes()) {
		committed = true
		return nil
	}
	if err := os.Rename(tmp.Name(), configPath); err != nil {
		return fmt.Errorf("replace model config: %w", err)
	}
	committed = true
	if err := syncAdapterDirectory(filepath.Dir(configPath)); err != nil {
		return fmt.Errorf("adapter configured, but syncing config directory failed: %w", err)
	}
	return nil
}

func adapterConfigLockError(ctx context.Context, err error) error {
	if err != nil {
		return err
	}
	return ctx.Err()
}

// Reject indirect or ambiguous YAML before mutation: modifying an anchored map
// or an inherited field must never silently change another model's settings.
func validateAdapterConfigNode(node *yaml.Node) error {
	if node.Kind == yaml.AliasNode || node.Tag == "!!merge" {
		return errors.New("adapter setup does not support YAML aliases or merges")
	}
	if node.Kind == yaml.MappingNode {
		keys := make(map[string]bool)
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || keys[key.Value] {
				return errors.New("model config contains a non-string or duplicate mapping key")
			}
			keys[key.Value] = true
		}
	}
	for _, child := range node.Content {
		if err := validateAdapterConfigNode(child); err != nil {
			return err
		}
	}
	return nil
}

func adapterConfigValue(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func adapterConfigMapping(parent *yaml.Node, key string) (*yaml.Node, error) {
	node := adapterConfigValue(parent, key)
	if node == nil {
		node = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		parent.Content = append(parent.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, node)
	}
	if node.Tag == "!!null" {
		node.Kind, node.Tag, node.Value = yaml.MappingNode, "!!map", ""
	}
	if node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("model config %q must be a mapping", key)
	}
	return node, nil
}

func adapterConfigComments(node *yaml.Node) string {
	var comments strings.Builder
	for _, comment := range []string{node.HeadComment, node.LineComment, node.FootComment} {
		if comment != "" {
			comments.WriteString(comment + "\n")
		}
	}
	for _, child := range node.Content {
		comments.WriteString(adapterConfigComments(child))
	}
	return comments.String()
}

func copyConfiguredAdapter(ctx context.Context, source, directory string) (string, bool, error) {
	info, err := os.Lstat(source)
	if err != nil {
		return "", false, fmt.Errorf("stat adapter artifact: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", false, errors.New("adapter artifact must be a nonempty regular file")
	}
	in, err := os.Open(source)
	if err != nil {
		return "", false, fmt.Errorf("open adapter artifact: %w", err)
	}
	defer in.Close()
	tmp, err := os.CreateTemp(directory, ".adapter-*")
	if err != nil {
		return "", false, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	digest := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, digest), adapterContextReader{ctx, in}); err != nil {
		return "", false, fmt.Errorf("copy adapter artifact: %w", err)
	}
	if err := tmp.Chmod(0o444); err != nil {
		return "", false, err
	}
	if err := tmp.Sync(); err != nil {
		return "", false, err
	}
	if err := tmp.Close(); err != nil {
		return "", false, err
	}
	path := filepath.Join(directory, fmt.Sprintf("%x.gguf", digest.Sum(nil)))
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return "", false, fmt.Errorf("publish adapter: %w", err)
		}
		existingInfo, err := os.Lstat(path)
		if err != nil {
			return "", false, err
		}
		if !existingInfo.Mode().IsRegular() || existingInfo.Mode().Perm()&0o222 != 0 {
			return "", false, errors.New("existing durable adapter is not an immutable regular file")
		}
		existing, err := os.Open(path)
		if err != nil {
			return "", false, err
		}
		defer existing.Close()
		actual := sha256.New()
		if _, err := io.Copy(actual, adapterContextReader{ctx, existing}); err != nil {
			return "", false, err
		}
		if !bytes.Equal(actual.Sum(nil), digest.Sum(nil)) {
			return "", false, errors.New("existing durable adapter does not match its content digest")
		}
		return path, false, nil
	}
	if err := syncAdapterDirectory(directory); err != nil {
		_ = os.Remove(path)
		return "", false, err
	}
	return path, true, nil
}

type adapterContextReader struct {
	ctx context.Context
	in  io.Reader
}

func (r adapterContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.in.Read(p)
}

func syncAdapterDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
