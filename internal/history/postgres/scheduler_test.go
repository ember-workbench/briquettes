package postgres

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/migrations"
	"github.com/ember-workbench/briquettes/internal/schedulerhistory"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/converter"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestCompletedVisitSurvivesLaterWorkflowFailureAndReprocessing(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	dc := converter.GetDefaultDataConverter()
	startInput, err := dc.ToPayloads(definition.Execution{RunID: "job", Definition: definition.Definition{Name: "investigate"}, Inputs: map[string]string{"repository": "https://github.com/example/repo"}})
	require.NoError(t, err)
	input, err := dc.ToPayloads(agent.ReportInput{Invocation: execution.Invocation{RunID: "job", StepID: "report", Visit: 1, WorkerID: "coder"}})
	require.NoError(t, err)
	output, err := dc.ToPayloads(agent.ReportResult{Outcome: "completed", Summary: "keep this completed report"})
	require.NoError(t, err)
	events := []*historypb.HistoryEvent{
		{EventId: 1, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, Attributes: &historypb.HistoryEvent_WorkflowExecutionStartedEventAttributes{WorkflowExecutionStartedEventAttributes: &historypb.WorkflowExecutionStartedEventAttributes{Input: startInput}}},
		{EventId: 2, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, Attributes: &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{ActivityId: "report/1/1", ActivityType: &commonpb.ActivityType{Name: "ReportV1"}, Input: input}}},
		{EventId: 3, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED, Attributes: &historypb.HistoryEvent_ActivityTaskStartedEventAttributes{ActivityTaskStartedEventAttributes: &historypb.ActivityTaskStartedEventAttributes{ScheduledEventId: 2, Attempt: 1}}},
		{EventId: 4, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, Attributes: &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{ScheduledEventId: 2, StartedEventId: 3, Result: output}}},
		{EventId: 5, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED},
	}
	var records []history.Record
	for _, event := range events {
		event.EventTime = timestamppb.New(time.Date(2026, 10, 20, 12, 0, int(event.EventId), 0, time.UTC))
		data, err := proto.Marshal(event)
		require.NoError(t, err)
		records = append(records, history.Record{EnvelopeVersion: 1, ID: history.SchedulerRecordID("ns", "job", "run", event.EventId), Correlation: history.Correlation{RunID: "job", ExecutionID: history.ExecutionID("ns", "job", "run")}, Source: "scheduler", Format: "temporal.history", FormatVersion: "1", CapturedAt: event.EventTime.AsTime(), Sequence: event.EventId, Provider: &history.ProviderReference{Namespace: "ns", WorkflowID: "job", RunID: "run", EventID: event.EventId}, Body: history.InlineBody(data)})
	}
	require.NoError(t, repo.Ingest(ctx, records))
	processor := history.NewProcessor(repo, nil, map[string]history.Transformer{"scheduler": schedulerhistory.NewTransformer(repo, nil)})
	for range 2 {
		for {
			worked, err := processor.ProcessNext(ctx)
			require.NoError(t, err)
			if !worked {
				break
			}
		}
		view, err := repo.History(ctx, "job")
		require.NoError(t, err)
		require.Equal(t, "failed", view.Run.State)
		require.Equal(t, "https://github.com/example/repo", view.Run.Repository)
		require.Len(t, view.Visits, 1)
		require.Contains(t, string(view.Visits[0].Result), "keep this completed report")
		require.NoError(t, repo.Reprocess(ctx, ""))
	}
}

