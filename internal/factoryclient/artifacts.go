package factoryclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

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
func (c *Client) Put(ctx context.Context, job, media string, source io.Reader) (artifact.Ref, error) {
	ctx, cancel := context.WithTimeout(ctx, UploadTimeout)
	defer cancel()
	hash := sha256.New()
	count := &countReader{source: io.TeeReader(source, hash)}
	response, err := c.client.UploadArtifactWithBody(ctx, job, &wire.UploadArtifactParams{ContentType: media}, media, count)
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
	expected, err := artifact.NewReference(media, hex.EncodeToString(hash.Sum(nil)))
	if err != nil {
		return artifact.Ref{}, err
	}
	if !count.eof || ref != expected {
		return artifact.Ref{}, fmt.Errorf("%w: upload receipt mismatch or incomplete request", artifact.ErrIntegrity)
	}
	return ref, nil
}

type countReader struct {
	source io.Reader
	eof    bool
}

func (r *countReader) Read(p []byte) (int, error) {
	n, err := r.source.Read(p)
	if err == io.EOF {
		r.eof = true
	}
	return n, err
}
