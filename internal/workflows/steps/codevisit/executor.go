package codevisit

import (
	"fmt"
	"slices"

	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/internal/scheduling"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

type PrepareExecutor struct{}
type CommitExecutor struct{}
type PushExecutor struct{}

func (PrepareExecutor) Execute(ctx workflow.Context, r steps.ExecutionRequest) (steps.Result, error) {
	input, ok := r.Input.(CheckoutInput)
	if !ok {
		return steps.Result{}, fmt.Errorf("unexpected preparation input %T", r.Input)
	}
	input.Invocation = r.Invocation
	input.Workspace = workspace.For(r.Invocation, r.WorkspaceGroup, r.WorkspaceName)
	if input.SourceWorkspace != "" {
		if !slices.Contains(r.LocalWorkspaces, input.SourceWorkspace) || input.SourceWorkspace == r.WorkspaceName {
			return steps.Result{}, fmt.Errorf("source workspace must be a different directory on the same worker")
		}
		ref := workspace.For(r.Invocation, r.WorkspaceGroup, input.SourceWorkspace)
		input.Source = &ref
	}
	return scheduling.Execute(ctx, r, CheckoutActivity, input, PrepareDescriptor(), 0)
}

func (CommitExecutor) Execute(ctx workflow.Context, r steps.ExecutionRequest) (steps.Result, error) {
	input, ok := r.Input.(CommitInput)
	if !ok {
		return steps.Result{}, fmt.Errorf("unexpected commit input %T", r.Input)
	}
	input.Invocation = r.Invocation
	input.Workspace = workspace.For(r.Invocation, r.WorkspaceGroup, r.WorkspaceName)
	return scheduling.Execute(ctx, r, CommitWorkspaceActivity, input, CommitDescriptor(), 0)
}

func (PushExecutor) Execute(ctx workflow.Context, r steps.ExecutionRequest) (steps.Result, error) {
	input, ok := r.Input.(PushInput)
	if !ok {
		return steps.Result{}, fmt.Errorf("unexpected push input %T", r.Input)
	}
	input.Invocation = r.Invocation
	input.Workspace = workspace.For(r.Invocation, r.WorkspaceGroup, r.WorkspaceName)
	return scheduling.Execute(ctx, r, PushCandidateActivity, input, PushDescriptor(), 0)
}