func TestSchedulerHistoryRetainsJourneyOrderFromProviderEvidence(t *testing.T) {
	for _, mode := range []string{"running", "completed", "completed-without-activities"} {
		t.Run(mode, func(t *testing.T) {
			pool, dsn := testDatabase(t)
			ctx := context.Background()
			require.NoError(t, migrations.Run(ctx, dsn, 0))
			repo := testRepository(t, pool)
			dc := converter.GetDefaultDataConverter()
			startInput, err := dc.ToPayloads(definition.Execution{RunID: "job", Definition: definition.Definition{Name: "loop"}})
			require.NoError(t, err)
			events := []*historypb.HistoryEvent{{EventId: 1, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, Attributes: &historypb.HistoryEvent_WorkflowExecutionStartedEventAttributes{WorkflowExecutionStartedEventAttributes: &historypb.WorkflowExecutionStartedEventAttributes{Input: startInput}}}}
			journey := []execution.VisitResult{
				{Invocation: execution.Invocation{RunID: "job", StepID: "implement", Visit: 1, WorkerID: "coder"}},
				{Invocation: execution.Invocation{RunID: "job", StepID: "checks", Visit: 1, WorkerID: "coder"}},
				{Invocation: execution.Invocation{RunID: "job", StepID: "implement", Visit: 2, WorkerID: "coder"}},
			}
			if mode != "completed-without-activities" {
				for index, visit := range journey {
					input, err := dc.ToPayloads(agent.ReportInput{Invocation: visit.Invocation})
					require.NoError(t, err)
					output, err := dc.ToPayloads(agent.ReportResult{Outcome: "completed", Summary: "preserved"})
					require.NoError(t, err)
					scheduled := int64(2 + index*3)
					events = append(events,
						&historypb.HistoryEvent{EventId: scheduled, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, Attributes: &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{ActivityId: fmt.Sprintf("%s/%d/report", visit.Invocation.StepID, visit.Invocation.Visit), ActivityType: &commonpb.ActivityType{Name: "ReportV1"}, Input: input}}},
						&historypb.HistoryEvent{EventId: scheduled + 1, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED, Attributes: &historypb.HistoryEvent_ActivityTaskStartedEventAttributes{ActivityTaskStartedEventAttributes: &historypb.ActivityTaskStartedEventAttributes{ScheduledEventId: scheduled, Attempt: 1}}},
						&historypb.HistoryEvent{EventId: scheduled + 2, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, Attributes: &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{ScheduledEventId: scheduled, StartedEventId: scheduled + 1, Result: output}}},
					)
				}
			}
			if mode != "running" {
				result, err := dc.ToPayloads(execution.Result{Outcome: "completed", History: journey})
				require.NoError(t, err)
				events = append(events, &historypb.HistoryEvent{EventId: 20, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED, Attributes: &historypb.HistoryEvent_WorkflowExecutionCompletedEventAttributes{WorkflowExecutionCompletedEventAttributes: &historypb.WorkflowExecutionCompletedEventAttributes{Result: result}}})
			}
			for index := len(events) - 1; index >= 0; index-- {
				event := events[index]
				event.EventTime = timestamppb.New(time.Date(2026, 10, 20, 12, 0, int(event.EventId), 0, time.UTC))
				body, err := proto.Marshal(event)
				require.NoError(t, err)
				require.NoError(t, repo.Ingest(ctx, []history.Record{{EnvelopeVersion: 1, ID: history.SchedulerRecordID("ns", "job", "run", event.EventId), Correlation: history.Correlation{RunID: "job", ExecutionID: history.ExecutionID("ns", "job", "run")}, Source: "scheduler", Format: "temporal.history", FormatVersion: "1", CapturedAt: event.EventTime.AsTime(), Sequence: event.EventId, Provider: &history.ProviderReference{Namespace: "ns", WorkflowID: "job", RunID: "run", EventID: event.EventId}, Body: history.InlineBody(body)}}))
			}
			processor := history.NewProcessor(repo, nil, map[string]history.Transformer{"scheduler": schedulerhistory.NewTransformer(repo, nil)})
			for {
				worked, err := processor.ProcessNext(ctx)
				require.NoError(t, err)
				if !worked {
					break
				}
			}
			view, err := repo.History(ctx, "job")
			require.NoError(t, err)
			require.Len(t, view.Visits, 3)
			var visits []string
			for _, visit := range view.Visits {
				visits = append(visits, fmt.Sprintf("%s:%d", visit.StepID, visit.Visit))
			}
			require.Equal(t, []string{"implement:1", "checks:1", "implement:2"}, visits)
			if mode != "completed-without-activities" {
				require.Len(t, view.Attempts, 3)
				for index, attempt := range view.Attempts {
					require.Equal(t, view.Visits[index].StepID, attempt.StepID)
					require.Equal(t, view.Visits[index].Visit, attempt.Visit)
				}
			}
		})
	}
}
