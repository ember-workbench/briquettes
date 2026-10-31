package orchestrator

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
)

type workspaceLifecycleProbe struct{ setups []workspaceflow.SetupInput }

func registerWorkspaceManagement(env *testsuite.TestWorkflowEnvironment) *workspaceLifecycleProbe {
	probe := &workspaceLifecycleProbe{}
	env.RegisterActivityWithOptions(func(ctx context.Context, input workspaceflow.DescribeInput) (workspaceflow.Target, error) {
		return workspaceflow.Target{ID: input.WorkerID, Queue: input.WorkerID, Endpoint: input.WorkerID, Generation: "test-process"}, nil
	}, activity.RegisterOptions{Name: workspaceflow.DescribeActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, input workspaceflow.SetupInput) (workspaceflow.Target, error) {
		probe.setups = append(probe.setups, input)
		return input.Target, nil
	}, activity.RegisterOptions{Name: workspaceflow.SetupActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, input workspaceflow.SaveInput) (workspaceflow.CopyRef, error) {
		return workspaceflow.CopyRef{ExecutionID: input.Invocation.ExecutionID, Group: input.Group, RunID: input.RunID, StepID: input.Invocation.StepID, Visit: input.Invocation.Visit}, nil
	}, activity.RegisterOptions{Name: workspaceflow.SaveActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, input workspaceflow.CleanupInput) error { return nil }, activity.RegisterOptions{Name: workspaceflow.CleanupActivity})
	return probe
}

func TestWorkspaceCopiesFollowSuccessfulSteps(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	scenario := &configuredScenario{}
	scenario.register(env)
	probe := registerWorkspaceManagement(env)
	env.ExecuteWorkflow(Workflow, configuredExecution(t))
	require.NoError(t, env.GetWorkflowError())
	require.Greater(t, len(probe.setups), 1)
	require.Nil(t, probe.setups[0].Source)
	var sawContinuation bool
	for _, setup := range probe.setups {
		if setup.Source != nil {
			sawContinuation = true
			require.Equal(t, "job", setup.Source.ExecutionID)
			require.Equal(t, setup.Group, setup.Source.Group)
			require.NotEqual(t, setup.Invocation.StepID, setup.Source.StepID)
		}
	}
	require.True(t, sawContinuation)
}
