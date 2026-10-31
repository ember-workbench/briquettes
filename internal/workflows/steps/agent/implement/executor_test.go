package implement

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestAgentExecutorSchedulesOneActivity(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(func(_ context.Context, input Input) (map[string]any, error) {
		require.Equal(t, "working", input.Workspace.Name)
		return map[string]any{"outcome": "completed", "summary": "Implemented the task", "commit_title": "fix: task", "workspace": input.Workspace}, nil
	}, activity.RegisterOptions{Name: ActivityName})
	env.ExecuteWorkflow(func(ctx workflow.Context) (steps.Result, error) {
		return (Executor{}).Execute(ctx, steps.ExecutionRequest{
			Invocation: steps.Invocation{ExecutionID: "flow", StepID: "write", Visit: 1},
			Input:      Input{AgentContext: AgentContext{TaskTitle: "task"}},
			Queue:      "development", WorkspaceGroup: "development", WorkspaceName: "working",
			Timeout: time.Minute, ScheduleTimeout: time.Minute, Attempts: 1, ActivityID: "write",
		})
	})
	require.NoError(t, env.GetWorkflowError())
	var result steps.Result
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, "completed", result.Outcome)
	require.JSONEq(t, `"Implemented the task"`, string(result.Exports["summary"]))
}
