package implement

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

func implementationFixture(t *testing.T) (*Activities, *fakeHarness, Input, *codevisit.Activities, string) {
	t.Helper()
	a, harness, input := agentFixture(t)
	root := t.TempDir()
	store, err := artifact.New(filepath.Join(root, "artifacts"))
	if err != nil {
		t.Fatal(err)
	}
	a.Receipts = store
	remote := filepath.Join(root, "remote.git")
	gitCommand(t, root, "init", "--bare", "--initial-branch=main", remote)
	seed := filepath.Join(root, "seed")
	gitCommand(t, root, "init", "--initial-branch=main", seed)
	if err := os.WriteFile(filepath.Join(seed, "code.txt"), []byte("baseline"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seed, ".gitignore"), []byte("node_modules/\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gitCommand(t, seed, "add", ".")
	gitCommand(t, seed, "commit", "-m", "baseline")
	gitCommand(t, seed, "push", remote, "main")
	git := &codevisit.Activities{Workspaces: a.Workspaces, Receipts: store, Client: &codevisit.Client{GitEnv: []string{"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0=https://github.com/example/project.git", "GIT_CONFIG_KEY_1=commit.gpgsign", "GIT_CONFIG_VALUE_1=false"}}}
	a.Checkouts = git.Client
	input.Workspace = workspace.For(input.Invocation, a.Workspaces.Group(), "working")
	input.Repository = "https://github.com/example/project.git"
	input.BaseBranch = "main"
	input.WorkingBranch = "factory/job"
	prepareImplementation(t, git, &input)
	return a, harness, input, git, root
}

func TestImplementationLeavesChangesForSeparateCommit(t *testing.T) {
	a, _, input, _, _ := implementationFixture(t)
	result, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := a.Workspaces.Acquire(context.Background(), input.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	if status := gitCommand(t, lease.Path(), "status", "--porcelain"); status == "" {
		t.Fatal("implementation committed implicitly")
	}
	if got := gitCommand(t, lease.Path(), "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatal("unexpected commit", got)
	}
	if result.CommitTitle != "fix: task" {
		t.Fatal(result)
	}
}

func TestImplementationLostCompletionDoesNotRepeatAgent(t *testing.T) {
	a, harness, input, _, root := implementationFixture(t)
	first, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "artifacts", input.ExecutionID, "receipts", input.StepID, "1.json")); err != nil {
		t.Fatal(err)
	}
	harness.fail = true
	second, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(harness.requests) != 1 || first != second {
		t.Fatal("lost completion repeated agent or changed commit", len(harness.requests), first, second)
	}
}

func TestImplementationDoesNotArchiveIgnoredDependencies(t *testing.T) {
	a, _, input, _, root := implementationFixture(t)
	lease, err := a.Workspaces.Acquire(context.Background(), input.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	dependency := filepath.Join(lease.Path(), "node_modules")
	if err := os.MkdirAll(dependency, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(dependency, "external-dependency")); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Implement(context.Background(), input); err != nil {
		t.Fatal("ignored dependencies should never be archived:", err)
	}
	if _, err := os.Stat(filepath.Join(root, "artifacts", input.ExecutionID, "objects")); !os.IsNotExist(err) {
		t.Fatal("implementation created file artifacts", err)
	}
}

func prepareImplementation(t *testing.T, git *codevisit.Activities, input *Input) {
	t.Helper()
	input.Workspace = workspace.For(input.Invocation, git.Workspaces.Group(), "working")
	result, err := git.Checkout(context.Background(), codevisit.CheckoutInput{Invocation: gitInvocation(input.Invocation, "prepare"), Workspace: input.Workspace, Repository: input.Repository, BaseBranch: input.BaseBranch, WorkingBranch: input.WorkingBranch, Candidate: input.Candidate})
	if err != nil {
		t.Fatal(err)
	}
	input.Candidate = &result.Candidate
}

func gitCommandWithEnv(t *testing.T, git *codevisit.Activities, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), git.Client.GitEnv...)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s %v", args, data, err)
	}
}

func gitInvocation(inv steps.Invocation, step string) steps.Invocation {
	inv.StepID += "-" + step
	return inv
}
