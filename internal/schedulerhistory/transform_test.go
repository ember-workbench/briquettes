package schedulerhistory

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/converter"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type recordedSources map[string]history.SourceDetail

func (r recordedSources) Record(_ context.Context, runID, id string) (history.SourceDetail, error) {
	record, ok := r[id]
	if !ok {
		return record, history.ErrNotFound
	}
	return record, nil
}

func providerRecord(t *testing.T, event *historypb.HistoryEvent) history.Record {
	t.Helper()
	event.EventTime = timestamppb.New(time.Date(2026, 10, 20, 12, 0, int(event.EventId), 0, time.UTC))
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(event)
	require.NoError(t, err)
	return history.Record{EnvelopeVersion: 1, ID: history.SchedulerRecordID("ns", "job", "run", event.EventId), Correlation: history.Correlation{RunID: "job", ExecutionID: history.ExecutionID("ns", "job", "run")}, Source: "scheduler", Format: "temporal.history", FormatVersion: "1", CapturedAt: event.EventTime.AsTime(), Sequence: event.EventId, Provider: &history.ProviderReference{Namespace: "ns", WorkflowID: "job", RunID: "run", EventID: event.EventId}, Body: history.InlineBody(data)}
}

func TestTransformsAcceptedInputAndTypedActivityFacts(t *testing.T) {
	ctx := context.Background()
	dc := converter.GetDefaultDataConverter()
	snapshot := definition.Execution{RunID: "job", Digest: "frozen", Definition: definition.Definition{Name: "code", Steps: []definition.Step{{ID: "implement", Worker: "coder"}}}, Inputs: map[string]string{"repository": "https://github.com/example/repo"}, Source: definition.WorkflowSource{Commit: "source-commit"}}
	startInput, err := dc.ToPayloads(snapshot)
	require.NoError(t, err)
	start := providerRecord(t, &historypb.HistoryEvent{EventId: 1, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, Attributes: &historypb.HistoryEvent_WorkflowExecutionStartedEventAttributes{WorkflowExecutionStartedEventAttributes: &historypb.WorkflowExecutionStartedEventAttributes{Input: startInput}}})
	inv := execution.Invocation{RunID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "revision"}
	input, err := dc.ToPayloads(gitops.CheckoutInput{Invocation: workspace.PhaseInvocation(inv, "checkout"), Repository: "https://github.com/example/repo"})
	require.NoError(t, err)
	scheduled := providerRecord(t, &historypb.HistoryEvent{EventId: 2, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, Attributes: &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{ActivityId: "implement/1/checkout", ActivityType: &commonpb.ActivityType{Name: "CheckoutV1"}, Input: input}}})
	started := providerRecord(t, &historypb.HistoryEvent{EventId: 3, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED, Attributes: &historypb.HistoryEvent_ActivityTaskStartedEventAttributes{ActivityTaskStartedEventAttributes: &historypb.ActivityTaskStartedEventAttributes{ScheduledEventId: 2, Attempt: 2}}})
	output, err := dc.ToPayloads(gitops.CheckoutResult{Outcome: "completed", Candidate: gitops.CandidateRef{Commit: "candidate-commit", BaseCommit: "base-commit"}})
	require.NoError(t, err)
	completed := providerRecord(t, &historypb.HistoryEvent{EventId: 4, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, Attributes: &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{ScheduledEventId: 2, StartedEventId: 3, Result: output}}})
	sources := recordedSources{}
	for _, record := range []history.Record{start, scheduled, started, completed} {
		sources[record.ID] = history.SourceDetail{Record: record}
	}
	transform := NewTransformer(sources, nil)
	initial, err := transform.Transform(ctx, start, *start.Body.Inline)
	require.NoError(t, err)
	require.Equal(t, "https://github.com/example/repo", initial.Projection.Run.Repository)
	require.Contains(t, string(initial.Projection.Run.AcceptedSnapshot), "source-commit")
	result, err := transform.Transform(ctx, completed, *completed.Body.Inline)
	require.NoError(t, err)
	require.Len(t, result.Events, 1)
	require.Equal(t, "activity.completed", result.Events[0].Type)
	require.Equal(t, "implement", result.Events[0].StepID)
	require.Equal(t, history.AttemptID("ns", "job", "run", "implement/1/checkout", 2), result.Events[0].AttemptID)
	require.Equal(t, 2, result.Projection.Attempt.Attempt)
	require.Contains(t, string(result.Events[0].Payload), "candidate-commit")
	require.Equal(t, "completed", result.Projection.Attempt.State)
	var details map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(result.Events[0].Payload, &details))
	require.Contains(t, details, "input")
	require.Contains(t, details, "result")
}

func TestSchedulerBookkeepingRemainsRawWithoutFeedNoise(t *testing.T) {
	record := providerRecord(t, &historypb.HistoryEvent{EventId: 5, EventType: enumspb.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED})
	result, err := NewTransformer(recordedSources{}, nil).Transform(context.Background(), record, *record.Body.Inline)
	require.NoError(t, err)
	require.Empty(t, result.Events)
}
