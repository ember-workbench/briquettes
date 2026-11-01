package codevisit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/workspace"
)

func TestCandidateCheckoutRetriesPreserveFilesAndNewVisitsAreFresh(t *testing.T) {
	coder, remote := fixture(t)
	checkoutCodingRepository(t, coder)
	changeWorkspace(t, coder)
	ctx := context.Background()
	committed, err := coder.Commit(ctx, CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "candidate"})
	require.NoError(t, err)
	manager, err := workspace.New(t.TempDir(), "reviewer")
	require.NoError(t, err)
	reviewer := &Activities{Workspaces: manager, Receipts: coder.Receipts, Client: &Client{GitEnv: coder.Client.GitEnv}}
	in := CheckoutInput{Invocation: invocation("checkout-reviewer"), Workspace: testWorkspace("checkout-reviewer"), Candidate: &committed.Candidate}
	in.WorkerID = "reviewer"
	_, err = reviewer.Checkout(ctx, in)
	require.Error(t, err, "unpublished candidate must not be consumed")
	_, err = coder.Push(ctx, PushInput{Invocation: invocation("push"), Workspace: testWorkspace("push"), Candidate: committed.Candidate})
	require.NoError(t, err)
	// A moving branch must not change the exact candidate chosen for checkout.
	newer := testGit(t, remote, "commit-tree", committed.Candidate.Commit+"^{tree}", "-p", committed.Candidate.Commit, "-m", "newer")
	testGit(t, remote, "update-ref", "refs/heads/"+committed.Candidate.WorkingBranch, newer)
	result, err := reviewer.Checkout(ctx, in)
	require.NoError(t, err)
	require.Equal(t, testWorkspace("checkout-reviewer"), result.Workspace)
	lease, err := manager.Acquire(ctx, result.Workspace)
	require.NoError(t, err)
	root := lease.Path()
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	checkout := root
	require.NoError(t, os.MkdirAll(filepath.Join(filepath.Dir(root), "notes"), 0700))
	require.Equal(t, committed.Candidate.Commit, testGit(t, checkout, "rev-parse", "HEAD"))
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(root), "notes", "review.md"), []byte("partial review"), 0600))
	// Successful checkout retry reuses local files without fetching again.
	require.NoError(t, os.Rename(remote, remote+"-offline"))
	_, err = reviewer.Checkout(ctx, in)
	require.NoError(t, err)
	require.NoError(t, os.Rename(remote+"-offline", remote))
	// A later visit has its own checkout and metadata.
	require.NoError(t, os.WriteFile(filepath.Join(checkout, "stale.txt"), []byte("old candidate"), 0600))
	in.Visit++
	in.Workspace.Name = "next"
	in.Candidate = &CandidateRef{Repository: committed.Candidate.Repository, BaseCommit: committed.Candidate.BaseCommit, Commit: newer, WorkingBranch: committed.Candidate.WorkingBranch}
	_, err = reviewer.Checkout(ctx, in)
	require.NoError(t, err)
	next, err := manager.Acquire(ctx, in.Workspace)
	require.NoError(t, err)
	require.NotEqual(t, root, next.Path())
	checkout = next.Path()
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	require.Equal(t, newer, testGit(t, checkout, "rev-parse", "HEAD"))
	_, err = os.Stat(filepath.Join(filepath.Dir(checkout), "notes", "review.md"))
	require.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(checkout, "stale.txt"))
	require.True(t, os.IsNotExist(err))
	notes, err := os.ReadFile(filepath.Join(filepath.Dir(root), "notes", "review.md"))
	require.NoError(t, err)
	require.Equal(t, "partial review", string(notes))
	// Receipts cannot conceal a deleted checkout.
	require.NoError(t, os.RemoveAll(checkout))
	_, err = reviewer.Checkout(ctx, in)
	require.Error(t, err)
}

