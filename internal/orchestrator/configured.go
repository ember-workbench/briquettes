package orchestrator

import (
	"fmt"
	"strings"

	"example.com/software-factory/internal/contracts"
	"go.temporal.io/sdk/workflow"
)

// ConfiguredWorkflow makes only durable scheduling/routing decisions. All
// configuration, inputs and persona instructions are frozen in execution.
func ConfiguredWorkflow(ctx workflow.Context, execution contracts.Execution) (contracts.ExecutionResult, error) {
	result := contracts.ExecutionResult{}
	progress := contracts.ExecutionProgress{Workflow: execution.Definition.Name, Digest: execution.Digest, Stage: "queued"}
	if err := workflow.SetQueryHandler(ctx, contracts.StatusQuery, func() (contracts.ExecutionProgress, error) { return progress, nil }); err != nil {
		return result, err
	}
	steps := map[string]contracts.Step{}
	for _, step := range execution.Definition.Steps {
		steps[step.ID] = step
	}
	visits := map[string]int{}
	state := contracts.BindingState{Inputs: execution.Inputs, Workers: execution.Workers, Personas: execution.Personas, Outputs: map[string]contracts.StepResult{}}
	next := execution.Definition.Start
	for !strings.HasPrefix(next, "end:") {
		step, ok := steps[next]
		if !ok {
			return result, fmt.Errorf("unknown step %q", next)
		}
		policy := contracts.EffectivePolicy(execution.Definition.Defaults, step.StepPolicy)
		if visits[step.ID] >= policy.MaxVisits {
			next = policy.OnLimit
			break
		}
		visits[step.ID]++
		invocation := contracts.Invocation{JobID: execution.JobID, StepID: step.ID, Visit: visits[step.ID], WorkerID: step.Worker, WorkerRevision: execution.Workers[step.Worker].Revision, WorkflowDigest: execution.Digest}
		progress.Step, progress.Worker, progress.Persona, progress.Visit, progress.Stage = step.ID, step.Worker, step.Persona, invocation.Visit, "running"
		output, err := executeStep(ctx, step, policy, invocation, state)
		if err != nil {
			progress.Stage = "failed"
			return result, fmt.Errorf("step %s visit %d: %w", step.ID, invocation.Visit, err)
		}
		result.History = append(result.History, contracts.VisitResult{Invocation: invocation, Result: output})
		state.Incoming = output
		state.Outputs[step.ID] = output
		next, ok = step.Routes[output.Outcome]
		if !ok {
			return result, fmt.Errorf("step %s has no route for %s", step.ID, output.Outcome)
		}
	}
	result.Outcome = strings.TrimPrefix(next, "end:")
	progress.Stage = "completed"
	return result, nil
}
