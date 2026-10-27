package orchestrator

import (
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/operations"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// Workflow interprets the frozen serial graph using Temporal’s deterministic APIs.
// It performs no file, Git, network, or model work: those effects belong to
// activities. Retry attempts and polling do not consume additional graph visits.
func Workflow(ctx workflow.Context, snapshot definition.Execution) (execution.Result, error) {
	result := execution.Result{}
	selectedWorkflow := snapshot.Request.Workflow
	if selectedWorkflow == "" {
		selectedWorkflow = snapshot.Definition.Name
	}
	progress := execution.Progress{Workflow: selectedWorkflow, Digest: snapshot.Digest, Stage: execution.ProgressStageQueued}
	if err := workflow.SetQueryHandler(ctx, StatusQuery, func() (execution.Progress, error) { return progress, nil }); err != nil {
		return result, err
	}
	steps := map[string]definition.Step{}
	for _, step := range snapshot.Definition.Steps {
		steps[step.ID] = step
	}
	visits := map[string]int{}
	state := operations.BindingState{Workflow: snapshot.Request.Workflow, Inputs: snapshot.Inputs, Outputs: map[string]execution.StepResult{}}
	next := snapshot.Definition.Start
	for !strings.HasPrefix(next, definition.TerminalRoutePrefix) {
		step, ok := steps[next]
		if !ok {
			return result, fmt.Errorf("unknown step %q", next)
		}
		policy := definition.EffectivePolicy(snapshot.Definition.Defaults, step.StepPolicy)
		if visits[step.ID] >= policy.MaxVisits {
			next = policy.OnLimit
			if workflow.GetVersion(ctx, visitLimitFailureChangeID, workflow.DefaultVersion, visitLimitFailureVersion) != workflow.DefaultVersion {
				result.Outcome = strings.TrimPrefix(next, definition.TerminalRoutePrefix)
				progress.Stage = execution.ProgressStageFailed
				return result, temporal.NewNonRetryableApplicationError(
					fmt.Sprintf("step %s exhausted max_visits=%d (limit outcome %s)", step.ID, policy.MaxVisits, result.Outcome),
					VisitLimitErrorType, nil,
					VisitLimitDetails{StepID: step.ID, MaxVisits: policy.MaxVisits, Outcome: result.Outcome, LastResult: state.Incoming},
				)
			}
			break
		}
		visits[step.ID]++
		invocation := execution.Invocation{RunID: snapshot.RunID, StepID: step.ID, Visit: visits[step.ID], WorkerID: step.Worker, WorkerRevision: snapshot.Workers[step.Worker].Revision, WorkflowDigest: snapshot.Digest}
		progress.Step, progress.Worker, progress.Visit, progress.Stage = step.ID, step.Worker, invocation.Visit, execution.ProgressStageRunning
		output, err := executeStep(ctx, step, policy, invocation, state, snapshot.Workers[step.Worker], snapshot.AgentSettings[step.ID])
		if err != nil {
			progress.Stage = execution.ProgressStageFailed
			return result, fmt.Errorf("step %s visit %d: %w", step.ID, invocation.Visit, err)
		}
		result.History = append(result.History, execution.VisitResult{Invocation: invocation, Result: output})
		// Feedback follows the edge just taken; named outputs retain their latest
		// completed visit without replacing the separate chronological result history.
		state.Incoming = output
		state.Outputs[step.ID] = output
		next, ok = step.Routes[output.Outcome]
		if !ok {
			return result, fmt.Errorf("step %s has no route for %s", step.ID, output.Outcome)
		}
	}
	result.Outcome = strings.TrimPrefix(next, definition.TerminalRoutePrefix)
	progress.Stage = execution.ProgressStageCompleted
	return result, nil
}
