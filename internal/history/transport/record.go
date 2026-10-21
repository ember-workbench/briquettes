// Package transport translates generated history wire types at process boundaries.
package transport

import (
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/history"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	AuthorizationHeader = "Authorization"
	AuthorizationScheme = "Bearer"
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
func FromRecord(input wire.SourceRecord) history.Record {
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
			JobID:          input.JobId,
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
		p := input.Provider
		result.Provider = &history.ProviderReference{
			Namespace:  valueOf(p.Namespace),
			WorkflowID: valueOf(p.WorkflowId),
			RunID:      valueOf(p.RunId),
			ActivityID: valueOf(p.ActivityId),
			Attempt:    int(valueOf(p.Attempt)),
			EventID:    valueOf(p.EventId),
		}
	}
	return result
}

func ToProvider(input *history.ProviderReference) *wire.ProviderReference {
	if input == nil {
		return nil
	}
	var eventID *int64
	if input.EventID != 0 {
		value := input.EventID
		eventID = &value
	}
	return &wire.ProviderReference{
		Namespace:  optionalString(input.Namespace),
		WorkflowId: optionalString(input.WorkflowID),
		RunId:      optionalString(input.RunID),
		ActivityId: optionalString(input.ActivityID),
		Attempt:    optionalInt(input.Attempt),
		EventId:    eventID,
	}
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
		JobId:           input.JobID,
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
