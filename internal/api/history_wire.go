package api

import (
	"encoding/json"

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
func optionalJSON(value json.RawMessage) *wire.JSONValue {
	if len(value) == 0 {
		return nil
	}
	return &value
}

func fromWireRecord(input wire.SourceRecord) history.Record {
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

func toWireProvider(input *history.ProviderReference) *wire.ProviderReference {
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

func toWireRecord(input history.Record) wire.SourceRecord {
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
		Provider:        toWireProvider(input.Provider),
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

func toWireJob(input history.Job) wire.RecordedJob {
	return wire.RecordedJob{
		Id:               input.ID,
		Repository:       optionalString(input.Repository),
		Workflow:         optionalString(input.Workflow),
		State:            input.State,
		RecordedCursor:   input.RecordedCursor,
		AcceptedSnapshot: optionalJSON(input.AcceptedSnapshot),
	}
}
func toWireEvent(input history.Event) wire.HistoryEvent {
	return wire.HistoryEvent{
		Id:               input.ID,
		Cursor:           input.Cursor,
		Generation:       input.Generation,
		TransformVersion: input.TransformVersion,
		SourceRecordId:   input.SourceRecordID,
		SourceSequence:   input.SourceSequence,
		Source:           input.Source,
		Type:             input.Type,
		JobId:            input.JobID,
		ExecutionId:      optionalString(input.ExecutionID),
		AttemptId:        optionalString(input.AttemptID),
		SessionId:        optionalString(input.SessionID),
		StepId:           optionalString(input.StepID),
		Visit:            optionalInt(input.Visit),
		WorkerId:         optionalString(input.WorkerID),
		WorkerRevision:   optionalString(input.WorkerRevision),
		TraceId:          optionalString(input.TraceID),
		SpanId:           optionalString(input.SpanID),
		OccurredAt:       input.OccurredAt,
		ReceivedAt:       input.ReceivedAt,
		Payload:          input.Payload,
		RawOutput:        input.RawOutput,
	}
}
func toWireEventPage(input history.EventPage) wire.EventPage {
	result := wire.EventPage{Items: make([]wire.HistoryEvent, len(input.Items)), NextCursor: input.NextCursor}
	for i, event := range input.Items {
		result.Items[i] = toWireEvent(event)
	}
	return result
}

func toWireHistory(input history.JobHistory) wire.JobHistory {
	result := wire.JobHistory{
		Job:        toWireJob(input.Job),
		Executions: make([]wire.HistoryExecution, len(input.Executions)),
		Visits:     make([]wire.HistoryVisit, len(input.Visits)),
		Attempts:   make([]wire.HistoryAttempt, len(input.Attempts)),
		Sessions:   make([]wire.AgentSession, len(input.Sessions)),
		Processing: wire.ProcessingSummary{
			Pending:     input.Processing.Pending,
			Failed:      input.Processing.Failed,
			Unsupported: input.Processing.Unsupported,
			Processed:   input.Processing.Processed,
		},
	}
	for i, e := range input.Executions {
		result.Executions[i] = wire.HistoryExecution{
			Id:               e.ID,
			JobId:            e.JobID,
			State:            e.State,
			Provider:         toWireProvider(&e.Provider),
			StartedAt:        e.StartedAt,
			ClosedAt:         e.ClosedAt,
			CollectionStatus: wire.HistoryExecutionCollectionStatus(e.CollectionStatus),
			CollectionError:  optionalString(e.CollectionError),
		}
	}
	for i, v := range input.Visits {
		result.Visits[i] = wire.HistoryVisit{
			ExecutionId:    v.ExecutionID,
			StepId:         v.StepID,
			Visit:          int64(v.Visit),
			WorkerId:       v.WorkerID,
			WorkerRevision: optionalString(v.WorkerRevision),
			Result:         optionalJSON(v.Result),
		}
	}
	for i, a := range input.Attempts {
		result.Attempts[i] = wire.HistoryAttempt{
			Id:           a.ID,
			ExecutionId:  a.ExecutionID,
			ActivityId:   a.ActivityID,
			ActivityType: optionalString(a.ActivityType),
			Attempt:      int64(a.Attempt),
			StepId:       optionalString(a.StepID),
			Visit:        optionalInt(a.Visit),
			WorkerId:     optionalString(a.WorkerID),
			State:        a.State,
			Details:      optionalJSON(a.Details),
		}
	}
	for i, s := range input.Sessions {
		m, u := s.Model, s.Usage
		result.Sessions[i] = wire.AgentSession{
			Id:              s.ID,
			JobId:           s.JobID,
			ExecutionId:     optionalString(s.ExecutionID),
			AttemptId:       optionalString(s.AttemptID),
			StepId:          optionalString(s.StepID),
			Visit:           optionalInt(s.Visit),
			WorkerId:        optionalString(s.WorkerID),
			WorkerRevision:  optionalString(s.WorkerRevision),
			State:           s.State,
			CaptureComplete: s.CaptureComplete,
			Diagnostic:      optionalString(s.Diagnostic),
			Model: wire.SessionModel{
				Backend:         m.Backend,
				CliVersion:      m.CLIVersion,
				SelectionPolicy: wire.SessionModelSelectionPolicy(m.SelectionPolicy),
				RequestedModel:  optionalString(m.RequestedModel),
				ReportedModel:   optionalString(m.ReportedModel),
				ReportedSource:  optionalString(m.ReportedSource),
				ReasoningEffort: optionalString(m.ReasoningEffort),
				Provider:        optionalString(m.Provider),
			},
			Usage: wire.TokenUsage{
				Known:                 u.Known,
				Complete:              u.Complete,
				InputTokens:           u.InputTokens,
				CachedInputTokens:     u.CachedInputTokens,
				CacheWriteInputTokens: u.CacheWriteInputTokens,
				OutputTokens:          u.OutputTokens,
				ReasoningOutputTokens: u.ReasoningOutputTokens,
			},
		}
	}
	return result
}
