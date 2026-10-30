package githubpr

import (
	"fmt"

	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/internal/scheduling"
)

// Executor schedules one pull request reconciliation activity under the resolved step policy.
type Executor struct{}

// Execute passes the typed step input to its activity and validates the returned contract.
func (Executor) Execute(ctx workflow.Context, r steps.ExecutionRequest) (steps.Result, error) {
	input, ok := r.Input.(Input)
	if !ok {
		return steps.Result{}, fmt.Errorf("unexpected githubpr input %T", r.Input)
	}
	input.Invocation = r.Invocation
	return scheduling.Execute(ctx, r, ActivityName, input, Descriptor(), 0)
}
