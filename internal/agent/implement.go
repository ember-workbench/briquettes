package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
)

// Implement holds the workspace lease through agent execution and mechanical
// commit. Before answer acceptance, retries start a fresh agent on retained files;
// after acceptance, they recover the saved answer and commit without another agent.
func (a *Activities) Implement(ctx context.Context, input contracts.ImplementationInput) (contracts.ImplementationResult, error) {
	var result contracts.ImplementationResult
	lease, err := a.acquire(ctx, input.Invocation, input.AgentIdentity, input.AgentContext, "implementation")
	if err != nil {
		return result, err
	}
	defer lease.Close()
	if err := a.Checkouts.VerifyCheckout(ctx, nil, lease); err != nil {
		return result, err
	}
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if a.Committer == nil {
		return result, fmt.Errorf("implementation requires a workspace committer")
	}
	if found, err := a.Artifacts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil {
		return result, err
	} else if found {
		return result, a.Committer.VerifyCandidate(ctx, result.Candidate, lease)
	}
	// Save the accepted answer on the owning PVC before commit side effects.
	// A retry after this point resumes commit reconciliation without invoking the agent.
	accepted, err := artifact.New(filepath.Join(filepath.Dir(lease.Path()), "accepted-implementations"))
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
		if strings.TrimSpace(answer.Summary) == "" || len(answer.Summary) > 16*1024 || !utf8.ValidString(answer.CommitMessage) || strings.TrimSpace(answer.CommitMessage) == "" || len(answer.CommitMessage) > 8192 || strings.ContainsRune(answer.CommitMessage, 0) {
			return result, fmt.Errorf("agent must return a summary and valid commit_message")
		}
		if err := accepted.SaveReceipt(ctx, input.Invocation, digest, answer); err != nil {
			return result, err
		}
	}
	commit, err := a.Committer.CommitWorkspace(ctx, contracts.CommitInput{Invocation: input.Invocation, CommitMessage: answer.CommitMessage}, lease)
	if err != nil {
		return result, err
	}
	result = contracts.ImplementationResult{Outcome: "completed", Summary: answer.Summary, CommitMessage: answer.CommitMessage, Candidate: commit.Candidate}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}
