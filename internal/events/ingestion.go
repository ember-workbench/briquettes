package events

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/ember-workbench/briquettes/internal/artifact"
)

// RecordWriter atomically accepts immutable source records or reports a conflict.
type RecordWriter interface {
	Ingest(ctx context.Context, records []Record) error
}

// Ingestor validates source batches and verifies referenced artifact bodies before persistence.
type Ingestor struct {
	repository RecordWriter
	bodies     BodyStore
}

// NewIngestor binds a record writer and the API-owned artifact body store.
func NewIngestor(repository RecordWriter, bodies BodyStore) *Ingestor {
	return &Ingestor{repository: repository, bodies: bodies}
}

// TransportSize measures the envelope and decoded inline bytes. Artifact content
// is already in API-owned storage, so only its reference crosses this HTTP boundary.
func (r Record) TransportSize() (int64, error) {
	encoded, err := json.Marshal(r)
	if err != nil {
		return 0, err
	}
	size := int64(len(encoded))
	if r.Body.Inline != nil {
		size += int64(len(*r.Body.Inline) - base64.StdEncoding.EncodedLen(len(*r.Body.Inline)))
	}
	return size, nil
}

// Ingest validates batch limits and referenced bytes before storing immutable originals.
func (s *Ingestor) Ingest(ctx context.Context, records []Record) ([]string, error) {
	if len(records) == 0 {
		return nil, fmt.Errorf("%w: empty batch", ErrInvalid)
	}
	if len(records) > BatchRecordLimit {
		return nil, ErrTooLarge
	}
	var size int64
	ids := make([]string, 0, len(records))
	for _, record := range records {
		if err := record.Validate(); err != nil {
			return nil, err
		}
		cost, err := record.TransportSize()
		if err != nil {
			return nil, fmt.Errorf("%w: envelope encoding: %v", ErrInvalid, err)
		}
		size += cost
		if size > BatchBodyLimit {
			return nil, ErrTooLarge
		}
		if record.Body.Artifact != nil {
			if err := s.verifyArtifact(ctx, record); err != nil {
				return nil, err
			}
		}
		ids = append(ids, record.ID)
	}
	if err := s.repository.Ingest(ctx, records); err != nil {
		return nil, fmt.Errorf("commit history batch: %w", err)
	}
	return ids, nil
}

func (s *Ingestor) verifyArtifact(ctx context.Context, record Record) (resultErr error) {
	if s.bodies == nil {
		return fmt.Errorf("history artifact storage unavailable")
	}
	reader, err := s.bodies.Open(ctx, record.ExecutionID, *record.Body.Artifact)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, artifact.ErrIntegrity) {
			return fmt.Errorf("%w: referenced artifact unavailable: %w", ErrInvalid, err)
		}
		return fmt.Errorf("verify referenced artifact: %w", err)
	}
	defer func() { resultErr = errors.Join(resultErr, reader.Close()) }()
	size, err := io.Copy(io.Discard, io.LimitReader(reader, record.Body.Size))
	if err != nil {
		return err
	}
	if size != record.Body.Size {
		return fmt.Errorf("%w: artifact size mismatch", ErrInvalid)
	}
	var extra [1]byte
	n, err := reader.Read(extra[:])
	if err != nil && err != io.EOF {
		return err
	}
	if n != 0 {
		return fmt.Errorf("%w: artifact size mismatch", ErrInvalid)
	}
	return nil
}
