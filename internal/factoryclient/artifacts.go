package factoryclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"sync"

	"github.com/ember-workbench/briquettes/internal/artifact"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func readReceipt(response *http.Response) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(response.Body, receiptBodyLimit+1))
	err = errors.Join(err, response.Body.Close())
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, &ResponseError{response.StatusCode}
	}
	if len(data) > receiptBodyLimit {
		return nil, fmt.Errorf("publication receipt exceeds size limit")
	}
	return data, nil
}

// Put streams immutable bytes to the API and validates the returned artifact reference.
func (c *Client) Put(ctx context.Context, job, media string, source io.Reader) (artifact.Ref, error) {
	ctx, cancel := context.WithTimeout(ctx, UploadTimeout)
	defer cancel()
	content := &streamedUpload{source: source, hash: sha256.New()}
	response, err := c.client.UploadArtifactWithBody(ctx, job, &wire.UploadArtifactParams{ContentType: media}, media, content)
	if err != nil {
		return artifact.Ref{}, fmt.Errorf("upload artifact: %w", err)
	}
	data, err := readReceipt(response)
	if err != nil {
		return artifact.Ref{}, err
	}
	var ref artifact.Ref
	if err := json.Unmarshal(data, &ref); err != nil {
		return artifact.Ref{}, fmt.Errorf("decode artifact receipt: %w", err)
	}
	digest, complete := content.snapshot()
	expected, err := artifact.NewReference(media, digest)
	if err != nil {
		return artifact.Ref{}, err
	}
	if !complete || ref != expected {
		return artifact.Ref{}, fmt.Errorf("%w: upload receipt mismatch or incomplete request", artifact.ErrIntegrity)
	}
	return ref, nil
}

// HTTP peers may respond before the transport finishes sending the request.
// Snapshot only the hash/EOF state under the mutex; never hold it across source
// reads, which may block and remain owned by the caller.
type streamedUpload struct {
	source io.Reader
	mu     sync.Mutex
	hash   hash.Hash
	eof    bool
}

// Read streams upload bytes while tracking their digest and whether the source reached EOF.
func (r *streamedUpload) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	r.mu.Lock()
	defer r.mu.Unlock()
	if n > 0 {
		_, _ = r.hash.Write(p[:n])
	}
	if err == io.EOF {
		r.eof = true
	}
	return n, err
}
func (r *streamedUpload) snapshot() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return hex.EncodeToString(r.hash.Sum(nil)), r.eof
}
