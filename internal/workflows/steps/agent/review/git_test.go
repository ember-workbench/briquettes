package review

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

func gitCommand(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func reviewFixture(t *testing.T) (*Activities, *fakeHarness, Input, *codevisit.Activities, string) {
	t.Helper()
	a, fake, input := agentFixture(t)
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	seed := filepath.Join(root, "seed")
	gitCommand(t, root, "init", "--bare", "--initial-branch=main", remote)
	gitCommand(t, root, "init", "--initial-branch=main", seed)
	require.NoError(t, os.WriteFile(filepath.Join(seed, "code.txt"), []byte("baseline"), 0600))
	gitCommand(t, seed, "add", ".")
	gitCommand(t, seed, "commit", "-m", "baseline")
	gitCommand(t, seed, "push", remote, "HEAD:main", "HEAD:factory/job")
	commit := gitCommand(t, seed, "rev-parse", "HEAD")
	candidate := codevisit.CandidateRef{Repository: "https://github.com/example/project.git", BaseCommit: commit, Commit: commit, WorkingBranch: "factory/job"}
	manager, err := workspace.New(t.TempDir(), "reviewer")
	require.NoError(t, err)
	a.Workspaces = manager
	git := &codevisit.Activities{Workspaces: manager, Receipts: a.Receipts, Client: &codevisit.Client{GitEnv: []string{"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0=https://github.com/example/project.git", "GIT_CONFIG_KEY_1=commit.gpgsign", "GIT_CONFIG_VALUE_1=false"}}}
	a.Checkouts = git.Client
	input.WorkerID, input.StepID = "reviewer", "review"
	input.Candidate = &candidate
	checkout, err := git.Checkout(context.Background(), codevisit.CheckoutInput{Invocation: gitInvocation(input.Invocation, "prepare"), Workspace: workspace.For(input.Invocation, "reviewer", "working"), Candidate: &candidate})
	require.NoError(t, err)
	input.Workspace = checkout.Workspace
	return a, fake, input, git, remote
}

func gitInvocation(inv steps.Invocation, step string) steps.Invocation {
	inv.StepID += "-" + step
	return inv
}
