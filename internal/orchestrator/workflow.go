package orchestrator

import (
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"go.temporal.io/sdk/workflow"
)

// Workflow interprets the frozen serial graph using Temporal’s deterministic APIs.
// It performs no file, Git, network, or model work: those effects belong to
// activities. Retry attempts and polling do not consume additional graph visits.
func Workflow(ctx workflow.Context, execution contracts.Execution) (contracts.ExecutionResult, error) {
	result := contracts.ExecutionResult{}
	progress := contracts.ExecutionProgress{Workflow: execution.Definition.Name, Digest: execution.Digest, Stage: contracts.ProgressStageQueued}
	if err := workflow.SetQueryHandler(ctx, contracts.StatusQuery, func() (contracts.ExecutionProgress, error) { return progress, nil }); err != nil {
		return result, err
	}
	steps := map[string]contracts.Step{}
	for _, step := range execution.Definition.Steps {
		steps[step.ID] = step
	}
	visits := map[string]int{}
	state := contracts.BindingState{Request: execution.Request, Inputs: execution.Inputs, Workers: execution.Workers, Outputs: map[string]contracts.StepResult{}}
	next := execution.Definition.Start
	for !strings.HasPrefix(next, contracts.TerminalRoutePrefix) {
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
		progress.Step, progress.Worker, progress.Visit, progress.Stage = step.ID, step.Worker, invocation.Visit, contracts.ProgressStageRunning
		output, err := executeStep(ctx, step, policy, invocation, state)
		if err != nil {
			progress.Stage = contracts.ProgressStageFailed
			return result, fmt.Errorf("step %s visit %d: %w", step.ID, invocation.Visit, err)
		}
		result.History = append(result.History, contracts.VisitResult{Invocation: invocation, Result: output})
		// Feedback follows the edge just taken; named outputs retain their latest
		// completed visit without replacing the separate chronological result history.
		state.Incoming = output
		state.Outputs[step.ID] = output
		next, ok = step.Routes[output.Outcome]
		if !ok {
			return result, fmt.Errorf("step %s has no route for %s", step.ID, output.Outcome)
		}
	}
	result.Outcome = strings.TrimPrefix(next, contracts.TerminalRoutePrefix)
	progress.Stage = contracts.ProgressStageCompleted
	return result, nil
}
