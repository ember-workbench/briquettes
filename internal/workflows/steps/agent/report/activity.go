package report

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
)

// Report runs an investigative agent without requiring a prepared Git repository.
// It saves the report as an artifact and reconciles completion through a receipt.
func (a *Activities) Report(ctx context.Context, input Input) (Result, error) {
	var result Result
	if err := ValidateTaskTitle(input.TaskTitle); err != nil {
		return result, err
	}
	notes := ""
	id := input.Workspace
	if err := id.ValidateFor(input.Invocation, a.Workspaces.Group()); err != nil {
		return result, temporal.NewNonRetryableApplicationError(err.Error(), "InvalidWorkspace", nil)
	}
	lease, err := a.Workspaces.Acquire(ctx, id)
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
		return result, nil
	}

	if a.Publisher == nil {
		return result, fmt.Errorf("report content publisher is not configured")
	}
	accepted, err := artifact.New(filepath.Join(lease.Dir(), acceptedDirectory))
	if err != nil {
		return result, err
	}
	var answer struct {
		Code    string `json:"code"`
		Summary string `json:"summary"`
		Report  string `json:"report"`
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
			if strings.TrimSpace(answer.Report) == "" {
				return fmt.Errorf("report needs summary and content")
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
	ref, err := a.Publisher.Put(ctx, input.ExecutionID, reportMediaType, strings.NewReader(answer.Report))
	if err != nil {
		return result, err
	}
	result = Result{Workspace: input.Workspace, Outcome: OutcomeCompleted, Summary: answer.Summary, Report: ref}
	return result, a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result)
}

const reportMediaType = "text/markdown"
