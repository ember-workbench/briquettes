package integration

import (
	"context"
	"github.com/ember-workbench/briquettes/internal/workflows/orchestrator"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/review"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
)

func newTestOrchestrator() (*orchestrator.Orchestrator, error) {
	return orchestrator.New(workspaceflow.ManagerQueue, orchestrator.StepRegistration{Descriptor: codevisit.PrepareDescriptor(), Executor: codevisit.PrepareExecutor{}}, orchestrator.StepRegistration{Descriptor: codevisit.CommitDescriptor(), Executor: codevisit.CommitExecutor{}}, orchestrator.StepRegistration{Descriptor: codevisit.PushDescriptor(), Executor: codevisit.PushExecutor{}}, orchestrator.StepRegistration{Descriptor: implement.Descriptor(), Executor: implement.Executor{}}, orchestrator.StepRegistration{Descriptor: review.Descriptor(), Executor: review.Executor{}}, orchestrator.StepRegistration{Descriptor: report.Descriptor(), Executor: report.Executor{}}, orchestrator.StepRegistration{Descriptor: githubci.Descriptor(), Executor: githubci.Executor{}}, orchestrator.StepRegistration{Descriptor: githubpr.Descriptor(), Executor: githubpr.Executor{}})
}

// Local business-activity tests share one filesystem and substitute management
// effects. The Compose session tests exercise the production transfer activities.
func registerLocalWorkspaceLifecycle(env *testsuite.TestWorkflowEnvironment) {
	env.RegisterActivityWithOptions(func(_ context.Context, input workspaceflow.DescribeInput) (workspaceflow.Target, error) {
		return workspaceflow.Target{ID: input.WorkerID, Queue: input.WorkerID, Endpoint: input.WorkerID, Generation: "fixture"}, nil
	}, activity.RegisterOptions{Name: workspaceflow.DescribeActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, input workspaceflow.SetupInput) (workspaceflow.Target, error) {
		return input.Target, nil
	}, activity.RegisterOptions{Name: workspaceflow.SetupActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, input workspaceflow.SaveInput) (workspaceflow.CopyRef, error) {
		return workspaceflow.CopyRef{ExecutionID: input.Invocation.ExecutionID, Group: input.Group, RunID: input.RunID, StepID: input.Invocation.StepID, Visit: input.Invocation.Visit}, nil
	}, activity.RegisterOptions{Name: workspaceflow.SaveActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, input workspaceflow.CleanupInput) error { return nil }, activity.RegisterOptions{Name: workspaceflow.CleanupActivity})
}
