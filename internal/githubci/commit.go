package githubci

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"go.temporal.io/sdk/temporal"
)

// InspectCommit evaluates reported results for one literal candidate SHA. Empty
// results and unfinished suites cannot pass. It cannot discover an expected check
// GitHub has not reported; completed decisions are not re-evaluated after return.
func (a Activities) InspectCommit(ctx context.Context, i contracts.CommitCIInput) (contracts.CIResult, error) {
	result := contracts.CIResult{Candidate: i.Candidate, Outcome: contracts.CIOutcomePending, Checks: contracts.CICheckReport{Status: contracts.CIOutcomePending, CandidateCommit: i.Candidate.Commit}}
	u, err := url.Parse(i.Candidate.Repository)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return result, invalidCommitCI("invalid GitHub repository")
	}
	repo := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(repo, "%?#\\") {
		return result, invalidCommitCI("invalid GitHub repository")
	}
	if _, err := hex.DecodeString(i.Candidate.Commit); err != nil || len(i.Candidate.Commit) != contracts.GitSHA1HexLength {
		return result, invalidCommitCI("CI requires an exact GitHub commit SHA")
	}
	prefix := "repos/" + repo + "/commits/" + i.Candidate.Commit
	var checkPages []struct {
		Checks []checkRun `json:"check_runs"`
	}
	if err := a.Client.read(ctx, &checkPages, "api", "--paginate", "--slurp", prefix+"/check-runs?filter=all&per_page="+strconv.Itoa(apiPageSize)); err != nil {
		return result, err
	}
	var all []checkRun
	for _, p := range checkPages {
		all = append(all, p.Checks...)
	}
	checks, err := selectChecks(all, i.Candidate.Commit)
	if err != nil {
		return result, invalidCommitCI(err.Error())
	}
	var suitePages []struct {
		Suites []checkSuite `json:"check_suites"`
	}
	if err := a.Client.read(ctx, &suitePages, "api", "--paginate", "--slurp", prefix+"/check-suites?per_page="+strconv.Itoa(apiPageSize)); err != nil {
		return result, err
	}
	var statusPages []struct {
		SHA      string         `json:"sha"`
		Statuses []commitStatus `json:"statuses"`
	}
	if err := a.Client.read(ctx, &statusPages, "api", "--paginate", "--slurp", prefix+"/status?per_page="+strconv.Itoa(apiPageSize)); err != nil {
		return result, err
	}
	var allStatuses []commitStatus
	if len(statusPages) == 0 {
		return result, invalidCommitCI("GitHub status response has no candidate identity")
	}
	for _, p := range statusPages {
		if p.SHA != i.Candidate.Commit {
			return result, invalidCommitCI("GitHub status candidate SHA mismatch")
		}
		allStatuses = append(allStatuses, p.Statuses...)
	}
	statuses, err := selectStatuses(allStatuses)
	if err != nil {
		return result, invalidCommitCI(err.Error())
	}
	outcome := contracts.CIOutcomePassed
	if len(checks)+len(statuses) == 0 {
		outcome = contracts.CIOutcomePending
	}
	var failed []checkRun
	var details []string
	for _, c := range checks {
		state, err := checkOutcome(c.Status, c.Conclusion)
		if err != nil {
			return result, invalidCommitCI(err.Error())
		}
		outcome = aggregate(outcome, state)
		result.Checks.Results = append(result.Checks.Results, publicCheck(c))
		if state == contracts.CIOutcomeFailed {
			failed = append(failed, c)
			details = append(details, fmt.Sprintf("%s: %s %s\n%s\n%s\n%s", clip(c.Name, diagnosticNameLimit), c.Conclusion, clip(c.URL, checkURLLimit), clip(c.Output.Title, diagnosticTitleLimit), clip(c.Output.Summary, diagnosticSummaryLimit), clip(c.Output.Text, checkTextLimit)))
		}
	}
	for _, p := range suitePages {
		for _, s := range p.Suites {
			if s.HeadSHA != i.Candidate.Commit || s.ID <= 0 {
				return result, invalidCommitCI("GitHub suite candidate identity mismatch")
			}
			state, err := checkOutcome(s.Status, s.Conclusion)
			if err != nil {
				return result, invalidCommitCI(err.Error())
			}
			outcome = aggregate(outcome, state)
			if state == contracts.CIOutcomeFailed {
				details = append(details, fmt.Sprintf("Check suite %d: %s", s.ID, s.Conclusion))
			}
		}
	}
	for _, s := range statuses {
		state := ""
		switch s.State {
		case commitStatusSuccess:
			state = contracts.CIOutcomePassed
		case commitStatusPending:
			state = contracts.CIOutcomePending
		case commitStatusFailure, commitStatusError:
			state = contracts.CIOutcomeFailed
		default:
			return result, invalidCommitCI("unrecognized GitHub commit status: " + s.State)
		}
		outcome = aggregate(outcome, state)
		result.Checks.Results = append(result.Checks.Results, contracts.CICheck{Name: s.Context, Source: contracts.CheckSourceCommitStatus, Status: s.State, Conclusion: s.State, URL: s.URL})
		if state == contracts.CIOutcomeFailed {
			details = append(details, fmt.Sprintf("%s: %s %s\n%s", clip(s.Context, diagnosticNameLimit), s.State, clip(s.URL, checkURLLimit), clip(s.Description, diagnosticDescriptionLimit)))
		}
	}
	result.Outcome = outcome
	result.Checks.Status = outcome
	if outcome == contracts.CIOutcomeFailed {
		result.Feedback = clip(fmt.Sprintf("GitHub CI failed for candidate %s.\n%s", i.Candidate.Commit, strings.Join(details, "\n")), failureFeedbackLimit)
		diagnostics := a.failureDetails(ctx, repo, i.Candidate.Commit, failed)
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		result.Feedback = clip(result.Feedback+diagnostics, enrichedFeedbackLimit)
		result.Checks.Feedback = result.Feedback
	}
	boundResult(&result)
	return result, nil
}
func invalidCommitCI(message string) error {
	return temporal.NewNonRetryableApplicationError(message, "InvalidGitHubCommitCI", nil)
}