func TestCheckoutRejectsMixedModesBeforeChangingFiles(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	_, err := a.Checkout(context.Background(), CheckoutInput{Invocation: invocation("mixed"), Workspace: testWorkspace("mixed"), Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job", Candidate: &CandidateRef{Commit: "bad"}})
	require.Error(t, err)
	lease, err := a.Workspaces.Acquire(context.Background(), testWorkspace("implement"))
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	data, err := os.ReadFile(filepath.Join(lease.Path(), "code.txt"))
	require.NoError(t, err)
	require.Equal(t, "implemented", string(data))
}

func TestBranchCheckoutRejectsChangedRepositoryState(t *testing.T) {
	for _, change := range []string{"detached", "branch", "origin"} {
		t.Run(change, func(t *testing.T) {
			a, _ := fixture(t)
			first := checkoutCodingRepository(t, a)
			lease, err := a.Workspaces.Acquire(context.Background(), first.Workspace)
			require.NoError(t, err)
			root := lease.Path()
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			switch change {
			case "detached":
				testGit(t, root, "checkout", "--detach", "HEAD")
			case "branch":
				testGit(t, root, "switch", "-c", "other")
			case "origin":
				testGit(t, root, "remote", "set-url", "origin", "https://github.com/other/project.git")
			}
			_, err = a.Checkout(context.Background(), CheckoutInput{Invocation: invocation("checkout-coder"), Workspace: testWorkspace("checkout-coder"), Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job"})
			require.Error(t, err, "receipt must not conceal an incorrect checkout")
		})
	}
}

func TestCheckoutVerificationOperationalErrorsRemainRetryable(t *testing.T) {
	for _, command := range []string{"config", "rev-parse", "merge-base", "symbolic-ref"} {
		t.Run(command, func(t *testing.T) {
			a, _ := fixture(t)
			checkoutCodingRepository(t, a)
			binary, err := exec.LookPath("git")
			require.NoError(t, err)
			tools := t.TempDir()
			script := fmt.Sprintf("#!/bin/sh\nfor arg do\n if [ \"$arg\" = %q ]; then exit 128; fi\ndone\nexec %q \"$@\"\n", command, binary)
			require.NoError(t, os.WriteFile(filepath.Join(tools, "git"), []byte(script), 0700))
			t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
			lease, err := a.Workspaces.Acquire(context.Background(), testWorkspace("implement"))
			require.NoError(t, err)
			defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
			err = a.Client.VerifyCheckout(context.Background(), preparedSource(t, a, lease.Path()), lease)
			require.Error(t, err)
			var application *temporal.ApplicationError
			if errors.As(err, &application) && application.NonRetryable() {
				t.Fatal("operational Git failure marked nonretryable", err)
			}
		})
	}
}

func TestCheckoutVerificationPreservesCancellation(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	lease, err := a.Workspaces.Acquire(context.Background(), testWorkspace("implement"))
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, a.Client.VerifyCheckout(ctx, preparedSource(t, a, lease.Path()), lease), context.Canceled)
}

func TestBranchCheckoutIsShallow(t *testing.T) {
	a, remote := fixture(t)
	seed := filepath.Join(filepath.Dir(remote), "seed")
	testGit(t, seed, "commit", "--allow-empty", "-m", "more history")
	testGit(t, seed, "push", remote, "main")
	a.Client.GitEnv[1] = "GIT_CONFIG_KEY_0=url.file://" + remote + ".insteadOf"
	out := checkoutCodingRepository(t, a)
	lease, err := a.Workspaces.Acquire(context.Background(), out.Workspace)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	require.Equal(t, "true", testGit(t, lease.Path(), "rev-parse", "--is-shallow-repository"))
	require.Equal(t, "1", testGit(t, lease.Path(), "rev-list", "--count", "HEAD"))
}

func TestCandidateCheckoutFetchesOnlyShallowHistory(t *testing.T) {
	a, remote := fixture(t)
	seed := filepath.Join(filepath.Dir(remote), "seed")
	for n := 0; n < 6; n++ {
		testGit(t, seed, "commit", "--allow-empty", "-m", fmt.Sprintf("old %d", n))
	}
	testGit(t, seed, "push", remote, "main")
	checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	committed, err := a.Commit(context.Background(), CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: candidate"})
	require.NoError(t, err)
	_, err = a.Push(context.Background(), PushInput{Invocation: invocation("push"), Workspace: testWorkspace("push"), Candidate: committed.Candidate})
	require.NoError(t, err)
	destination := filepath.Join(t.TempDir(), "candidate")
	require.NoError(t, a.Client.materialize(context.Background(), committed.Candidate, destination))
	require.Equal(t, "true", testGit(t, destination, "rev-parse", "--is-shallow-repository"))
	require.Equal(t, "2", testGit(t, destination, "rev-list", "--count", "HEAD"))
	require.Equal(t, "factory/job", testGit(t, destination, "branch", "--show-current"))
}

func TestRevisionCheckoutDoesNotReplaceSourceDirectories(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	ctx := context.Background()
	lease, err := a.Workspaces.Acquire(ctx, testWorkspace("implement"))
	require.NoError(t, err)
	root := lease.Path()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "candidate"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "candidate", "source.txt"), []byte("source data"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes"), []byte("source notes"), 0600))
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	committed, err := a.Commit(ctx, CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "source with private-looking names"})
	require.NoError(t, err)
	_, err = a.Push(ctx, PushInput{Invocation: invocation("push"), Workspace: testWorkspace("push"), Candidate: committed.Candidate})
	require.NoError(t, err)
	_, err = a.Checkout(ctx, CheckoutInput{Invocation: invocation("checkout-revision"), Workspace: testWorkspace("checkout-revision"), Candidate: &committed.Candidate})
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(root, "candidate", "source.txt"))
	require.NoError(t, err)
	require.Equal(t, "source data", string(data))
	data, err = os.ReadFile(filepath.Join(root, "notes"))
	require.NoError(t, err)
	require.Equal(t, "source notes", string(data))
	// Loss of the active checkout must fail, without falling back to the initial tree.
	require.NoError(t, os.RemoveAll(root))
	_, err = a.Workspaces.Acquire(ctx, testWorkspace("implement"))
	require.Error(t, err)
}

func TestPreparationRecoveryPinsSourceAndRejectsChangedInputs(t *testing.T) {
	a, remote := fixture(t)
	input := CheckoutInput{Invocation: invocation("checkout-coder"), Workspace: testWorkspace("implement"), Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job"}
	out, err := a.Checkout(context.Background(), input)
	require.NoError(t, err)
	removeCompletion(t, remote, invocation("checkout-coder"))
	lease, err := a.Workspaces.Acquire(context.Background(), input.Workspace)
	require.NoError(t, err)
	repo, dir := lease.Path(), lease.Dir()
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	// Model a crash after the pinned initialization intent was persisted but before publication.
	var prep preparation
	data, err := os.ReadFile(filepath.Join(dir, "preparations", "checkout-coder", "1", preparationFile))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &prep))
	prep.Initialized = false
	require.NoError(t, saveJSON(filepath.Join(dir, "preparations", "checkout-coder", "1", preparationFile), prep))
	require.NoError(t, os.RemoveAll(repo))
	require.NoError(t, os.Mkdir(repo, 0700))
	require.NoError(t, os.Remove(statePath(repo)))
	seed := filepath.Join(filepath.Dir(remote), "seed")
	testGit(t, seed, "commit", "--allow-empty", "-m", "base moved")
	testGit(t, seed, "push", remote, "main")
	retry, err := a.Checkout(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, out, retry)
	input.BaseBranch = "other"
	_, err = a.Checkout(context.Background(), input)
	require.ErrorContains(t, err, "different identity or inputs")
}

func TestPreparationRecoveryReplacesDestinationLink(t *testing.T) {
	a, remote := fixture(t)
	out := checkoutCodingRepository(t, a)
	removeCompletion(t, remote, invocation("checkout-coder"))
	lease, err := a.Workspaces.Acquire(context.Background(), out.Workspace)
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(lease.Dir(), "preparations", "checkout-coder", "1", "initialization.json"))
	require.NoError(t, err)
	var prep preparation
	require.NoError(t, json.Unmarshal(data, &prep))
	prep.Initialized = false
	require.NoError(t, saveJSON(filepath.Join(lease.Dir(), "preparations", "checkout-coder", "1", "initialization.json"), prep))
	require.NoError(t, os.Remove(filepath.Join(lease.Dir(), "factory-state.json")))
	outside := filepath.Join(t.TempDir(), "sentinel")
	require.NoError(t, os.WriteFile(outside, []byte("untouched"), 0600))
	target := filepath.Join(lease.Path(), "code.txt")
	require.NoError(t, os.Remove(target))
	require.NoError(t, os.Symlink(outside, target))
	require.NoError(t, lease.Close())
	retry := checkoutCodingRepository(t, a)
	require.Equal(t, out, retry)
	data, err = os.ReadFile(outside)
	require.NoError(t, err)
	require.Equal(t, "untouched", string(data))
	data, err = os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, "baseline", string(data))
}

