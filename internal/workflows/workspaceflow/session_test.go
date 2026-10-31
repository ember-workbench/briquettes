package workspaceflow

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestSessionLastsOneStepWhileManagerUsesItsOwnQueue(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	target := Target{ID: "worker-a", Queue: "business", Endpoint: "transfer-a", Generation: "generation"}
	var calls []string
	env.RegisterActivityWithOptions(func(ctx context.Context, input DescribeInput) (Target, error) {
		calls = append(calls, "describe")
		return target, nil
	}, activity.RegisterOptions{Name: DescribeActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, input SetupInput) (Target, error) {
		require.Equal(t, "manager", activity.GetInfo(ctx).TaskQueue)
		require.Equal(t, target, input.Target)
		calls = append(calls, "setup")
		return input.Target, nil
	}, activity.RegisterOptions{Name: SetupActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, input SaveInput) (CopyRef, error) {
		require.Equal(t, "manager", activity.GetInfo(ctx).TaskQueue)
		calls = append(calls, "save")
		return CopyRef{ExecutionID: input.Invocation.ExecutionID, Group: input.Group, RunID: input.RunID, StepID: input.Invocation.StepID, Visit: input.Invocation.Visit}, nil
	}, activity.RegisterOptions{Name: SaveActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, input CleanupInput) error {
		require.Equal(t, "manager", activity.GetInfo(ctx).TaskQueue)
		calls = append(calls, "cleanup")
		return nil
	}, activity.RegisterOptions{Name: CleanupActivity})
	env.ExecuteWorkflow(func(ctx workflow.Context) ([]string, error) {
		var sessions []string
		for visit := 1; visit <= 2; visit++ {
			var session workflow.Context
			request := Request{Setup: SetupInput{Invocation: steps.Invocation{ExecutionID: "job", StepID: "step", Visit: visit}, Group: "development"}, ActivityID: steps.ActivityID(steps.Invocation{StepID: "step", Visit: visit}, "1"), WorkerQueue: "business", SessionOptions: workflow.SessionOptions{CreationTimeout: time.Minute, ExecutionTimeout: time.Hour}, ManagerOptions: workflow.ActivityOptions{TaskQueue: "manager", StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Hour}}
			_, err := ExecuteSession(ctx, request, func(pinned workflow.Context, actual Target) (steps.Result, error) {
				session = pinned
				require.NotNil(t, workflow.GetSessionInfo(pinned))
				sessions = append(sessions, workflow.GetSessionInfo(pinned).SessionID)
				calls = append(calls, "business")
				return steps.Result{Outcome: "completed"}, nil
			})
			if err != nil {
				return nil, err
			}
			require.Equal(t, workflow.SessionStateClosed, workflow.GetSessionInfo(session).SessionState)
		}
		return sessions, nil
	})
	require.NoError(t, env.GetWorkflowError())
	var sessions []string
	require.NoError(t, env.GetWorkflowResult(&sessions))
	require.NotEqual(t, sessions[0], sessions[1])
	require.Equal(t, []string{"describe", "setup", "business", "save", "cleanup", "describe", "setup", "business", "save", "cleanup"}, calls)
}
