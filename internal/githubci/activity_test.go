package githubci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"go.temporal.io/sdk/temporal"
)

type fakeCLI struct {
	pages []run
	view  runView
	jobs  []job
	err   error
	calls [][]string
}

func (f *fakeCLI) Output(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	if f.err != nil {
		return nil, f.err
	}
	if args[0] == "api" {
		endpoint := args[len(args)-1]
		if strings.Contains(endpoint, "/jobs?") {
			return json.Marshal([]jobPage{{Jobs: f.jobs}})
		}
		return json.Marshal([]runPage{{Runs: f.pages}})
	}
	if strings.Contains(strings.Join(args, " "), "--log-failed") {
		return []byte("test: expected correct output"), nil
	}
	return json.Marshal(f.view)
}

func ciInput() contracts.CIInput {
	return contracts.CIInput{Invocation: contracts.Invocation{JobID: "job", StepID: "checks", Visit: 1}, Candidate: contracts.CandidateRef{Repository: "https://github.com/example/project.git", Commit: strings.Repeat("a", 40), WorkingBranch: "factory/job"}, Workflow: "ci.yml", Event: "push", RequiredJobs: []string{"test"}}
}
func matchingRun() run {
	return run{ID: 12, WorkflowID: 9, Path: ".github/workflows/ci.yml", HeadSHA: strings.Repeat("a", 40), HeadBranch: "factory/job", Event: "push", CreatedAt: "2026-10-17T12:00:00Z", Attempt: 2, Status: "completed", Conclusion: "success", URL: "https://github.com/example/project/actions/runs/12"}
}
func passingCLI() *fakeCLI {
	return &fakeCLI{pages: []run{matchingRun()}, view: runView{ID: 12, WorkflowID: 9, HeadSHA: strings.Repeat("a", 40), HeadBranch: "factory/job", Event: "push", Attempt: 2, Status: "completed", Conclusion: "success", URL: "https://github.com/example/project/actions/runs/12"}, jobs: []job{{Name: "test", Status: "completed", Conclusion: "success", URL: "https://github.com/example/project/actions/runs/12/jobs/1"}}}
}
func inspect(t *testing.T, cli *fakeCLI) (contracts.CIResult, error) {
	t.Helper()
	a := Activities{Client: &Client{Command: cli}}
	return a.Inspect(context.Background(), ciInput())
}

func TestCIExactCandidate(t *testing.T) {
	for _, field := range []string{"commit", "branch", "workflow", "event", "missing"} {
		t.Run(field, func(t *testing.T) {
			cli := passingCLI()
			switch field {
			case "commit":
				cli.pages[0].HeadSHA = strings.Repeat("b", 40)
			case "branch":
				cli.pages[0].HeadBranch = "main"
			case "workflow":
				cli.pages[0].Path = ".github/workflows/other.yml"
			case "event":
				cli.pages[0].Event = "pull_request"
			case "missing":
				cli.pages = nil
			}
			out, err := inspect(t, cli)
			if err != nil || out.Outcome != "pending" {
				t.Fatal(out, err)
			}
		})
	}
	cli := passingCLI()
	out, err := inspect(t, cli)
	if err != nil || out.Outcome != "passed" || out.Checks.CandidateCommit != ciInput().Candidate.Commit || out.Checks.RunAttempt != 2 {
		t.Fatal(out, err)
	}
	if !strings.Contains(strings.Join(cli.calls[0], " "), "head_sha=") || !strings.Contains(strings.Join(cli.calls[0], " "), "--paginate") {
		t.Fatal("incomplete CLI lookup", cli.calls)
	}
}

func TestCIRequiredJobs(t *testing.T) {
	for _, scenario := range []string{"missing", "cancelled", "job-skipped", "failed", "queued", "old-attempt"} {
		t.Run(scenario, func(t *testing.T) {
			cli := passingCLI()
			switch scenario {
			case "missing":
				cli.jobs = nil
			case "cancelled":
				cli.view.Conclusion = "cancelled"
			case "job-skipped":
				cli.jobs[0].Conclusion = "skipped"
			case "failed":
				cli.view.Conclusion = "failure"
				cli.jobs[0].Conclusion = "failure"
			case "queued":
				cli.view.Status = "queued"
				cli.view.Conclusion = ""
			case "old-attempt":
				cli.view.Attempt = 1
			}
			out, err := inspect(t, cli)
			switch scenario {
			case "missing", "cancelled", "old-attempt":
				if err == nil {
					t.Fatal("invalid run accepted", out)
				}
			case "queued":
				if err != nil || out.Outcome != "pending" {
					t.Fatal(out, err)
				}
			default:
				if err != nil || out.Outcome != "failed" || out.Feedback == "" {
					t.Fatal(out, err)
				}
			}
		})
	}
}

func TestCINewestMatchingRun(t *testing.T) {
	cli := passingCLI()
	older := matchingRun()
	older.ID = 11
	older.CreatedAt = "2026-10-16T12:00:00Z"
	cli.pages = append([]run{older}, cli.pages...)
	out, err := inspect(t, cli)
	if err != nil || out.Checks.RunID != 12 {
		t.Fatal(out, err)
	}
}
func TestCICommandFailures(t *testing.T) {
	for _, message := range []string{"HTTP 401: bad credentials", "HTTP 403: rate limit exceeded"} {
		cli := passingCLI()
		cli.err = fmt.Errorf("%s", message)
		_, err := inspect(t, cli)
		if err == nil {
			t.Fatal("missing error")
		}
		var app *temporal.ApplicationError
		if strings.Contains(message, "401") && (!errors.As(err, &app) || !app.NonRetryable()) {
			t.Fatal("auth failure must not revise code or retry", err)
		}
		if strings.Contains(message, "rate limit") && errors.As(err, &app) && app.NonRetryable() {
			t.Fatal("rate limit must remain retryable")
		}
	}
}

type recordedCLI struct{}

func (recordedCLI) Output(_ context.Context, args ...string) ([]byte, error) {
	name := "view"
	if args[0] == "api" {
		name = "runs"
		if strings.Contains(args[len(args)-1], "/jobs?") {
			name = "jobs"
		}
	}
	return os.ReadFile("testdata/" + name + ".json")
}

func TestGitHubRecordedJSON(t *testing.T) {
	a := Activities{Client: &Client{Command: recordedCLI{}}}
	result, err := a.Inspect(context.Background(), ciInput())
	if err != nil || result.Outcome != "passed" || result.Checks.RunID != 12 || len(result.Checks.Jobs) != 1 {
		t.Fatal(result, err)
	}
}

func TestCIJobPagesAndMissingAfterSkipped(t *testing.T) {
	cli := passingCLI()
	cli.jobs[0].Conclusion = "skipped"
	input := ciInput()
	input.RequiredJobs = []string{"test", "missing"}
	_, err := (Activities{Client: &Client{Command: cli}}).Inspect(context.Background(), input)
	if err == nil {
		t.Fatal("missing required job hidden by another skipped job")
	}
}
