package githubpr

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"errors"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

const headSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const prURL = "https://github.com/example/project/pull/7"

func input() contracts.PRInput {
	return contracts.PRInput{Candidate: contracts.CandidateRef{Repository: "https://github.com/example/project.git", Commit: headSHA, WorkingBranch: "factory/job"}, BaseBranch: "main", Title: "Fix $(literal)\nmore task", Body: "Summary `literal`"}
}
func pr() map[string]any {
	return map[string]any{"number": 7, "html_url": prURL, "state": "open", "merged_at": nil, "head": map[string]any{"sha": headSHA, "ref": "factory/job", "repo": map[string]any{"full_name": "example/project"}}, "base": map[string]any{"ref": "main", "repo": map[string]any{"full_name": "example/project"}}}
}

type fake struct {
	existing   []map[string]any
	creates    int
	uncertain  bool
	err        error
	moved      bool
	createArgs []string
}

func (f *fake) Output(ctx context.Context, args ...string) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if f.err != nil {
		return nil, f.err
	}
	endpoint := ""
	for _, arg := range args {
		if strings.HasPrefix(arg, "repos/") {
			endpoint = arg
			break
		}
	}
	switch {
	case strings.Contains(endpoint, "/branches/"):
		sha := headSHA
		if f.moved && f.creates > 0 {
			sha = strings.Repeat("b", 40)
		}
		return json.Marshal(map[string]any{"commit": map[string]string{"sha": sha}})
	case strings.Contains(endpoint, "/pulls?"):
		return json.Marshal([]any{f.existing})
	case strings.HasSuffix(endpoint, "/pulls"):
		f.creates++
		f.createArgs = args
		f.existing = []map[string]any{pr()}
		if f.uncertain {
			return nil, fmt.Errorf("connection lost after creation")
		}
		return json.Marshal(pr())
	default:
		return nil, fmt.Errorf("unexpected argv: %q", args)
	}
}
func TestCreateReconcilesPR(t *testing.T) {
	for _, tc := range []struct {
		name        string
		existing    bool
		uncertain   bool
		wantCreates int
	}{{"new", false, false, 1}, {"existing", true, false, 0}, {"lost-response", false, true, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{uncertain: tc.uncertain}
			if tc.existing {
				f.existing = []map[string]any{pr()}
			}
			a := Activities{Command: f}
			for i := 0; i < 2; i++ {
				r, err := a.Create(context.Background(), input())
				require.NoError(t, err)
				require.Equal(t, "completed", r.Outcome)
				require.Equal(t, prURL, r.URL)
			}
			require.Equal(t, tc.wantCreates, f.creates)
			if f.creates > 0 {
				require.Contains(t, f.createArgs, "title=Fix $(literal)")
				require.Contains(t, f.createArgs, "body=Summary `literal`")
			}
		})
	}
}
func TestCreateRejectsMismatch(t *testing.T) {
	for _, tc := range []string{"head-sha", "head-repo", "base-repo", "base", "head", "closed", "merged", "ambiguous", "branch-moved"} {
		t.Run(tc, func(t *testing.T) {
			p := pr()
			f := &fake{existing: []map[string]any{p}}
			switch tc {
			case "head-sha":
				p["head"].(map[string]any)["sha"] = strings.Repeat("b", 40)
			case "head-repo":
				p["head"].(map[string]any)["repo"] = map[string]string{"full_name": "other/project"}
			case "base-repo":
				p["base"].(map[string]any)["repo"] = map[string]string{"full_name": "other/project"}
			case "base":
				p["base"].(map[string]any)["ref"] = "other"
			case "head":
				p["head"].(map[string]any)["ref"] = "other"
			case "closed":
				p["state"] = "closed"
			case "merged":
				p["merged_at"] = "2026-10-17T00:00:00Z"
			case "ambiguous":
				f.existing = append(f.existing, pr())
			case "branch-moved":
				f.existing = nil
				f.moved = true
			}
			r, err := (Activities{Command: f}).Create(context.Background(), input())
			require.Error(t, err)
			require.Empty(t, r.URL)
		})
	}
}
func TestCreateErrors(t *testing.T) {
	for _, tc := range []struct {
		message  string
		nonretry bool
	}{{"HTTP 401", true}, {"HTTP 403", true}, {"HTTP 429 rate limit", false}} {
		t.Run(tc.message, func(t *testing.T) {
			_, err := (Activities{Command: &fake{err: errors.New(tc.message)}}).Create(context.Background(), input())
			require.Error(t, err)
			var app *temporal.ApplicationError
			nonretry := errors.As(err, &app) && app.NonRetryable()
			require.Equal(t, tc.nonretry, nonretry)
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := (Activities{Command: &fake{}}).Create(ctx, input())
	require.ErrorIs(t, err, context.Canceled)
}
func TestCreateInvalidInput(t *testing.T) {
	for _, tc := range []string{"repo", "sha", "branch", "base", "title"} {
		t.Run(tc, func(t *testing.T) {
			i := input()
			switch tc {
			case "repo":
				i.Candidate.Repository = "https://github.com/a/b/extra"
			case "sha":
				i.Candidate.Commit = "main"
			case "branch":
				i.Candidate.WorkingBranch = "bad..ref"
			case "base":
				i.BaseBranch = ""
			case "title":
				i.Title = "\n "
			}
			f := &fake{}
			_, err := (Activities{Command: f}).Create(context.Background(), i)
			require.Error(t, err)
			require.Zero(t, f.creates)
		})
	}
}

// A concurrent creation can return 422 while the subsequent read is rate limited.
// The next activity attempt must be allowed to reconcile the existing PR.
type duplicateThenTransient struct {
	fake
	lookupFailed bool
}

func (f *duplicateThenTransient) Output(ctx context.Context, args ...string) ([]byte, error) {
	endpoint := ""
	for _, arg := range args {
		if strings.HasPrefix(arg, "repos/") {
			endpoint = arg
			break
		}
	}
	if strings.Contains(endpoint, "/pulls?") && f.creates > 0 && !f.lookupFailed {
		f.lookupFailed = true
		return nil, errors.New("HTTP 429 rate limit")
	}
	data, err := f.fake.Output(ctx, args...)
	if err == nil && strings.HasSuffix(endpoint, "/pulls") {
		return nil, errors.New("HTTP 422: a pull request already exists")
	}
	return data, err
}
func TestCreateRetriesTransientReconciliationAfterDuplicate(t *testing.T) {
	f := &duplicateThenTransient{}
	a := Activities{Command: f}
	_, err := a.Create(context.Background(), input())
	require.Error(t, err)
	var app *temporal.ApplicationError
	require.False(t, errors.As(err, &app) && app.NonRetryable(), "a transient reconciliation failure must permit retry")
	r, err := a.Create(context.Background(), input())
	require.NoError(t, err)
	require.Equal(t, prURL, r.URL)
	require.Equal(t, 1, f.creates)
}
