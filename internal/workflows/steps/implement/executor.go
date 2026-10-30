package implement

import (
	"fmt"

	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Executor schedules the activities that complete a configured implementation step.
type Executor struct{}

// Execute binds the resolved input and executes the owning step's activity sequence.
func (Executor) Execute(ctx workflow.Context, r steps.ExecutionRequest) (steps.Result, error) {
	input, ok := r.Input.(Input)
	if !ok {
		return steps.Result{}, fmt.Errorf("unexpected implement input %T", r.Input)
	}
	input.Invocation = r.Invocation
	input.Runtime = r.Runtime
	input.Workspace = workspace.For(r.Invocation, r.WorkspaceOwner)
	checkout := codevisit.CheckoutInput{Invocation: workspace.PhaseInvocation(r.Invocation, workspace.PhaseCheckout), Workspace: input.Workspace, Candidate: input.Candidate}
	checkout.Repository, checkout.BaseBranch, checkout.WorkingBranch = input.Repository, input.BaseBranch, input.WorkingBranch
	answer := answerDescriptor()
	return codevisit.Execute(ctx, r, codevisit.Plan{CommitMessage: publicationMessage, Checkout: checkout, Activity: ActivityName,
		BindAgent:    func(candidate codevisit.CandidateRef) any { input.Candidate = &candidate; return input },
		DecodeAnswer: answer.DecodeResult,
		Complete: func(answer steps.Result, candidate codevisit.CandidateRef) (steps.Result, error) {
			return codevisit.Complete(Descriptor(), answer, candidate)
		},
	})
}

func publicationMessage(answer steps.Result) (string, error) {
	raw, err := steps.EncodeResult(answer)
	if err != nil {
		return "", err
	}
	var result Result
	if err := steps.Decode(raw, &result); err != nil {
		return "", err
	}
	return codevisit.FormatCommitMessage(result.CommitTitle, result.Summary, "")
}
