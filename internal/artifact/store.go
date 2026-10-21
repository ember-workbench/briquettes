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

	"github.com/ember-workbench/briquettes/internal/execution"
)

// Store keeps job-scoped content-addressed objects and invocation receipts under
// a supplied root. Deployment decides its durability and which consumers can read it.
type Store struct{ root string }

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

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

func (s *Store) jobDir(jobID string) (string, error) {
	if !execution.ValidID(jobID) {
		return "", fmt.Errorf("invalid artifact job ID")
	}
	return filepath.Join(s.root, jobID), nil
}

// Put streams and hashes output before publishing its data and manifest. Object
// identity includes media type; objects are addressed within the owning job.
func (s *Store) Put(ctx context.Context, jobID, mediaType string, source io.Reader) (Ref, error) {
	var ref Ref
	dir, err := s.jobDir(jobID)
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
	defer os.Remove(f.Name())
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, hash), contextReader{ctx, source}); err != nil {
		return ref, err
	}
	ref.Digest = hex.EncodeToString(hash.Sum(nil))
	ref.MediaType = mediaType
	identity := sha256.Sum256([]byte(mediaType + "\x00" + ref.Digest))
	ref.ID = hex.EncodeToString(identity[:])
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
func (s *Store) Open(ctx context.Context, jobID string, ref Ref) (io.ReadCloser, error) {
	dir, err := s.jobDir(jobID)
	if err != nil {
		return nil, err
	}
	if !digestPattern.MatchString(ref.ID) || !digestPattern.MatchString(ref.Digest) {
		return nil, fmt.Errorf("invalid artifact reference")
	}
	path := filepath.Join(dir, "objects", ref.ID)
	metadata, err := os.ReadFile(path + ".json")
	if err != nil {
		return nil, err
	}
	var recorded Ref
	if err := json.Unmarshal(metadata, &recorded); err != nil || recorded != ref {
		return nil, fmt.Errorf("artifact manifest mismatch")
	}
	f, err := os.Open(path + ".data")
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, contextReader{ctx, f}); err != nil {
		f.Close()
		return nil, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != ref.Digest {
		f.Close()
		return nil, fmt.Errorf("artifact digest mismatch")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return &contextReadCloser{contextReader: contextReader{ctx, f}, Closer: f}, nil
}

// Reference resolves an API-visible opaque ID through its trusted manifest.
func (s *Store) Reference(jobID, id string) (Ref, error) {
	var ref Ref
	dir, err := s.jobDir(jobID)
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
	defer os.Remove(f.Name())
	defer f.Close()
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
	defer parent.Close()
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

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
