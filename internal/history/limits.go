// Package history owns durable factory evidence independently of transport and scheduler SDKs.
package history

import (
	"errors"
	"time"
)

const (
	EnvelopeMetadataLimit        = 512
	SourceWorker                 = "worker"
	SourceCodex                  = "codex"
	SourceScheduler              = "scheduler"
	FormatVersion                = "1"
	InlineBodyLimit        int64 = 256 << 10
	ParsingBodyLimit       int64 = 16 << 20
	BatchRecordLimit             = 128
	BatchBodyLimit         int64 = 4 << 20
	HTTPBodyLimit          int64 = 8 << 20
	DefaultPageSize              = 100
	MaxPageSize                  = 500
	ProcessingPoll               = 250 * time.Millisecond
	StreamPoll                   = 250 * time.Millisecond
	StreamHeartbeat              = 15 * time.Second
	StreamWriteTimeout           = 10 * time.Second
	ProcessingPending            = "pending"
	ProcessingProcessed          = "processed"
	ProcessingFailed             = "failed"
	ProcessingUnsupported        = "unsupported"
	SchemaVersion                = 2
	FormatNameLimit              = 128
	FormatVersionLimit           = 32
	ProviderReferenceLimit       = 256
	EnvDatabaseURL               = "HISTORY_DATABASE_URL"
	EnvIngestToken               = "HISTORY_INGEST_TOKEN"
	EnvIngestURL                 = "HISTORY_INGEST_URL"
)

var (
	ErrInvalid     = errors.New("invalid history record")
	ErrTooLarge    = errors.New("history size limit exceeded")
	ErrConflict    = errors.New("history record conflict")
	ErrNotFound    = errors.New("history not found")
	ErrUnsupported = errors.New("unsupported source record")
)
