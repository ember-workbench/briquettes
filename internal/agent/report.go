package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Report runs an investigative agent without requiring a prepared Git repository.
// It saves the report as an artifact and reconciles completion through a receipt.
func (a *Activities) Report(ctx context.Context, input ReportInput) (ReportResult, error) {
	var result ReportResult
	lease, err := a.acquire(ctx, input.Invocation, input.AgentContext, workspace.For(input.Invocation, a.Workspaces.Owner()), harness.ResultReport)
	if err != nil {
		return result, err
	}
	defer lease.Close()
	digest, err := artifact.InputDigest(input)
	if err != nil {
		return result, err
	}
	if found, err := a.Receipts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil {
		return result, err
	} else if found {
		return result, agentResultError(result.Outcome, result.Summary)
	}

	if a.Publisher == nil {
		return result, fmt.Errorf("report content publisher is not configured")
	}
	accepted, err := artifact.New(filepath.Join(lease.Dir(), acceptedReportsDirectory))
	if err != nil {
		return result, err
	}
	var answer struct {
		Code    string `json:"code,omitempty"`
		Summary string `json:"summary"`
		Report  string `json:"report"`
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
			if !isFailureCode(code) && strings.TrimSpace(answer.Report) == "" {
				return fmt.Errorf("report needs summary and content")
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
	if isFailureCode(code) {
		result = ReportResult{Outcome: code, Summary: answer.Summary}
		if err := a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result); err != nil {
			return result, err
		}
		return result, agentResultError(result.Outcome, result.Summary)
	}
	ref, err := a.Publisher.Put(ctx, input.JobID, reportMediaType, strings.NewReader(answer.Report))
	if err != nil {
		return result, err
	}
	result = ReportResult{Outcome: OutcomeCompleted, Summary: answer.Summary, Report: ref}
	return result, a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result)
}

const reportMediaType = "text/markdown"