func TestPrivateGitRejectsInvalidWorkspace(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	wrong := testWorkspace("implement")
	wrong.Name = "../outside"
	_, err := a.Commit(context.Background(), CommitInput{Invocation: invocation("commit"), Workspace: wrong, CommitMessage: "wrong visit"})
	require.Error(t, err)
	_, err = a.Push(context.Background(), PushInput{Invocation: invocation("push"), Workspace: wrong})
	require.Error(t, err)
}

func TestPreparationRecoversStageWithObjectsButNoCheckout(t *testing.T) {
	a, remote := fixture(t)
	out := checkoutCodingRepository(t, a)
	removeCompletion(t, remote, invocation("checkout-coder"))
	lease, err := a.Workspaces.Acquire(context.Background(), out.Workspace)
	require.NoError(t, err)
	repo, dir := lease.Path(), lease.Dir()
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	var prep preparation
	data, err := os.ReadFile(filepath.Join(dir, "preparations", "checkout-coder", "1", preparationFile))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &prep))
	prep.Initialized = false
	require.NoError(t, saveJSON(filepath.Join(dir, "preparations", "checkout-coder", "1", preparationFile), prep))
	stage := filepath.Join(dir, "preparations", "checkout-coder", "1", initializationDirectory)
	testGit(t, dir, "clone", "--no-checkout", repo, stage)
	require.NoError(t, os.RemoveAll(repo))
	require.NoError(t, os.Mkdir(repo, 0700))
	require.NoError(t, os.Remove(statePath(repo)))
	testGit(t, stage, "update-ref", "-d", "refs/heads/"+prep.Source.WorkingBranch)
	retry := checkoutCodingRepository(t, a)
	require.Equal(t, out, retry)
}

