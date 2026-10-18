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
	"github.com/ember-workbench/briquettes/internal/contracts"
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
	coderGit := &gitops.Activities{Workspaces: coderManager, Artifacts: store, Client: &gitops.Client{GitEnv: gitEnv}}
	reviewerGit := &gitops.Activities{Workspaces: reviewerManager, Artifacts: store, Client: &gitops.Client{GitEnv: gitEnv}}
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
			return `{"summary":"implemented","commit_message":"fix: implementation"}`, nil
		case "review":
			reviewCalls++
			if reviewCalls == 1 {
				require.NoError(t, os.WriteFile(filepath.Join(r.Repo, "review.txt"), []byte("reviewer change"), 0600))
				return `{"summary":"fixed review finding","approved":false,"feedback":"finish follow-up","commit_message":"fix: review"}`, nil
			}
			return `{"summary":"approved","approved":true,"feedback":"","commit_message":"review: approved"}`, nil
		default:
			return "", errors.New("unexpected agent mode")
		}
	})
	coder := &agent.Activities{Harness: briquettes, Workspaces: coderManager, Artifacts: store, Checkouts: coderGit.Client}
	reviewer := &agent.Activities{Harness: briquettes, Workspaces: reviewerManager, Artifacts: store, Checkouts: reviewerGit.Client}
	selectGit := func(worker string) *gitops.Activities {
		if worker == "coder" {
			return coderGit
		}
		return reviewerGit
	}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(func(ctx context.Context, i contracts.CheckoutInput) (contracts.CheckoutResult, error) {
		return selectGit(i.WorkerID).Checkout(ctx, i)
	}, activity.RegisterOptions{Name: contracts.CheckoutActivity})
	env.RegisterActivityWithOptions(coder.Implement, activity.RegisterOptions{Name: contracts.ImplementActivity})
	env.RegisterActivityWithOptions(reviewer.Review, activity.RegisterOptions{Name: contracts.AgentReviewActivity})
	lostCommit, lostPush := false, false
	env.RegisterActivityWithOptions(func(ctx context.Context, i contracts.CommitInput) (contracts.CommitResult, error) {
		result, err := selectGit(i.WorkerID).Commit(ctx, i)
		if err != nil {
			return result, err
		}
		if !lostCommit {
			lostCommit = true
			return result, errors.New("lost commit reply")
		}
		return result, nil
	}, activity.RegisterOptions{Name: contracts.CommitWorkspaceActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, i contracts.PushInput) (contracts.PushResult, error) {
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
	}, activity.RegisterOptions{Name: contracts.PushCandidateActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.PRInput) (contracts.PRResult, error) {
		return contracts.PRResult{Outcome: "completed", URL: "https://github.com/a/b/pull/1"}, nil
	}, activity.RegisterOptions{Name: contracts.CreateGitHubPRActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, i contracts.CIInput) (contracts.CIResult, error) {
		return contracts.CIResult{Outcome: "passed", Candidate: i.Candidate, Checks: contracts.CICheckReport{Status: "passed", CandidateCommit: i.Candidate.Commit}}, nil
	}, activity.RegisterOptions{Name: contracts.InspectGitHubCIActivity})
	execution := configuredExecution(t)
	for n := range execution.Definition.Steps {
		delete(execution.Definition.Steps[n].With, "instruction_files")
	}
	env.ExecuteWorkflow(Workflow, execution)
	require.NoError(t, env.GetWorkflowError())
	var result contracts.ExecutionResult
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, "approved", result.Outcome)
	require.Equal(t, 2, codeCalls)
	require.Equal(t, 2, reviewCalls)
	require.NotEmpty(t, reviewCommit)
	require.Equal(t, reviewCommit, git(remote, "rev-parse", "refs/heads/factory/job"))
}
