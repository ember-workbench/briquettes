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

func (a *Activities) acquire(ctx context.Context, inv stepcontract.Invocation, id workspace.ID) (*workspace.Lease, error) {
	if err := id.ValidateFor(inv, a.Workspaces.Group()); err != nil {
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

// Checkout prepares or explicitly refreshes a named workspace.
func (a *Activities) Checkout(ctx context.Context, input CheckoutInput) (CheckoutResult, error) {
	var result CheckoutResult
	if err := validateCheckoutInput(input); err != nil {
		return result, activityError(err)
	}
	if input.SourceWorkspace != "" && input.Source == nil {
		return result, activityError(invalid("unresolved source workspace"))
	}
	if input.Source != nil {
		if err := input.Source.ValidateFor(input.Invocation, a.Workspaces.Group()); err != nil {
			return result, activityError(err)
		}
		if *input.Source == input.Workspace {
			return result, activityError(invalid("source and destination workspaces must differ"))
		}
	}
	if err := input.Workspace.ValidateFor(input.Invocation, a.Workspaces.Group()); err != nil {
		return result, activityError(err)
	}
	lease, err := a.Workspaces.Acquire(ctx, input.Workspace)
	if err != nil {
		return result, err
	}
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Receipts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil {
		return result, err
	} else if found {
		if _, err := a.Client.CurrentCandidate(ctx, lease); err != nil {
			return result, activityError(err)
		}
		return result, nil
	}
	var source *workspace.Lease
	if input.Source != nil {
		source, err = a.Workspaces.Acquire(ctx, *input.Source)
		if err != nil {
			return result, err
		}
		defer func(close func() error) { _ = close() }(source.Close) // Best-effort cleanup.
	}
	result, err = a.Client.prepare(ctx, input, digest, lease, source)
	if err != nil {
		return result, activityError(err)
	}
	return result, a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result)
}

// Commit completes the accepted edits without rerunning the agent.
func (a *Activities) Commit(ctx context.Context, input CommitInput) (CommitResult, error) {
	var result CommitResult
	if err := input.Workspace.ValidateFor(input.Invocation, a.Workspaces.Group()); err != nil {
		return result, activityError(err)
	}
	lease, err := a.Workspaces.Acquire(ctx, input.Workspace)
	if err != nil {
		return result, err
	}
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	if _, err := readState(lease.Path()); err != nil {
		return result, err
	}
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Receipts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil {
		return result, err
	} else if found {
		if _, err := a.Client.CurrentCandidate(ctx, lease); err != nil {
			return result, activityError(err)
		}
		return result, nil
	}
	result, err = a.Client.commit(ctx, input, lease)
	if err != nil {
		return result, activityError(err)
	}
	return result, a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result)
}

// Push checks local identity before reusing a receipt or reconciling publication.
func (a *Activities) Push(ctx context.Context, input PushInput) (PushResult, error) {
	var result PushResult
	lease, err := a.acquire(ctx, input.Invocation, input.Workspace)
	if err != nil {
		return result, err
	}
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	if _, err := a.Client.CurrentCandidate(ctx, lease); err != nil {
		return result, activityError(err)
	}
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Receipts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil || found {
		return result, err
	}
	if err := a.Client.validatePush(input, lease); err != nil {
		return result, activityError(err)
	}
	result, err = a.Client.push(ctx, input, lease)
	if err != nil {
		return result, activityError(err)
	}
	return result, a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result)
}
