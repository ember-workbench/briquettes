package orchestrator

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/operations"
	"go.temporal.io/sdk/workflow"
)

const agentHeartbeatTimeout = time.Minute

// executeCodeVisit completes one configured visit with independent phase retries.
func executeCodeVisit(ctx workflow.Context, step contracts.Step, options workflow.ActivityOptions, inv contracts.Invocation, input any, owner string) (contracts.StepResult, error) {
	var output contracts.StepResult
	id := contracts.WorkspaceFor(inv, owner)
	checkout := contracts.CheckoutInput{Invocation: contracts.PhaseInvocation(inv, contracts.PhaseCheckout), Workspace: id}
	var activityName string
	switch v := input.(type) {
	case contracts.ImplementationInput:
		checkout.Repository, checkout.BaseBranch, checkout.WorkingBranch, checkout.Candidate = v.Repository, v.BaseBranch, v.WorkingBranch, v.Candidate
		activityName = contracts.ImplementActivity
	case contracts.AgentReviewInput:
		checkout.Candidate = v.Candidate
		activityName = contracts.AgentReviewActivity
	default:
		return output, fmt.Errorf("unsupported code visit input %T", input)
	}
	call := func(phase, name string, arg, out any) error {
		phaseOptions := options
		phaseOptions.ActivityID = fmt.Sprintf("%s/%d/%s", inv.StepID, inv.Visit, phase)
		phaseOptions.HeartbeatTimeout = 0
		if phase == contracts.PhaseAgent {
			phaseOptions.HeartbeatTimeout = agentHeartbeatTimeout
		}
		return workflow.ExecuteActivity(workflow.WithActivityOptions(ctx, phaseOptions), name, arg).Get(ctx, out)
	}
	var prepared contracts.CheckoutResult
	if err := call(contracts.PhaseCheckout, contracts.CheckoutActivity, checkout, &prepared); err != nil {
		return output, err
	}
	if prepared.Outcome != contracts.OutcomeCompleted || prepared.Workspace != id || prepared.Candidate.Repository == "" || prepared.Candidate.BaseCommit == "" || prepared.Candidate.Commit == "" || !contracts.ValidBranch(prepared.Candidate.WorkingBranch) {
		return output, fmt.Errorf("invalid preparation result")
	}
	if checkout.Candidate != nil && *checkout.Candidate != prepared.Candidate {
		return output, fmt.Errorf("preparation changed candidate")
	}
	if checkout.Repository != "" && (prepared.Candidate.Repository != checkout.Repository || prepared.Candidate.WorkingBranch != checkout.WorkingBranch) {
		return output, fmt.Errorf("preparation changed repository or branch")
	}
	switch v := input.(type) {
	case contracts.ImplementationInput:
		v.Invocation = inv
		v.Workspace = id
		v.Candidate = &prepared.Candidate
		input = v
	case contracts.AgentReviewInput:
		v.Invocation = inv
		v.Workspace = id
		v.Candidate = &prepared.Candidate
		input = v
	}
	var raw json.RawMessage
	if err := call(contracts.PhaseAgent, activityName, input, &raw); err != nil {
		return output, err
	}
	var err error
	output, err = operations.DecodeActivityResult(step, raw)
	if err != nil {
		return output, err
	}
	var message string
	if err := json.Unmarshal(output.Exports[contracts.FieldCommitMessage], &message); err != nil {
		return output, err
	}
	if err := gitops.ValidateCommitMessage(message); err != nil {
		return output, err
	}
	var committed contracts.CommitResult
	if err := call(contracts.PhaseCommit, contracts.CommitWorkspaceActivity, contracts.CommitInput{Invocation: contracts.PhaseInvocation(inv, contracts.PhaseCommit), Workspace: id, CommitMessage: message}, &committed); err != nil {
		return output, err
	}
	c := committed.Candidate
	if committed.Outcome != contracts.OutcomeCompleted || c.Commit == "" || c.Repository != prepared.Candidate.Repository || c.BaseCommit != prepared.Candidate.BaseCommit || c.WorkingBranch != prepared.Candidate.WorkingBranch {
		return output, fmt.Errorf("commit result does not match prepared source")
	}
	var pushed contracts.PushResult
	if err := call(contracts.PhasePush, contracts.PushCandidateActivity, contracts.PushInput{Invocation: contracts.PhaseInvocation(inv, contracts.PhasePush), Workspace: id, Candidate: c}, &pushed); err != nil {
		return output, err
	}
	if pushed.Outcome != contracts.OutcomeCompleted || pushed.Repository != c.Repository || pushed.Commit != c.Commit || pushed.WorkingBranch != c.WorkingBranch {
		return output, fmt.Errorf("push result does not match committed candidate")
	}
	output.Exports[contracts.FieldCandidate], _ = json.Marshal(c)
	output.Exports[contracts.FieldWorkingBranch], _ = json.Marshal(c.WorkingBranch)
	return output, nil
}
