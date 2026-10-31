package implement

import (
	"fmt"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/internal/scheduling"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"go.temporal.io/sdk/workflow"
)

// Executor schedules this configured agent step's single activity.
type Executor struct{}

func (Executor) Execute(ctx workflow.Context, r steps.ExecutionRequest) (steps.Result, error) {
	input, ok := r.Input.(Input)
	if !ok {
		return steps.Result{}, fmt.Errorf("unexpected agent input %T", r.Input)
	}
	input.Invocation = r.Invocation
	input.Runtime = r.Runtime
	input.Conversation = r.Conversation
	input.Workspace = workspace.For(r.Invocation, r.WorkspaceGroup, r.WorkspaceName)
	return scheduling.Execute(ctx, r, ActivityName, input, Descriptor(), codevisit.HeartbeatTimeout)
}
