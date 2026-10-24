package orchestrator

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const agentHeartbeatTimeout = time.Minute

// executeCodeVisit completes one configured visit with independent phase retries.
func executeCodeVisit(ctx workflow.Context, step definition.Step, operation operations.Contract, options workflow.ActivityOptions, inv execution.Invocation, input any, owner string) (execution.StepResult, error) {
	var output execution.StepResult
	request, err := prepareCodeVisitInput(inv, owner, input)
	if err != nil {
		return output, err
	}
	checkout := request.checkout
	id := checkout.Workspace
	call := func(phase, name string, arg, out any) error {
		phaseOptions := options
		phaseOptions.ActivityID = fmt.Sprintf("%s/%d/%s", inv.StepID, inv.Visit, phase)
		phaseOptions.HeartbeatTimeout = 0
		if phase == workspace.PhaseAgent {
			phaseOptions.HeartbeatTimeout = agentHeartbeatTimeout
		}
		return workflow.ExecuteActivity(workflow.WithActivityOptions(ctx, phaseOptions), name, arg).Get(ctx, out)
	}
	var prepared gitops.CheckoutResult
	if err := call(workspace.PhaseCheckout, gitops.CheckoutActivity, checkout, &prepared); err != nil {
		return output, err
	}
	if prepared.Outcome != gitops.OutcomeCompleted || prepared.Workspace != id || prepared.Candidate.Repository == "" || prepared.Candidate.BaseCommit == "" || prepared.Candidate.Commit == "" || !gitops.ValidBranch(prepared.Candidate.WorkingBranch) {
		return output, fmt.Errorf("invalid preparation result")
	}
	if checkout.Candidate != nil && *checkout.Candidate != prepared.Candidate {
		return output, fmt.Errorf("preparation changed candidate")
	}
	if checkout.Repository != "" && (prepared.Candidate.Repository != checkout.Repository || prepared.Candidate.WorkingBranch != checkout.WorkingBranch) {
		return output, fmt.Errorf("preparation changed repository or branch")
	}
	input = request.bindAgent(prepared.Candidate)
	var raw json.RawMessage
	if err := call(workspace.PhaseAgent, operation.Activity, input, &raw); err != nil {
		return output, err
	}
	output, err = operations.DecodeActivityResult(operation, raw)
	if err != nil {
		return output, err
	}
	var title, summary, feedback string
	for _, field := range []struct {
		key         string
		destination *string
	}{
		{operations.FieldCommitTitle, &title}, {operations.FieldSummary, &summary}, {operations.FieldFeedback, &feedback},
	} {
		if raw, ok := output.Exports[field.key]; ok {
			if err := json.Unmarshal(raw, field.destination); err != nil {
				return output, err
			}
		}
	}
	message, err := gitops.FormatCommitMessage(title, summary, feedback)
	if err != nil {
		return output, temporal.NewNonRetryableApplicationError(err.Error(), gitops.ValidationErrorType, nil)
	}
	var committed gitops.CommitResult
	if err := call(workspace.PhaseCommit, gitops.CommitWorkspaceActivity, gitops.CommitInput{Invocation: workspace.PhaseInvocation(inv, workspace.PhaseCommit), Workspace: id, CommitMessage: message}, &committed); err != nil {
		return output, err
	}
	c := committed.Candidate
	if committed.Outcome != gitops.OutcomeCompleted || c.Commit == "" || c.Repository != prepared.Candidate.Repository || c.BaseCommit != prepared.Candidate.BaseCommit || c.WorkingBranch != prepared.Candidate.WorkingBranch {
		return output, fmt.Errorf("commit result does not match prepared source")
	}
	var pushed gitops.PushResult
	if err := call(workspace.PhasePush, gitops.PushCandidateActivity, gitops.PushInput{Invocation: workspace.PhaseInvocation(inv, workspace.PhasePush), Workspace: id, Candidate: c}, &pushed); err != nil {
		return output, err
	}
	if pushed.Outcome != gitops.OutcomeCompleted || pushed.Repository != c.Repository || pushed.Commit != c.Commit || pushed.WorkingBranch != c.WorkingBranch {
		return output, fmt.Errorf("push result does not match committed candidate")
	}
	return operations.CompleteCodeResult(operation, output, c)
}

// codeVisitInput keeps the source request and typed agent binding together.
type codeVisitInput struct {
	checkout  gitops.CheckoutInput
	bindAgent func(gitops.CandidateRef) any
}

func prepareCodeVisitInput(inv execution.Invocation, owner string, input any) (codeVisitInput, error) {
	id := workspace.For(inv, owner)
	request := codeVisitInput{checkout: gitops.CheckoutInput{Invocation: workspace.PhaseInvocation(inv, workspace.PhaseCheckout), Workspace: id}}
	switch v := input.(type) {
	case agent.ImplementationInput:
		request.checkout.Repository, request.checkout.BaseBranch, request.checkout.WorkingBranch, request.checkout.Candidate = v.Repository, v.BaseBranch, v.WorkingBranch, v.Candidate
		v.Invocation, v.Workspace = inv, id
		request.bindAgent = func(source gitops.CandidateRef) any { v.Candidate = &source; return v }
	case agent.AgentReviewInput:
		request.checkout.Candidate = v.Candidate
		v.Invocation, v.Workspace = inv, id
		request.bindAgent = func(source gitops.CandidateRef) any { v.Candidate = &source; return v }
	default:
		return request, fmt.Errorf("unsupported code visit input %T", input)
	}
	return request, nil
}
