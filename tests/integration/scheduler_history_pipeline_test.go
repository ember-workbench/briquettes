package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/converter"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	eventmodel "github.com/ember-workbench/briquettes/internal/events"
	temporalevents "github.com/ember-workbench/briquettes/internal/events/temporal"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/report"
)

func TestCompletedVisitSurvivesLaterWorkflowFailureAndReprocessing(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := seededEventRepository(t, pool)
	dc := converter.GetDefaultDataConverter()
	startInput, err := dc.ToPayloads(executionmodel.Snapshot{
		ExecutionID: "job",
		Definition: definition.Definition{
			Name: "investigate",
			Steps: []definition.Step{{
				ID:        "report",
				Worker:    "coder",
				Operation: "agent.run",
				With:      map[string]stepcontract.Binding{"result_contract": {Value: json.RawMessage(`"report"`)}},
			}},
		},
		Inputs: map[string]string{"repository": "https://github.com/example/repo"},
	})
	require.NoError(t, err)
	input, err := dc.ToPayloads(report.Input{ExecutionID: "job", StepID: "report", Visit: 1, WorkerID: "coder"})
	require.NoError(t, err)
	output, err := dc.ToPayloads(report.Result{Outcome: "completed", Summary: "keep this completed report", Report: validReportReference(t)})
	require.NoError(t, err)
	events := []*historypb.HistoryEvent{
		{
			EventId:   1,
			EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED,
			Attributes: &historypb.HistoryEvent_WorkflowExecutionStartedEventAttributes{
				WorkflowExecutionStartedEventAttributes: &historypb.WorkflowExecutionStartedEventAttributes{Input: startInput},
			},
		},
		{
			EventId:   2,
			EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED,
			Attributes: &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{
				ActivityId:   "report/1/1",
				ActivityType: &commonpb.ActivityType{Name: "ReportV1"},
				Input:        input,
			}},
		},
		{
			EventId:   3,
			EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED,
			Attributes: &historypb.HistoryEvent_ActivityTaskStartedEventAttributes{
				ActivityTaskStartedEventAttributes: &historypb.ActivityTaskStartedEventAttributes{ScheduledEventId: 2, Attempt: 1},
			},
		},
		{
			EventId:   4,
			EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED,
			Attributes: &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{
				ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{ScheduledEventId: 2, StartedEventId: 3, Result: output},
			},
		},
		{EventId: 5, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED},
	}
	var records []eventmodel.Record
	for _, event := range events {
		event.EventTime = timestamppb.New(time.Date(2026, 10, 20, 12, 0, int(event.EventId), 0, time.UTC))
		records = append(records, schedulerSourceRecord(t, event))
	}
	require.NoError(t, repo.Ingest(ctx, records))
	processor := eventmodel.NewProcessor(repo, nil, map[string]eventmodel.Transformer{"temporal": temporalevents.NewTransformer(repo, nil, testRegistry(t))})
	for range 2 {
		for {
			worked, err := processor.ProcessNext(ctx)
			require.NoError(t, err)
			if !worked {
				break
			}
		}
		view, err := executionrepo.New(pool).Detail(ctx, "job")
		require.NoError(t, err)
		require.Equal(t, "failed", view.Execution.State)
		require.Equal(t, "https://github.com/example/repo", view.Execution.Repository)
		require.Len(t, view.Visits, 1)
		require.Empty(t, view.Visits[0].Result)
		require.Equal(t, "completed", view.Visits[0].State)
		require.Contains(t, string(view.Attempts[0].Details), "keep this completed report")
		require.NoError(t, repo.Reprocess(ctx, ""))
	}
}

