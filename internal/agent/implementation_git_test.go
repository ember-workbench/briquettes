package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/gitops"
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

func implementationFixture(t *testing.T) (*Activities, *fakeHarness, contracts.ImplementationInput, *gitops.Activities, string) {
	t.Helper()
	a, harness, input := agentFixture(t)
	root := t.TempDir()
	store, err := artifact.New(filepath.Join(root, "artifacts"))
	if err != nil {
		t.Fatal(err)
	}
	a.Artifacts = store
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
	git := &gitops.Activities{Workspaces: a.Workspaces, Artifacts: store, GitEnv: []string{"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0=https://github.com/example/project.git", "GIT_CONFIG_KEY_1=commit.gpgsign", "GIT_CONFIG_VALUE_1=false"}}
	a.Committer = git
	a.Checkouts = git
	input.Checkout = &contracts.WorkspaceID{JobID: input.JobID, OwnerID: a.Workspaces.Owner()}
	inv := input.Invocation
	inv.StepID = "checkout-coder"
	if _, err := git.Checkout(context.Background(), contracts.CheckoutInput{Invocation: inv, Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job"}); err != nil {
		t.Fatal(err)
	}
	return a, harness, input, git, root
}

func TestImplementationReturnsCleanCommittedCandidate(t *testing.T) {
	a, _, input, _, _ := implementationFixture(t)
	result, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := a.Workspaces.Acquire(context.Background(), contracts.WorkspaceID{JobID: input.JobID, OwnerID: a.Workspaces.Owner()})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if status := gitCommand(t, lease.Path(), "status", "--porcelain"); status != "" {
		t.Fatalf("coding succeeded with dirty files: %s", status)
	}
	var output struct {
		Candidate contracts.CandidateRef `json:"candidate"`
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &output); err != nil {
		t.Fatal(err)
	}
	if head := gitCommand(t, lease.Path(), "rev-parse", "HEAD"); output.Candidate.Commit != head {
		t.Fatalf("candidate %s differs from HEAD %s", output.Candidate.Commit, head)
	}
	if count := gitCommand(t, lease.Path(), "rev-list", "--count", output.Candidate.BaseCommit+"..HEAD"); count != "1" {
		t.Fatal("expected one implementation commit:", count)
	}
}

func TestImplementationLostCompletionDoesNotRepeatAgent(t *testing.T) {
	a, harness, input, _, root := implementationFixture(t)
	first, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "artifacts", input.JobID, "receipts", input.StepID, "1.json")); err != nil {
		t.Fatal(err)
	}
	harness.fail = true
	second, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(harness.requests) != 1 || first.Candidate != second.Candidate {
		t.Fatal("lost completion repeated agent or changed commit", len(harness.requests), first, second)
	}
}

func TestImplementationDoesNotArchiveIgnoredDependencies(t *testing.T) {
	a, _, input, _, root := implementationFixture(t)
	lease, err := a.Workspaces.Acquire(context.Background(), contracts.WorkspaceID{JobID: input.JobID, OwnerID: a.Workspaces.Owner()})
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
	lease.Close()
	if _, err := a.Implement(context.Background(), input); err != nil {
		t.Fatal("ignored dependencies should never be archived:", err)
	}
	if _, err := os.Stat(filepath.Join(root, "artifacts", input.JobID, "objects")); !os.IsNotExist(err) {
		t.Fatal("implementation created file artifacts", err)
	}
}

type interruptedCommitter struct {
	WorkspaceCommitter
	fail bool
}

func (c *interruptedCommitter) CommitWorkspace(ctx context.Context, input contracts.CommitInput, lease *workspace.Lease) (contracts.CommitResult, error) {
	result, err := c.WorkspaceCommitter.CommitWorkspace(ctx, input, lease)
	if err == nil && c.fail {
		c.fail = false
		return contracts.CommitResult{}, fmt.Errorf("lost commit result")
	}
	return result, err
}
func TestImplementationRecoversCommitBeforeCompletion(t *testing.T) {
	a, harness, input, _, _ := implementationFixture(t)
	a.Committer = &interruptedCommitter{WorkspaceCommitter: a.Committer, fail: true}
	if _, err := a.Implement(context.Background(), input); err == nil || !strings.Contains(err.Error(), "lost commit result") {
		t.Fatal("missing interruption", err)
	}
	harness.fail = true
	result, err := a.Implement(context.Background(), input)
	if err != nil || len(harness.requests) != 1 {
		t.Fatal("commit retry repeated agent", err, len(harness.requests))
	}
	lease, err := a.Workspaces.Acquire(context.Background(), contracts.WorkspaceID{JobID: input.JobID, OwnerID: a.Workspaces.Owner()})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if got := gitCommand(t, lease.Path(), "rev-list", "--count", result.Candidate.BaseCommit+"..HEAD"); got != "1" {
		t.Fatal("duplicated commit", got)
	}
}
