package workspaceflow

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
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

func TestCancellationStopsSetupRetriesBeforeBusinessStarts(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	target := Target{ID: "worker-a", Queue: "business", Endpoint: "transfer-a", Generation: "boot-a"}
	env.RegisterActivityWithOptions(func(context.Context, DescribeInput) (Target, error) { return target, nil }, activity.RegisterOptions{Name: DescribeActivity})
	setupCalls := 0
	env.RegisterActivityWithOptions(func(context.Context, SetupInput) (Target, error) {
		setupCalls++
		return Target{}, errors.New("transfer unavailable")
	}, activity.RegisterOptions{Name: SetupActivity})
	env.RegisterDelayedCallback(env.CancelWorkflow, time.Second)
	businessCalls := 0
	env.ExecuteWorkflow(func(ctx workflow.Context) error {
		request := Request{Setup: SetupInput{Invocation: steps.Invocation{ExecutionID: "job", StepID: "step", Visit: 1}, Group: "development"}, ActivityID: "step/1/1", WorkerQueue: "business", SessionOptions: workflow.SessionOptions{CreationTimeout: time.Minute, ExecutionTimeout: time.Hour}, ManagerOptions: workflow.ActivityOptions{TaskQueue: "manager", StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Hour, RetryPolicy: &temporal.RetryPolicy{InitialInterval: 10 * time.Second}}}
		_, err := ExecuteSession(ctx, request, func(workflow.Context, Target) (steps.Result, error) {
			businessCalls++
			return steps.Result{Outcome: "completed"}, nil
		})
		return err
	})
	require.True(t, temporal.IsCanceledError(env.GetWorkflowError()), "Setup cancellation must reach the workflow, got %v", env.GetWorkflowError())
	require.Equal(t, 1, setupCalls, "cancellation must stop transfer retry backoff")
	require.Zero(t, businessCalls)
}

func TestSessionRecoveryAndManagerRetriesAreBounded(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		failure                     func(int) error
		describes, setups, business int
		wantError                   string
	}{
		{"replaced worker gets a new session", func(n int) error {
			if n == 1 {
				return temporal.NewNonRetryableApplicationError("worker replaced", "WorkspaceWorkerUnavailable", nil)
			}
			return nil
		}, 2, 2, 1, ""},
		{"repeated replacements stop", func(int) error {
			return temporal.NewNonRetryableApplicationError("worker replaced", "WorkspaceWorkerUnavailable", nil)
		}, 3, 3, 0, "worker replaced"},
		{"transfer failures stop", func(int) error { return errors.New("transfer unavailable") }, 1, 3, 0, "transfer unavailable"},
		{"invalid requests fail immediately", func(int) error {
			return temporal.NewNonRetryableApplicationError("invalid workspace", "InvalidExecutionWorkspace", nil)
		}, 1, 1, 0, "invalid workspace"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
			source := CopyRef{ExecutionID: "job", Group: "development", RunID: "previous-run", StepID: "previous", Visit: 1}
			describes, setups, business := 0, 0, 0
			env.RegisterActivityWithOptions(func(context.Context, DescribeInput) (Target, error) {
				describes++
				return Target{ID: "worker", Queue: "business", Endpoint: "transfer", Generation: strconv.Itoa(describes)}, nil
			}, activity.RegisterOptions{Name: DescribeActivity})
			env.RegisterActivityWithOptions(func(_ context.Context, input SetupInput) (Target, error) {
				setups++
				require.Equal(t, source, *input.Source, "recovery must retain the established workspace identity")
				return input.Target, tc.failure(setups)
			}, activity.RegisterOptions{Name: SetupActivity})
			env.RegisterActivityWithOptions(func(_ context.Context, input SaveInput) (CopyRef, error) {
				return CopyRef{ExecutionID: "job", Group: "development", RunID: input.RunID, StepID: "step", Visit: 1}, nil
			}, activity.RegisterOptions{Name: SaveActivity})
			env.RegisterActivityWithOptions(func(context.Context, CleanupInput) error { return nil }, activity.RegisterOptions{Name: CleanupActivity})
			env.ExecuteWorkflow(func(ctx workflow.Context) error {
				request := Request{Setup: SetupInput{Invocation: steps.Invocation{ExecutionID: "job", StepID: "step", Visit: 1}, Group: "development", Source: &source}, ActivityID: "step/1/1", WorkerQueue: "business", SessionOptions: workflow.SessionOptions{CreationTimeout: time.Minute, ExecutionTimeout: time.Hour}, ManagerOptions: workflow.ActivityOptions{TaskQueue: "manager", StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Hour}}
				_, err := ExecuteSession(ctx, request, func(workflow.Context, Target) (steps.Result, error) {
					business++
					return steps.Result{Outcome: "completed"}, nil
				})
				return err
			})
			if tc.wantError == "" {
				require.NoError(t, env.GetWorkflowError())
			} else {
				require.ErrorContains(t, env.GetWorkflowError(), tc.wantError)
			}
			require.Equal(t, tc.describes, describes)
			require.Equal(t, tc.setups, setups)
			require.Equal(t, tc.business, business)
		})
	}
}

func TestSessionLossDoesNotRepeatTerminalBusinessFailure(t *testing.T) {
	for _, duringBusiness := range []bool{false, true} {
		t.Run(strconv.FormatBool(duringBusiness), func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
			target := Target{ID: "worker", Queue: "business", Endpoint: "transfer", Generation: "boot"}
			env.RegisterActivityWithOptions(func(context.Context, DescribeInput) (Target, error) { return target, nil }, activity.RegisterOptions{Name: DescribeActivity})
			env.RegisterActivityWithOptions(func(context.Context, SetupInput) (Target, error) { return target, nil }, activity.RegisterOptions{Name: SetupActivity})
			var session *workflow.SessionInfo
			env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, _ converter.EncodedValues) {
				if info.ActivityType.Name == SaveActivity {
					session.SessionState = workflow.SessionStateFailed
				}
			})
			env.RegisterActivityWithOptions(func(context.Context, SaveInput) (CopyRef, error) {
				return CopyRef{}, temporal.NewNonRetryableApplicationError("worker replaced", "WorkspaceWorkerUnavailable", nil)
			}, activity.RegisterOptions{Name: SaveActivity})
			calls := 0
			env.ExecuteWorkflow(func(ctx workflow.Context) error {
				request := Request{Setup: SetupInput{Invocation: steps.Invocation{ExecutionID: "job", StepID: "step", Visit: 1}, Group: "development"}, ActivityID: "step/1/1", WorkerQueue: "business", SessionOptions: workflow.SessionOptions{CreationTimeout: time.Minute, ExecutionTimeout: time.Hour}, ManagerOptions: workflow.ActivityOptions{TaskQueue: "manager", StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Hour}}
				_, err := ExecuteSession(ctx, request, func(pinned workflow.Context, _ Target) (steps.Result, error) {
					calls++
					session = workflow.GetSessionInfo(pinned)
					if duringBusiness {
						session.SessionState = workflow.SessionStateFailed
					}
					return steps.Result{}, temporal.NewNonRetryableApplicationError("invalid task", "InvalidTask", nil)
				})
				return err
			})
			var failure *temporal.ApplicationError
			require.ErrorAs(t, env.GetWorkflowError(), &failure)
			require.Equal(t, "InvalidTask", failure.Type())
			require.True(t, failure.NonRetryable())
			require.Equal(t, 1, calls, "worker loss cannot erase a terminal business decision")
		})
	}
}
