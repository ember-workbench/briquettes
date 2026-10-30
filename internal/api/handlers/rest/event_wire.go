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
		PlanId:         input.PlanID,
		SubmittedAt:    input.SubmittedAt,
		StartedAt:      input.StartedAt,
		ClosedAt:       input.ClosedAt,
		ExecutionId:    input.ID,
		Repository:     optionalString(input.Repository),
		Workflow:       optionalString(input.Workflow),
		State:          input.State,
		RecordedCursor: optionalString(input.RecordedCursor),
	}
}
func toWireEvent(input events.Event) wire.Event {
	return wire.Event{
		Id:               input.ID,
		Cursor:           input.Cursor,
		Generation:       input.Generation,
		TransformVersion: input.TransformVersion,
		SourceRecordId:   input.SourceRecordID,
		SourceSequence:   input.SourceSequence,
		Source:           input.Source,
		Type:             input.Type,
		ExecutionId:      input.ExecutionID,
		VisitId:          optionalString(input.VisitID),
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
		CurrentVisitId:    optionalString(input.CurrentVisitID),
		ObservationStatus: wire.ExecutionDetailObservationStatus(input.ObservationStatus),
		Processing:        wire.ProcessingSummary{Pending: input.Processing.Pending, Failed: input.Processing.Failed, Unsupported: input.Processing.Unsupported, Processed: input.Processing.Processed},
	}
	for i, item := range input.PendingOperations {
		result.PendingOperations[i] = toWirePending(item)
	}
	for i, v := range input.Visits {
		result.Visits[i] = wire.StepVisit{
			Operation: v.Operation, State: v.State,
			Id:             v.ID,
			StepId:         v.StepID,
			Visit:          int64(v.Visit),
			WorkerId:       v.WorkerID,
			WorkerRevision: optionalString(v.WorkerRevision),
			Result:         optionalJSON(v.Result),
		}
	}
	for i, a := range input.Attempts {
		result.Attempts[i] = wire.ActivityAttempt{
			Operation: optionalString(a.Operation), Phase: optionalString(a.Phase),
			Id:             a.ID,
			VisitId:        optionalString(a.VisitID),
			Attempt:        int64(a.Attempt),
			StepId:         optionalString(a.StepID),
			Visit:          optionalInt(a.Visit),
			WorkerId:       optionalString(a.WorkerID),
			State:          a.State,
			WorkerObserved: a.WorkerObserved,
		}
	}
	for i, s := range input.Sessions {
		m, u := s.Model, s.Usage
		result.Sessions[i] = wire.AgentSession{
			Id:             s.ID,
			ExecutionId:    s.ExecutionID,
			VisitId:        optionalString(s.VisitID),
			AttemptId:      optionalString(s.AttemptID),
			StepId:         optionalString(s.StepID),
			Visit:          optionalInt(s.Visit),
			WorkerId:       optionalString(s.WorkerID),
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
	return wire.PendingOperation{VisitId: value.VisitID, StepId: value.StepID, Visit: value.Visit, Operation: value.Operation, Phase: optionalString(value.Phase), State: wire.PendingOperationState(value.State), Attempt: int64(value.Attempt), ObservedAt: value.ObservedAt, LastHeartbeatAt: value.LastHeartbeatAt}
}

// Source inspection uses a distinct response contract from worker ingestion.
func toWireOutputSource(detail events.SourceDetail) wire.OutputSourceRecord {
	input := detail.Record
	result := wire.OutputSourceRecord{EnvelopeVersion: wire.OutputSourceRecordEnvelopeVersion(input.EnvelopeVersion), Id: input.ID, ExecutionId: input.ExecutionID, VisitId: optionalString(detail.VisitID), AttemptId: optionalString(input.AttemptID), SessionId: optionalString(input.SessionID), StepId: optionalString(input.StepID), Visit: optionalInt(input.Visit), WorkerId: optionalString(input.WorkerID), WorkerRevision: optionalString(input.WorkerRevision), TraceId: optionalString(input.TraceID), SpanId: optionalString(input.SpanID), Source: wire.OutputSourceRecordSource(input.Source), Format: input.Format, FormatVersion: input.FormatVersion, CapturedAt: input.CapturedAt, Sequence: input.Sequence, Body: transport.ToRecord(input).Body}
	if input.Stream != "" {
		stream := wire.OutputSourceRecordStream(input.Stream)
		result.Stream = &stream
	}
	return result
}
