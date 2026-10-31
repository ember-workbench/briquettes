package temporal

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/converter"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
)

type recordedSources map[string]events.SourceDetail

func (r recordedSources) Record(_ context.Context, executionID, id string) (events.SourceDetail, error) {
	record, ok := r[id]
	if !ok {
		return record, events.ErrNotFound
	}
	return record, nil
}

func providerRecord(t *testing.T, event *historypb.HistoryEvent) events.Record {
	t.Helper()
	event.EventTime = timestamppb.New(time.Date(2026, 10, 20, 12, 0, int(event.EventId), 0, time.UTC))
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(event)
	require.NoError(t, err)
	return events.Record{EnvelopeVersion: 2, ID: events.TemporalRecordID("ns", "job", "run", event.EventId), ExecutionID: "job", TemporalExecutionID: events.TemporalExecutionID("ns", "job", "run"), Source: "temporal", Format: "temporal.history", FormatVersion: "1", CapturedAt: event.EventTime.AsTime(), Sequence: event.EventId, Temporal: &events.TemporalReference{Namespace: "ns", WorkflowID: "job", RunID: "run", EventID: event.EventId}, Body: events.InlineBody(data)}
}

func TestTransformsAcceptedInputAndTypedActivityFacts(t *testing.T) {
	ctx := context.Background()
	dc := converter.GetDefaultDataConverter()
	snapshot := executionmodel.Snapshot{ExecutionID: "job", RepositoryID: "configured-project", Digest: "frozen", Definition: definition.Definition{Name: "code", Steps: []definition.Step{{ID: "implement", Worker: "coder", Type: "workspace.prepare", With: map[string]stepcontract.Binding{}}}}, Inputs: map[string]string{"repository": "https://github.com/example/repo"}, Source: executionmodel.WorkflowSource{Kind: "configuration", ConfigDigest: "source-configuration"}}
	startInput, err := dc.ToPayloads(snapshot)
	require.NoError(t, err)
	start := providerRecord(t, &historypb.HistoryEvent{EventId: 1, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, Attributes: &historypb.HistoryEvent_WorkflowExecutionStartedEventAttributes{WorkflowExecutionStartedEventAttributes: &historypb.WorkflowExecutionStartedEventAttributes{Input: startInput}}})
	inv := stepcontract.Invocation{ExecutionID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "revision"}
	input, err := dc.ToPayloads(codevisit.CheckoutInput{Invocation: inv, Repository: "https://github.com/example/repo"})
	require.NoError(t, err)
	scheduled := providerRecord(t, &historypb.HistoryEvent{EventId: 2, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, Attributes: &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{ActivityId: "implement/1/checkout", ActivityType: &commonpb.ActivityType{Name: "CheckoutV1"}, Input: input}}})
	started := providerRecord(t, &historypb.HistoryEvent{EventId: 3, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED, Attributes: &historypb.HistoryEvent_ActivityTaskStartedEventAttributes{ActivityTaskStartedEventAttributes: &historypb.ActivityTaskStartedEventAttributes{ScheduledEventId: 2, Attempt: 2}}})
	output, err := dc.ToPayloads(codevisit.CheckoutResult{Outcome: "completed", Candidate: codevisit.CandidateRef{Commit: "candidate-commit", BaseCommit: "base-commit"}})
	require.NoError(t, err)
	completed := providerRecord(t, &historypb.HistoryEvent{EventId: 4, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, Attributes: &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{ScheduledEventId: 2, StartedEventId: 3, Result: output}}})
	sources := recordedSources{}
	for _, record := range []events.Record{start, scheduled, started, completed} {
		sources[record.ID] = events.SourceDetail{Record: record}
	}
	transform := NewTransformer(sources, nil, testRegistry(t))
	initial, err := transform.Transform(ctx, start, *start.Body.Inline)
	require.NoError(t, err)
	require.Equal(t, "configured-project", initial.Projection.Execution.Repository)
	require.Contains(t, string(initial.Projection.Execution.AcceptedSnapshot), "source-configuration")
	result, err := transform.Transform(ctx, completed, *completed.Body.Inline)
	require.NoError(t, err)
	require.Len(t, result.Events, 1)
	require.Equal(t, "activity.completed", result.Events[0].Type)
	require.Equal(t, "implement", result.Events[0].StepID)
	require.Equal(t, events.AttemptID("ns", "job", "run", "implement/1/checkout", 2), result.Events[0].AttemptID)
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
	result, err := NewTransformer(recordedSources{}, nil, nil).Transform(context.Background(), record, *record.Body.Inline)
	require.NoError(t, err)
	require.Empty(t, result.Events)
}

func TestSessionActivitiesRemainRawWithoutBusinessHistory(t *testing.T) {
	for _, nativeType := range []string{"internalSessionCreationActivity", "internalSessionCompletionActivity"} {
		t.Run(nativeType, func(t *testing.T) {
			input, err := converter.GetDefaultDataConverter().ToPayloads("native-session-input")
			require.NoError(t, err)
			lifecycle := []*historypb.HistoryEvent{
				{EventId: 2, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, Attributes: &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{ActivityType: &commonpb.ActivityType{Name: nativeType}, Input: input}}},
				{EventId: 3, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED, Attributes: &historypb.HistoryEvent_ActivityTaskStartedEventAttributes{ActivityTaskStartedEventAttributes: &historypb.ActivityTaskStartedEventAttributes{ScheduledEventId: 2, Attempt: 1}}},
				{EventId: 4, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, Attributes: &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{ScheduledEventId: 2, StartedEventId: 3}}},
				{EventId: 5, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_FAILED, Attributes: &historypb.HistoryEvent_ActivityTaskFailedEventAttributes{ActivityTaskFailedEventAttributes: &historypb.ActivityTaskFailedEventAttributes{ScheduledEventId: 2, StartedEventId: 3}}},
				{EventId: 6, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_TIMED_OUT, Attributes: &historypb.HistoryEvent_ActivityTaskTimedOutEventAttributes{ActivityTaskTimedOutEventAttributes: &historypb.ActivityTaskTimedOutEventAttributes{ScheduledEventId: 2, StartedEventId: 3}}},
				{EventId: 7, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_CANCELED, Attributes: &historypb.HistoryEvent_ActivityTaskCanceledEventAttributes{ActivityTaskCanceledEventAttributes: &historypb.ActivityTaskCanceledEventAttributes{ScheduledEventId: 2, StartedEventId: 3}}},
				{EventId: 8, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_CANCEL_REQUESTED, Attributes: &historypb.HistoryEvent_ActivityTaskCancelRequestedEventAttributes{ActivityTaskCancelRequestedEventAttributes: &historypb.ActivityTaskCancelRequestedEventAttributes{ScheduledEventId: 2}}},
			}
			scheduled := providerRecord(t, lifecycle[0])
			sources := recordedSources{scheduled.ID: {Record: scheduled}}
			transform := NewTransformer(sources, nil, testRegistry(t))
			for _, event := range lifecycle {
				record := providerRecord(t, event)
				result, err := transform.Transform(context.Background(), record, *record.Body.Inline)
				require.NoError(t, err, event.EventType.String())
				require.Empty(t, result.Events)
				require.Equal(t, events.Projection{}, result.Projection)
			}
		})
	}
}
