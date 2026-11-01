package implement

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Implement accepts a durable agent answer and leaves edits for the workflow's
// independently retried mechanical commit and push activities.
func (a *Activities) Implement(ctx context.Context, input Input) (Result, error) {
	var result Result
	if err := ValidateTaskTitle(input.TaskTitle); err != nil {
		return result, err
	}
	notes := ""
	lease, err := a.acquire(ctx, input)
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
		if _, err := a.Checkouts.CurrentCandidate(ctx, lease); err != nil {
			return result, err
		}
		return result, nil
	}
	if input.Candidate == nil {
		candidate, err := a.Checkouts.CurrentCandidate(ctx, lease)
		if err != nil {
			return result, err
		}
		input.Candidate = &candidate
	}
	if err := validateSource(input); err != nil {
		return result, temporal.NewNonRetryableApplicationError(err.Error(), codevisit.ValidationErrorType, nil)
	}
	if err := a.verifyCheckout(ctx, *input.Candidate, lease); err != nil {
		return result, err
	}
	// Preserve answer acceptance independently of the completion receipt store.
	accepted, err := artifact.New(filepath.Join(lease.Dir(), acceptedDirectory))
	if err != nil {
		return result, err
	}
	var answer struct {
		Code        string `json:"code"`
		Summary     string `json:"summary"`
		CommitTitle string `json:"commit_title"`
	}
	found, err := accepted.LoadReceipt(ctx, input.Invocation, digest, &answer)
	if err != nil {
		return result, err
	}
	if !found {
		call := agentinvocation.Call{
			Invocation:   input.Invocation,
			Runtime:      input.Runtime,
			Input:        input,
			Prompt:       BuildPrompt(input, lease.Path(), notes),
			Schema:       ResponseSchema(),
			Conversation: input.Conversation,
		}
		err = a.Agent.Invoke(ctx, lease, call, func(response string) error {
			if err := DecodeResponse(response, &answer); err != nil {
				return err
			}
			if err := ValidateCode(answer.Code, OutcomeCompleted); err != nil {
				return err
			}
			if err := ValidateSummary(answer.Summary); err != nil {
				return err
			}
			if codevisit.ValidateCommitTitle(answer.CommitTitle) != nil {
				return fmt.Errorf("agent must return a summary and valid commit_title")
			}
			return accepted.SaveReceipt(ctx, input.Invocation, digest, answer)
		})
		if err != nil {
			return result, err
		}
	}
	if err := ValidateCode(answer.Code, OutcomeCompleted); err != nil {
		return result, err
	}
	result = Result{Workspace: input.Workspace, Outcome: answer.Code, Summary: answer.Summary, CommitTitle: answer.CommitTitle}
	if err := a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result); err != nil {
		return result, err
	}
	return result, nil
}

func (a *Activities) acquire(ctx context.Context, input Input) (*workspace.Lease, error) {
	if a.Checkouts == nil {
		return nil, temporal.NewNonRetryableApplicationError("activity requires a prepared source", "InvalidCheckout", nil)
	}
	if err := input.Workspace.ValidateFor(input.Invocation, a.Workspaces.Group()); err != nil {
		return nil, temporal.NewNonRetryableApplicationError(err.Error(), "InvalidWorkspace", nil)
	}
	return a.Workspaces.Acquire(ctx, input.Workspace)
}

func (a *Activities) verifyCheckout(ctx context.Context, candidate codevisit.CandidateRef, lease *workspace.Lease) error {
	err := a.Checkouts.VerifyCheckout(ctx, candidate, lease)
	var validation *codevisit.ValidationError
	if errors.As(err, &validation) {
		return temporal.NewNonRetryableApplicationError(validation.Error(), codevisit.ValidationErrorType, nil)
	}
	return err
}
