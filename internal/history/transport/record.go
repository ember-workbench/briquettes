// Package transport translates generated history wire types at process boundaries.
package transport

import (
	"encoding/json"
	"fmt"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/history"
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
func FromRecord(input wire.SourceRecord) (history.Record, error) {
	result := history.Record{
		EnvelopeVersion: int(input.EnvelopeVersion),
		ID:              input.Id,
		Source:          string(input.Source),
		Format:          input.Format,
		FormatVersion:   input.FormatVersion,
		CapturedAt:      input.CapturedAt,
		Sequence:        input.Sequence,
		Stream:          string(valueOf(input.Stream)),
		Correlation: history.Correlation{
			RunID:          input.RunId,
			ExecutionID:    valueOf(input.ExecutionId),
			AttemptID:      valueOf(input.AttemptId),
			SessionID:      valueOf(input.SessionId),
			StepID:         valueOf(input.StepId),
			Visit:          int(valueOf(input.Visit)),
			WorkerID:       valueOf(input.WorkerId),
			WorkerRevision: valueOf(input.WorkerRevision),
			TraceID:        valueOf(input.TraceId),
			SpanID:         valueOf(input.SpanId),
		},
		Body: history.Body{Inline: input.Body.Inline, Size: input.Body.Size},
	}
	if input.Body.Artifact != nil {
		a := input.Body.Artifact
		result.Body.Artifact = &artifact.Ref{ID: a.Id, Digest: a.Digest, MediaType: a.MediaType}
	}

	if input.Provider != nil {
		var provider history.ProviderReference
		if err := json.Unmarshal(*input.Provider, &provider); err != nil {
			return result, fmt.Errorf("%w: invalid source diagnostics: %v", history.ErrInvalid, err)
		}
		result.Provider = &provider
	}
	return result, nil
}

func ToProvider(input *history.ProviderReference) *wire.SourceDiagnostics {
	if input == nil {
		return nil
	}
	data, _ := json.Marshal(input) // This struct contains only strings and integers.
	value := wire.SourceDiagnostics(data)
	return &value
}

func ToRecord(input history.Record) wire.SourceRecord {
	result := wire.SourceRecord{
		EnvelopeVersion: wire.SourceRecordEnvelopeVersion(input.EnvelopeVersion),
		Id:              input.ID,
		Source:          wire.SourceRecordSource(input.Source),
		Format:          input.Format,
		FormatVersion:   input.FormatVersion,
		CapturedAt:      input.CapturedAt,
		Sequence:        input.Sequence,
		RunId:           input.RunID,
		ExecutionId:     optionalString(input.ExecutionID),
		AttemptId:       optionalString(input.AttemptID),
		SessionId:       optionalString(input.SessionID),
		StepId:          optionalString(input.StepID),
		Visit:           optionalInt(input.Visit),
		WorkerId:        optionalString(input.WorkerID),
		WorkerRevision:  optionalString(input.WorkerRevision),
		TraceId:         optionalString(input.TraceID),
		SpanId:          optionalString(input.SpanID),
		Provider:        ToProvider(input.Provider),
		Body:            wire.SourceBody{Inline: input.Body.Inline, Size: input.Body.Size},
	}
	if input.Stream != "" {
		stream := wire.SourceRecordStream(input.Stream)
		result.Stream = &stream
	}
	if input.Body.Artifact != nil {
		a := input.Body.Artifact
		result.Body.Artifact = &wire.ArtifactReference{Id: a.ID, Digest: a.Digest, MediaType: a.MediaType}
	}
	return result
}
