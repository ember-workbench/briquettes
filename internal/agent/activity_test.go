package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

type rejectingCheckout struct{ err error }

func (v rejectingCheckout) VerifyCheckout(context.Context, gitops.CandidateRef, *workspace.Lease) error {
	return v.err
}

func TestCheckoutValidationErrorIsNonRetryable(t *testing.T) {
	a, fake, input := agentFixture(t)
	input.Workspace = workspace.For(input.Invocation, "coder")
	input.Candidate = &gitops.CandidateRef{}
	a.Checkouts = rejectingCheckout{&gitops.ValidationError{Message: "wrong source"}}
	_, err := a.Implement(context.Background(), input)
	var app *temporal.ApplicationError
	require.ErrorAs(t, err, &app)
	require.Equal(t, "InvalidGitOperation", app.Type())
	require.True(t, app.NonRetryable())
	require.Empty(t, fake.requests)
}

type fakeHarness struct {
	requests []harness.Request
	fail     bool
	response string
	seen     map[string]bool
}

func (f *fakeHarness) Run(_ context.Context, r harness.Request) (string, error) {
	f.requests = append(f.requests, r)
	if r.ResultContract == "implementation" {
		data, _ := os.ReadFile(filepath.Join(r.Repo, "partial.txt"))
		if f.seen[r.Repo] && string(data) != "unfinished" {
			return "", errors.New("partial work lost")
		}
		if f.seen == nil {
			f.seen = map[string]bool{}
		}
		f.seen[r.Repo] = true
		os.WriteFile(filepath.Join(r.Repo, "partial.txt"), []byte("unfinished"), 0600)
	}
	if f.fail {
		f.fail = false
		return "", errors.New("interrupted")
	}
	if f.response != "" {
		return f.response, nil
	}
	return `{"code":"completed","summary":"implemented","commit_title":"fix: task"}`, nil
}

func agentFixture(t *testing.T) (*Activities, *fakeHarness, ImplementationInput) {
	t.Helper()
	manager, _ := workspace.New(t.TempDir(), "coder")
	store, _ := artifact.New(t.TempDir())
	fake := &fakeHarness{}
	a := &Activities{Harness: fake, Workspaces: manager, Receipts: store, Publisher: store}
	input := ImplementationInput{Invocation: execution.Invocation{RunID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "flow"}, AgentContext: AgentContext{Instructions: "Implement", TaskTitle: "fix slugify", IssueURL: "https://trollee.example/issues/123", ResultContract: "implementation"}}
	return a, fake, input
}

func TestAgentLostReplyUsesReceipt(t *testing.T) {
	a, fake, input, _, _ := implementationFixture(t)
	first, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.Implement(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.requests) != 1 || first != second || second.CommitTitle != "fix: task" {
		t.Fatal("agent was repeated", first, second, len(fake.requests))
	}
}

