package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Review may edit an explicitly checked-out candidate. Supplied CI must describe
// its exact SHA; the workflow chooses gates and any later publication activities.
func (a *Activities) Review(ctx context.Context, input Input) (Result, error) {
	var result Result
	if err := ValidateTaskTitle(input.TaskTitle); err != nil {
		return result, err
	}
	notes := ""
	if input.Candidate == nil {
		return result, temporal.NewNonRetryableApplicationError("review requires a candidate", "InvalidReview", nil)
	}
	if err := validateChecks(input.Checks, *input.Candidate); err != nil {
		return result, temporal.NewNonRetryableApplicationError(err.Error(), "InvalidReview", nil)
	}
	lease, err := a.acquire(ctx, input)
	if err != nil {
		return result, err
	}
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	notes = filepath.Join(lease.Dir(), notesDirectory)
	if err := os.MkdirAll(notes, 0700); err != nil {
		return result, err
	}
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
	if err := a.verifyCheckout(ctx, *input.Candidate, lease); err != nil {
		return result, err
	}

	var answer struct {
		Code        string  `json:"code"`
		Summary     string  `json:"summary"`
		Feedback    *string `json:"feedback"`
		CommitTitle string  `json:"commit_title"`
	}
	accepted, err := artifact.New(filepath.Join(lease.Dir(), acceptedDirectory))
	if err != nil {
		return result, err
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
			if answer.Feedback == nil {
				return fmt.Errorf("feedback must be a string")
			}
			if err := ValidateSummary(answer.Summary); err != nil {
				return err
			}
			if err := ValidateCode(answer.Code, OutcomeApproved, OutcomeChangesRequested); err != nil {
				return err
			}
			if (answer.Code == OutcomeChangesRequested && strings.TrimSpace(*answer.Feedback) == "") || len(*answer.Feedback) > ReviewFeedbackLimit || codevisit.ValidateCommitTitle(answer.CommitTitle) != nil {
				return fmt.Errorf("invalid review decision, commit title or feedback")
			}
			return accepted.SaveReceipt(ctx, input.Invocation, digest, answer)
		})
		if err != nil {
			return result, err
		}
	}
	if err := ValidateCode(answer.Code, OutcomeApproved, OutcomeChangesRequested); err != nil {
		return result, err
	}
	if answer.Feedback == nil {
		return result, fmt.Errorf("feedback must be a string")
	}
	result = Result{Workspace: input.Workspace, Outcome: answer.Code, Summary: answer.Summary, Feedback: *answer.Feedback, CommitTitle: answer.CommitTitle}
	if err := a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result); err != nil {
		return result, err
	}
	return result, nil
}

func (a *Activities) acquire(ctx context.Context, input Input) (*workspace.Lease, error) {
	if input.Candidate == nil || a.Checkouts == nil {
		return nil, temporal.NewNonRetryableApplicationError("activity requires a prepared source", "InvalidCheckout", nil)
	}
	if err := input.Workspace.ValidateFor(input.Invocation, a.Workspaces.Group()); err != nil {
		return nil, temporal.NewNonRetryableApplicationError(err.Error(), "InvalidWorkspace", nil)
	}
	return a.Workspaces.Acquire(ctx, input.Workspace)
}

const notesDirectory = "notes"

func (a *Activities) verifyCheckout(ctx context.Context, candidate codevisit.CandidateRef, lease *workspace.Lease) error {
	err := a.Checkouts.VerifyCheckout(ctx, candidate, lease)
	var validation *codevisit.ValidationError
	if errors.As(err, &validation) {
		return temporal.NewNonRetryableApplicationError(validation.Error(), codevisit.ValidationErrorType, nil)
	}
	return err
}
