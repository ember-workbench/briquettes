package githubci

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"go.temporal.io/sdk/temporal"
)

// InspectCommit evaluates reported results for one literal candidate SHA. Empty
// results and unfinished suites cannot pass. It cannot discover an expected check
// GitHub has not reported; completed decisions are not re-evaluated after return.
func (a Activities) InspectCommit(ctx context.Context, i contracts.CommitCIInput) (contracts.CIResult, error) {
	result := contracts.CIResult{Outcome: "pending", Checks: contracts.CICheckReport{Status: "pending", CandidateCommit: i.Candidate.Commit}}
	u, err := url.Parse(i.Candidate.Repository)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return result, invalidCommitCI("invalid GitHub repository")
	}
	repo := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(repo, "%?#\\") {
		return result, invalidCommitCI("invalid GitHub repository")
	}
	if _, err := hex.DecodeString(i.Candidate.Commit); err != nil || len(i.Candidate.Commit) != 40 {
		return result, invalidCommitCI("CI requires an exact GitHub commit SHA")
	}
	prefix := "repos/" + repo + "/commits/" + i.Candidate.Commit
	var checkPages []struct {
		Checks []checkRun `json:"check_runs"`
	}
	if err := a.Client.read(ctx, &checkPages, "api", "--paginate", "--slurp", prefix+"/check-runs?filter=all&per_page=100"); err != nil {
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
	if err := a.Client.read(ctx, &suitePages, "api", "--paginate", "--slurp", prefix+"/check-suites?per_page=100"); err != nil {
		return result, err
	}
	var statusPages []struct {
		SHA      string         `json:"sha"`
		Statuses []commitStatus `json:"statuses"`
	}
	if err := a.Client.read(ctx, &statusPages, "api", "--paginate", "--slurp", prefix+"/status?per_page=100"); err != nil {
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
	outcome := "passed"
	if len(checks)+len(statuses) == 0 {
		outcome = "pending"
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
		if state == "failed" {
			failed = append(failed, c)
			details = append(details, fmt.Sprintf("%s: %s %s\n%s\n%s\n%s", clip(c.Name, 512), c.Conclusion, clip(c.URL, 2048), clip(c.Output.Title, 1024), clip(c.Output.Summary, 2048), clip(c.Output.Text, 8192)))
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
			if state == "failed" {
				details = append(details, fmt.Sprintf("Check suite %d: %s", s.ID, s.Conclusion))
			}
		}
	}
	for _, s := range statuses {
		state := ""
		switch s.State {
		case "success":
			state = "passed"
		case "pending":
			state = "pending"
		case "failure", "error":
			state = "failed"
		default:
			return result, invalidCommitCI("unrecognized GitHub commit status: " + s.State)
		}
		outcome = aggregate(outcome, state)
		result.Checks.Results = append(result.Checks.Results, contracts.CICheck{Name: s.Context, Source: "commit-status", Status: s.State, Conclusion: s.State, URL: s.URL})
		if state == "failed" {
			details = append(details, fmt.Sprintf("%s: %s %s\n%s", clip(s.Context, 512), s.State, clip(s.URL, 2048), clip(s.Description, 2048)))
		}
	}
	result.Outcome = outcome
	result.Checks.Status = outcome
	if outcome == "failed" {
		result.Feedback = clip(fmt.Sprintf("GitHub CI failed for candidate %s.\n%s", i.Candidate.Commit, strings.Join(details, "\n")), 8*1024)
		diagnostics := a.failureDetails(ctx, repo, i.Candidate.Commit, failed)
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		result.Feedback = clip(result.Feedback+diagnostics, 12*1024)
		result.Checks.Feedback = result.Feedback
	}
	boundResult(&result)
	return result, nil
}
func invalidCommitCI(message string) error {
	return temporal.NewNonRetryableApplicationError(message, "InvalidGitHubCommitCI", nil)
}