func TestNewAgentVisitUsesFreshWorkspace(t *testing.T) {
	a, fake, input, git, _ := implementationFixture(t)
	ctx := context.Background()
	fake.fail = true
	_, err := a.Implement(ctx, input)
	require.ErrorContains(t, err, "interrupted")
	_, err = a.Implement(ctx, input)
	require.NoError(t, err)
	firstPath := fake.requests[0].Repo
	require.NoError(t, os.MkdirAll(filepath.Join(firstPath, "node_modules"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(firstPath, "node_modules", "dependency"), []byte("cache"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(firstPath, "untracked"), []byte("partial"), 0600))
	// Publish only the intended source file; the new visit must not inherit local files.
	gitCommand(t, firstPath, "add", "code.txt")
	gitCommand(t, firstPath, "commit", "--allow-empty", "-m", "published source")
	gitCommandWithEnv(t, git, firstPath, "push", "origin", "HEAD:"+input.WorkingBranch)
	next := *input.Candidate
	next.Commit = gitCommand(t, firstPath, "rev-parse", "HEAD")
	input.Visit++
	input.Feedback = "current rejection"
	input.Candidate = &next
	prepareImplementation(t, git, &input)
	lease, err := a.Workspaces.Acquire(ctx, input.Workspace)
	require.NoError(t, err)
	require.NotEqual(t, firstPath, lease.Path())
	require.Equal(t, next.Commit, gitCommand(t, lease.Path(), "rev-parse", "HEAD"))
	for _, name := range []string{"partial.txt", "node_modules", "untracked"} {
		_, err := os.Stat(filepath.Join(lease.Path(), name))
		require.True(t, os.IsNotExist(err), name)
	}
	lease.Close()
	_, err = a.Implement(ctx, input)
	require.NoError(t, err)
	require.Len(t, fake.requests, 3)
	require.Equal(t, fake.requests[0].Repo, fake.requests[1].Repo)
	require.NotEqual(t, firstPath, fake.requests[2].Repo)
	require.Contains(t, fake.requests[2].Prompt, "current rejection")
	require.Contains(t, fake.requests[2].Prompt, input.IssueURL)
}

func TestReportDoesNotRequireGit(t *testing.T) {
	a, fake, input := agentFixture(t)
	fake.response = `{"code":"completed","summary":"triaged","report":"investigation details"}`
	report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	report.ResultContract = "report"
	result, err := a.Report(context.Background(), report)
	if err != nil || result.Report.ID == "" {
		t.Fatal(result, err)
	}
	if _, err := os.Stat(filepath.Join(fake.requests[0].Repo, ".git")); !os.IsNotExist(err) {
		t.Fatal("report required a repository")
	}
}

func TestAgentRejectsWrongModeAndMessage(t *testing.T) {
	a, fake, input, _, _ := implementationFixture(t)
	input.ResultContract = "review"
	if _, err := a.Implement(context.Background(), input); err == nil {
		t.Fatal("wrong mode accepted")
	}
	input.ResultContract = "implementation"
	for _, response := range []string{`{"code":"completed","summary":"done"}`, `{"code":"completed","summary":"done","commit_message":"fix: old"}`, `{"code":"completed","summary":"done","commit_title":"fix: one\ntwo"}`} {
		fake.response = response
		if _, err := a.Implement(context.Background(), input); err == nil {
			t.Fatal("invalid commit title accepted", response)
		}
	}
}

func TestReviewDoesNotPrepareMissingCheckout(t *testing.T) {
	a, fake, input := agentFixture(t)
	a.Checkouts = &gitops.Client{}
	fake.response = `{"code":"approved","commit_title":"fix: review","summary":"reviewed"}`
	review := AgentReviewInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	review.ResultContract = "review"
	review.Candidate = &gitops.CandidateRef{Commit: "candidate"}
	review.Workspace = workspace.For(review.Invocation, "coder")
	if _, err := a.Review(context.Background(), review); err == nil {
		t.Fatal("review silently prepared its own checkout")
	}
	if len(fake.requests) != 0 {
		t.Fatal("review invoked an agent without code")
	}
}

func reviewFixture(t *testing.T) (*Activities, *fakeHarness, AgentReviewInput, *gitops.Activities, string) {
	t.Helper()
	a, fake, input, coder, root := implementationFixture(t)
	ctx := context.Background()
	committed, err := coder.Commit(ctx, gitops.CommitInput{Invocation: workspace.PhaseInvocation(input.Invocation, workspace.PhaseCommit), Workspace: input.Workspace, CommitMessage: "candidate"})
	require.NoError(t, err)
	inv := input.Invocation
	inv = workspace.PhaseInvocation(input.Invocation, workspace.PhasePush)
	_, err = coder.Push(ctx, gitops.PushInput{Invocation: inv, Workspace: input.Workspace, Candidate: committed.Candidate})
	require.NoError(t, err)
	manager, err := workspace.New(t.TempDir(), "reviewer")
	require.NoError(t, err)
	a.Workspaces = manager
	reviewer := &gitops.Activities{Workspaces: manager, Receipts: a.Receipts, Client: &gitops.Client{GitEnv: coder.Client.GitEnv}}
	a.Checkouts = reviewer.Client
	inv.WorkerID = "reviewer"
	inv.StepID = "review"
	checkout, err := reviewer.Checkout(ctx, gitops.CheckoutInput{Invocation: workspace.PhaseInvocation(inv, workspace.PhaseCheckout), Workspace: workspace.For(inv, inv.WorkerID), Candidate: &committed.Candidate})
	require.NoError(t, err)
	review := AgentReviewInput{Invocation: inv, Workspace: checkout.Workspace, AgentContext: AgentContext{ResultContract: "review", TaskTitle: "task_title", Instructions: "review", Candidate: &committed.Candidate}}
	review.StepID = "review"
	return a, fake, review, reviewer, filepath.Join(root, "remote.git")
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
	a.Harness = h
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
	_, err = checkout.Checkout(context.Background(), gitops.CheckoutInput{Invocation: workspace.PhaseInvocation(inv, workspace.PhaseCheckout), Workspace: review.Workspace, Candidate: &next})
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
				review.Workspace.RunID = "other"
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

func TestImplementationRejectsUnpreparedWorkspaceBeforeAgent(t *testing.T) {
	a, fake, input := agentFixture(t)
	git := &gitops.Activities{Workspaces: a.Workspaces, Receipts: a.Receipts, Client: &gitops.Client{}}
	a.Checkouts = git.Client
	input.Workspace = workspace.For(input.Invocation, a.Workspaces.Owner())
	_, err := a.Implement(context.Background(), input)
	require.Error(t, err)
	require.Empty(t, fake.requests)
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
	a.Harness = h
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
	committed, err := git.Commit(ctx, gitops.CommitInput{Invocation: inv, Workspace: input.Workspace, CommitMessage: answer.CommitTitle})
	require.NoError(t, err)
	recovered, err := git.Commit(ctx, gitops.CommitInput{Invocation: inv, Workspace: input.Workspace, CommitMessage: answer.CommitTitle})
	require.NoError(t, err)
	require.Equal(t, committed, recovered)
	require.NotEqual(t, input.Candidate.Commit, committed.Candidate.Commit)
	inv = workspace.PhaseInvocation(input.Invocation, workspace.PhasePush)
	_, err = git.Push(ctx, gitops.PushInput{Invocation: inv, Workspace: input.Workspace, Candidate: committed.Candidate})
	require.NoError(t, err)
	require.Equal(t, committed.Candidate.Commit, gitCommand(t, remote, "rev-parse", "refs/heads/factory/job"))
	// A distinct coder workspace receives the reviewer's exact published changes.
	manager, err := workspace.New(t.TempDir(), "coder")
	require.NoError(t, err)
	coder := &gitops.Activities{Workspaces: manager, Receipts: a.Receipts, Client: &gitops.Client{GitEnv: git.Client.GitEnv}}
	inv = input.Invocation
	inv.WorkerID, inv.StepID = "coder", "revision"
	checkout, err := coder.Checkout(ctx, gitops.CheckoutInput{Invocation: workspace.PhaseInvocation(inv, workspace.PhaseCheckout), Workspace: workspace.For(inv, "coder"), Candidate: &committed.Candidate})
	require.NoError(t, err)
	lease, err = manager.Acquire(ctx, checkout.Workspace)
	require.NoError(t, err)
	require.Equal(t, "reviewer change", gitCommand(t, lease.Path(), "show", "HEAD:review-fix.txt"))
	lease.Close()
	// A review with no further edits creates a child and survives commit retry.
	git = coder
	inv = workspace.PhaseInvocation(inv, workspace.PhaseCommit)
	input.Workspace = checkout.Workspace
	unchanged, err := git.Commit(ctx, gitops.CommitInput{Invocation: inv, Workspace: input.Workspace, CommitMessage: "review: no further changes"})
	require.NoError(t, err)
	require.NotEqual(t, committed.Candidate.Commit, unchanged.Candidate.Commit)
	again, err := git.Commit(ctx, gitops.CommitInput{Invocation: inv, Workspace: input.Workspace, CommitMessage: "review: no further changes"})
	require.NoError(t, err)
	require.Equal(t, unchanged, again)
}

func TestReportVisitsHaveFreshDirectories(t *testing.T) {
	a, fake, input := agentFixture(t)
	fake.response = `{"code":"completed","summary":"done","report":"details"}`
	report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	report.ResultContract = "report"
	_, err := a.Report(context.Background(), report)
	require.NoError(t, err)
	first := fake.requests[0].Repo
	require.NoError(t, os.WriteFile(filepath.Join(first, "prior"), []byte("old"), 0600))
	report.Visit++
	_, err = a.Report(context.Background(), report)
	require.NoError(t, err)
	require.NotEqual(t, first, fake.requests[1].Repo)
	_, err = os.Stat(filepath.Join(fake.requests[1].Repo, "prior"))
	require.True(t, os.IsNotExist(err))
}
