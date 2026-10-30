package codevisit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/artifact"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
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
	a := &Activities{Workspaces: manager, Receipts: store, Client: &Client{GitEnv: []string{"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=url." + remote + ".insteadOf", "GIT_CONFIG_VALUE_0=https://github.com/example/project.git", "GIT_CONFIG_KEY_1=commit.gpgsign", "GIT_CONFIG_VALUE_1=false"}}}
	return a, remote
}
func invocation(step string) stepcontract.Invocation {
	inv := stepcontract.Invocation{ExecutionID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "workflow"}
	phase := ""
	switch step {
	case "commit":
		phase = workspace.PhaseCommit
	case "push":
		phase = workspace.PhasePush
	case "checkout-coder":
		phase = workspace.PhaseCheckout
	case "checkout-reviewer":
		inv.StepID = "review"
		inv.WorkerID = "reviewer"
		phase = workspace.PhaseCheckout
	case "checkout-revision":
		inv.StepID = "revision"
		phase = workspace.PhaseCheckout
	default:
		inv.StepID = step
	}
	if phase != "" {
		return workspace.PhaseInvocation(inv, phase)
	}
	return inv
}
func testWorkspace(step string) workspace.ID {
	inv := invocation("implement")
	if step == "checkout-reviewer" {
		inv.StepID = "review"
		inv.WorkerID = "reviewer"
	}
	if step == "checkout-revision" {
		inv.StepID = "revision"
	}
	return workspace.For(inv, inv.WorkerID)
}
func preparedSource(t *testing.T, a *Activities, repo string) CandidateRef {
	t.Helper()
	c, err := readCandidate(repo)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func checkoutCodingRepository(t *testing.T, a *Activities) CheckoutResult {
	t.Helper()
	out, err := a.Checkout(context.Background(), CheckoutInput{Invocation: invocation("checkout-coder"), Workspace: testWorkspace("checkout-coder"), Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job"})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func changeWorkspace(t *testing.T, a *Activities) {
	t.Helper()
	lease, err := a.Workspaces.Acquire(context.Background(), testWorkspace("implement"))
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if err := os.WriteFile(filepath.Join(lease.Path(), "code.txt"), []byte("implemented"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestBranchCheckoutPreservesPartialWork(t *testing.T) {
	a, _ := fixture(t)
	first := checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	second := checkoutCodingRepository(t, a)
	if first.Candidate.BaseCommit != second.Candidate.BaseCommit {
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
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	ctx := context.Background()
	changeWorkspace(t, a)
	input := CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: task\n\nPreserve $(commands) and --flags as text."}
	first, err := a.Commit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	// Model a lost activity reply: the durable workspace still contains the commit.
	second, err := a.Commit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if first.Candidate.Commit != second.Candidate.Commit {
		t.Fatal("retry created another commit")
	}
	lease, _ := a.Workspaces.Acquire(ctx, testWorkspace("implement"))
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
	checkoutCodingRepository(t, a)
	ctx := context.Background()
	changeWorkspace(t, a)
	candidate, err := a.Commit(ctx, CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: task"})
	if err != nil {
		t.Fatal(err)
	}
	input := PushInput{Invocation: invocation("push"), Workspace: testWorkspace("push"), Candidate: candidate.Candidate}
	if _, err := a.Push(ctx, input); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(remote), "artifacts", "job", "receipts", invocation("push").StepID, "1.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Push(ctx, input); err != nil {
		t.Fatal(err)
	}
	if got := testGit(t, remote, "rev-parse", "refs/heads/factory/job"); got != candidate.Candidate.Commit {
		t.Fatal(got)
	}
	testGit(t, remote, "update-ref", "refs/heads/factory/job", candidate.Candidate.BaseCommit)
	// Model a lost completion receipt while preserving the correct visit reference.
	if err := os.Remove(filepath.Join(filepath.Dir(remote), "artifacts", "job", "receipts", input.StepID, "1.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Push(ctx, input); err == nil || !strings.Contains(err.Error(), "remote job branch changed unexpectedly") {
		t.Fatal("expected remote-movement rejection", err)
	}
}

func TestPushReceiptDoesNotBypassCheckoutIdentity(t *testing.T) {
	a, _ := fixture(t)
	out := checkoutCodingRepository(t, a)
	committed, err := a.Commit(context.Background(), CommitInput{Invocation: invocation("commit"), Workspace: out.Workspace, CommitMessage: "fix: task"})
	require.NoError(t, err)
	input := PushInput{Invocation: invocation("push"), Workspace: out.Workspace, Candidate: committed.Candidate}
	_, err = a.Push(context.Background(), input)
	require.NoError(t, err)
	lease, err := a.Workspaces.Acquire(context.Background(), out.Workspace)
	require.NoError(t, err)
	state, err := readState(lease.Path())
	require.NoError(t, err)
	state.Repository = "https://github.com/other/repository.git"
	require.NoError(t, saveJSON(statePath(lease.Path()), state))
	require.NoError(t, lease.Close())
	_, err = a.Push(context.Background(), input)
	require.ErrorContains(t, err, "mismatch")
}

func TestGitRecoveryRecordFormats(t *testing.T) {
	a, _ := fixture(t)
	out := checkoutCodingRepository(t, a)
	_, err := a.Commit(context.Background(), CommitInput{Invocation: invocation("commit"), Workspace: out.Workspace, CommitMessage: "fix: task"})
	require.NoError(t, err)
	lease, err := a.Workspaces.Acquire(context.Background(), out.Workspace)
	require.NoError(t, err)
	defer lease.Close()
	for name, keys := range map[string][]string{
		"initialization.json":  {"input_digest", "source", "state", "initialized"},
		"prepared-source.json": {"repository", "base_commit", "commit", "working_branch"},
		"factory-state.json":   {"repository", "base_branch", "base_commit", "working_branch"},
		filepath.Join("intents", "standalone", invocation("commit").StepID+"-1.json"): {"InputDigest", "Parent", "Commit"},
	} {
		data, err := os.ReadFile(filepath.Join(lease.Dir(), name))
		require.NoError(t, err)
		var record map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(data, &record))
		require.Len(t, record, len(keys))
		for _, key := range keys {
			require.Contains(t, record, key)
		}
	}
}

func TestCandidateConsumerFetchesExactPublishedCommit(t *testing.T) {
	a, remote := fixture(t)
	checkoutCodingRepository(t, a)
	ctx := context.Background()
	changeWorkspace(t, a)
	result, err := a.Commit(ctx, CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: candidate"})
	if err != nil {
		t.Fatal(err)
	}
	candidate := CandidateRef{Repository: result.Candidate.Repository, BaseCommit: result.Candidate.BaseCommit, Commit: result.Candidate.Commit, WorkingBranch: result.Candidate.WorkingBranch}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+remote+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/example/project.git")
	reader := a
	checkout := filepath.Join(t.TempDir(), "candidate")
	if err := reader.Client.materialize(ctx, candidate, checkout); err == nil {
		t.Fatal("review accepted an unpublished commit")
	}
	if _, err := a.Push(ctx, PushInput{Invocation: invocation("push"), Workspace: testWorkspace("push"), Candidate: candidate}); err != nil {
		t.Fatal(err)
	}
	// Advance the published branch after CI: review must still inspect the exact candidate SHA.
	newer := testGit(t, remote, "commit-tree", candidate.Commit+"^{tree}", "-p", candidate.Commit, "-m", "later commit")
	testGit(t, remote, "update-ref", "refs/heads/"+candidate.WorkingBranch, newer)
	if err := reader.Client.materialize(ctx, candidate, checkout); err != nil {
		t.Fatal(err)
	}
	if head := testGit(t, checkout, "rev-parse", "HEAD"); head != candidate.Commit {
		t.Fatalf("reviewed %s instead of %s", head, candidate.Commit)
	}
	if origin := testGit(t, checkout, "remote", "get-url", "origin"); origin != remote {
		t.Fatal(origin)
	}
	data, err := os.ReadFile(filepath.Join(checkout, "code.txt"))
	if err != nil || string(data) != "implemented" {
		t.Fatal(string(data), err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "stale.txt"), []byte("old review"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := reader.Client.materialize(ctx, candidate, checkout); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(checkout, "stale.txt")); !os.IsNotExist(err) {
		t.Fatal("stale candidate files survived", err)
	}
	for _, bad := range []CandidateRef{
		{Repository: "file:///tmp/untrusted", BaseCommit: candidate.BaseCommit, Commit: candidate.Commit},
		{Repository: candidate.Repository, BaseCommit: candidate.BaseCommit, Commit: "--upload-pack=bad"},
		{Repository: candidate.Repository, BaseCommit: "invalid", Commit: candidate.Commit},
	} {
		if err := reader.Client.materialize(ctx, bad, checkout); err == nil {
			t.Fatal("invalid candidate accepted")
		}
	}
	if head := testGit(t, checkout, "rev-parse", "HEAD"); head != candidate.Commit {
		t.Fatal("invalid input replaced checkout")
	}
}

func TestRejectInvalidCommitMessages(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	for _, message := range []string{" ", "bad\x00text", string([]byte{0xff}), strings.Repeat("x", 34817)} {
		if _, err := a.Commit(context.Background(), CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: message}); err == nil {
			t.Fatal("invalid message accepted")
		}
	}
}

func TestPreparedCommitSurvivesRetryFromParentAndGarbageCollection(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	ctx := context.Background()
	input := CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: prepared candidate"}
	first, err := a.Commit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := a.Workspaces.Acquire(ctx, testWorkspace("implement"))
	if err != nil {
		t.Fatal(err)
	}
	repo := lease.Path()
	// Recreate the durable state just before the branch update: only the internal ref pins C.
	testGit(t, repo, "update-ref", "refs/heads/"+first.Candidate.WorkingBranch, first.Candidate.BaseCommit)
	testGit(t, repo, "reflog", "expire", "--expire=now", "--all")
	testGit(t, repo, "gc", "--prune=now")
	lease.Close()
	// Commit identity must come from the saved object, not reconstructed environment.
	a.Client.AuthorName = "Changed worker identity"
	second, err := a.Commit(ctx, input)
	if err != nil || first.Candidate != second.Candidate {
		t.Fatal("prepared commit changed", err, first, second)
	}
	if got := testGit(t, repo, "status", "--porcelain"); got != "" {
		t.Fatal("dirty recovery", got)
	}
}

func TestCommitRetryRejectsNewEditsWithoutErasingThem(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	ctx := context.Background()
	input := CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: task"}
	first, err := a.Commit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := a.Workspaces.Acquire(ctx, testWorkspace("implement"))
	if err != nil {
		t.Fatal(err)
	}
	repo := lease.Path()
	if err := os.WriteFile(filepath.Join(repo, "code.txt"), []byte("unexpected edits"), 0600); err != nil {
		t.Fatal(err)
	}
	lease.Close()
	if _, err := a.Commit(ctx, input); err == nil {
		t.Fatal("retry silently accepted changed files")
	}
	if got := testGit(t, repo, "rev-parse", "HEAD"); got != first.Candidate.Commit {
		t.Fatal("retry changed commit", got)
	}
	if data, err := os.ReadFile(filepath.Join(repo, "code.txt")); err != nil || string(data) != "unexpected edits" {
		t.Fatal("retry erased edits", string(data), err)
	}
}

func TestCommitRetryPreservesUnexpectedStagedChanges(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	ctx := context.Background()
	input := CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: task"}
	first, err := a.Commit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := a.Workspaces.Acquire(ctx, testWorkspace("implement"))
	if err != nil {
		t.Fatal(err)
	}
	repo := lease.Path()
	file := filepath.Join(repo, "code.txt")
	if err := os.WriteFile(file, []byte("staged change"), 0600); err != nil {
		t.Fatal(err)
	}
	testGit(t, repo, "add", "code.txt")
	if err := os.WriteFile(file, []byte("implemented"), 0600); err != nil {
		t.Fatal(err)
	}
	lease.Close()
	if _, err := a.Commit(ctx, input); err == nil {
		t.Fatal("retry discarded staged changes")
	}
	if got := testGit(t, repo, "show", ":code.txt"); got != "staged change" {
		t.Fatal("staged content lost", got)
	}
	if got := testGit(t, repo, "rev-parse", "HEAD"); got != first.Candidate.Commit {
		t.Fatal("HEAD changed", got)
	}
}

func TestUnrecordedPreparedCommitDoesNotDuplicateWork(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	ctx := context.Background()
	input := CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: prepared candidate"}
	prepared, err := a.Commit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := a.Workspaces.Acquire(ctx, testWorkspace("implement"))
	if err != nil {
		t.Fatal(err)
	}
	repo := lease.Path()
	// Recreate a crash after pinning C but before saving intent: HEAD is still P.
	testGit(t, repo, "update-ref", "refs/heads/"+prepared.Candidate.WorkingBranch, prepared.Candidate.BaseCommit)
	if err := os.Remove(filepath.Join(filepath.Dir(repo), "intents", "standalone", invocation("commit").StepID+"-1.json")); err != nil {
		t.Fatal(err)
	}
	lease.Close()
	result, err := a.Commit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if got := testGit(t, repo, "rev-list", "--count", result.Candidate.BaseCommit+"..HEAD"); got != "1" {
		t.Fatal("duplicated prepared commit", got)
	}
	if got := testGit(t, repo, "status", "--porcelain"); got != "" {
		t.Fatal("dirty result", got)
	}
}

func TestCommitOperationalDiffFailureRemainsRetryable(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	ctx := context.Background()
	input := CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: task"}
	if _, err := a.Commit(ctx, input); err != nil {
		t.Fatal(err)
	}
	binary, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	tools := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nfor arg do\n if [ \"$arg\" = diff ]; then exit 128; fi\ndone\nexec %q \"$@\"\n", binary)
	if err := os.WriteFile(filepath.Join(tools, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err = a.Commit(ctx, input)
	if err == nil {
		t.Fatal("missing Git failure")
	}
	var application *temporal.ApplicationError
	if errors.As(err, &application) && application.NonRetryable() {
		t.Fatal("operational Git failure marked nonretryable", err)
	}
}

func TestCommitUnchangedTreeCreatesOneChild(t *testing.T) {
	for _, recovery := range []string{"reply-lost", "before-branch-update"} {
		t.Run(recovery, func(t *testing.T) {
			a, remote := fixture(t)
			prepared := checkoutCodingRepository(t, a)
			ctx := context.Background()
			input := CommitInput{Invocation: invocation("commit"), Workspace: prepared.Workspace, CommitMessage: "chore: record review\n\nSummary:\nReviewed 第二行 $(literal) `text`."}
			first, err := a.Commit(ctx, input)
			require.NoError(t, err)
			require.NotEqual(t, prepared.Candidate.Commit, first.Candidate.Commit)
			lease, err := a.Workspaces.Acquire(ctx, prepared.Workspace)
			require.NoError(t, err)
			repo := lease.Path()
			require.Equal(t, prepared.Candidate.Commit, testGit(t, repo, "rev-parse", "HEAD^"))
			require.Equal(t, testGit(t, repo, "rev-parse", "HEAD^{tree}"), testGit(t, repo, "rev-parse", "HEAD^^{tree}"))
			require.Equal(t, input.CommitMessage, testGit(t, repo, "show", "-s", "--format=%B", "HEAD"))
			if recovery == "before-branch-update" {
				testGit(t, repo, "update-ref", "refs/heads/"+prepared.Candidate.WorkingBranch, prepared.Candidate.Commit)
				a.Client.AuthorName = "Changed identity"
			}
			require.NoError(t, lease.Close())
			second, err := a.Commit(ctx, input)
			require.NoError(t, err)
			require.Equal(t, first, second)
			require.Equal(t, "1", testGit(t, repo, "rev-list", "--count", prepared.Candidate.Commit+"..HEAD"))
			push := PushInput{Invocation: invocation("push"), Workspace: prepared.Workspace, Candidate: first.Candidate}
			_, err = a.Push(ctx, push)
			require.NoError(t, err)
			_, err = a.Push(ctx, push)
			require.NoError(t, err)
			require.Equal(t, first.Candidate.Commit, testGit(t, remote, "rev-parse", "refs/heads/factory/job"))
		})
	}
}
