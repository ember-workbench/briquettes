package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
)

type workspaceGitFixture struct {
	activities *codevisit.Activities
	remote     string
	git        func(string, ...string) string
}

func newWorkspaceGitFixture(t *testing.T) *workspaceGitFixture {
	t.Helper()
	root := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(context.Background(), "git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, string(output))
		return strings.TrimSpace(string(output))
	}
	remote, seed := filepath.Join(root, "remote.git"), filepath.Join(root, "seed")
	git(root, "init", "--bare", "--initial-branch=main", remote)
	git(root, "init", "--initial-branch=main", seed)
	require.NoError(t, os.WriteFile(filepath.Join(seed, "code.txt"), []byte("baseline"), 0600))
	git(seed, "add", ".")
	git(seed, "commit", "-m", "baseline")
	git(seed, "push", remote, "main")
	manager, err := workspace.New(filepath.Join(root, "workspaces"), "development")
	require.NoError(t, err)
	receipts, err := artifact.New(filepath.Join(root, "receipts"))
	require.NoError(t, err)
	client := &codevisit.Client{GitEnv: []string{"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0=https://github.com/a/b.git", "GIT_CONFIG_KEY_1=commit.gpgsign", "GIT_CONFIG_VALUE_1=false"}}
	return &workspaceGitFixture{activities: &codevisit.Activities{Workspaces: manager, Receipts: receipts, Client: client}, remote: remote, git: git}
}

func workspaceInvocation(step string, visit int) steps.Invocation {
	return steps.Invocation{ExecutionID: "job", StepID: step, Visit: visit, WorkerID: "development", WorkerRevision: "1", WorkflowDigest: "frozen"}
}

func (f *workspaceGitFixture) prepare(t *testing.T, name string, visit int) codevisit.CheckoutResult {
	t.Helper()
	inv := workspaceInvocation("prepare-"+name, visit)
	result, err := f.activities.Checkout(context.Background(), codevisit.CheckoutInput{Invocation: inv, Workspace: workspace.For(inv, "development", name), Repository: "https://github.com/a/b.git", BaseBranch: "main", WorkingBranch: "factory/job"})
	require.NoError(t, err)
	return result
}

func (f *workspaceGitFixture) path(t *testing.T, id workspace.ID) string {
	t.Helper()
	lease, err := f.activities.Workspaces.Acquire(context.Background(), id)
	require.NoError(t, err)
	path := lease.Path()
	require.NoError(t, lease.Close())
	return path
}

func TestUnchangedCommitKeepsSHA(t *testing.T) {
	f := newWorkspaceGitFixture(t)
	prepared := f.prepare(t, "working", 1)
	result, err := f.activities.Commit(context.Background(), codevisit.CommitInput{Invocation: workspaceInvocation("commit", 1), Workspace: prepared.Workspace, CommitMessage: "chore: no changes"})
	require.NoError(t, err)
	require.Equal(t, "unchanged", result.Outcome)
	require.Equal(t, prepared.Candidate, result.Candidate)
}

func TestLocalCleanCheckoutWithoutPush(t *testing.T) {
	f := newWorkspaceGitFixture(t)
	prepared := f.prepare(t, "working", 1)
	source := f.path(t, prepared.Workspace)
	require.NoError(t, os.WriteFile(filepath.Join(source, "code.txt"), []byte("implemented"), 0600))
	committed, err := f.activities.Commit(context.Background(), codevisit.CommitInput{Invocation: workspaceInvocation("commit", 1), Workspace: prepared.Workspace, CommitMessage: "fix: implementation"})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(source, "code.txt"), []byte("unfinished"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "untracked.txt"), []byte("private"), 0600))
	inv := workspaceInvocation("prepare-clean", 1)
	result, err := f.activities.Checkout(context.Background(), codevisit.CheckoutInput{Invocation: inv, Workspace: workspace.For(inv, "development", "clean"), Candidate: &committed.Candidate, Source: &prepared.Workspace})
	require.NoError(t, err)
	require.Equal(t, committed.Candidate, result.Candidate)
	clean := f.path(t, result.Workspace)
	require.NotEqual(t, source, clean)
	data, err := os.ReadFile(filepath.Join(clean, "code.txt"))
	require.NoError(t, err)
	require.Equal(t, "implemented", string(data))
	_, err = os.Stat(filepath.Join(clean, "untracked.txt"))
	require.True(t, os.IsNotExist(err))
	data, err = os.ReadFile(filepath.Join(source, "code.txt"))
	require.NoError(t, err)
	require.Equal(t, "unfinished", string(data))
	require.Empty(t, f.git(f.remote, "for-each-ref", "--format=%(refname)", "refs/heads/factory/job"))
}

func TestPrepareNewVisitAndRetry(t *testing.T) {
	f := newWorkspaceGitFixture(t)
	first := f.prepare(t, "working", 1)
	path := f.path(t, first.Workspace)
	require.NoError(t, os.WriteFile(filepath.Join(path, "discarded"), []byte("old"), 0600))
	second := f.prepare(t, "working", 2)
	require.Equal(t, first.Workspace, second.Workspace)
	_, err := os.Stat(filepath.Join(path, "discarded"))
	require.True(t, os.IsNotExist(err))
	require.NoError(t, os.WriteFile(filepath.Join(path, "keep"), []byte("later work"), 0600))
	require.Equal(t, first, f.prepare(t, "working", 1))
	require.Equal(t, second, f.prepare(t, "working", 2))
	data, err := os.ReadFile(filepath.Join(path, "keep"))
	require.NoError(t, err)
	require.Equal(t, "later work", string(data))
}

func TestGitReceiptsDoNotConcealMissingCheckout(t *testing.T) {
	f := newWorkspaceGitFixture(t)
	prepared := f.prepare(t, "working", 1)
	input := codevisit.CommitInput{Invocation: workspaceInvocation("commit", 1), Workspace: prepared.Workspace, CommitMessage: "chore: unchanged"}
	committed, err := f.activities.Commit(context.Background(), input)
	require.NoError(t, err)
	push := codevisit.PushInput{Invocation: workspaceInvocation("push", 1), Workspace: prepared.Workspace, Candidate: committed.Candidate}
	_, err = f.activities.Push(context.Background(), push)
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(filepath.Join(f.path(t, prepared.Workspace), ".git")))
	_, err = f.activities.Commit(context.Background(), input)
	require.Error(t, err)
	_, err = f.activities.Push(context.Background(), push)
	require.Error(t, err)
}

func TestHistoricalGitReceiptPreservesLaterWork(t *testing.T) {
	f := newWorkspaceGitFixture(t)
	prepared := f.prepare(t, "working", 1)
	path := f.path(t, prepared.Workspace)
	input := codevisit.CommitInput{Invocation: workspaceInvocation("commit", 1), Workspace: prepared.Workspace, CommitMessage: "fix: first"}
	require.NoError(t, os.WriteFile(filepath.Join(path, "code.txt"), []byte("first"), 0600))
	first, err := f.activities.Commit(context.Background(), input)
	require.NoError(t, err)
	next := input
	next.Visit++
	next.CommitMessage = "fix: second"
	require.NoError(t, os.WriteFile(filepath.Join(path, "code.txt"), []byte("second"), 0600))
	second, err := f.activities.Commit(context.Background(), next)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(path, "later"), []byte("keep"), 0600))
	recovered, err := f.activities.Commit(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, first, recovered)
	require.Equal(t, second.Candidate.Commit, f.git(path, "rev-parse", "HEAD"))
	data, err := os.ReadFile(filepath.Join(path, "later"))
	require.NoError(t, err)
	require.Equal(t, "keep", string(data))
}
