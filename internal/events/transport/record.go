// Package transport maps event source records to generated HTTP wire types.
package transport

import (
	"encoding/json"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/events"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func valueOf[T any](value *T) T {
	if value != nil {
		return *value
	}
	var zero T
	return zero
}
func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
func optionalInt(value int) *int64 {
	if value == 0 {
		return nil
	}
	n := int64(value)
	return &n
}

// FromRecord maps generated wire fields into a domain record and decodes raw Temporal diagnostics.
func FromRecord(input wire.SourceRecord) (events.Record, error) {
	result := events.Record{
		EnvelopeVersion:     int(input.EnvelopeVersion),
		ID:                  input.ID,
		Source:              string(input.Source),
		Format:              input.Format,
		FormatVersion:       input.FormatVersion,
		CapturedAt:          input.CapturedAt,
		Sequence:            input.Sequence,
		Stream:              string(valueOf(input.Stream)),
		ExecutionID:         input.ExecutionID,
		TemporalExecutionID: valueOf(input.TemporalExecutionID),
		AttemptID:           valueOf(input.AttemptID),
		SessionID:           valueOf(input.SessionID),
		StepID:              valueOf(input.StepID),
		Visit:               int(valueOf(input.Visit)),
		WorkerID:            valueOf(input.WorkerID),
		WorkerRevision:      valueOf(input.WorkerRevision),
		TraceID:             valueOf(input.TraceID),
		SpanID:              valueOf(input.SpanID),
		Body:                events.Body{Inline: input.Body.Inline, Size: input.Body.Size},
	}
	if input.Body.Artifact != nil {
		a := input.Body.Artifact
		result.Body.Artifact = &artifact.Ref{ID: a.ID, Digest: a.Digest, MediaType: a.MediaType}
	}

	if input.Temporal != nil {
		var provider events.TemporalReference
		if err := json.Unmarshal(*input.Temporal, &provider); err != nil {
			return result, fmt.Errorf("%w: invalid source diagnostics: %v", events.ErrInvalid, err)
		}
		result.Temporal = &provider
	}
	return result, nil
}

// ToTemporal encodes raw Temporal diagnostic metadata for the wire contract.
func ToTemporal(input *events.TemporalReference) *wire.TemporalReference {
	if input == nil {
		return nil
	}
	data, _ := json.Marshal(input) // This struct contains only strings and integers.
	value := wire.TemporalReference(data)
	return &value
}

// ToRecord maps a domain source record into the generated HTTP wire representation.
func ToRecord(input events.Record) wire.SourceRecord {
	result := wire.SourceRecord{
		EnvelopeVersion:     wire.SourceRecordEnvelopeVersion(input.EnvelopeVersion),
		ID:                  input.ID,
		Source:              wire.SourceRecordSource(input.Source),
		Format:              input.Format,
		FormatVersion:       input.FormatVersion,
		CapturedAt:          input.CapturedAt,
		Sequence:            input.Sequence,
		ExecutionID:         input.ExecutionID,
		TemporalExecutionID: optionalString(input.TemporalExecutionID),
		AttemptID:           optionalString(input.AttemptID),
		SessionID:           optionalString(input.SessionID),
		StepID:              optionalString(input.StepID),
		Visit:               optionalInt(input.Visit),
		WorkerID:            optionalString(input.WorkerID),
		WorkerRevision:      optionalString(input.WorkerRevision),
		TraceID:             optionalString(input.TraceID),
		SpanID:              optionalString(input.SpanID),
		Temporal:            ToTemporal(input.Temporal),
		Body:                wire.SourceBody{Inline: input.Body.Inline, Size: input.Body.Size},
	}
	if input.Stream != "" {
		stream := wire.SourceRecordStream(input.Stream)
		result.Stream = &stream
	}
	if input.Body.Artifact != nil {
		a := input.Body.Artifact
		result.Body.Artifact = &wire.ArtifactReference{ID: a.ID, Digest: a.Digest, MediaType: a.MediaType}
	}
	return result
}
