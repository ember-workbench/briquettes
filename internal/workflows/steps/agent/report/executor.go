package report

import (
	"fmt"
	"time"

	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/internal/scheduling"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Executor schedules the activities that complete a configured report publication step.
type Executor struct{}

// Execute binds the resolved input and executes the owning step's activity sequence.
func (Executor) Execute(ctx workflow.Context, r steps.ExecutionRequest) (steps.Result, error) {
	input, ok := r.Input.(Input)
	if !ok {
		return steps.Result{}, fmt.Errorf("unexpected report input %T", r.Input)
	}
	input.Invocation = r.Invocation
	input.Runtime = r.Runtime
	input.Conversation = r.Conversation
	input.Workspace = workspace.For(r.Invocation, r.WorkspaceGroup, r.WorkspaceName)
	return scheduling.Execute(ctx, r, ActivityName, input, Descriptor(), agentHeartbeatTimeout)
}

const agentHeartbeatTimeout = time.Minute
