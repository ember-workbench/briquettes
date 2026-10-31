package orchestrator

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
)

const (
	workspaceManagerActivityTimeout = 5 * time.Minute
	workspaceManagerScheduleTimeout = 30 * time.Minute
	// Identity, setup, save and cleanup each have a bounded scheduling budget.
	workspaceSessionManagementBudget = 4 * workspaceManagerScheduleTimeout
)

// Workflow interprets the frozen serial graph using Temporal’s deterministic APIs.
// It performs no file, Git, network, or model work: those effects belong to
// activities. Retry attempts and polling do not consume additional graph visits.
func (o *Orchestrator) Workflow(ctx workflow.Context, snapshot executionmodel.Snapshot) (executionmodel.Result, error) {
	result := executionmodel.Result{}
	selectedWorkflow := snapshot.Request.Workflow
	if selectedWorkflow == "" {
		selectedWorkflow = snapshot.Definition.Name
	}
	progress := executionmodel.Progress{Workflow: selectedWorkflow, Digest: snapshot.Digest, Stage: executionmodel.ProgressStageQueued}
	if err := workflow.SetQueryHandler(ctx, StatusQuery, func() (executionmodel.Progress, error) { return progress, nil }); err != nil {
		return result, err
	}
	run, cancel := workflow.WithCancel(ctx)
	defer cancel()
	savedWorkspaces := map[string]workspaceflow.CopyRef{}
	steps := map[string]definition.Step{}
	for _, step := range snapshot.Definition.Steps {
		steps[step.ID] = step
	}
	visits := map[string]int{}
	localWorkspaces := map[string][]string{}
	for name, ref := range snapshot.Definition.Workspaces {
		localWorkspaces[ref.Worker] = append(localWorkspaces[ref.Worker], name)
	}
	for worker := range localWorkspaces {
		slices.Sort(localWorkspaces[worker])
	}
	state := stepcontract.BindingState{Workflow: snapshot.Request.Workflow, Inputs: snapshot.Inputs, Outputs: map[string]stepcontract.Result{}}
	next := snapshot.Definition.Start
	for !strings.HasPrefix(next, definition.TerminalRoutePrefix) {
		step, ok := steps[next]
		if !ok {
			return result, fmt.Errorf("unknown step %q", next)
		}
		policy := definition.EffectivePolicy(snapshot.Definition.Defaults, step.StepPolicy)
		if visits[step.ID] >= policy.MaxVisits {
			next = policy.OnLimit
			result.Outcome = strings.TrimPrefix(next, definition.TerminalRoutePrefix)
			progress.Stage = executionmodel.ProgressStageFailed
			return result, temporal.NewNonRetryableApplicationError(
				fmt.Sprintf("step %s exhausted max_visits=%d (limit outcome %s)", step.ID, policy.MaxVisits, result.Outcome),
				VisitLimitErrorType, nil,
				VisitLimitDetails{StepID: step.ID, MaxVisits: policy.MaxVisits, Outcome: result.Outcome, LastResult: state.Incoming},
			)
		}
		visits[step.ID]++
		invocation := stepcontract.Invocation{ExecutionID: snapshot.ExecutionID, StepID: step.ID, Visit: visits[step.ID], WorkerID: step.Worker, WorkerRevision: snapshot.Workers[step.Worker].Revision, WorkflowDigest: snapshot.Digest}
		progress.Step, progress.Worker, progress.Visit, progress.Stage = step.ID, step.Worker, invocation.Visit, executionmodel.ProgressStageRunning

		worker := snapshot.Workers[step.Worker]
		var output stepcontract.Result
		var err error
		if step.Workspace != "" {
			creationTimeout, parseErr := time.ParseDuration(policy.ScheduleTimeout)
			if parseErr != nil {
				return result, parseErr
			}
			request := workspaceflow.Request{
				Setup:          workspaceflow.SetupInput{Invocation: invocation, Group: worker.WorkspaceGroup, Names: localWorkspaces[step.Worker]},
				ActivityID:     stepcontract.ActivityID(invocation, "1"),
				WorkerQueue:    worker.Queue,
				SessionOptions: workflow.SessionOptions{CreationTimeout: creationTimeout, ExecutionTimeout: creationTimeout + workspaceSessionManagementBudget},
				ManagerOptions: workflow.ActivityOptions{TaskQueue: o.managerQueue, StartToCloseTimeout: workspaceManagerActivityTimeout, ScheduleToCloseTimeout: workspaceManagerScheduleTimeout},
			}
			if saved, ok := savedWorkspaces[worker.WorkspaceGroup]; ok {
				request.Setup.Source = &saved
			}
			managed, managedErr := workspaceflow.ExecuteSession(run, request, func(pinned workflow.Context, _ workspaceflow.Target) (stepcontract.Result, error) {
				return o.executeStep(pinned, step, policy, invocation, state, worker, snapshot.AgentSettings[step.ID], localWorkspaces[step.Worker])
			})
			output, err = managed.Output, managedErr
			if err == nil {
				savedWorkspaces[worker.WorkspaceGroup] = managed.Saved
			}
		} else {
			output, err = o.executeStep(run, step, policy, invocation, state, worker, snapshot.AgentSettings[step.ID], localWorkspaces[step.Worker])
		}

		if err != nil {
			progress.Stage = executionmodel.ProgressStageFailed
			return result, fmt.Errorf("step %s visit %d: %w", step.ID, invocation.Visit, err)
		}
		result.Visits = append(result.Visits, stepcontract.VisitResult{Invocation: invocation, Result: output})
		// Feedback follows the edge just taken; named outputs retain their latest
		// completed visit without replacing the separate chronological result events.
		state.Incoming = output
		state.Outputs[step.ID] = output
		next, ok = step.Routes[output.Outcome]
		if !ok {
			return result, fmt.Errorf("step %s has no route for %s", step.ID, output.Outcome)
		}
	}
	result.Outcome = strings.TrimPrefix(next, definition.TerminalRoutePrefix)
	progress.Stage = executionmodel.ProgressStageCompleted
	return result, nil
}
