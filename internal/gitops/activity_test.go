package gitops

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"example.com/software-factory/internal/artifact"
	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/workspace"
)

func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s %v", args, data, err)
	}
	return strings.TrimSpace(string(data))
}
func fixture(t *testing.T) (*Activities, string) {
	t.Helper()
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	testGit(t, root, "init", "--bare", "--initial-branch=main", remote)
	seed := filepath.Join(root, "seed")
	testGit(t, root, "init", "--initial-branch=main", seed)
	os.WriteFile(filepath.Join(seed, "code.txt"), []byte("baseline"), 0644)
	testGit(t, seed, "add", ".")
	testGit(t, seed, "commit", "-m", "baseline")
	testGit(t, seed, "push", remote, "main")
	manager, _ := workspace.New(filepath.Join(root, "workspaces"), "coder")
	store, _ := artifact.New(filepath.Join(root, "artifacts"))
	a := &Activities{Workspaces: manager, Artifacts: store, GitEnv: []string{"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0=https://github.com/example/project.git", "GIT_CONFIG_KEY_1=commit.gpgsign", "GIT_CONFIG_VALUE_1=false"}}
	return a, remote
}
func invocation(step string) contracts.Invocation {
	return contracts.Invocation{JobID: "job", StepID: step, Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "workflow"}
}
func prepare(t *testing.T, a *Activities) contracts.PrepareResult {
	t.Helper()
	out, err := a.Prepare(context.Background(), contracts.PrepareInput{Invocation: invocation("prepare"), Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job"})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func changedCheckpoint(t *testing.T, a *Activities) contracts.ArtifactRef {
	t.Helper()
	lease, err := a.Workspaces.Acquire(context.Background(), contracts.WorkspaceID{JobID: "job", PersonaID: "coder"})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	os.WriteFile(filepath.Join(lease.Path(), "code.txt"), []byte("implemented"), 0644)
	ref, err := a.Artifacts.Snapshot(context.Background(), "job", lease.Path())
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestPreparePreservesPartialWork(t *testing.T) {
	a, _ := fixture(t)
	first := prepare(t, a)
	ref := changedCheckpoint(t, a)
	second := prepare(t, a)
	if first.BaseCommit != second.BaseCommit || ref.ID == "" {
		t.Fatal("baseline changed")
	}
	lease, _ := a.Workspaces.Acquire(context.Background(), first.Workspace)
	defer lease.Close()
	data, _ := os.ReadFile(filepath.Join(lease.Path(), "code.txt"))
	if string(data) != "implemented" {
		t.Fatal("partial work overwritten")
	}
}

func TestCommitLostReply(t *testing.T) {
	a, remote := fixture(t)
	prepare(t, a)
	ctx := context.Background()
	input := contracts.CommitInput{Invocation: invocation("commit"), Checkpoint: changedCheckpoint(t, a), CommitMessage: "fix: task\n\nPreserve $(commands) and --flags as text."}
	first, err := a.Commit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	// Remove only the public completion receipt to model response loss after the
	// commit was written. The durable intent still identifies that exact commit.
	if err := os.Remove(filepath.Join(filepath.Dir(remote), "artifacts", "job", "receipts", "commit", "1.json")); err != nil {
		t.Fatal(err)
	}
	second, err := a.Commit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if first.Candidate.Commit != second.Candidate.Commit {
		t.Fatal("retry created another commit")
	}
	lease, _ := a.Workspaces.Acquire(ctx, contracts.WorkspaceID{JobID: "job", PersonaID: "coder"})
	defer lease.Close()
	if got := testGit(t, lease.Path(), "log", "-1", "--format=%B"); got != input.CommitMessage {
		t.Fatalf("message changed: %q", got)
	}
	if got := testGit(t, lease.Path(), "rev-list", "--count", first.Candidate.BaseCommit+"..HEAD"); got != "1" {
		t.Fatal("extra commits:", got)
	}
	lease.Close()
	input.CommitMessage = "different"
	if _, err := a.Commit(ctx, input); err == nil {
		t.Fatal("changed message reused invocation")
	}
}

func TestPushLostReplyAndConflict(t *testing.T) {
	a, remote := fixture(t)
	prepare(t, a)
	ctx := context.Background()
	candidate, err := a.Commit(ctx, contracts.CommitInput{Invocation: invocation("commit"), Checkpoint: changedCheckpoint(t, a), CommitMessage: "fix: task"})
	if err != nil {
		t.Fatal(err)
	}
	input := contracts.PushInput{Invocation: invocation("push"), Candidate: candidate.Candidate}
	if _, err := a.Push(ctx, input); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(remote), "artifacts", "job", "receipts", "push", "1.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Push(ctx, input); err != nil {
		t.Fatal(err)
	}
	if got := testGit(t, remote, "rev-parse", "refs/heads/factory/job"); got != candidate.Candidate.Commit {
		t.Fatal(got)
	}
	testGit(t, remote, "update-ref", "refs/heads/factory/job", candidate.Candidate.BaseCommit)
	input.Visit = 2
	if _, err := a.Push(ctx, input); err == nil {
		t.Fatal("unexpected remote movement accepted")
	}
}

func TestPortableCandidateReconstructsExactCommits(t *testing.T) {
	a, _ := fixture(t)
	prepare(t, a)
	ctx := context.Background()
	result, err := a.Commit(ctx, contracts.CommitInput{Invocation: invocation("commit"), Checkpoint: changedCheckpoint(t, a), CommitMessage: "fix: portable"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := a.Artifacts.Open(ctx, "job", result.Candidate.GitArtifact)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	dir := t.TempDir()
	bundle := filepath.Join(dir, "candidate.bundle")
	file, err := os.Create(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(file, r); err != nil {
		t.Fatal(err)
	}
	file.Close()
	checkout := filepath.Join(dir, "review")
	testGit(t, dir, "clone", "--no-checkout", bundle, checkout)
	testGit(t, checkout, "checkout", "--detach", result.Candidate.Commit)
	if head := testGit(t, checkout, "rev-parse", "HEAD"); head != result.Candidate.Commit {
		t.Fatal(head)
	}
	testGit(t, checkout, "cat-file", "-e", result.Candidate.BaseCommit+"^{commit}")
	data, err := os.ReadFile(filepath.Join(checkout, "code.txt"))
	if err != nil || string(data) != "implemented" {
		t.Fatal(string(data), err)
	}
	reader := Materializer{Artifacts: a.Artifacts}
	separate := filepath.Join(t.TempDir(), "checkout")
	if err := reader.Materialize(ctx, "job", result.Candidate, separate); err != nil {
		t.Fatal(err)
	}
	if got := testGit(t, separate, "rev-parse", "HEAD"); got != result.Candidate.Commit {
		t.Fatal(got)
	}
	if err := reader.Materialize(ctx, "other", result.Candidate, separate); err == nil {
		t.Fatal("cross-job candidate imported")
	}
}

func TestRejectInvalidCommitMessages(t *testing.T) {
	a, _ := fixture(t)
	prepare(t, a)
	ref := changedCheckpoint(t, a)
	for _, message := range []string{" ", "bad\x00text", string([]byte{0xff}), strings.Repeat("x", 8193)} {
		if _, err := a.Commit(context.Background(), contracts.CommitInput{Invocation: invocation("commit"), Checkpoint: ref, CommitMessage: message}); err == nil {
			t.Fatal("invalid message accepted")
		}
	}
}