func TestCandidatePreparationRejectsWorkingOnDeclaredBase(t *testing.T) {
	a, _ := fixture(t)
	first := checkoutCodingRepository(t, a)
	candidate := first.Candidate
	candidate.WorkingBranch = "main"
	inv := invocation("implement-on-base")
	input := CheckoutInput{Invocation: inv, Workspace: workspace.For(inv, "coder", "working"), Repository: candidate.Repository, BaseBranch: "main", WorkingBranch: "main", Candidate: &candidate}
	_, err := a.Checkout(context.Background(), input)
	require.ErrorContains(t, err, "invalid base or working branch")
}

func TestPreparationRecoversPublishedDirectoryWithoutFetching(t *testing.T) {
	a, remote := fixture(t)
	input := CheckoutInput{
		Invocation: invocation("checkout-coder"), Workspace: testWorkspace("implement"),
		Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job",
	}
	first, err := a.Checkout(context.Background(), input)
	require.NoError(t, err)
	removeCompletion(t, remote, input.Invocation)
	lease, err := a.Workspaces.Acquire(context.Background(), input.Workspace)
	require.NoError(t, err)
	record, _, _ := preparationPaths(input, lease)
	data, err := os.ReadFile(record)
	require.NoError(t, err)
	var prep preparation
	require.NoError(t, json.Unmarshal(data, &prep))
	// The directory rename succeeded, but durable finalization/reply was lost.
	prep.Initialized = false
	require.NoError(t, saveJSON(record, prep))
	require.NoError(t, lease.Close())
	require.NoError(t, os.Rename(remote, remote+".offline"))
	recovered, err := a.Checkout(context.Background(), input)
	require.NoError(t, err, "published invocation evidence must avoid another fetch")
	require.Equal(t, first, recovered)
}
