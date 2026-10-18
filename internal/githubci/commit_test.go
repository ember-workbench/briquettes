package githubci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

const candidateSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func commitInput() contracts.CommitCIInput {
	return contracts.CommitCIInput{Candidate: contracts.CandidateRef{Repository: "https://github.com/example/project.git", Commit: candidateSHA, WorkingBranch: "factory/job"}}
}
func check(id int64, conclusion string) map[string]any {
	return map[string]any{"id": id, "name": "test", "head_sha": candidateSHA, "status": "completed", "conclusion": conclusion, "started_at": "2026-10-17T00:00:00Z", "html_url": "https://github.com/example/project/actions/runs/12/job/1", "app": map[string]any{"id": 1, "slug": "github-actions"}, "check_suite": map[string]any{"id": 9}, "output": map[string]any{"title": "test result", "summary": "Expected correct output", "annotations_count": 1}}
}
func suite(status, conclusion string) map[string]any {
	return map[string]any{"id": 9, "head_sha": candidateSHA, "status": status, "conclusion": conclusion, "app": map[string]any{"id": 1}}
}
func status(id int64, state string) map[string]any {
	return map[string]any{"id": id, "context": "external-ci", "state": state, "description": "compile result", "target_url": "https://ci.example/result", "updated_at": "2026-10-17T00:00:00Z"}
}

type commitCLI struct {
	checks     [][]map[string]any
	suites     []map[string]any
	statuses   []map[string]any
	sha        string
	err        error
	logsErr    bool
	calls      [][]string
	badRun     bool
	annotation string
}

