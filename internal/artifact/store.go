// Package artifact stores durable outputs independently of mutable workspaces.
package artifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/ember-workbench/briquettes/internal/workspace"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// Store keeps job-scoped content-addressed objects and invocation receipts under
// a supplied root. Deployment decides its durability and which consumers can read it.
type Store struct{ root, group string }

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// New opens an immutable artifact store rooted at the supplied directory.
func New(root string) (*Store, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absolute, 0700); err != nil {
		return nil, err
	}
	return &Store{root: absolute}, nil
}

// NewExecutionStore keeps worker receipts and objects beside the execution's
// named workspaces, so a transfer preserves existing completion semantics.
func NewExecutionStore(root, group string) (*Store, error) {
	if _, err := workspace.ExecutionDirectory(root, "validation", group); err != nil {
		return nil, err
	}
	store, err := New(root)
	if err != nil {
		return nil, err
	}
	store.group = group
	return store, nil
}

func (s *Store) jobDir(executionID string) (string, error) {
	if !stepcontract.ValidID(executionID) {
		return "", fmt.Errorf("invalid artifact run ID")
	}
	if s.group != "" {
		return workspace.ExecutionDirectory(s.root, executionID, s.group)
	}
	return filepath.Join(s.root, executionID), nil
}

// Put streams and hashes output before publishing its data and manifest. Object
// identity includes media type; objects are addressed within the owning job.
func (s *Store) Put(ctx context.Context, executionID, mediaType string, source io.Reader) (Ref, error) {
	var ref Ref
	dir, err := s.jobDir(executionID)
	if err != nil {
		return ref, err
	}
	dir = filepath.Join(dir, "objects")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ref, err
	}
	f, err := os.CreateTemp(dir, ".object-*")
	if err != nil {
		return ref, err
	}
	defer func(path string) { _ = os.Remove(path) }(f.Name()) // Best-effort temporary-file cleanup.
	defer func(close func() error) { _ = close() }(f.Close)   // Best-effort cleanup.
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, hash), contextReader{ctx, source}); err != nil {
		return ref, err
	}
	ref, err = NewReference(mediaType, hex.EncodeToString(hash.Sum(nil)))
	if err != nil {
		return ref, err
	}
	if err := f.Sync(); err != nil {
		return ref, err
	}
	if err := f.Close(); err != nil {
		return ref, err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, ref.ID+".data")); err != nil {
		return ref, err
	}
	metadata, _ := json.Marshal(ref)
	if err := writeAtomic(filepath.Join(dir, ref.ID+".json"), metadata); err != nil {
		return ref, err
	}
	return ref, nil
}

// Open verifies the trusted manifest and all stored bytes before returning a reader.
// A missing or corrupt object fails explicitly rather than yielding partial output.
func (s *Store) Open(ctx context.Context, executionID string, ref Ref) (io.ReadCloser, error) {
	dir, err := s.jobDir(executionID)
	if err != nil {
		return nil, err
	}
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "objects", ref.ID)
	metadata, err := os.ReadFile(path + ".json")
	if err != nil {
		return nil, err
	}
	var recorded Ref
	if err := json.Unmarshal(metadata, &recorded); err != nil || recorded != ref {
		return nil, fmt.Errorf("%w: manifest mismatch", ErrIntegrity)
	}
	f, err := os.Open(path + ".data")
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, contextReader{ctx, f}); err != nil {
		_ = f.Close() // Best-effort cleanup after an earlier failure.
		return nil, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != ref.Digest {
		_ = f.Close() // Best-effort cleanup after an earlier failure.
		return nil, fmt.Errorf("%w: digest mismatch", ErrIntegrity)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close() // Best-effort cleanup after an earlier failure.
		return nil, err
	}
	return &contextReadCloser{contextReader: contextReader{ctx, f}, Closer: f}, nil
}

// Reference resolves an API-visible opaque ID through its trusted manifest.
func (s *Store) Reference(executionID, id string) (Ref, error) {
	var ref Ref
	dir, err := s.jobDir(executionID)
	if err != nil {
		return ref, err
	}
	if !digestPattern.MatchString(id) {
		return ref, fmt.Errorf("invalid artifact ID")
	}
	data, err := os.ReadFile(filepath.Join(dir, "objects", id+".json"))
	if err != nil {
		return ref, err
	}
	err = json.Unmarshal(data, &ref)
	return ref, err
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".pending-*")
	if err != nil {
		return err
	}
	defer func(path string) { _ = os.Remove(path) }(f.Name()) // Best-effort temporary-file cleanup.
	defer func(close func() error) { _ = close() }(f.Close)   // Best-effort cleanup.
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(parent.Close) // Best-effort cleanup.
	return parent.Sync()
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

type contextReadCloser struct {
	contextReader
	io.Closer
}

// Read checks cancellation before reading from the underlying artifact stream.
func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
