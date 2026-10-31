package temporal

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/converter"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
)

func TestWorkspaceSaveCompletesVisitWithoutAddingBusinessAttempt(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[failed], func(t *testing.T) {
			descriptor := steps.Descriptor{Type: "fixture.measure", Contract: steps.Contract{Outcomes: []string{"ready"}}}
			registry, err := steps.NewRegistry(descriptor)
			require.NoError(t, err)
			snapshot := executionmodel.Snapshot{ExecutionID: "job", Definition: definition.Definition{Steps: []definition.Step{{ID: "measure", Worker: "measurement-worker", Type: descriptor.Type, Workspace: "working"}}}}
			dc := converter.GetDefaultDataConverter()
			payload, err := dc.ToPayloads(snapshot)
			require.NoError(t, err)
			start := providerRecord(t, &historypb.HistoryEvent{EventId: 1, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, Attributes: &historypb.HistoryEvent_WorkflowExecutionStartedEventAttributes{WorkflowExecutionStartedEventAttributes: &historypb.WorkflowExecutionStartedEventAttributes{Input: payload}}})
			inv := steps.Invocation{ExecutionID: "job", StepID: "measure", Visit: 1, WorkerID: "measurement-worker"}
			input := workspaceflow.SaveInput{Invocation: inv, Group: "development", RunID: "run", Output: steps.Result{Outcome: "ready", Exports: map[string]json.RawMessage{}}, BusinessFailed: failed}
			payload, err = dc.ToPayloads(input)
			require.NoError(t, err)
			scheduled := providerRecord(t, &historypb.HistoryEvent{EventId: 2, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, Attributes: &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{ActivityId: "measure/1/1/workspace-save", ActivityType: &commonpb.ActivityType{Name: workspaceflow.SaveActivity}, Input: payload}}})
			payload, err = dc.ToPayloads(workspaceflow.CopyRef{ExecutionID: "job", Group: "development", RunID: "run", StepID: "measure", Visit: 1})
			require.NoError(t, err)
			completed := providerRecord(t, &historypb.HistoryEvent{EventId: 3, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, Attributes: &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{ScheduledEventId: 2, Result: payload}}})
			sources := recordedSources{start.ID: {Record: start}, scheduled.ID: {Record: scheduled}}
			transformer := NewTransformer(sources, nil, registry)
			pending, err := transformer.Transform(context.Background(), scheduled, *scheduled.Body.Inline)
			require.NoError(t, err)
			require.Nil(t, pending.Projection.Attempt)
			result, err := transformer.Transform(context.Background(), completed, *completed.Body.Inline)
			require.NoError(t, err)
			require.NotNil(t, result.Projection.Visit)
			require.Equal(t, "measure", result.Projection.Visit.StepID)
			require.Equal(t, map[bool]string{false: "completed", true: "failed"}[failed], result.Projection.Visit.State)
			require.Nil(t, result.Projection.Attempt)
		})
	}
}
