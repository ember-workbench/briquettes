// Package events owns source records, normalization and queries independently of transport and Temporal SDKs.
package events

import (
	"errors"
	"time"
)

const (
	// EnvelopeMetadataLimit bounds individual capture correlation metadata strings.
	EnvelopeMetadataLimit = 512
	// SourceWorker identifies originals captured from worker.
	SourceWorker = "worker"
	// SourceCodex identifies originals captured from codex.
	SourceCodex = "codex"
	// SourceClaude identifies originals captured from claude.
	SourceClaude = "claude"
	// SourceTemporal identifies originals captured from temporal.
	SourceTemporal = "temporal"
	// FormatVersion identifies the worker capture payload format independently of its envelope.
	FormatVersion = "1"
	// InlineBodyLimit bounds original bytes stored directly in a source-record envelope.
	InlineBodyLimit int64 = 4 << 20
	// ParsingBodyLimit bounds original bytes loaded for semantic interpretation.
	ParsingBodyLimit int64 = 16 << 20
	// BatchRecordLimit bounds the number of originals in one ingestion request.
	BatchRecordLimit = 128
	// BatchBodyLimit bounds decoded original bytes in one ingestion batch.
	BatchBodyLimit int64 = 8 << 20
	// HTTPBodyLimit bounds the encoded HTTP ingestion request body.
	HTTPBodyLimit int64 = 16 << 20
	// DefaultPageSize sets the result limit when a read request omits it.
	DefaultPageSize = 100
	// MaxPageSize bounds the number of results returned by one read request.
	MaxPageSize = 500
	// ProcessingPoll sets the interval between pending-original processing checks.
	ProcessingPoll = 250 * time.Millisecond
	// StreamPoll sets the interval between live event-feed reads.
	StreamPoll = 250 * time.Millisecond
	// StreamHeartbeat sets the interval between SSE heartbeat comments.
	StreamHeartbeat = 15 * time.Second
	// StreamWriteTimeout bounds a blocked write to an SSE subscriber.
	StreamWriteTimeout = 10 * time.Second
	// ProcessingPending marks source interpretation as pending.
	ProcessingPending = "pending"
	// ProcessingProcessed marks source interpretation as processed.
	ProcessingProcessed = "processed"
	// ProcessingFailed marks source interpretation as failed.
	ProcessingFailed = "failed"
	// ProcessingUnsupported marks source interpretation as unsupported.
	ProcessingUnsupported = "unsupported"
	// FormatNameLimit bounds the source format identifier length.
	FormatNameLimit = 128
	// FormatVersionLimit bounds the source format version identifier length.
	FormatVersionLimit = 32
	// ProviderReferenceLimit bounds each raw Temporal diagnostic identity string.
	ProviderReferenceLimit = 256
)

var (
	// ErrInvalid identifies a malformed source record or query.
	ErrInvalid = errors.New("invalid history record")
	// ErrTooLarge identifies an exceeded source-record or ingestion size bound.
	ErrTooLarge = errors.New("history size limit exceeded")
	// ErrConflict identifies a conflicting immutable record or collection checkpoint.
	ErrConflict = errors.New("history record conflict")
	// ErrNotFound identifies an absent execution or original source record.
	ErrNotFound = errors.New("history not found")
	// ErrUnsupported identifies a retained source format that cannot be interpreted.
	ErrUnsupported = errors.New("unsupported source record")
)
