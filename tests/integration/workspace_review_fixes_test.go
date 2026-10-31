package integration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/review"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

func TestExplicitSameCandidateRefreshDiscardsIgnoredAndGitLocalState(t *testing.T) {
	f := newWorkspaceGitFixture(t)
	working := f.prepare(t, "working", 1)
	inv := workspaceInvocation("prepare-clean", 1)
	input := codevisit.CheckoutInput{
		Invocation: inv, Workspace: workspace.For(inv, "development", "clean"),
		Candidate: &working.Candidate, Source: &working.Workspace,
	}
	first, err := f.activities.Checkout(context.Background(), input)
	require.NoError(t, err)
	path := f.path(t, first.Workspace)
	require.NoError(t, os.WriteFile(filepath.Join(path, ".git", "info", "exclude"), []byte("build/\n"), 0600))
	require.NoError(t, os.Mkdir(filepath.Join(path, "build"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(path, "build", "cached"), []byte("stale"), 0600))
	f.git(path, "config", "--local", "factory.sentinel", "stale")
	input.Visit++
	second, err := f.activities.Checkout(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, first.Candidate, second.Candidate)
	_, err = os.Stat(filepath.Join(path, "build"))
	require.True(t, os.IsNotExist(err), "a new explicit prepare must replace ignored build output too")
	require.NotContains(t, f.git(path, "config", "--local", "--list"), "factory.sentinel")
}

func TestDeletedConversationDirectoryFailsBeforeRetryTurn(t *testing.T) {
	_, activity, responses := newConversationFixture(t)
	responses.respond = func(harness.Request) (string, error) { return "", errors.New("interrupted") }
	input := conversationInput()
	_, err := activity.Report(context.Background(), input)
	require.Error(t, err)
	require.NoError(t, os.RemoveAll(filepath.Dir(responses.requests[0].SessionDir)))
	responses.respond = nil
	_, err = activity.Report(context.Background(), input)
	require.Error(t, err)
	require.Len(t, responses.requests, 1, "missing retained state cannot start a fresh conversation")
}

func TestDeletedConversationRootFailsBeforeLaterVisit(t *testing.T) {
	_, activity, responses := newConversationFixture(t)
	input := conversationInput()
	_, err := activity.Report(context.Background(), input)
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(filepath.Dir(filepath.Dir(responses.requests[0].SessionDir))))
	input.Visit++
	_, err = activity.Report(context.Background(), input)
	require.Error(t, err)
	require.Len(t, responses.requests, 1)
}

func TestImplementRejectsMisboundWorkspaceWithoutCandidate(t *testing.T) {
	for _, mismatch := range []string{"repository", "branch"} {
		t.Run(mismatch, func(t *testing.T) {
			f := newWorkspaceGitFixture(t)
			prepared := f.prepare(t, "working", 1)
			calls := 0
			native := visitHarness(func(_ context.Context, request harness.Request) (string, error) {
				calls++
				require.NoError(t, os.WriteFile(filepath.Join(request.Repo, "code.txt"), []byte("wrong task edits"), 0600))
				return `{"code":"completed","summary":"edited","commit_title":"fix: task"}`, nil
			})
			a := &implement.Activities{
				Agent:      &agentinvocation.Briquettes{Executor: &agent.Executor{Harness: native}},
				Workspaces: f.activities.Workspaces, Receipts: f.activities.Receipts, Checkouts: f.activities.Client,
			}
			input := implement.Input{
				Invocation: workspaceInvocation("implement", 1), Workspace: prepared.Workspace,
				TaskTitle: "Work in the requested source", Repository: "https://github.com/a/b.git",
				BaseBranch: "main", WorkingBranch: "factory/job",
			}
			if mismatch == "repository" {
				input.Repository = "https://github.com/a/other.git"
			} else {
				input.WorkingBranch = "factory/other"
			}
			_, err := a.Implement(context.Background(), input)
			require.Error(t, err)
			require.Zero(t, calls)
			data, err := os.ReadFile(filepath.Join(f.path(t, prepared.Workspace), "code.txt"))
			require.NoError(t, err)
			require.Equal(t, "baseline", string(data))
		})
	}
}

func TestReviewActivityUsesWorkflowSelectedCheckStatus(t *testing.T) {
	for _, status := range []string{"failed", "pending", "invalid", "wrong-sha"} {
		t.Run(status, func(t *testing.T) {
			f := newWorkspaceGitFixture(t)
			prepared := f.prepare(t, "working", 1)
			calls := 0
			native := visitHarness(func(_ context.Context, request harness.Request) (string, error) {
				calls++
				require.Contains(t, request.Prompt, `"status":"`+status+`"`)
				return `{"code":"approved","summary":"reviewed the available evidence","feedback":"","commit_title":"review: inspected"}`, nil
			})
			a := &review.Activities{
				Agent:      &agentinvocation.Briquettes{Executor: &agent.Executor{Harness: native}},
				Workspaces: f.activities.Workspaces, Receipts: f.activities.Receipts, Checkouts: f.activities.Client,
			}
			checks := &githubci.CheckReport{Status: status, CandidateCommit: prepared.Candidate.Commit}
			if status == "wrong-sha" {
				checks.Status = "passed"
				checks.CandidateCommit = "0000000000000000000000000000000000000001"
			}
			_, err := a.Review(context.Background(), review.Input{
				Invocation: workspaceInvocation("review", 1), Workspace: prepared.Workspace,
				TaskTitle: "Inspect reported checks", Candidate: &prepared.Candidate, Checks: checks,
			})
			if status == "invalid" || status == "wrong-sha" {
				require.Error(t, err)
				require.Zero(t, calls)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, calls)
		})
	}
}
