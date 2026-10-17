package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"go.temporal.io/sdk/temporal"
)

// Review fetches the exact published candidate into this persona’s private
// checkout. Replacing that checkout preserves sibling notes; supplied CI must
// have passed for the same SHA before it is included in the review prompt.
func (a *Activities) Review(ctx context.Context, input contracts.AgentReviewInput) (contracts.AgentReviewResult, error) {
	var result contracts.AgentReviewResult
	if input.Candidate == nil || a.Candidates == nil {
		return result, temporal.NewNonRetryableApplicationError("review requires a candidate and configured reader", "InvalidReview", nil)
	}
	if input.Checks != nil && (input.Checks.CandidateCommit != input.Candidate.Commit || input.Checks.Status != "passed") {
		return result, temporal.NewNonRetryableApplicationError("CI result must pass for the reviewed commit", "InvalidReview", nil)
	}
	lease, err := a.acquire(ctx, input.Invocation, input.AgentIdentity, input.AgentContext, "review")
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
	checkout := filepath.Join(lease.Path(), "candidate")
	for _, dir := range []string{checkout, filepath.Join(lease.Path(), "notes")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return result, err
		}
	}
	if err := a.Candidates.Materialize(ctx, input.JobID, *input.Candidate, checkout); err != nil {
		return result, err
	}
	response, err := a.invoke(ctx, lease, input.Invocation, input.AgentContext)
	if err != nil {
		return result, err
	}
	var answer struct {
		Summary  string `json:"summary"`
		Approved *bool  `json:"approved"`
		Feedback string `json:"feedback"`
	}
	if err := decodeResponse(response, &answer); err != nil {
		return result, err
	}
	if answer.Approved == nil || strings.TrimSpace(answer.Summary) == "" || (!*answer.Approved && strings.TrimSpace(answer.Feedback) == "") || len(answer.Feedback) > 16*1024 || len(answer.Summary) > 16*1024 {
		return result, fmt.Errorf("invalid review decision, summary or feedback")
	}
	outcome := "changes_requested"
	if *answer.Approved {
		outcome = "approved"
	}
	result = contracts.AgentReviewResult{Outcome: outcome, Summary: answer.Summary, Feedback: answer.Feedback}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}
