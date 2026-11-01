package implement

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

type rejectingCheckout struct{ err error }

func (v rejectingCheckout) CurrentCandidate(context.Context, *workspace.Lease) (codevisit.CandidateRef, error) {
	return codevisit.CandidateRef{}, v.err
}

func (v rejectingCheckout) VerifyCheckout(context.Context, codevisit.CandidateRef, *workspace.Lease) error {
	return v.err
}

func TestCheckoutValidationErrorIsNonRetryable(t *testing.T) {
	a, fake, input := agentFixture(t)
	input.Workspace = workspace.For(input.Invocation, "coder", "working")
	input.Candidate = &codevisit.CandidateRef{}
	a.Checkouts = rejectingCheckout{&codevisit.ValidationError{Message: "wrong source"}}
	_, err := a.Implement(context.Background(), input)
	var app *temporal.ApplicationError
	require.ErrorAs(t, err, &app)
	require.Equal(t, "InvalidGitOperation", app.Type())
	require.True(t, app.NonRetryable())
	require.Empty(t, fake.requests)
}

func TestAcceptedAnswerSkipsNewAgentSession(t *testing.T) {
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

func TestUnacceptedRetryStartsFreshSession(t *testing.T) {
	a, fake, input, git, _ := implementationFixture(t)
	ctx := context.Background()
	fake.fail = true
	_, err := a.Implement(ctx, input)
	require.ErrorContains(t, err, "interrupted")
	_, err = a.Implement(ctx, input)
	require.NoError(t, err)
	require.NotEqual(t, fake.requests[0].SessionDir, fake.requests[1].SessionDir)
	firstPath := fake.requests[0].Repo
	require.NoError(t, os.MkdirAll(filepath.Join(firstPath, "node_modules"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(firstPath, "node_modules", "dependency"), []byte("cache"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(firstPath, "untracked"), []byte("partial"), 0600))
	// An explicit prepare refreshes this same named directory for the new visit.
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
	require.Equal(t, firstPath, lease.Path())
	require.Equal(t, next.Commit, gitCommand(t, lease.Path(), "rev-parse", "HEAD"))
	for _, name := range []string{"partial.txt", "node_modules", "untracked"} {
		_, err := os.Stat(filepath.Join(lease.Path(), name))
		require.True(t, os.IsNotExist(err), name)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	delete(fake.seen, firstPath) // The explicit prepare intentionally discarded partial work.
	_, err = a.Implement(ctx, input)
	require.NoError(t, err)
	require.Len(t, fake.requests, 3)
	require.Equal(t, fake.requests[0].Repo, fake.requests[1].Repo)
	require.Equal(t, firstPath, fake.requests[2].Repo)
	require.Contains(t, fake.requests[2].Prompt, "current rejection")
	require.Contains(t, fake.requests[2].Prompt, input.IssueURL)
}

func TestAgentRejectsInvalidCommitMessage(t *testing.T) {
	a, fake, input, _, _ := implementationFixture(t)
	for _, response := range []string{`{"code":"completed","summary":"done"}`, `{"code":"completed","summary":"done","commit_message":"fix: old"}`, `{"code":"completed","summary":"done","commit_title":"fix: one\ntwo"}`} {
		fake.response = response
		if _, err := a.Implement(context.Background(), input); err == nil {
			t.Fatal("invalid commit title accepted", response)
		}
	}
}

func TestImplementationRejectsUnpreparedWorkspaceBeforeAgent(t *testing.T) {
	a, fake, input := agentFixture(t)
	git := &codevisit.Activities{Workspaces: a.Workspaces, Receipts: a.Receipts, Client: &codevisit.Client{}}
	a.Checkouts = git.Client
	input.Workspace = workspace.For(input.Invocation, a.Workspaces.Group(), "working")
	_, err := a.Implement(context.Background(), input)
	require.Error(t, err)
	require.Empty(t, fake.requests)
}
