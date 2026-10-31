package workspaceflow

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const fixtureBusinessActivity = "FixtureWorkspaceBusiness"

type lifecycleFixture struct {
	calls           []string
	businessCalls   int
	saveCalls       int
	cleanupCalls    int
	businessError   error
	saveError       error
	cleanupError    error
	failSaveOnce    bool
	queue           string
	waitForCancel   bool
	businessStarted chan struct{}
}

func (f *lifecycleFixture) environment(t *testing.T) *testsuite.TestWorkflowEnvironment {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(func(_ context.Context, input SetupInput) (Target, error) {
		f.calls = append(f.calls, "setup")
		require.Equal(t, "execution-1", input.Invocation.ExecutionID)
		require.Equal(t, "development", input.Group)
		require.Equal(t, []string{"working", "clean"}, input.Names)
		return Target{ID: "replica-b", Queue: "replica-b-queue", Endpoint: "replica-b:2222", Generation: "boot-1"}, nil
	}, activity.RegisterOptions{Name: SetupActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, target Target) (steps.Result, error) {
		f.calls = append(f.calls, "business")
		f.businessCalls++
		f.queue = activity.GetInfo(ctx).TaskQueue
		require.Equal(t, "replica-b", target.ID)
		if f.waitForCancel {
			close(f.businessStarted)
			<-ctx.Done()
			return steps.Result{}, ctx.Err()
		}
		return steps.Result{Outcome: "completed"}, f.businessError
	}, activity.RegisterOptions{Name: fixtureBusinessActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, input SaveInput) (CopyRef, error) {
		f.calls = append(f.calls, "save")
		f.saveCalls++
		require.Equal(t, "replica-b", input.Target.ID)
		require.Equal(t, "execution-1", input.Invocation.ExecutionID)
		if f.failSaveOnce && f.saveCalls == 1 {
			return CopyRef{}, errors.New("transfer interrupted")
		}
		require.Equal(t, "default-test-run-id", input.RunID)
		return CopyRef{ExecutionID: "execution-1", Group: "development", RunID: input.RunID, StepID: "implement", Visit: 1}, f.saveError
	}, activity.RegisterOptions{Name: SaveActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, input CleanupInput) error {
		f.calls = append(f.calls, "cleanup")
		f.cleanupCalls++
		require.Equal(t, "replica-b", input.Target.ID)
		require.Equal(t, "execution-1", input.Saved.ExecutionID)
		return f.cleanupError
	}, activity.RegisterOptions{Name: CleanupActivity})
	return env
}

func fixtureWorkflow(ctx workflow.Context) (Result, error) {
	request := Request{
		Setup: SetupInput{
			Invocation: steps.Invocation{ExecutionID: "execution-1", StepID: "implement", Visit: 1, WorkerID: "development"},
			Group:      "development",
			Names:      []string{"working", "clean"},
		},
		ActivityID: "implement/1/1",
		ManagerOptions: workflow.ActivityOptions{
			TaskQueue:              "manager-queue",
			StartToCloseTimeout:    time.Minute,
			ScheduleToCloseTimeout: time.Minute,
			RetryPolicy:            &temporal.RetryPolicy{MaximumAttempts: 2},
		},
	}
	return Execute(ctx, request, func(ctx workflow.Context, target Target) (steps.Result, error) {
		var output steps.Result
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			TaskQueue:              target.Queue,
			StartToCloseTimeout:    time.Minute,
			ScheduleToCloseTimeout: time.Minute,
			RetryPolicy:            &temporal.RetryPolicy{MaximumAttempts: 2},
			WaitForCancellation:    true,
		})
		err := workflow.ExecuteActivity(ctx, fixtureBusinessActivity, target).Get(ctx, &output)
		return output, err
	})
}

func TestLifecycleTargetsPreparedWorker(t *testing.T) {
	f := &lifecycleFixture{}
	env := f.environment(t)
	env.ExecuteWorkflow(fixtureWorkflow)
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, []string{"setup", "business", "save", "cleanup"}, f.calls)
	require.Equal(t, "replica-b-queue", f.queue)
	var result Result
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, "completed", result.Output.Outcome)
	require.Equal(t, "implement", result.Saved.StepID)
}

