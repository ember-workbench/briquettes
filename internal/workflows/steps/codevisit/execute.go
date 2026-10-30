// Package codevisit owns candidate preparation, publication and recovery for
// code-producing workflow steps, including their shared Temporal phase sequence.
package codevisit

import (
	"encoding/json"
	"fmt"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/internal/scheduling"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/ember-workbench/briquettes/pkg/git"
)

// HeartbeatTimeout bounds missing heartbeats during the agent phase.
const HeartbeatTimeout = time.Minute
const fieldCandidate = "candidate"
const fieldWorkingBranch = "working_branch"
const fieldOutcome = "outcome"

// Plan supplies the owning step's binding, answer validation and publication callbacks.
type Plan struct {
	Checkout      CheckoutInput
	Activity      string
	BindAgent     func(CandidateRef) any
	DecodeAnswer  func(json.RawMessage) (steps.Result, error)
	Complete      func(steps.Result, CandidateRef) (steps.Result, error)
	CommitMessage func(steps.Result) (string, error)
}

// Execute runs checkout, agent, commit and push with independent activity retry boundaries.
func Execute(ctx workflow.Context, request steps.ExecutionRequest, plan Plan) (steps.Result, error) {
	if plan.CommitMessage == nil {
		return steps.Result{}, fmt.Errorf("publication message builder is required")
	}
	var output steps.Result
	var err error
	checkout := plan.Checkout
	options := scheduling.Options(request, "", 0)
	id := checkout.Workspace
	call := func(phase, name string, arg, out any) error {
		phaseOptions := options
		phaseOptions.ActivityID = steps.ActivityID(request.Invocation, phase)
		phaseOptions.HeartbeatTimeout = 0
		if phase == workspace.PhaseAgent {
			phaseOptions.HeartbeatTimeout = HeartbeatTimeout
		}
		return workflow.ExecuteActivity(workflow.WithActivityOptions(ctx, phaseOptions), name, arg).Get(ctx, out)
	}
	var prepared CheckoutResult
	if err := call(workspace.PhaseCheckout, CheckoutActivity, checkout, &prepared); err != nil {
		return output, err
	}
	if prepared.Outcome != OutcomeCompleted || prepared.Workspace != id || prepared.Candidate.Repository == "" || prepared.Candidate.BaseCommit == "" || prepared.Candidate.Commit == "" || !git.ValidBranch(prepared.Candidate.WorkingBranch) {
		return output, fmt.Errorf("invalid preparation result")
	}
	if checkout.Candidate != nil && *checkout.Candidate != prepared.Candidate {
		return output, fmt.Errorf("preparation changed candidate")
	}
	if checkout.Repository != "" && (prepared.Candidate.Repository != checkout.Repository || prepared.Candidate.WorkingBranch != checkout.WorkingBranch) {
		return output, fmt.Errorf("preparation changed repository or branch")
	}
	input := plan.BindAgent(prepared.Candidate)
	var raw json.RawMessage
	if err := call(workspace.PhaseAgent, plan.Activity, input, &raw); err != nil {
		return output, err
	}
	output, err = plan.DecodeAnswer(raw)
	if err != nil {
		return output, err
	}
	message, err := plan.CommitMessage(output)
	if err != nil {
		return output, temporal.NewNonRetryableApplicationError(err.Error(), ValidationErrorType, nil)
	}
	var committed CommitResult
	if err := call(workspace.PhaseCommit, CommitWorkspaceActivity, CommitInput{Invocation: workspace.PhaseInvocation(request.Invocation, workspace.PhaseCommit), Workspace: id, CommitMessage: message}, &committed); err != nil {
		return output, err
	}
	c := committed.Candidate
	if committed.Outcome != OutcomeCompleted || c.Commit == "" || c.Repository != prepared.Candidate.Repository || c.BaseCommit != prepared.Candidate.BaseCommit || c.WorkingBranch != prepared.Candidate.WorkingBranch {
		return output, fmt.Errorf("commit result does not match prepared source")
	}
	var pushed PushResult
	if err := call(workspace.PhasePush, PushCandidateActivity, PushInput{Invocation: workspace.PhaseInvocation(request.Invocation, workspace.PhasePush), Workspace: id, Candidate: c}, &pushed); err != nil {
		return output, err
	}
	if pushed.Outcome != OutcomeCompleted || pushed.Repository != c.Repository || pushed.Commit != c.Commit || pushed.WorkingBranch != c.WorkingBranch {
		return output, fmt.Errorf("push result does not match committed candidate")
	}
	return plan.Complete(output, c)
}

// Complete adds a published candidate to an accepted answer and validates the final contract.
func Complete(d steps.Descriptor, answer steps.Result, candidate CandidateRef) (steps.Result, error) {
	fields := map[string]json.RawMessage{}
	for name, value := range answer.Exports {
		fields[name] = value
	}
	fields[fieldCandidate], _ = json.Marshal(candidate)
	fields[fieldWorkingBranch], _ = json.Marshal(candidate.WorkingBranch)
	fields[fieldOutcome], _ = json.Marshal(answer.Outcome)
	raw, err := json.Marshal(fields)
	if err != nil {
		return steps.Result{}, err
	}
	return d.DecodeResult(raw)
}
