package orchestrator

import (
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// StepExecutor schedules one owning step's effects with Temporal's deterministic
// workflow APIs. Activity implementations and external I/O remain on workers.
type StepExecutor interface {
	Execute(workflow.Context, steps.ExecutionRequest) (steps.Result, error)
}
