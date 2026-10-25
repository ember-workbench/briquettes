package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/harness"
	"go.temporal.io/sdk/temporal"
)

// Review may edit an explicitly checked-out candidate. Supplied CI must have
// passed for the input SHA; edits are published by separate workflow activities.
func (a *Activities) Review(ctx context.Context, input AgentReviewInput) (AgentReviewResult, error) {
	var result AgentReviewResult
	if input.Candidate == nil {
		return result, temporal.NewNonRetryableApplicationError("review requires a candidate", "InvalidReview", nil)
	}
	if input.Checks != nil && (input.Checks.CandidateCommit != input.Candidate.Commit || input.Checks.Status != githubci.OutcomePassed) {
		return result, temporal.NewNonRetryableApplicationError("CI result must pass for the reviewed commit", "InvalidReview", nil)
	}
	lease, err := a.acquire(ctx, input.Invocation, input.AgentContext, input.Workspace, harness.ResultReview)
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

	var answer struct {
		Code        string `json:"code,omitempty"`
		Summary     string `json:"summary"`
		Approved    *bool  `json:"approved"`
		Feedback    string `json:"feedback"`
		CommitTitle string `json:"commit_title"`
	}
	accepted, err := artifact.New(filepath.Join(lease.Dir(), acceptedReviewsDirectory))
	if err != nil {
		return result, err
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
			if err := validateSummary(answer.Summary); err != nil {
				return err
			}
			legacyCode := ""
			if answer.Approved != nil {
				legacyCode = OutcomeChangesRequested
				if *answer.Approved {
					legacyCode = OutcomeApproved
				}
			}
			outcome, err := resolveResponseCode(answer.Code, legacyCode, OutcomeApproved, OutcomeChangesRequested)
			if err != nil {
				return err
			}
			if err := agentResultError(outcome, answer.Summary); err != nil {
				return err
			}
			if (legacyCode != "" && legacyCode != outcome) || (outcome == OutcomeChangesRequested && strings.TrimSpace(answer.Feedback) == "") || len(answer.Feedback) > ReviewFeedbackLimit || gitops.ValidateCommitTitle(answer.CommitTitle) != nil {
				return fmt.Errorf("invalid review decision, commit title or feedback")
			}
			return accepted.SaveReceipt(ctx, input.Invocation, digest, answer)
		})
		if err != nil {
			return result, err
		}
	}
	legacyCode := ""
	if answer.Approved != nil {
		legacyCode = OutcomeChangesRequested
		if *answer.Approved {
			legacyCode = OutcomeApproved
		}
	}
	outcome, err := resolveResponseCode(answer.Code, legacyCode, OutcomeApproved, OutcomeChangesRequested)
	if err != nil {
		return result, err
	}
	result = AgentReviewResult{Outcome: outcome, Summary: answer.Summary, Feedback: answer.Feedback, CommitTitle: answer.CommitTitle}
	if err := agentResultError(result.Outcome, result.Summary); err != nil {
		return result, err
	}
	if err := a.Receipts.SaveReceipt(ctx, input.Invocation, digest, result); err != nil {
		return result, err
	}
	return result, nil
}
