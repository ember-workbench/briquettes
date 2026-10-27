package api

import (
	"encoding/json"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/workspace"
	enumspb "go.temporal.io/api/enums/v1"
	"strconv"
	"strings"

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

func toWireRecordedRun(input history.Run) wire.Run {
	return wire.Run{
		PlanId:           input.PlanID,
		SubmittedAt:      input.SubmittedAt,
		StartedAt:        input.StartedAt,
		ClosedAt:         input.ClosedAt,
		RunId:            input.ID,
		Repository:       optionalString(input.Repository),
		Workflow:         optionalString(input.Workflow),
		State:            input.State,
		RecordedCursor:   optionalString(input.RecordedCursor),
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
		RunId:            input.RunID,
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

func toWireHistory(input history.RunHistory) wire.RunHistory {
	result := wire.RunHistory{
		Run:        toWireStatus(input.Run),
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
		snapshots := pendingOperations(input.Run.AcceptedSnapshot, e.PendingActivities)
		result.Executions[i] = wire.HistoryExecution{
			Id:                e.ID,
			RunId:             e.RunID,
			State:             e.State,
			StartedAt:         e.StartedAt,
			ClosedAt:          e.ClosedAt,
			CollectionStatus:  wire.HistoryExecutionCollectionStatus(e.CollectionStatus),
			CollectionError:   optionalString(e.CollectionError),
			PendingOperations: snapshots,
		}
	}
	for i, v := range input.Visits {
		result.Visits[i] = wire.HistoryVisit{
			Operation: v.Operation, State: v.State,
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
			Operation: optionalString(a.Operation), Phase: optionalString(a.Phase),
			Id:             a.ID,
			ExecutionId:    a.ExecutionID,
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
			RunId:           s.RunID,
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

const scheduledOperationIDParts = 3

// pendingOperations exposes workflow identity, not scheduler operation identifiers.
func pendingOperations(raw json.RawMessage, snapshots *[]history.ActivitySnapshot) *[]wire.PendingOperation {
	if snapshots == nil {
		return nil
	}
	var snapshot definition.Execution
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil
	}
	steps := map[string]definition.Step{}
	for _, step := range snapshot.Definition.Steps {
		steps[step.ID] = step
	}
	result := make([]wire.PendingOperation, 0, len(*snapshots))
	for _, item := range *snapshots {
		parts := strings.Split(item.ActivityID, "/")
		if len(parts) != scheduledOperationIDParts {
			continue
		}
		step, ok := steps[parts[0]]
		if !ok {
			continue
		}
		visit, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || visit < 1 {
			continue
		}
		state := wire.PendingOperationStateUnknown
		switch item.State {
		case enumspb.PENDING_ACTIVITY_STATE_SCHEDULED.String():
			state = wire.PendingOperationStateQueued
		case enumspb.PENDING_ACTIVITY_STATE_STARTED.String():
			state = wire.PendingOperationStateRunning
		case enumspb.PENDING_ACTIVITY_STATE_CANCEL_REQUESTED.String():
			state = wire.PendingOperationStateCancelRequested
		}
		var phase *string
		switch parts[2] {
		case workspace.PhaseCheckout, workspace.PhaseAgent, workspace.PhaseCommit, workspace.PhasePush:
			phase = optionalString(parts[2])
		}
		result = append(result, wire.PendingOperation{StepId: step.ID, Visit: visit, Operation: step.Operation, Phase: phase, State: state, Attempt: int64(item.Attempt), ObservedAt: item.ObservedAt, LastHeartbeatAt: item.LastHeartbeatAt})
	}
	return &result
}