func TestSaveRetryDoesNotRepeatBusinessActivity(t *testing.T) {
	f := &lifecycleFixture{failSaveOnce: true}
	env := f.environment(t)
	env.ExecuteWorkflow(fixtureWorkflow)
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, 1, f.businessCalls)
	require.Equal(t, 2, f.saveCalls)
	require.Equal(t, []string{"setup", "business", "save", "save", "cleanup"}, f.calls)
}

func TestBusinessFailureIsCollectedAfterNativeRetries(t *testing.T) {
	f := &lifecycleFixture{businessError: errors.New("agent process failed")}
	env := f.environment(t)
	env.ExecuteWorkflow(fixtureWorkflow)
	require.ErrorContains(t, env.GetWorkflowError(), "agent process failed")
	require.Equal(t, 2, f.businessCalls)
	require.Equal(t, []string{"setup", "business", "business", "save", "cleanup"}, f.calls)
}

func TestCollectionFailureRetainsWorkerFiles(t *testing.T) {
	f := &lifecycleFixture{saveError: errors.New("cannot collect files")}
	env := f.environment(t)
	env.ExecuteWorkflow(fixtureWorkflow)
	require.ErrorContains(t, env.GetWorkflowError(), "cannot collect files")
	require.Equal(t, 1, f.businessCalls)
	require.Equal(t, 2, f.saveCalls)
	require.Zero(t, f.cleanupCalls)
}

func TestNonRetryableBusinessFailureStaysNonRetryable(t *testing.T) {
	f := &lifecycleFixture{businessError: temporal.NewNonRetryableApplicationError("invalid task", "InvalidTask", nil)}
	env := f.environment(t)
	env.ExecuteWorkflow(fixtureWorkflow)
	var failure *temporal.ApplicationError
	require.ErrorAs(t, env.GetWorkflowError(), &failure)
	require.Equal(t, "InvalidTask", failure.Type())
	require.True(t, failure.NonRetryable())
	require.Equal(t, 1, f.businessCalls)
	require.Equal(t, 1, f.saveCalls)
	require.Equal(t, 1, f.cleanupCalls)
}

func TestCleanupFailureDoesNotRepeatCompletedWork(t *testing.T) {
	f := &lifecycleFixture{cleanupError: errors.New("cleanup unavailable")}
	env := f.environment(t)
	env.ExecuteWorkflow(fixtureWorkflow)
	require.ErrorContains(t, env.GetWorkflowError(), "cleanup unavailable")
	require.Equal(t, 1, f.businessCalls)
	require.Equal(t, 1, f.saveCalls)
	require.Equal(t, 2, f.cleanupCalls)
}

func TestCancelledBusinessStillCollectsFiles(t *testing.T) {
	f := &lifecycleFixture{waitForCancel: true, businessStarted: make(chan struct{})}
	env := f.environment(t)
	env.RegisterDelayedCallback(func() {
		<-f.businessStarted
		env.CancelWorkflow()
	}, time.Second)
	env.ExecuteWorkflow(fixtureWorkflow)
	require.Error(t, env.GetWorkflowError())
	require.Equal(t, []string{"setup", "business", "save", "cleanup"}, f.calls)
}

func TestCollectionFailureDoesNotMaskBusinessFailureClassification(t *testing.T) {
	f := &lifecycleFixture{
		businessError: temporal.NewNonRetryableApplicationError("invalid task", "InvalidTask", nil),
		saveError:     errors.New("collection unavailable"),
	}
	env := f.environment(t)
	env.ExecuteWorkflow(fixtureWorkflow)
	var failure *temporal.ApplicationError
	require.ErrorAs(t, env.GetWorkflowError(), &failure)
	require.Equal(t, "InvalidTask", failure.Type())
	require.True(t, failure.NonRetryable())
	require.Equal(t, 2, f.saveCalls)
	require.Zero(t, f.cleanupCalls)
}
