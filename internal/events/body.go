package events

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/ember-workbench/briquettes/internal/artifact"
)

// BodyStore resolves already-durable job-scoped content without exposing paths.
type BodyStore interface {
	Open(context.Context, string, artifact.Ref) (io.ReadCloser, error)
}

// ReadBody resolves an original for semantic interpretation within the parser's
// memory bound. Oversized originals remain downloadable without interpretation.
func ReadBody(ctx context.Context, store BodyStore, record Record) (data []byte, resultErr error) {
	if record.Body.Size > ParsingBodyLimit {
		return nil, fmt.Errorf("%w: original exceeds semantic parsing limit", ErrUnsupported)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if record.Body.Inline != nil {
		return *record.Body.Inline, nil
	}
	if store == nil || record.Body.Artifact == nil {
		return nil, fmt.Errorf("%w: artifact storage unavailable", ErrInvalid)
	}
	reader, err := store.Open(ctx, record.ExecutionID, *record.Body.Artifact)
	if err != nil {
		return nil, fmt.Errorf("open original source body: %w", err)
	}
	defer func() { resultErr = errors.Join(resultErr, reader.Close()) }()
	data, err = io.ReadAll(io.LimitReader(reader, ParsingBodyLimit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != record.Body.Size {
		return nil, fmt.Errorf("%w: stored body size mismatch", ErrInvalid)
	}
	return data, nil
}
