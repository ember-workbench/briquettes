package temporal

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/converter"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestActivityMapsDirectlyToConfiguredVisit(t *testing.T) {
	result := transformSampleActivity(t, "MeasureSampleV1")
	require.NotNil(t, result.Projection.Visit)
	require.Equal(t, "measure", result.Projection.Visit.StepID)
	require.Equal(t, "completed", result.Projection.Visit.State)
	require.Empty(t, result.Projection.Visit.Result, "activity output is not a final workflow visit result")
	require.Contains(t, string(result.Events[0].Payload), "9007199254740993")
}
func TestUnknownActivityRemainsOpaque(t *testing.T) {
	result := transformSampleActivity(t, "UnknownSampleV1")
	require.Nil(t, result.Projection.Visit)
	require.Contains(t, string(result.Events[0].Payload), "9007199254740993")
	require.Equal(t, "measure", result.Events[0].StepID, "retain supplied invocation identity without guessing a different step")
}
func transformSampleActivity(t *testing.T, name string, workspaceStep ...bool) events.TransformResult {
	t.Helper()
	descriptor := steps.Descriptor{Type: "fixture.measure", Contract: steps.Contract{Outcomes: []string{"ready"}}, Phases: []steps.Phase{{Activity: "MeasureSampleV1", Name: "sampling", Completion: func(_ json.RawMessage, raw json.RawMessage) (steps.Completion, error) {
		var value struct {
			Reading int64 `json:"reading"`
		}
		if err := steps.Decode(raw, &value); err != nil {
			return steps.Completion{}, err
		}
		if value.Reading != 9007199254740993 {
			return steps.Completion{}, fmt.Errorf("unexpected reading")
		}
		return steps.Completion{State: steps.CompletionCompleted, Outcome: "ready"}, nil
	}}}}
	registry, err := steps.NewRegistry(descriptor)
	require.NoError(t, err)
	snapshot := executionmodel.Snapshot{ExecutionID: "job", Definition: definition.Definition{Steps: []definition.Step{{ID: "measure", Worker: "measurement-worker", Type: "fixture.measure"}}}}
	if len(workspaceStep) > 0 && workspaceStep[0] {
		snapshot.Definition.Steps[0].Workspace = "working"
	}
	dc := converter.GetDefaultDataConverter()
	input, err := dc.ToPayloads(snapshot)
	require.NoError(t, err)
	start := providerRecord(t, &historypb.HistoryEvent{EventId: 1, EventType: enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, Attributes: &historypb.HistoryEvent_WorkflowExecutionStartedEventAttributes{WorkflowExecutionStartedEventAttributes: &historypb.WorkflowExecutionStartedEventAttributes{Input: input}}})
	input, err = dc.ToPayloads(struct {
		steps.Invocation
		Sample string `json:"sample"`
	}{steps.Invocation{ExecutionID: "job", StepID: "measure", Visit: 1, WorkerID: "measurement-worker"}, "supplied"})
	require.NoError(t, err)
	scheduled := providerRecord(t, &historypb.HistoryEvent{EventId: 2, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED, Attributes: &historypb.HistoryEvent_ActivityTaskScheduledEventAttributes{ActivityTaskScheduledEventAttributes: &historypb.ActivityTaskScheduledEventAttributes{ActivityId: "sample/1", ActivityType: &commonpb.ActivityType{Name: name}, Input: input}}})
	output, err := dc.ToPayloads(json.RawMessage(`{"reading":9007199254740993}`))
	require.NoError(t, err)
	completed := providerRecord(t, &historypb.HistoryEvent{EventId: 3, EventType: enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED, Attributes: &historypb.HistoryEvent_ActivityTaskCompletedEventAttributes{ActivityTaskCompletedEventAttributes: &historypb.ActivityTaskCompletedEventAttributes{ScheduledEventId: 2, Result: output}}})
	sources := recordedSources{start.ID: {Record: start}, scheduled.ID: {Record: scheduled}}
	result, err := NewTransformer(sources, nil, registry).Transform(context.Background(), completed, *completed.Body.Inline)
	require.NoError(t, err)
	return result
}

func TestWorkspaceBusinessCompletionWaitsForSave(t *testing.T) {
	result := transformSampleActivity(t, "MeasureSampleV1", true)
	require.NotNil(t, result.Projection.Visit)
	require.Empty(t, result.Projection.Visit.State, "business completion alone does not establish a saved workspace")
}
