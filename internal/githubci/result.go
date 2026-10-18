package githubci

import (
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"go.temporal.io/sdk/temporal"
)

type runPage struct {
	Runs []run `json:"workflow_runs"`
}
type run struct {
	CheckSuiteID int64  `json:"check_suite_id"`
	ID           int64  `json:"id"`
	WorkflowID   int64  `json:"workflow_id"`
	Path         string `json:"path"`
	HeadSHA      string `json:"head_sha"`
	HeadBranch   string `json:"head_branch"`
	Event        string `json:"event"`
	CreatedAt    string `json:"created_at"`
	Attempt      int    `json:"run_attempt"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	URL          string `json:"html_url"`
}
type runView struct {
	ID         int64  `json:"databaseId"`
	WorkflowID int64  `json:"workflowDatabaseId"`
	HeadSHA    string `json:"headSha"`
	HeadBranch string `json:"headBranch"`
	Event      string `json:"event"`
	Attempt    int    `json:"attempt"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url"`
}
type jobPage struct {
	Jobs []job `json:"jobs"`
}
type job struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"html_url"`
}

func summarize(input contracts.CIInput, view runView, jobs []job) (contracts.CIResult, error) {
	report := contracts.CICheckReport{Status: contracts.CIOutcomePending, CandidateCommit: input.Candidate.Commit, Workflow: input.Workflow, RunID: view.ID, RunAttempt: view.Attempt, RunURL: view.URL}
	result := contracts.CIResult{Outcome: contracts.CIOutcomePending, Checks: report}
	if view.Status != checkStatusCompleted {
		return result, nil
	}
	if view.Conclusion == conclusionCancelled || view.Conclusion == conclusionActionRequired {
		return result, temporal.NewNonRetryableApplicationError("GitHub run was cancelled or needs operator action", "GitHubRunStopped", nil)
	}
	present := map[string]bool{}
	successful := map[string]bool{}
	for _, j := range jobs {
		result.Checks.Jobs = append(result.Checks.Jobs, contracts.CIJob{Name: j.Name, Conclusion: j.Conclusion, URL: j.URL})
		if !present[j.Name] {
			successful[j.Name] = true
		}
		present[j.Name] = true
		successful[j.Name] = successful[j.Name] && j.Status == checkStatusCompleted && j.Conclusion == conclusionSuccess
	}
	passed := view.Conclusion == conclusionSuccess
	for _, required := range input.RequiredJobs {
		if !present[required] {
			if view.Conclusion == conclusionSuccess {
				return result, temporal.NewNonRetryableApplicationError("required CI job is missing: "+required, "MissingCIJob", nil)
			}
			passed = false
			continue
		}
		passed = passed && successful[required]
	}
	result.Outcome = contracts.CIOutcomeFailed
	if passed {
		result.Outcome = contracts.CIOutcomePassed
	}
	result.Checks.Status = result.Outcome
	if !passed {
		var details strings.Builder
		fmt.Fprintf(&details, "GitHub CI %s did not pass required validation (workflow: %s).\nRun: %s", input.Workflow, view.Conclusion, view.URL)
		for _, j := range jobs {
			if j.Conclusion != conclusionSuccess {
				fmt.Fprintf(&details, "\n%s: %s %s", j.Name, j.Conclusion, j.URL)
			}
		}
		result.Feedback = details.String()
		result.Checks.Feedback = result.Feedback
	}
	return result, nil
}
