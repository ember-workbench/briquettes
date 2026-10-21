package agent

import (
	"context"
	"fmt"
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
	if found, err := a.Artifacts.LoadReceipt(ctx, input.Invocation, digest, &result); err != nil || found {
		return result, err
	}

	var answer struct {
		Summary string `json:"summary"`
		Report  string `json:"report"`
	}
	err = a.invoke(ctx, lease, input.Invocation, input.AgentContext, func(response string) error {
		if err := decodeResponse(response, &answer); err != nil {
			return err
		}
		if strings.TrimSpace(answer.Summary) == "" || len(answer.Summary) > SummaryLimit || strings.TrimSpace(answer.Report) == "" {
			return fmt.Errorf("report needs summary and content")
		}
		ref, err := a.Artifacts.Put(ctx, input.JobID, "text/markdown", strings.NewReader(answer.Report))
		if err != nil {
			return err
		}
		result = ReportResult{Outcome: OutcomeCompleted, Summary: answer.Summary, Report: ref}
		return a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
	})
	return result, err
}
