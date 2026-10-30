package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

func TestReviewDoesNotPrepareMissingCheckout(t *testing.T) {
	a, fake, input := agentFixture(t)
	a.Checkouts = &codevisit.Client{}
	fake.response = `{"code":"approved","commit_title":"fix: review","summary":"reviewed"}`
	review := Input{Invocation: input.Invocation, AgentContext: input.AgentContext}

	review.Candidate = &codevisit.CandidateRef{Commit: "candidate"}
	review.Workspace = workspace.For(review.Invocation, "coder")
	if _, err := a.Review(context.Background(), review); err == nil {
		t.Fatal("review silently prepared its own checkout")
	}
	if len(fake.requests) != 0 {
		t.Fatal("review invoked an agent without code")
	}
}

func TestReviewValidatesDecisionAndCandidateChecks(t *testing.T) {
	a, fake, review, _, _ := reviewFixture(t)
	review.Checks = &githubci.CheckReport{Status: "passed", CandidateCommit: "other"}
	if _, err := a.Review(context.Background(), review); err == nil {
		t.Fatal("mismatched CI accepted")
	}
	review.Checks.CandidateCommit = review.Candidate.Commit
	for _, response := range []string{`{"code":"changes_requested","commit_title":"fix: review","summary":"reviewed","feedback":""}`, `{"code":"approved","summary":"reviewed","commit_message":"fix: old"}`, `{"code":"approved","summary":"reviewed","commit_title":"fix: one\ntwo"}`, `not json`} {
		fake.response = response
		if _, err := a.Review(context.Background(), review); err == nil {
			t.Fatal("invalid decision accepted", response)
		}
	}
	fake.response = `{"code":"changes_requested","commit_title":"fix: review","summary":"reviewed","feedback":"fix correctness"}`
	out, err := a.Review(context.Background(), review)
	if err != nil || out.Outcome != "changes_requested" {
		t.Fatal(out, err)
	}
	if fake.requests[len(fake.requests)-1].ReadOnly {
		t.Fatal("review must allow edits")
	}
}

type notesHarness struct {
	root  string
	calls int
}

func (h *notesHarness) Run(_ context.Context, r harness.Request) (string, error) {
	h.calls++
	if r.Repo != h.root {
		return "", fmt.Errorf("candidate must have a separate checkout: %s", r.Repo)
	}
	notes := filepath.Join(filepath.Dir(h.root), "notes", "review.md")
	if !strings.Contains(r.Prompt, filepath.Dir(notes)) {
		return "", errors.New("persistent notes path missing from prompt")
	}
	if h.calls == 2 {
		if data, err := os.ReadFile(notes); err != nil || string(data) != "unfinished review" {
			return "", errors.New("review notes lost")
		}
	}
	if err := os.WriteFile(notes, []byte("unfinished review"), 0600); err != nil {
		return "", err
	}
	if h.calls == 1 {
		return "", errors.New("interrupted review")
	}
	return `{"code":"approved","commit_title":"fix: review","summary":"reviewed","feedback":""}`, nil
}

func TestReviewPreservesNotesAcrossRetryAndCandidateReplacement(t *testing.T) {
	a, _, review, checkout, remote := reviewFixture(t)
	lease, err := a.Workspaces.Acquire(context.Background(), review.Workspace)
	require.NoError(t, err)
	root := lease.Path()
	lease.Close()
	h := &notesHarness{root: root}
	a.Agent.Executor = &agent.Executor{Harness: h}
	require.NoError(t, os.Rename(remote, remote+"-offline"))
	if _, err := a.Review(context.Background(), review); err == nil || !strings.Contains(err.Error(), "interrupted review") {
		t.Fatalf("did not reach injected interruption: %v", err)
	}
	if _, err := a.Review(context.Background(), review); err != nil {
		t.Fatal(err)
	}
	require.NoError(t, os.Rename(remote+"-offline", remote))
	review.Visit = 2
	review.Workspace = workspace.For(review.Invocation, "reviewer")
	next := *review.Candidate
	next.Commit = gitCommand(t, remote, "commit-tree", next.Commit+"^{tree}", "-p", next.Commit, "-m", "next")
	gitCommand(t, remote, "update-ref", "refs/heads/"+next.WorkingBranch, next.Commit)
	review.Candidate = &next
	inv := review.Invocation
	inv.StepID = "review"
	_, err = checkout.Checkout(context.Background(), codevisit.CheckoutInput{Invocation: workspace.PhaseInvocation(inv, workspace.PhaseCheckout), Workspace: review.Workspace, Candidate: &next})
	require.NoError(t, err)
	nextLease, err := a.Workspaces.Acquire(context.Background(), review.Workspace)
	require.NoError(t, err)
	h.root = nextLease.Path()
	nextLease.Close()
	if _, err := os.Stat(filepath.Join(filepath.Dir(h.root), "notes", "review.md")); !os.IsNotExist(err) {
		t.Fatal("notes crossed visits")
	}
	if _, err := a.Review(context.Background(), review); err != nil {
		t.Fatal(err)
	}
	if h.calls != 3 {
		t.Fatal(h.calls)
	}
}