func TestSchedulerHistoryRetainsJourneyOrderFromProviderEvidence(t *testing.T) {
	for _, mode := range []string{"running", "completed", "completed-without-activities"} {
		t.Run(mode, func(t *testing.T) {
			pool, dsn := testDatabase(t)
			ctx := context.Background()
			require.NoError(t, migrations.Run(ctx, dsn, 0))
			repo := seededEventRepository(t, pool)
			dc := converter.GetDefaultDataConverter()
			startInput, err := dc.ToPayloads(executionmodel.Snapshot{
				ExecutionID: "job",
				Definition: definition.Definition{
					Name: "loop",
					Steps: []definition.Step{
						{
							ID:        "implement",
							Worker:    "coder",
							Operation: "agent.run",
							With:      map[string]stepcontract.Binding{"result_contract": {Value: json.RawMessage(`"report"`)}},
						},
						{
							ID:        "checks",
							Worker:    "coder",
							Operation: "agent.run",
							With:      map[string]stepcontract.Binding{"result_contract": {Value: json.RawMessage(`"report"`)}},
						},
					},
				},
			})
			require.NoError(t, err)
			events := []*historypb.HistoryEvent{{
				EventId:   1,
				EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED,
				Attributes: &historypb.HistoryEvent_WorkflowExecutionStartedEventAttributes{
					WorkflowExecutionStartedEventAttributes: &historypb.WorkflowExecutionStartedEventAttributes{Input: startInput},
				},
			}}
			journey := []stepcontract.VisitResult{
				{
					Invocation: stepcontract.Invocation{ExecutionID: "job", StepID: "implement", Visit: 1, WorkerID: "coder"},
				},
				{
					Invocation: stepcontract.Invocation{ExecutionID: "job", StepID: "checks", Visit: 1, WorkerID: "coder"},
				},
				{
					Invocation: stepcontract.Invocation{ExecutionID: "job", StepID: "implement", Visit: 2, WorkerID: "coder"},
				},
			}
			if mode != "completed-without-activities" {
				for index, visit := range journey {
					input, err := dc.ToPayloads(report.Input{Invocation: visit.Invocation})
					require.NoError(t, err)
					output, err := dc.ToPayloads(report.Result{Outcome: "completed", Summary: "preserved", Report: validReportReference(t)})
					require.NoError(t, err)
					scheduled := int64(2 + index*3)
					events = append(events,
						&historypb.HistoryEvent{
							EventId:   scheduled,
							EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED,
							Attributes: &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{
								ActivityId:   fmt.Sprintf("%s/%d/report", visit.Invocation.StepID, visit.Invocation.Visit),
								ActivityType: &commonpb.ActivityType{Name: "ReportV1"},
								Input:        input,
							}},
						},
						&historypb.HistoryEvent{
							EventId:   scheduled + 1,
							EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED,
							Attributes: &historypb.HistoryEvent_ActivityTaskStartedEventAttributes{
								ActivityTaskStartedEventAttributes: &historypb.ActivityTaskStartedEventAttributes{ScheduledEventId: scheduled, Attempt: 1},
							},
						},
						&historypb.HistoryEvent{
							EventId:   scheduled + 2,
							EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED,
							Attributes: &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{
								ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{ScheduledEventId: scheduled, StartedEventId: scheduled + 1, Result: output},
							},
						},
					)
				}
			}
			if mode != "running" {
				result, err := dc.ToPayloads(executionmodel.Result{Outcome: "completed", Visits: journey})
				require.NoError(t, err)
				events = append(events, &historypb.HistoryEvent{
					EventId:   20,
					EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED,
					Attributes: &historypb.HistoryEvent_WorkflowExecutionCompletedEventAttributes{
						WorkflowExecutionCompletedEventAttributes: &historypb.WorkflowExecutionCompletedEventAttributes{Result: result},
					},
				})
			}
			for index := len(events) - 1; index >= 0; index-- {
				event := events[index]
				event.EventTime = timestamppb.New(time.Date(2026, 10, 20, 12, 0, int(event.EventId), 0, time.UTC))
				record := schedulerSourceRecord(t, event)
				require.NoError(t, repo.Ingest(ctx, []eventmodel.Record{record}))
			}
			processor := eventmodel.NewProcessor(repo, nil, map[string]eventmodel.Transformer{"temporal": temporalevents.NewTransformer(repo, nil, testRegistry(t))})
			for {
				worked, err := processor.ProcessNext(ctx)
				require.NoError(t, err)
				if !worked {
					break
				}
			}
			view, err := executionrepo.New(pool).Detail(ctx, "job")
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

func validReportReference(t *testing.T) artifact.Ref {
	t.Helper()
	ref, err := artifact.NewReference("text/markdown", strings.Repeat("a", 64))
	require.NoError(t, err)
	return ref
}

func schedulerSourceRecord(t *testing.T, event *historypb.HistoryEvent) eventmodel.Record {
	t.Helper()
	data, err := proto.Marshal(event)
	require.NoError(t, err)
	return eventmodel.Record{
		EnvelopeVersion:     2,
		ID:                  eventmodel.TemporalRecordID("ns", "job", "run", event.EventId),
		ExecutionID:         "job",
		TemporalExecutionID: eventmodel.TemporalExecutionID("ns", "job", "run"),
		Source:              "temporal",
		Format:              "temporal.history",
		FormatVersion:       "1",
		CapturedAt:          event.EventTime.AsTime(),
		Sequence:            event.EventId,
		Temporal:            &eventmodel.TemporalReference{Namespace: "ns", WorkflowID: "job", RunID: "run", EventID: event.EventId},
		Body:                eventmodel.InlineBody(data),
	}
}
