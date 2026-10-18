package githubci

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"go.temporal.io/sdk/temporal"
)

// Activities exposes versioned CI inspections. Artifacts is optional diagnostic
// storage; core check results are returned through Temporal.
type Activities struct {
	Client    *Client
	Artifacts *artifact.Store
}

// Inspect preserves V1 workflow/event/job selection for historical executions.
// Newly configured workflows dispatch InspectCommit using the V2 activity name.
func (a Activities) Inspect(ctx context.Context, input contracts.CIInput) (contracts.CIResult, error) {
	result := contracts.CIResult{Candidate: input.Candidate, Outcome: contracts.CIOutcomePending, Checks: contracts.CICheckReport{Status: contracts.CIOutcomePending, CandidateCommit: input.Candidate.Commit, Workflow: input.Workflow}}
	u, err := url.Parse(input.Candidate.Repository)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || input.Workflow == "" || input.Event == "" || len(input.RequiredJobs) == 0 {
		return result, temporal.NewNonRetryableApplicationError("invalid GitHub CI configuration", "InvalidCIInput", nil)
	}
	repo := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	if len(strings.Split(repo, "/")) != 2 {
		return result, temporal.NewNonRetryableApplicationError("invalid GitHub repository", "InvalidCIInput", nil)
	}
	for _, name := range input.RequiredJobs {
		if strings.TrimSpace(name) == "" {
			return result, temporal.NewNonRetryableApplicationError("required job names must be nonblank", "InvalidCIInput", nil)
		}
	}
	if _, err := hex.DecodeString(input.Candidate.Commit); err != nil || (len(input.Candidate.Commit) != contracts.GitSHA1HexLength && len(input.Candidate.Commit) != contracts.GitSHA256HexLength) || input.Candidate.WorkingBranch == "" {
		return result, temporal.NewNonRetryableApplicationError("CI requires an exact commit and branch", "InvalidCIInput", nil)
	}
	query := url.Values{"head_sha": {input.Candidate.Commit}, "branch": {input.Candidate.WorkingBranch}, "event": {input.Event}, "per_page": {strconv.Itoa(apiPageSize)}}
	endpoint := "repos/" + repo + "/actions/workflows/" + url.PathEscape(path.Base(input.Workflow)) + "/runs?" + query.Encode()
	var pages []runPage
	if err := a.Client.read(ctx, &pages, "api", "--paginate", "--slurp", endpoint); err != nil {
		return result, err
	}
	var selected *run
	var selectedTime time.Time
	for _, page := range pages {
		for _, r := range page.Runs {
			workflowMatches := path.Base(strings.Split(r.Path, "@")[0]) == path.Base(input.Workflow) || strconv.FormatInt(r.WorkflowID, 10) == input.Workflow
			if r.HeadSHA != input.Candidate.Commit || r.HeadBranch != input.Candidate.WorkingBranch || r.Event != input.Event || !workflowMatches {
				continue
			}
			created, err := time.Parse(time.RFC3339, r.CreatedAt)
			if err != nil {
				return result, fmt.Errorf("GitHub run has invalid creation time: %w", err)
			}
			if selected == nil || created.After(selectedTime) || (created.Equal(selectedTime) && r.ID > selected.ID) {
				copy := r
				selected = &copy
				selectedTime = created
			}
		}
	}
	if selected == nil {
		return result, nil
	}
	if selected.ID <= 0 || selected.Attempt <= 0 {
		return result, fmt.Errorf("GitHub run lacks identity or attempt")
	}
	var view runView
	if err := a.Client.read(ctx, &view, "run", "view", strconv.FormatInt(selected.ID, 10), "--repo", repo, "--attempt", strconv.Itoa(selected.Attempt), "--json", "databaseId,workflowDatabaseId,headSha,headBranch,event,attempt,status,conclusion,url"); err != nil {
		return result, err
	}
	if view.ID != selected.ID || view.WorkflowID != selected.WorkflowID || view.Attempt != selected.Attempt || view.HeadSHA != input.Candidate.Commit || view.HeadBranch != input.Candidate.WorkingBranch || view.Event != input.Event {
		return result, temporal.NewNonRetryableApplicationError("CI run identity changed during inspection", "GitHubRunMismatch", nil)
	}
	if view.Status != checkStatusCompleted {
		return summarize(input, view, nil)
	}
	var jobPages []jobPage
	jobsEndpoint := fmt.Sprintf("repos/%s/actions/runs/%d/attempts/%d/jobs?per_page=%d", repo, view.ID, view.Attempt, apiPageSize)
	if err := a.Client.read(ctx, &jobPages, "api", "--paginate", "--slurp", jobsEndpoint); err != nil {
		return result, err
	}
	var jobs []job
	for _, page := range jobPages {
		jobs = append(jobs, page.Jobs...)
	}
	result, err = summarize(input, view, jobs)
	if err != nil || result.Outcome != contracts.CIOutcomeFailed {
		return result, err
	}
	logs, logErr := a.Client.Command.Output(ctx, "run", "view", strconv.FormatInt(view.ID, 10), "--repo", repo, "--attempt", strconv.Itoa(view.Attempt), "--log-failed")
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if logErr == nil && len(logs) > 0 {
		if len(logs) > failedLogExcerptLimit {
			logs = logs[:failedLogExcerptLimit]
		}
		result.Feedback += "\nFailed-job log excerpt:\n" + string(logs)
		result.Checks.Feedback = result.Feedback
		if a.Artifacts != nil {
			if ref, err := a.Artifacts.Put(ctx, input.JobID, "text/plain", strings.NewReader(string(logs))); err == nil {
				result.Checks.LogArtifact = &ref
			}
		}
	}
	return result, nil
}
