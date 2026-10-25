package agent

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/harness"
)

// Implement accepts a durable agent answer and leaves edits for the workflow's
// independently retried mechanical commit and push activities.
func (a *Activities) Implement(ctx context.Context, input ImplementationInput) (ImplementationResult, error) {
	var result ImplementationResult
	lease, err := a.acquire(ctx, input.Invocation, input.AgentContext, input.Workspace, harness.ResultImplementation)
	if err != nil {
		return result, err
	}
	defer lease.Close()
	if err := a.verifyCheckout(ctx, *input.Candidate, lease); err != nil {
		return result, err
	}
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Receipts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil {
		return result, err
	} else if found {
		return result, agentResultError(result.Outcome, result.Summary)
	}
	// Preserve answer acceptance independently of the completion receipt store.
	accepted, err := artifact.New(filepath.Join(lease.Dir(), acceptedImplementationsDirectory))
	if err != nil {
		return result, err
	}
	var answer struct {
		Code        string `json:"code,omitempty"`
		Summary     string `json:"summary"`
		CommitTitle string `json:"commit_title"`
	}
	found, err := accepted.LoadReceipt(ctx, input.Invocation, digest, &answer)
	if err != nil {
		return result, err
	}
	if !found {
		err = a.invoke(ctx, lease, input.Invocation, input.AgentContext, func(response string) error {
			if err := decodeResponse(response, &answer); err != nil {
				return err
			}
			code, err := resolveResponseCode(answer.Code, OutcomeCompleted, OutcomeCompleted)
			if err != nil {
				return err
			}
			if err := validateSummary(answer.Summary); err != nil {
				return err
			}
			if err := agentResultError(code, answer.Summary); err != nil {
				return err
			}
			if gitops.ValidateCommitTitle(answer.CommitTitle) != nil {
				return fmt.Errorf("agent must return a summary and valid commit_title")
			}
			return accepted.SaveReceipt(ctx, input.Invocation, digest, answer)
		})
		if err != nil {
			return result, err
		}
	}
	code, err := resolveResponseCode(answer.Code, OutcomeCompleted, OutcomeCompleted)
	if err != nil {
		return result, err
	}
	result = ImplementationResult{Outcome: code, Summary: answer.Summary, CommitTitle: answer.CommitTitle}
	if err := agentResultError(result.Outcome, result.Summary); err != nil {
		return result, err
	}
	if err := a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result); err != nil {
		return result, err
	}
	return result, nil
}
