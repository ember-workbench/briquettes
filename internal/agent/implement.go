package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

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
	if found, err := a.Artifacts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil {
		return result, err
	} else if found {
		return result, nil
	}
	// Preserve answer acceptance independently of the shared result store.
	accepted, err := artifact.New(filepath.Join(lease.Dir(), acceptedImplementationsDirectory))
	if err != nil {
		return result, err
	}
	var answer struct {
		Summary       string `json:"summary"`
		CommitMessage string `json:"commit_message"`
	}
	found, err := accepted.LoadReceipt(ctx, input.Invocation, digest, &answer)
	if err != nil {
		return result, err
	}
	if !found {
		response, err := a.invoke(ctx, lease, input.Invocation, input.AgentContext)
		if err != nil {
			return result, err
		}
		if err := decodeResponse(response, &answer); err != nil {
			return result, err
		}
		if strings.TrimSpace(answer.Summary) == "" || len(answer.Summary) > SummaryLimit || gitops.ValidateCommitMessage(answer.CommitMessage) != nil {
			return result, fmt.Errorf("agent must return a summary and valid commit_message")
		}
		if err := accepted.SaveReceipt(ctx, input.Invocation, digest, answer); err != nil {
			return result, err
		}
	}
	result = ImplementationResult{Outcome: OutcomeCompleted, Summary: answer.Summary, CommitMessage: answer.CommitMessage}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}