func (f *commitCLI) Output(ctx context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if f.err != nil {
		return nil, f.err
	}
	endpoint := args[len(args)-1]
	switch {
	case strings.Contains(endpoint, "/check-runs?"):
		pages := []any{}
		for _, p := range f.checks {
			pages = append(pages, map[string]any{"check_runs": p})
		}
		return json.Marshal(pages)
	case strings.Contains(endpoint, "/check-suites?"):
		return json.Marshal([]any{map[string]any{"check_suites": f.suites}})
	case strings.Contains(endpoint, "/status?"):
		sha := candidateSHA
		if f.sha != "" {
			sha = f.sha
		}
		return json.Marshal([]any{map[string]any{"sha": sha, "statuses": f.statuses}})
	case strings.Contains(endpoint, "/annotations?"):
		text := f.annotation
		if text == "" {
			text = "slugify_test.go: expected a-b, received a--b"
		}
		return json.Marshal([]any{[]any{map[string]any{"path": "slugify_test.go", "start_line": 12, "message": text}}})
	case strings.Contains(endpoint, "/actions/runs?"):
		sha := candidateSHA
		if f.badRun {
			sha = strings.Repeat("b", 40)
		}
		return json.Marshal([]runPage{{Runs: []run{{ID: 12, HeadSHA: sha, Attempt: 2, Status: "completed", Conclusion: "failure", CheckSuiteID: 9}}}})
	case args[0] == "run":
		if f.logsErr {
			return nil, errors.New("logs unavailable")
		}
		return []byte("test: expected a-b, got a--b"), nil
	default:
		return nil, fmt.Errorf("unexpected commit CI command: %q", args)
	}
}
func inspectCommit(t *testing.T, f *commitCLI) contracts.CIResult {
	t.Helper()
	r, err := (Activities{Client: &Client{Command: f}}).InspectCommit(context.Background(), commitInput())
	require.Equal(t, commitInput().Candidate, r.Candidate)
	require.NoError(t, err)
	for _, call := range f.calls {
		if len(call) > 1 && call[0] == "api" {
			endpoint, err := url.Parse(call[len(call)-1])
			require.NoError(t, err)
			require.Equal(t, "100", endpoint.Query().Get("per_page"), "GitHub requests must retain the literal pagination contract")
		}
	}
	return r
}
func TestCommitCIOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name string
		f    commitCLI
		want string
	}{
		{"empty", commitCLI{}, "pending"}, {"suite-only", commitCLI{suites: []map[string]any{suite("completed", "success")}}, "pending"},
		{"check-success", commitCLI{checks: [][]map[string]any{{check(1, "success")}}}, "passed"},
		{"status-success", commitCLI{statuses: []map[string]any{status(1, "success")}}, "passed"},
		{"suite-queued", commitCLI{checks: [][]map[string]any{{check(1, "success")}}, suites: []map[string]any{suite("queued", "")}}, "pending"},
		{"failure", commitCLI{checks: [][]map[string]any{{check(1, "failure")}}}, "failed"},
		{"status-pending", commitCLI{statuses: []map[string]any{status(1, "pending")}}, "pending"},
		{"status-error", commitCLI{statuses: []map[string]any{status(1, "error")}}, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := inspectCommit(t, &tc.f)
			require.Equal(t, tc.want, r.Outcome)
			require.Equal(t, candidateSHA, r.Checks.CandidateCommit)
			if tc.want == "failed" {
				require.NotEmpty(t, r.Feedback)
			}
		})
	}
	for _, c := range []string{"skipped", "neutral", "cancelled", "timed_out", "action_required", "stale", "startup_failure"} {
		t.Run(c, func(t *testing.T) {
			require.Equal(t, "failed", inspectCommit(t, &commitCLI{checks: [][]map[string]any{{check(1, c)}}}).Outcome)
		})
	}
}
func TestCommitCILatestAndPagination(t *testing.T) {
	old := check(1, "failure")
	newer := check(2, "success")
	require.Equal(t, "passed", inspectCommit(t, &commitCLI{checks: [][]map[string]any{{old}, {newer}}}).Outcome)
	newer["status"] = "in_progress"
	newer["conclusion"] = nil
	require.Equal(t, "pending", inspectCommit(t, &commitCLI{checks: [][]map[string]any{{old, newer}}}).Outcome)
	newer = check(2, "success")
	old["app"] = map[string]any{"id": 2}
	require.Equal(t, "failed", inspectCommit(t, &commitCLI{checks: [][]map[string]any{{newer}, {old}}}).Outcome)
	require.Equal(t, "passed", inspectCommit(t, &commitCLI{statuses: []map[string]any{status(2, "success"), status(1, "failure")}}).Outcome)
	pending := check(3, "")
	pending["name"] = "other"
	pending["status"] = "queued"
	require.Equal(t, "failed", inspectCommit(t, &commitCLI{checks: [][]map[string]any{{check(1, "failure"), pending}}}).Outcome)
}
func TestCommitCIRejectsMismatch(t *testing.T) {
	for _, tc := range []string{"status-sha", "check-sha", "suite-sha", "check-state", "status-state", "suite-state"} {
		t.Run(tc, func(t *testing.T) {
			f := &commitCLI{checks: [][]map[string]any{{check(1, "success")}}, suites: []map[string]any{suite("completed", "success")}}
			switch tc {
			case "status-sha":
				f.sha = "wrong"
			case "check-sha":
				f.checks[0][0]["head_sha"] = "wrong"
			case "suite-sha":
				f.suites[0]["head_sha"] = "wrong"
			case "check-state":
				f.checks[0][0]["status"] = "unknown"
			case "status-state":
				f.statuses = []map[string]any{status(1, "unknown")}
			case "suite-state":
				f.suites[0]["status"] = "unknown"
			}
			_, err := (Activities{Client: &Client{Command: f}}).InspectCommit(context.Background(), commitInput())
			require.Error(t, err)
		})
	}
}
func TestCommitCIFeedback(t *testing.T) {
	for _, logsErr := range []bool{false, true} {
		f := &commitCLI{checks: [][]map[string]any{{check(1, "failure")}}, logsErr: logsErr}
		r := inspectCommit(t, f)
		require.Contains(t, r.Feedback, "expected a-b")
		require.Contains(t, r.Feedback, "slugify_test.go")
		require.Contains(t, r.Feedback, "https://github.com/example/project")
		if !logsErr {
			require.Contains(t, r.Feedback, "got a--b")
			require.Contains(t, strings.Join(f.calls[len(f.calls)-1], " "), "--attempt 2")
		}
	}
	f := &commitCLI{checks: [][]map[string]any{{check(1, "failure")}}, badRun: true}
	r := inspectCommit(t, f)
	require.Equal(t, "failed", r.Outcome)
	for _, c := range f.calls {
		require.NotEqual(t, "run", c[0])
	}
	for _, text := range []string{strings.Repeat("x", 100000), strings.Repeat("😃", 30000), strings.Repeat("\"\n\\", 30000)} {
		f := &commitCLI{checks: [][]map[string]any{{}}, annotation: text}
		for i := 0; i < 200; i++ {
			c := check(int64(i+1), "failure")
			c["name"] = fmt.Sprintf("check-%d-%s", i, text[:100])
			f.checks[0] = append(f.checks[0], c)
		}
		r := inspectCommit(t, f)
		data, err := json.Marshal(r)
		require.NoError(t, err)
		require.Less(t, len(data), 64*1024)
		require.Contains(t, r.Feedback, "truncated")
	}
}
func TestCommitCIErrors(t *testing.T) {
	for _, msg := range []string{"HTTP 401", "HTTP 403", "HTTP 429 rate limit"} {
		f := &commitCLI{err: errors.New(msg)}
		_, err := (Activities{Client: &Client{Command: f}}).InspectCommit(context.Background(), commitInput())
		require.Error(t, err)
		var app *temporal.ApplicationError
		require.Equal(t, !strings.Contains(msg, "429"), errors.As(err, &app) && app.NonRetryable())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := (Activities{Client: &Client{Command: &commitCLI{}}}).InspectCommit(ctx, commitInput())
	require.ErrorIs(t, err, context.Canceled)
}

func TestCommitCIIncludesThirdPartyDiagnosticText(t *testing.T) {
	c := check(1, "failure")
	c["app"] = map[string]any{"id": 2, "slug": "external-check"}
	c["output"] = map[string]any{"title": "Validation failed", "summary": "See diagnostic output", "text": "src/parser.go:42: expected closing bracket before EOF", "annotations_count": 0}
	r := inspectCommit(t, &commitCLI{checks: [][]map[string]any{{c}}})
	require.Equal(t, "failed", r.Outcome)
	require.Contains(t, r.Feedback, "src/parser.go:42: expected closing bracket before EOF")
	require.Equal(t, r.Feedback, r.Checks.Feedback)
}
