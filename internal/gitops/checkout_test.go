package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

func TestCandidateCheckoutRetryAndReplacementPreserveNotes(t *testing.T) {
	coder, remote := fixture(t)
	checkoutCodingRepository(t, coder)
	changeWorkspace(t, coder)
	ctx := context.Background()
	committed, err := coder.Commit(ctx, contracts.CommitInput{Invocation: invocation("commit"), CommitMessage: "candidate"})
	require.NoError(t, err)
	manager, err := workspace.New(t.TempDir(), "reviewer")
	require.NoError(t, err)
	reviewer := &Activities{Workspaces: manager, Artifacts: coder.Artifacts, GitEnv: coder.GitEnv}
	in := contracts.CheckoutInput{Invocation: invocation("checkout-reviewer"), Candidate: &committed.Candidate}
	in.WorkerID = "reviewer"
	_, err = reviewer.Checkout(ctx, in)
	require.Error(t, err, "unpublished candidate must not be consumed")
	_, err = coder.Push(ctx, contracts.PushInput{Invocation: invocation("push"), Candidate: committed.Candidate})
	require.NoError(t, err)
	// A moving branch must not change the exact candidate chosen for checkout.
	newer := testGit(t, remote, "commit-tree", committed.Candidate.Commit+"^{tree}", "-p", committed.Candidate.Commit, "-m", "newer")
	testGit(t, remote, "update-ref", "refs/heads/"+committed.Candidate.WorkingBranch, newer)
	result, err := reviewer.Checkout(ctx, in)
	require.NoError(t, err)
	require.Equal(t, contracts.WorkspaceID{JobID: "job", PersonaID: "reviewer"}, result.Workspace)
	lease, err := manager.Acquire(ctx, result.Workspace)
	require.NoError(t, err)
	root := lease.Path()
	lease.Close()
	checkout := filepath.Join(root, "candidate")
	require.Equal(t, committed.Candidate.Commit, testGit(t, checkout, "rev-parse", "HEAD"))
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes", "review.md"), []byte("partial review"), 0600))
	// Successful checkout retry reuses local files without fetching again.
	require.NoError(t, os.Rename(remote, remote+"-offline"))
	_, err = reviewer.Checkout(ctx, in)
	require.NoError(t, err)
	require.NoError(t, os.Rename(remote+"-offline", remote))
	// A later candidate replaces only the disposable checkout.
	require.NoError(t, os.WriteFile(filepath.Join(checkout, "stale.txt"), []byte("old candidate"), 0600))
	in.Visit++
	in.Candidate = &contracts.CandidateRef{Repository: committed.Candidate.Repository, BaseCommit: committed.Candidate.BaseCommit, Commit: newer, WorkingBranch: committed.Candidate.WorkingBranch}
	_, err = reviewer.Checkout(ctx, in)
	require.NoError(t, err)
	require.Equal(t, newer, testGit(t, checkout, "rev-parse", "HEAD"))
	_, err = os.Stat(filepath.Join(checkout, "stale.txt"))
	require.True(t, os.IsNotExist(err))
	notes, err := os.ReadFile(filepath.Join(root, "notes", "review.md"))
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
	_, err := a.Checkout(context.Background(), contracts.CheckoutInput{Invocation: invocation("mixed"), Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job", Candidate: &contracts.CandidateRef{Commit: "bad"}})
	require.Error(t, err)
	lease, err := a.Workspaces.Acquire(context.Background(), contracts.WorkspaceID{JobID: "job", PersonaID: "coder"})
	require.NoError(t, err)
	defer lease.Close()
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
			lease.Close()
			switch change {
			case "detached":
				testGit(t, root, "checkout", "--detach", "HEAD")
			case "branch":
				testGit(t, root, "switch", "-c", "other")
			case "origin":
				testGit(t, root, "remote", "set-url", "origin", "https://github.com/other/project.git")
			}
			_, err = a.Checkout(context.Background(), contracts.CheckoutInput{Invocation: invocation("checkout-coder"), Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job"})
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
			lease, err := a.Workspaces.Acquire(context.Background(), contracts.WorkspaceID{JobID: "job", PersonaID: "coder"})
			require.NoError(t, err)
			defer lease.Close()
			err = a.VerifyCheckout(context.Background(), nil, lease)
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
	lease, err := a.Workspaces.Acquire(context.Background(), contracts.WorkspaceID{JobID: "job", PersonaID: "coder"})
	require.NoError(t, err)
	defer lease.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, a.VerifyCheckout(ctx, nil, lease), context.Canceled)
}
