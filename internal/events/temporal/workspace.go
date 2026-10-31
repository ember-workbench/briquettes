package temporal

import (
	"context"
	"encoding/json"
	"fmt"

	historypb "go.temporal.io/api/history/v1"

	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
)

// workspaceSaved advances the existing visit only after its files are durable.
// Management activities never create extra business attempts or graph visits.
func (t *Transformer) workspaceSaved(ctx context.Context, record events.Record, event *historypb.HistoryEvent, scheduled *historypb.ActivityTaskScheduledEventAttributes, facts eventFacts) (events.TransformResult, error) {
	completed := event.GetActivityTaskCompletedEventAttributes()
	if completed == nil {
		return events.TransformResult{}, nil
	}
	var input workspaceflow.SaveInput
	if err := t.decode(scheduled.Input, &input); err != nil {
		return events.TransformResult{}, err
	}
	var saved workspaceflow.CopyRef
	if err := t.decode(completed.Result, &saved); err != nil {
		return events.TransformResult{}, err
	}
	inv := input.Invocation
	if inv.ExecutionID != record.ExecutionID || saved.ExecutionID != inv.ExecutionID || saved.Group != input.Group || saved.RunID != input.RunID || saved.StepID != inv.StepID || saved.Visit != inv.Visit {
		return events.TransformResult{}, fmt.Errorf("%w: saved workspace invocation mismatch", events.ErrInvalid)
	}
	start, err := t.original(ctx, record, firstHistoryEventID)
	if err != nil {
		return events.TransformResult{}, err
	}
	snapshot, err := t.accepted(record, start)
	if err != nil {
		return events.TransformResult{}, err
	}
	var stepType string
	for _, step := range snapshot.Definition.Steps {
		if step.ID == inv.StepID && step.Workspace != "" && step.Worker == inv.WorkerID {
			stepType = step.Type
			break
		}
	}
	if stepType == "" {
		return events.TransformResult{}, fmt.Errorf("%w: saved workspace has no configured step", events.ErrInvalid)
	}
	state := steps.CompletionFailed
	var result json.RawMessage
	if !input.BusinessFailed {
		descriptor, err := t.registry.Resolve(stepType)
		if err != nil {
			return events.TransformResult{}, err
		}
		raw, err := steps.EncodeResult(input.Output)
		if err != nil {
			return events.TransformResult{}, err
		}
		if _, err := descriptor.DecodeResult(raw); err != nil {
			return events.TransformResult{}, err
		}
		state = steps.CompletionCompleted
		if descriptor.OutcomeState != nil {
			state = descriptor.OutcomeState(input.Output.Outcome)
		}
		result, err = json.Marshal(input.Output)
		if err != nil {
			return events.TransformResult{}, err
		}
	}
	facts.Input, err = t.activityResult(scheduled.Input)
	if err != nil {
		return events.TransformResult{}, err
	}
	facts.Result, err = t.activityResult(completed.Result)
	if err != nil {
		return events.TransformResult{}, err
	}
	payload, err := json.Marshal(facts)
	if err != nil {
		return events.TransformResult{}, err
	}
	orderTime := record.CapturedAt
	if at := providerTime(start.EventTime); at != nil {
		orderTime = *at
	}
	return events.TransformResult{
		Events:     []events.Event{{Correlation: events.Correlation{StepID: inv.StepID, Visit: inv.Visit, WorkerID: inv.WorkerID, WorkerRevision: inv.WorkerRevision}, Type: ActivityCompleted, OccurredAt: providerTime(event.EventTime), Payload: payload}},
		Projection: events.Projection{Order: &events.ProjectionOrder{Sequence: event.EventId, ExecutionStartedAt: orderTime}, Visit: &executionmodel.Visit{TemporalExecutionID: record.TemporalExecutionID, StepID: inv.StepID, Visit: inv.Visit, WorkerID: inv.WorkerID, WorkerRevision: inv.WorkerRevision, State: string(state), Result: result}},
	}, nil
}
