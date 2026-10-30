package temporal

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"google.golang.org/protobuf/types/known/timestamppb"

	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

type observationClient struct {
	client.Client
	info     *workflowpb.WorkflowExecutionInfo
	err      error
	canceled bool
}

func (c *observationClient) DescribeWorkflowExecution(context.Context, string, string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	return &workflowservice.DescribeWorkflowExecutionResponse{WorkflowExecutionInfo: c.info}, c.err
}
func (c *observationClient) QueryWorkflow(context.Context, string, string, string, ...any) (converter.EncodedValue, error) {
	return nil, errors.New("query unavailable")
}
func (c *observationClient) CancelWorkflow(context.Context, string, string) error {
	c.canceled = true
	return c.err
}

func TestObserveMapsLifecycleAndTimes(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status enumspb.WorkflowExecutionStatus
		state  string
	}{
		{name: "running", status: enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, state: "running"},
		{name: "continued as new", status: enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW, state: "running"},
		{name: "failed", status: enumspb.WORKFLOW_EXECUTION_STATUS_FAILED, state: "failed"},
		{name: "canceled", status: enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED, state: "canceled"},
		{name: "timed out", status: enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT, state: "timed_out"},
		{name: "terminated", status: enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED, state: "terminated"},
		{name: "unknown", status: enumspb.WORKFLOW_EXECUTION_STATUS_UNSPECIFIED, state: "unknown"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &observationClient{
				info: &workflowpb.WorkflowExecutionInfo{Status: tt.status, StartTime: timestamppb.Now(), CloseTime: timestamppb.Now()},
			}
			got, err := New(c, "namespace").Observe(context.Background(), "run-1", "")
			require.NoError(t, err)
			require.Equal(t, tt.state, got.State)
			require.Equal(t, c.info.StartTime.AsTime(), *got.StartedAt)
			require.Equal(t, c.info.CloseTime.AsTime(), *got.ClosedAt)
			if tt.state == "running" {
				require.Equal(t, "queued", got.ExecutionProgress.Stage)
			}
		})
	}
}

func TestCancelRejectsAnotherPlanBeforeSendingCommand(t *testing.T) {
	payload, err := converter.GetDefaultDataConverter().ToPayload("another-plan")
	require.NoError(t, err)
	c := &observationClient{
		info: &workflowpb.WorkflowExecutionInfo{Memo: &commonpb.Memo{Fields: map[string]*commonpb.Payload{"plan_id": payload}}},
	}
	require.ErrorIs(t, New(c, "namespace").Cancel(context.Background(), "run-1", "plan-1"), executionmodel.ErrExecutionConflict)
	require.False(t, c.canceled)
	_, err = New(c, "namespace").Observe(context.Background(), "run-1", "plan-1")
	require.ErrorIs(t, err, executionmodel.ErrExecutionConflict)
}

func TestObserveTranslatesMissingExecution(t *testing.T) {
	_, err := New(&observationClient{err: serviceerror.NewNotFound("missing")}, "namespace").Observe(context.Background(), "run-1", "")
	require.ErrorIs(t, err, executionmodel.ErrExecutionNotFound)
}

func TestObserveUsesAuthoritativeRunScopeWithoutPublishingIt(t *testing.T) {
	c := &observationClient{info: &workflowpb.WorkflowExecutionInfo{
		Status:    enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING,
		Execution: &commonpb.WorkflowExecution{WorkflowId: "run-1", RunId: "provider-run-2"},
	}}
	got, err := New(c, "namespace").Observe(context.Background(), "run-1", "")
	require.NoError(t, err)
	require.Equal(t, "2b2ef960dc6cbc2acb0253fde386f9a64b616981a0fe7861337a126d96694305", got.ObservationScope)
	data, err := json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(data), got.ObservationScope)
	require.NotContains(t, string(data), "provider-run-2")
	require.NotContains(t, string(data), "ObservationScope")
	require.NotContains(t, string(data), "observation_scope")
}
