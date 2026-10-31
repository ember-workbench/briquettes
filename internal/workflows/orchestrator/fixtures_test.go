package orchestrator

import (
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/review"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
)

func Workflow(ctx workflow.Context, snapshot executions.Snapshot) (executions.Result, error) {
	host, err := New(workspaceflow.ManagerQueue, StepRegistration{codevisit.PrepareDescriptor(), codevisit.PrepareExecutor{}}, StepRegistration{codevisit.CommitDescriptor(), codevisit.CommitExecutor{}}, StepRegistration{codevisit.PushDescriptor(), codevisit.PushExecutor{}}, StepRegistration{implement.Descriptor(), implement.Executor{}}, StepRegistration{review.Descriptor(), review.Executor{}}, StepRegistration{report.Descriptor(), report.Executor{}}, StepRegistration{githubci.Descriptor(), githubci.Executor{}}, StepRegistration{githubpr.Descriptor(), githubpr.Executor{}})
	if err != nil {
		return executions.Result{}, err
	}
	return host.Workflow(ctx, snapshot)
}
