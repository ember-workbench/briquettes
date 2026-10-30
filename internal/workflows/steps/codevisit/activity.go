package codevisit

import (
	"context"
	"errors"

	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/artifact"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// ReceiptStore loads and saves Git phase results for an invocation and exact input digest.
type ReceiptStore interface {
	LoadReceipt(context.Context, stepcontract.Invocation, string, any) (bool, error)
	SaveReceipt(context.Context, stepcontract.Invocation, string, any) error
}

// Activities adapts leased Git work and durable receipts to Temporal activities.
type Activities struct {
	Workspaces *workspace.Manager
	Receipts   ReceiptStore
	Client     *Client
}

func (a *Activities) acquire(ctx context.Context, inv stepcontract.Invocation, id workspace.ID, phase string) (*workspace.Lease, error) {
	if err := id.ValidateFor(inv, a.Workspaces.Owner(), phase); err != nil {
		return nil, activityError(invalid("%v", err))
	}
	return a.Workspaces.Acquire(ctx, id)
}

func activityError(err error) error {
	var validation *ValidationError
	if errors.As(err, &validation) {
		return temporal.NewNonRetryableApplicationError(validation.Error(), ValidationErrorType, nil)
	}
	return err
}

// Checkout prepares one pinned source for the configured visit.
func (a *Activities) Checkout(ctx context.Context, input CheckoutInput) (CheckoutResult, error) {
	var result CheckoutResult
	if err := validateCheckoutInput(input); err != nil {
		return result, activityError(err)
	}
	lease, err := a.acquire(ctx, input.Invocation, input.Workspace, workspace.PhaseCheckout)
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
	return result, a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result)
}

// Commit completes the accepted edits without rerunning the agent.
func (a *Activities) Commit(ctx context.Context, input CommitInput) (CommitResult, error) {
	lease, err := a.acquire(ctx, input.Invocation, input.Workspace, workspace.PhaseCommit)
	if err != nil {
		return CommitResult{}, err
	}
	defer lease.Close()
	result, err := a.Client.commit(ctx, input, lease)
	return result, activityError(err)
}

// Push checks local identity before reusing a receipt or reconciling publication.
func (a *Activities) Push(ctx context.Context, input PushInput) (PushResult, error) {
	var result PushResult
	lease, err := a.acquire(ctx, input.Invocation, input.Workspace, workspace.PhasePush)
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
	if found, err := a.Receipts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil || found {
		return result, err
	}
	result, err = a.Client.push(ctx, input, lease)
	if err != nil {
		return result, activityError(err)
	}
	return result, a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result)
}
