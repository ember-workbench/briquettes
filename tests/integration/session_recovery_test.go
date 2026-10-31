package integration

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/tests/fixtures/managedworkspace"
)

func simpleSessionInput(f *affinityFixture, id, step string) nativeTransferInput {
	inv := workspaceInvocation(step, 1)
	inv.ExecutionID = id
	return nativeTransferInput{Prompt: "first-state", Request: workspaceflow.Request{Setup: workspaceflow.SetupInput{Invocation: inv, Group: "development", Names: []string{"working"}}, ActivityID: steps.ActivityID(inv, "1"), WorkerQueue: managedworkspace.SharedQueue, SessionOptions: workflow.SessionOptions{CreationTimeout: time.Minute, ExecutionTimeout: 2 * time.Minute, HeartbeatTimeout: 3 * time.Second}, ManagerOptions: workflow.ActivityOptions{TaskQueue: f.managerQueue, StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1}}}}
}

func startSessionRun(t *testing.T, f *affinityFixture, id string, input nativeTransferInput) client.WorkflowRun {
	t.Helper()
	run, err := f.connection.ExecuteWorkflow(context.Background(), client.StartWorkflowOptions{ID: id, TaskQueue: f.workflowQueue, WorkflowExecutionTimeout: 2 * time.Minute}, nativeTransferWorkflow, input)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.connection.CancelWorkflow(context.Background(), run.GetID(), run.GetRunID()) })
	return run
}

func TestCancelledSessionRemainsExclusiveThroughCollection(t *testing.T) {
	f := newAffinityFixture(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	gate := &collectionGate{step: "cancelled", entered: make(chan workspaceflow.SaveInput, 1), release: make(chan struct{})}
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate.release) }) })
	f.saveGate.Store(gate)
	firstInput := simpleSessionInput(f, f.workflowQueue+"-first", "cancelled")
	firstInput.Wait = true
	first := startSessionRun(t, f, firstInput.Request.Setup.Invocation.ExecutionID, firstInput)
	require.Eventually(t, func() bool {
		described, err := f.connection.DescribeWorkflowExecution(ctx, first.GetID(), first.GetRunID())
		if err != nil {
			return false
		}
		for _, pending := range described.PendingActivities {
			if pending.ActivityType.GetName() == managedworkspace.ActivityName && pending.HeartbeatDetails != nil {
				return true
			}
		}
		return false
	}, time.Minute, 100*time.Millisecond)
	require.NoError(t, f.connection.CancelWorkflow(ctx, first.GetID(), first.GetRunID()))
	var collecting workspaceflow.SaveInput
	select {
	case collecting = <-gate.entered:
	case <-ctx.Done():
		t.Fatal("cancelled work never reached collection")
	}
	require.True(t, collecting.BusinessFailed)
	secondInput := simpleSessionInput(f, f.workflowQueue+"-second", "competing")
	second := startSessionRun(t, f, secondInput.Request.Setup.Invocation.ExecutionID, secondInput)
	// Five seconds exceeds the configured native session heartbeat interval.
	// The real session worker must retain its token while collection is blocked.
	require.Never(t, func() bool {
		history := f.connection.GetWorkflowHistory(ctx, second.GetID(), second.GetRunID(), false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
		for history.HasNext() {
			event, err := history.Next()
			require.NoError(t, err)
			if scheduled := event.GetActivityTaskScheduledEventAttributes(); scheduled != nil && scheduled.ActivityType.GetName() == workspaceflow.DescribeActivity {
				return true
			}
		}
		return false
	}, 5*time.Second, 100*time.Millisecond, "a competing flow acquired the worker before collection completed")
	release.Do(func() { close(gate.release) })
	var result workspaceflow.Result
	require.Error(t, first.Get(ctx, nil))
	require.NoError(t, second.Get(ctx, &result))
	saved := workspaceflow.CopyRef{ExecutionID: collecting.Invocation.ExecutionID, Group: collecting.Group, RunID: collecting.RunID, StepID: collecting.Invocation.StepID, Visit: collecting.Invocation.Visit}
	path, err := f.manager.CopyPath(saved)
	require.NoError(t, err)
	require.Equal(t, "first-state", managedProofRead(t, path, managedworkspace.ContentFile))
}

func TestProductionSessionResetCollectsWithoutRepeatingBusiness(t *testing.T) {
	f := newAffinityFixture(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	input := simpleSessionInput(f, f.workflowQueue+"-reset", "native")
	input.SecondStep = true
	f.rejectSaveVisit.Store(2)
	failed := startSessionRun(t, f, input.Request.Setup.Invocation.ExecutionID, input)
	require.ErrorContains(t, failed.Get(ctx, nil), "injected collection failure")
	history := f.connection.GetWorkflowHistory(ctx, failed.GetID(), failed.GetRunID(), false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	var resetPoint int64
	for history.HasNext() {
		event, err := history.Next()
		require.NoError(t, err)
		if event.GetWorkflowTaskCompletedEventAttributes() != nil {
			resetPoint = event.EventId
		}
		if scheduled := event.GetActivityTaskScheduledEventAttributes(); scheduled != nil && scheduled.ActivityId == "native/2/1/workspace-save" {
			break
		}
	}
	require.Positive(t, resetPoint)
	f.rejectSaveVisit.Store(0)
	reset, err := f.connection.WorkflowService().ResetWorkflowExecution(ctx, &workflowservice.ResetWorkflowExecutionRequest{Namespace: env("TEMPORAL_NAMESPACE", "default"), WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: failed.GetID(), RunId: failed.GetRunID()}, Reason: "retry collection after completed business work", WorkflowTaskFinishEventId: resetPoint, RequestId: uuid.NewString()})
	require.NoError(t, err)
	var recovered workspaceflow.Result
	require.NoError(t, f.connection.GetWorkflow(ctx, failed.GetID(), reset.RunId).Get(ctx, &recovered))
	require.Equal(t, reset.RunId, recovered.Saved.RunID)
	path, err := f.manager.CopyPath(recovered.Saved)
	require.NoError(t, err)
	require.Equal(t, "1\n1\n", managedProofRead(t, path, managedworkspace.AttemptFile))
	earlier := recovered.Saved
	earlier.RunID = failed.GetRunID()
	earlier.Visit = 1
	earlierPath, err := f.manager.CopyPath(earlier)
	require.NoError(t, err)
	require.NotEqual(t, filepath.Clean(path), filepath.Clean(earlierPath))
	require.Equal(t, "first-state", managedProofRead(t, earlierPath, managedworkspace.ContentFile))
	input.SecondStep = false
	input.Request.Setup.Source = &recovered.Saved
	input.Request.Setup.Invocation.Visit = 3
	input.Request.ActivityID = steps.ActivityID(input.Request.Setup.Invocation, "1")
	input.Prompt, input.Expected = "third-state", "second-state"
	resumed := startSessionRun(t, f, failed.GetID()+"-restored", input)
	var final workspaceflow.Result
	require.NoError(t, resumed.Get(ctx, &final))
	finalPath, err := f.manager.CopyPath(final.Saved)
	require.NoError(t, err)
	require.Equal(t, "1\n1\n1\n", managedProofRead(t, finalPath, managedworkspace.AttemptFile))
}
