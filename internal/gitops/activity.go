package gitops

import (
	"context"
	"errors"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"go.temporal.io/sdk/temporal"
)

// Activities adapts leased Git work and durable receipts to Temporal activities.
type Activities struct {
	Workspaces *workspace.Manager
	Artifacts  *artifact.Store
	Client     *Client
}

func (a *Activities) acquire(ctx context.Context, inv contracts.Invocation, id contracts.WorkspaceID, phase string) (*workspace.Lease, error) {
	if err := id.ValidateFor(inv, a.Workspaces.Owner(), phase); err != nil {
		return nil, activityError(invalid("%v", err))
	}
	return a.Workspaces.Acquire(ctx, id)
}

func activityError(err error) error {
	var validation *contracts.GitValidationError
	if errors.As(err, &validation) {
		return temporal.NewNonRetryableApplicationError(validation.Error(), contracts.GitValidationErrorType, nil)
	}
	return err
}

// Checkout prepares one pinned source for the configured visit.
func (a *Activities) Checkout(ctx context.Context, input contracts.CheckoutInput) (contracts.CheckoutResult, error) {
	var result contracts.CheckoutResult
	if err := validateCheckoutInput(input); err != nil {
		return result, activityError(err)
	}
	lease, err := a.acquire(ctx, input.Invocation, input.Workspace, contracts.PhaseCheckout)
	if err != nil {
		return result, err
	}
	defer lease.Close()
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	result, err = a.Client.prepare(ctx, input, digest, lease)
	if err != nil {
		return result, activityError(err)
	}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}

// Commit completes the accepted edits without rerunning the agent.
func (a *Activities) Commit(ctx context.Context, input contracts.CommitInput) (contracts.CommitResult, error) {
	lease, err := a.acquire(ctx, input.Invocation, input.Workspace, contracts.PhaseCommit)
	if err != nil {
		return contracts.CommitResult{}, err
	}
	defer lease.Close()
	result, err := a.Client.commit(ctx, input, lease)
	return result, activityError(err)
}

// Push checks local identity before reusing a receipt or reconciling publication.
func (a *Activities) Push(ctx context.Context, input contracts.PushInput) (contracts.PushResult, error) {
	var result contracts.PushResult
	lease, err := a.acquire(ctx, input.Invocation, input.Workspace, contracts.PhasePush)
	if err != nil {
		return result, err
	}
	defer lease.Close()
	if err := a.Client.validatePush(input, lease); err != nil {
		return result, activityError(err)
	}
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Artifacts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil || found {
		return result, err
	}
	result, err = a.Client.push(ctx, input, lease)
	if err != nil {
		return result, activityError(err)
	}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}
