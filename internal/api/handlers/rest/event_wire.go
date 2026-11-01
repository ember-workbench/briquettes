package rest

import (
	"encoding/json"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/events/transport"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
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

func toWireRecordedExecution(input executionmodel.Execution) wire.Execution {
	return wire.Execution{
		PlanID:         input.PlanID,
		SubmittedAt:    input.SubmittedAt,
		StartedAt:      input.StartedAt,
		ClosedAt:       input.ClosedAt,
		ExecutionID:    input.ID,
		Repository:     optionalString(input.Repository),
		Workflow:       optionalString(input.Workflow),
		State:          input.State,
		RecordedCursor: optionalString(input.RecordedCursor),
	}
}
func toWireEvent(input events.Event) wire.Event {
	return wire.Event{
		ID:               input.ID,
		Cursor:           input.Cursor,
		Generation:       input.Generation,
		TransformVersion: input.TransformVersion,
		SourceRecordID:   input.SourceRecordID,
		SourceSequence:   input.SourceSequence,
		Source:           input.Source,
		Type:             input.Type,
		ExecutionID:      input.ExecutionID,
		VisitID:          optionalString(input.VisitID),
		AttemptID:        optionalString(input.AttemptID),
		SessionID:        optionalString(input.SessionID),
		StepID:           optionalString(input.StepID),
		Visit:            optionalInt(input.Visit),
		WorkerID:         optionalString(input.WorkerID),
		WorkerRevision:   optionalString(input.WorkerRevision),
		TraceID:          optionalString(input.TraceID),
		SpanID:           optionalString(input.SpanID),
		OccurredAt:       input.OccurredAt,
		ReceivedAt:       input.ReceivedAt,
		Payload:          input.Payload,
		RawOutput:        input.RawOutput,
	}
}
func toWireEventPage(input events.EventPage) wire.EventPage {
	result := wire.EventPage{Items: make([]wire.Event, len(input.Items)), NextCursor: input.NextCursor}
	for i, event := range input.Items {
		result.Items[i] = toWireEvent(event)
	}
	return result
}

func toWireDetail(input executionapp.State) wire.ExecutionDetail {
	result := wire.ExecutionDetail{
		Execution:         toWireStatus(input.Execution),
		Visits:            make([]wire.StepVisit, len(input.Visits)),
		Attempts:          make([]wire.ActivityAttempt, len(input.Attempts)),
		Sessions:          make([]wire.AgentSession, len(input.Sessions)),
		PendingOperations: make([]wire.PendingOperation, len(input.PendingOperations)),
		CurrentVisitID:    optionalString(input.CurrentVisitID),
		ObservationStatus: wire.ExecutionDetailObservationStatus(input.ObservationStatus),
		Processing:        wire.ProcessingSummary{Pending: input.Processing.Pending, Failed: input.Processing.Failed, Unsupported: input.Processing.Unsupported, Processed: input.Processing.Processed},
	}
	for i, item := range input.PendingOperations {
		result.PendingOperations[i] = toWirePending(item)
	}
	for i, v := range input.Visits {
		result.Visits[i] = wire.StepVisit{
			Operation: v.Operation, State: v.State,
			ID:             v.ID,
			StepID:         v.StepID,
			Visit:          int64(v.Visit),
			WorkerID:       v.WorkerID,
			WorkerRevision: optionalString(v.WorkerRevision),
			Result:         optionalJSON(v.Result),
		}
	}
	for i, a := range input.Attempts {
		result.Attempts[i] = wire.ActivityAttempt{
			Operation: optionalString(a.Operation), Phase: optionalString(a.Phase),
			ID:             a.ID,
			VisitID:        optionalString(a.VisitID),
			Attempt:        int64(a.Attempt),
			StepID:         optionalString(a.StepID),
			Visit:          optionalInt(a.Visit),
			WorkerID:       optionalString(a.WorkerID),
			State:          a.State,
			WorkerObserved: a.WorkerObserved,
		}
	}
	for i, s := range input.Sessions {
		m, u := s.Model, s.Usage
		result.Sessions[i] = wire.AgentSession{
			ID:             s.ID,
			ExecutionID:    s.ExecutionID,
			VisitID:        optionalString(s.VisitID),
			AttemptID:      optionalString(s.AttemptID),
			StepID:         optionalString(s.StepID),
			Visit:          optionalInt(s.Visit),
			WorkerID:       optionalString(s.WorkerID),
			WorkerRevision: optionalString(s.WorkerRevision),
			State:          s.State,
			CaptureStatus:  wire.AgentSessionCaptureStatus(s.CaptureStatus),
			Diagnostic:     optionalString(s.Diagnostic),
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

func toWirePending(value executionapp.PendingOperation) wire.PendingOperation {
	return wire.PendingOperation{VisitID: value.VisitID, StepID: value.StepID, Visit: value.Visit, Operation: value.Operation, Phase: optionalString(value.Phase), State: wire.PendingOperationState(value.State), Attempt: int64(value.Attempt), ObservedAt: value.ObservedAt, LastHeartbeatAt: value.LastHeartbeatAt}
}

// Source inspection uses a distinct response contract from worker ingestion.
func toWireOutputSource(detail events.SourceDetail) wire.OutputSourceRecord {
	input := detail.Record
	result := wire.OutputSourceRecord{EnvelopeVersion: wire.OutputSourceRecordEnvelopeVersion(input.EnvelopeVersion), ID: input.ID, ExecutionID: input.ExecutionID, VisitID: optionalString(detail.VisitID), AttemptID: optionalString(input.AttemptID), SessionID: optionalString(input.SessionID), StepID: optionalString(input.StepID), Visit: optionalInt(input.Visit), WorkerID: optionalString(input.WorkerID), WorkerRevision: optionalString(input.WorkerRevision), TraceID: optionalString(input.TraceID), SpanID: optionalString(input.SpanID), Source: wire.OutputSourceRecordSource(input.Source), Format: input.Format, FormatVersion: input.FormatVersion, CapturedAt: input.CapturedAt, Sequence: input.Sequence, Body: transport.ToRecord(input).Body}
	if input.Stream != "" {
		stream := wire.OutputSourceRecordStream(input.Stream)
		result.Stream = &stream
	}
	return result
}
