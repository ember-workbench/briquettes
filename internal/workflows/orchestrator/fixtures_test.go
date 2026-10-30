package orchestrator

import (
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/review"
)

func Workflow(ctx workflow.Context, snapshot executions.Snapshot) (executions.Result, error) {
	host, err := New(StepRegistration{implement.Descriptor(), implement.Executor{}}, StepRegistration{review.Descriptor(), review.Executor{}}, StepRegistration{report.Descriptor(), report.Executor{}}, StepRegistration{githubci.Descriptor(), githubci.Executor{}}, StepRegistration{githubpr.Descriptor(), githubpr.Executor{}})
	if err != nil {
		return executions.Result{}, err
	}
	return host.Workflow(ctx, snapshot)
}