func TestReviewRejectsMissingOrWrongCheckout(t *testing.T) {
	for _, test := range []string{"deleted", "wrong_commit", "wrong_job", "wrong_owner"} {
		t.Run(test, func(t *testing.T) {
			a, fake, review, _, _ := reviewFixture(t)
			lease, err := a.Workspaces.Acquire(context.Background(), review.Workspace)
			require.NoError(t, err)
			path := lease.Path()
			lease.Close()
			switch test {
			case "deleted":
				require.NoError(t, os.RemoveAll(path))
			case "wrong_commit":
				review.Candidate.Commit = strings.Repeat("a", 40)
			case "dirty":
				require.NoError(t, os.WriteFile(filepath.Join(path, "code.txt"), []byte("tampered"), 0600))
			case "wrong_job":
				review.Workspace.ExecutionID = "other"
			case "wrong_owner":
				review.Workspace.OwnerID = "coder"
			}
			_, err = a.Review(context.Background(), review)
			require.Error(t, err)
			require.Empty(t, fake.requests, "agent must not run without its exact checkout")
			if test == "deleted" {
				_, err = os.Stat(path)
				require.True(t, os.IsNotExist(err), "review must not recreate checkout")
			}
		})
	}
}

type editingReviewHarness struct{ calls int }

func (h *editingReviewHarness) Run(_ context.Context, request harness.Request) (string, error) {
	h.calls++
	if request.ReadOnly {
		return "", errors.New("review must be writable")
	}
	file := filepath.Join(request.Repo, "review-fix.txt")
	if h.calls == 1 {
		if err := os.WriteFile(file, []byte("reviewer change"), 0600); err != nil {
			return "", err
		}
		return "", errors.New("interrupted after editing")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "reviewer change" {
		return "", errors.New("partial reviewer edits lost")
	}
	return `{"code":"changes_requested","summary":"fixed finding","feedback":"finish follow-up","commit_title":"fix: review finding"}`, nil
}

func TestReviewerEditsPublishAndReachCoder(t *testing.T) {
	a, _, input, git, remote := reviewFixture(t)
	ctx := context.Background()
	h := &editingReviewHarness{}
	a.Agent.Executor = &agent.Executor{Harness: h}
	_, err := a.Review(ctx, input)
	require.ErrorContains(t, err, "interrupted after editing")
	answer, err := a.Review(ctx, input)
	require.NoError(t, err)
	retry, err := a.Review(ctx, input)
	require.NoError(t, err)
	require.Equal(t, answer, retry)
	require.Equal(t, 2, h.calls)
	lease, err := a.Workspaces.Acquire(ctx, input.Workspace)
	require.NoError(t, err)
	repo := lease.Path()
	lease.Close()
	require.Equal(t, input.Candidate.Commit, gitCommand(t, repo, "rev-parse", "HEAD"), "agent must not commit")
	inv := input.Invocation
	inv = workspace.PhaseInvocation(input.Invocation, workspace.PhaseCommit)
	committed, err := git.Commit(ctx, codevisit.CommitInput{Invocation: inv, Workspace: input.Workspace, CommitMessage: answer.CommitTitle})
	require.NoError(t, err)
	recovered, err := git.Commit(ctx, codevisit.CommitInput{Invocation: inv, Workspace: input.Workspace, CommitMessage: answer.CommitTitle})
	require.NoError(t, err)
	require.Equal(t, committed, recovered)
	require.NotEqual(t, input.Candidate.Commit, committed.Candidate.Commit)
	inv = workspace.PhaseInvocation(input.Invocation, workspace.PhasePush)
	_, err = git.Push(ctx, codevisit.PushInput{Invocation: inv, Workspace: input.Workspace, Candidate: committed.Candidate})
	require.NoError(t, err)
	require.Equal(t, committed.Candidate.Commit, gitCommand(t, remote, "rev-parse", "refs/heads/factory/job"))
	// A distinct coder workspace receives the reviewer's exact published changes.
	manager, err := workspace.New(t.TempDir(), "coder")
	require.NoError(t, err)
	coder := &codevisit.Activities{Workspaces: manager, Receipts: a.Receipts, Client: &codevisit.Client{GitEnv: git.Client.GitEnv}}
	inv = input.Invocation
	inv.WorkerID, inv.StepID = "coder", "revision"
	checkout, err := coder.Checkout(ctx, codevisit.CheckoutInput{Invocation: workspace.PhaseInvocation(inv, workspace.PhaseCheckout), Workspace: workspace.For(inv, "coder"), Candidate: &committed.Candidate})
	require.NoError(t, err)
	lease, err = manager.Acquire(ctx, checkout.Workspace)
	require.NoError(t, err)
	require.Equal(t, "reviewer change", gitCommand(t, lease.Path(), "show", "HEAD:review-fix.txt"))
	lease.Close()
	// A review with no further edits creates a child and survives commit retry.
	git = coder
	inv = workspace.PhaseInvocation(inv, workspace.PhaseCommit)
	input.Workspace = checkout.Workspace
	unchanged, err := git.Commit(ctx, codevisit.CommitInput{Invocation: inv, Workspace: input.Workspace, CommitMessage: "review: no further changes"})
	require.NoError(t, err)
	require.NotEqual(t, committed.Candidate.Commit, unchanged.Candidate.Commit)
	again, err := git.Commit(ctx, codevisit.CommitInput{Invocation: inv, Workspace: input.Workspace, CommitMessage: "review: no further changes"})
	require.NoError(t, err)
	require.Equal(t, unchanged, again)
}
