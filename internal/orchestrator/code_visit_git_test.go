package orchestrator

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
)

type visitHarness func(context.Context, harness.Request) (string, error)

func (f visitHarness) Run(ctx context.Context, r harness.Request) (string, error) { return f(ctx, r) }

func TestCodeVisitsPublishReviewerChangesIntoFreshCoder(t *testing.T) {
	root := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	remote := filepath.Join(root, "remote.git")
	seed := filepath.Join(root, "seed")
	git(root, "init", "--bare", "--initial-branch=main", remote)
	git(root, "init", "--initial-branch=main", seed)
	require.NoError(t, os.WriteFile(filepath.Join(seed, "code.txt"), []byte("baseline"), 0600))
	git(seed, "add", ".")
	git(seed, "commit", "-m", "baseline")
	git(seed, "push", remote, "main")
	store, err := artifact.New(filepath.Join(root, "artifacts"))
	require.NoError(t, err)
	coderManager, err := workspace.New(filepath.Join(root, "coder"), "coder")
	require.NoError(t, err)
	reviewerManager, err := workspace.New(filepath.Join(root, "reviewer"), "reviewer")
	require.NoError(t, err)
	gitEnv := []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0=https://github.com/a/b.git"}
	coderGit := &gitops.Activities{Workspaces: coderManager, Receipts: store, Client: &gitops.Client{GitEnv: gitEnv}}
	reviewerGit := &gitops.Activities{Workspaces: reviewerManager, Receipts: store, Client: &gitops.Client{GitEnv: gitEnv}}
	var firstPath, reviewCommit string
	codeCalls, reviewCalls := 0, 0
	briquettes := visitHarness(func(_ context.Context, r harness.Request) (string, error) {
		switch r.ResultContract {
		case "implementation":
			codeCalls++
			if r.Round == 1 {
				firstPath = r.Repo
			} else {
				require.NotEqual(t, firstPath, r.Repo)
				require.Equal(t, reviewCommit, git(r.Repo, "rev-parse", "HEAD"))
				data, err := os.ReadFile(filepath.Join(r.Repo, "review.txt"))
				require.NoError(t, err)
				require.Equal(t, "reviewer change", string(data))
				_, err = os.Stat(filepath.Join(r.Repo, "retry-only"))
				require.True(t, os.IsNotExist(err))
			}
			require.NoError(t, os.WriteFile(filepath.Join(r.Repo, "code.txt"), []byte("implementation"), 0600))
			return `{"code":"completed","summary":"implemented","commit_title":"fix: implementation"}`, nil
		case "review":
			reviewCalls++
			if reviewCalls == 1 {
				require.NoError(t, os.WriteFile(filepath.Join(r.Repo, "review.txt"), []byte("reviewer change"), 0600))
				return `{"code":"changes_requested","summary":"fixed review finding","feedback":"finish follow-up","commit_title":"fix: review"}`, nil
			}
			return `{"code":"approved","summary":"approved","feedback":"","commit_title":"review: approved"}`, nil
		default:
			return "", errors.New("unexpected agent mode")
		}
	})
	coder := &agent.Activities{Harness: briquettes, Workspaces: coderManager, Receipts: store, Checkouts: coderGit.Client}
	reviewer := &agent.Activities{Harness: briquettes, Workspaces: reviewerManager, Receipts: store, Checkouts: reviewerGit.Client}
	selectGit := func(worker string) *gitops.Activities {
		if worker == "coder" {
			return coderGit
		}
		return reviewerGit
	}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(func(ctx context.Context, i gitops.CheckoutInput) (gitops.CheckoutResult, error) {
		return selectGit(i.WorkerID).Checkout(ctx, i)
	}, activity.RegisterOptions{Name: gitops.CheckoutActivity})
	env.RegisterActivityWithOptions(coder.Implement, activity.RegisterOptions{Name: agent.ImplementActivity})
	env.RegisterActivityWithOptions(reviewer.Review, activity.RegisterOptions{Name: agent.AgentReviewActivity})
	lostCommit, lostPush := false, false
	env.RegisterActivityWithOptions(func(ctx context.Context, i gitops.CommitInput) (gitops.CommitResult, error) {
		result, err := selectGit(i.WorkerID).Commit(ctx, i)
		if err != nil {
			return result, err
		}
		if !lostCommit {
			lostCommit = true
			return result, errors.New("lost commit reply")
		}
		return result, nil
	}, activity.RegisterOptions{Name: gitops.CommitWorkspaceActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, i gitops.PushInput) (gitops.PushResult, error) {
		result, err := selectGit(i.WorkerID).Push(ctx, i)
		if err != nil {
			return result, err
		}
		if i.WorkerID == "reviewer" && i.Visit == 1 {
			reviewCommit = i.Candidate.Commit
		}
		if i.WorkerID == "coder" && i.Visit == 1 {
			lease, err := coderManager.Acquire(ctx, i.Workspace)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(lease.Path(), "retry-only"), []byte("local"), 0600))
			lease.Close()
		}
		if !lostPush {
			lostPush = true
			return result, errors.New("lost push reply")
		}
		return result, nil
	}, activity.RegisterOptions{Name: gitops.PushCandidateActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, i githubpr.Input) (githubpr.Result, error) {
		return githubpr.Result{Outcome: "completed", URL: "https://github.com/a/b/pull/1"}, nil
	}, activity.RegisterOptions{Name: githubpr.ActivityName})
	env.RegisterActivityWithOptions(func(_ context.Context, i githubci.Input) (githubci.Result, error) {
		return githubci.Result{Outcome: "passed", Candidate: i.Candidate, Checks: githubci.CheckReport{Status: "passed", CandidateCommit: i.Candidate.Commit}}, nil
	}, activity.RegisterOptions{Name: githubci.ActivityName})
	snapshot := configuredExecution(t)
	for n := range snapshot.Definition.Steps {
		delete(snapshot.Definition.Steps[n].With, "instruction_files")
	}
	env.ExecuteWorkflow(Workflow, snapshot)
	require.NoError(t, env.GetWorkflowError())
	var result execution.Result
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, "approved", result.Outcome)
	require.Equal(t, 2, codeCalls)
	require.Equal(t, 2, reviewCalls)
	require.NotEmpty(t, reviewCommit)
	head := git(remote, "rev-parse", "refs/heads/factory/job")
	require.NotEqual(t, reviewCommit, head)
	require.Equal(t, "4", git(remote, "rev-list", "--count", snapshot.Inputs["base_branch"]+".."+head))
	require.Equal(t, "review: approved\n\nSummary:\napproved", git(remote, "show", "-s", "--format=%B", head))
	require.Equal(t, "fix: review\n\nSummary:\nfixed review finding\n\nReview feedback:\nfinish follow-up", git(remote, "show", "-s", "--format=%B", reviewCommit))
	require.Equal(t, git(remote, "rev-parse", head+"^{tree}"), git(remote, "rev-parse", head+"^^{tree}"))
	require.Equal(t, "fix: implementation\n\nSummary:\nimplemented", git(remote, "show", "-s", "--format=%B", head+"^"))
}
