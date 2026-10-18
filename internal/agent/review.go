package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"go.temporal.io/sdk/temporal"
)

// Review may edit an explicitly checked-out candidate. Supplied CI must have
// passed for the input SHA; edits are published by separate workflow activities.
func (a *Activities) Review(ctx context.Context, input contracts.AgentReviewInput) (contracts.AgentReviewResult, error) {
	var result contracts.AgentReviewResult
	if input.Candidate == nil {
		return result, temporal.NewNonRetryableApplicationError("review requires a candidate", "InvalidReview", nil)
	}
	if input.Checks != nil && (input.Checks.CandidateCommit != input.Candidate.Commit || input.Checks.Status != contracts.CIOutcomePassed) {
		return result, temporal.NewNonRetryableApplicationError("CI result must pass for the reviewed commit", "InvalidReview", nil)
	}
	lease, err := a.acquire(ctx, input.Invocation, input.AgentContext, input.Workspace, contracts.ResultReview)
	if err != nil {
		return result, err
	}
	defer lease.Close()
	if err := a.Checkouts.VerifyCheckout(ctx, *input.Candidate, lease); err != nil {
		return result, err
	}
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
		Approved      *bool  `json:"approved"`
		Feedback      string `json:"feedback"`
		CommitMessage string `json:"commit_message"`
	}
	if err := decodeResponse(response, &answer); err != nil {
		return result, err
	}
	if answer.Approved == nil || strings.TrimSpace(answer.Summary) == "" || (!*answer.Approved && strings.TrimSpace(answer.Feedback) == "") || len(answer.Feedback) > contracts.ReviewFeedbackLimit || len(answer.Summary) > contracts.SummaryLimit || gitops.ValidateCommitMessage(answer.CommitMessage) != nil {
		return result, fmt.Errorf("invalid review decision, summary or feedback")
	}
	outcome := contracts.ReviewOutcomeChangesRequested
	if *answer.Approved {
		outcome = contracts.ReviewOutcomeApproved
	}
	result = contracts.AgentReviewResult{Outcome: outcome, Summary: answer.Summary, Feedback: answer.Feedback, CommitMessage: answer.CommitMessage}
	return result, a.Artifacts.SaveReceipt(ctx, input.Invocation, digest, result)
}
