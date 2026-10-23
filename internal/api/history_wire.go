package api

import (
	"encoding/json"

	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/history/transport"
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

func toWireJob(input history.Job) wire.RecordedJob {
	return wire.RecordedJob{
		StartedAt:        input.StartedAt,
		ClosedAt:         input.ClosedAt,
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
		var snapshots *[]wire.PendingActivitySnapshot
		if e.PendingActivities != nil {
			items := make([]wire.PendingActivitySnapshot, len(*e.PendingActivities))
			for index, snapshot := range *e.PendingActivities {
				items[index] = wire.PendingActivitySnapshot{
					ActivityId:      snapshot.ActivityID,
					ActivityType:    snapshot.ActivityType,
					State:           snapshot.State,
					Attempt:         int64(snapshot.Attempt),
					ObservedAt:      snapshot.ObservedAt,
					LastHeartbeatAt: snapshot.LastHeartbeatAt,
					LastFailure:     optionalJSON(snapshot.LastFailure),
				}
			}
			snapshots = &items
		}
		result.Executions[i] = wire.HistoryExecution{
			Id:                e.ID,
			JobId:             e.JobID,
			State:             e.State,
			Provider:          transport.ToProvider(&e.Provider),
			StartedAt:         e.StartedAt,
			ClosedAt:          e.ClosedAt,
			CollectionStatus:  wire.HistoryExecutionCollectionStatus(e.CollectionStatus),
			CollectionError:   optionalString(e.CollectionError),
			PendingActivities: snapshots,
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
			Id:             a.ID,
			ExecutionId:    a.ExecutionID,
			ActivityId:     a.ActivityID,
			ActivityType:   optionalString(a.ActivityType),
			Attempt:        int64(a.Attempt),
			StepId:         optionalString(a.StepID),
			Visit:          optionalInt(a.Visit),
			WorkerId:       optionalString(a.WorkerID),
			State:          a.State,
			Details:        optionalJSON(a.Details),
			WorkerObserved: a.WorkerObserved,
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
