package agent

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
)

func (a *Activities) Implement(ctx context.Context, input contracts.ImplementationInput) (contracts.ImplementationResult, error) {
	var result contracts.ImplementationResult
	lease, err := a.acquire(ctx, input.Invocation, input.AgentIdentity, input.AgentContext, "implementation")
	if err != nil {
		return result, err
	}
	defer lease.Close()
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Artifacts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil || found {
		return result, err
	}
	response, err := a.invoke(ctx, lease, input.Invocation, input.AgentContext)
	if err != nil {
		return result, err
	}
	var answer struct {
		Summary       string `json:"summary"`
		CommitMessage string `json:"commit_message"`
	}
	if err := decodeResponse(response, &answer); err != nil {
		return result, err
	}
	if strings.TrimSpace(answer.Summary) == "" || len(answer.Summary) > 16*1024 || !utf8.ValidString(answer.CommitMessage) || strings.TrimSpace(answer.CommitMessage) == "" || len(answer.CommitMessage) > 8192 || strings.ContainsRune(answer.CommitMessage, 0) {
		return result, fmt.Errorf("agent must return a summary and valid commit_message")
	}
	checkpoint, err := a.Artifacts.Snapshot(ctx, input.JobID, lease.Path())
	if err != nil {
		return result, err
	}
	result = contracts.ImplementationResult{Outcome: "completed", Summary: answer.Summary, CommitMessage: answer.CommitMessage, Checkpoint: checkpoint}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}
