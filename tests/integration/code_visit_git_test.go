package integration

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/review"
	"github.com/ember-workbench/briquettes/internal/workspace"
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
	gitEnv := []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=url." + remote + ".insteadOf",
		"GIT_CONFIG_VALUE_0=https://github.com/a/b.git",
	}
	coderGit := &codevisit.Activities{Workspaces: coderManager, Receipts: store, Client: &codevisit.Client{GitEnv: gitEnv}}
	reviewerGit := &codevisit.Activities{Workspaces: reviewerManager, Receipts: store, Client: &codevisit.Client{GitEnv: gitEnv}}
	var firstPath, reviewCommit string
	codeCalls, reviewCalls := 0, 0
	briquettes := visitHarness(func(_ context.Context, r harness.Request) (string, error) {
		switch {
		case bytes.Equal(r.ResultSchema, implement.ResponseSchema()):
			codeCalls++
			if codeCalls == 1 {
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
		case bytes.Equal(r.ResultSchema, review.ResponseSchema()):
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
	coder := &implement.Activities{
		Agent:      &agentinvocation.Briquettes{Executor: &agent.Executor{Harness: briquettes}},
		Workspaces: coderManager,
		Receipts:   store,
		Checkouts:  coderGit.Client,
	}
	reviewer := &review.Activities{
		Agent:      &agentinvocation.Briquettes{Executor: &agent.Executor{Harness: briquettes}},
		Workspaces: reviewerManager,
		Receipts:   store,
		Checkouts:  reviewerGit.Client,
	}
	selectGit := func(worker string) *codevisit.Activities {
		if worker == "coder" {
			return coderGit
		}
		return reviewerGit
	}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(func(ctx context.Context, i codevisit.CheckoutInput) (codevisit.CheckoutResult, error) {
		return selectGit(i.WorkerID).Checkout(ctx, i)
	}, activity.RegisterOptions{Name: codevisit.CheckoutActivity})
	env.RegisterActivityWithOptions(coder.Implement, activity.RegisterOptions{Name: implement.ActivityName})
	env.RegisterActivityWithOptions(reviewer.Review, activity.RegisterOptions{Name: review.ActivityName})
	lostCommit, lostPush := false, false
	env.RegisterActivityWithOptions(func(ctx context.Context, i codevisit.CommitInput) (codevisit.CommitResult, error) {
		result, err := selectGit(i.WorkerID).Commit(ctx, i)
		if err != nil {
			return result, err
		}
		if !lostCommit {
			lostCommit = true
			return result, errors.New("lost commit reply")
		}
		return result, nil
	}, activity.RegisterOptions{Name: codevisit.CommitWorkspaceActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, i codevisit.PushInput) (codevisit.PushResult, error) {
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
	}, activity.RegisterOptions{Name: codevisit.PushCandidateActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, i githubpr.Input) (githubpr.Result, error) {
		return githubpr.Result{Outcome: "completed", URL: "https://github.com/a/b/pull/1"}, nil
	}, activity.RegisterOptions{Name: githubpr.ActivityName})
	env.RegisterActivityWithOptions(func(_ context.Context, i githubci.Input) (githubci.Result, error) {
		return githubci.Result{
			Outcome:   "passed",
			Candidate: i.Candidate,
			Checks:    githubci.CheckReport{Status: "passed", CandidateCommit: i.Candidate.Commit},
		}, nil
	}, activity.RegisterOptions{Name: githubci.ActivityName})
	snapshot := codeVisitExecution(t)
	host, err := newTestOrchestrator()
	require.NoError(t, err)
	env.ExecuteWorkflow(host.Workflow, snapshot)
	require.NoError(t, env.GetWorkflowError())
	var result executionmodel.Result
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

func codeVisitExecution(t *testing.T) executionmodel.Snapshot {
	t.Helper()
	data, err := os.ReadFile("../fixtures/workflows/software-change/workflow.yaml")
	require.NoError(t, err)
	d, err := definition.Parse(data)
	require.NoError(t, err)
	return executionmodel.Snapshot{
		ExecutionID: "job",
		Request:     executionmodel.RequestContext{Workflow: d.Name},
		Digest:      "digest",
		Definition:  d,
		Inputs: map[string]string{
			"repository":     "https://github.com/a/b.git",
			"base_branch":    "main",
			"working_branch": "factory/job",
			"task_title":     "fix",
		},
		Workers: map[string]definition.WorkerDescriptor{
			"coder":    {ID: "coder", Queue: "coder", Revision: "1", WorkspaceOwner: "coder"},
			"reviewer": {ID: "reviewer", Queue: "reviewer", Revision: "1", WorkspaceOwner: "reviewer"},
			"github":   {ID: "github", Queue: "github", Revision: "1"},
		},
	}
}
