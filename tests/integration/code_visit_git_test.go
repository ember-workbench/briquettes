package integration

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/review"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
)

type visitHarness func(context.Context, harness.Request) (string, error)

func (f visitHarness) Run(ctx context.Context, r harness.Request) (string, error) { return f(ctx, r) }

func TestAgentStepsShareDirectoryAndExplicitPublicationRecovers(t *testing.T) {
	f := newWorkspaceGitFixture(t)
	var firstPath, reviewSource string
	codeCalls, reviewCalls := 0, 0
	briquettes := visitHarness(func(_ context.Context, r harness.Request) (string, error) {
		switch {
		case bytes.Equal(r.ResultSchema, implement.ResponseSchema()):
			codeCalls++
			if codeCalls == 1 {
				firstPath = r.Repo
			} else {
				require.Equal(t, firstPath, r.Repo)
				require.Equal(t, reviewSource, f.git(r.Repo, "rev-parse", "HEAD"))
				data, err := os.ReadFile(filepath.Join(r.Repo, "review.txt"))
				require.NoError(t, err)
				require.Equal(t, "reviewer change", string(data))
				data, err = os.ReadFile(filepath.Join(r.Repo, "retry-only"))
				require.NoError(t, err)
				require.Equal(t, "local", string(data))
			}
			require.NoError(t, os.WriteFile(filepath.Join(r.Repo, "code.txt"), []byte("implementation"), 0600))
			return `{"code":"completed","summary":"implemented","commit_title":"fix: implementation"}`, nil
		case bytes.Equal(r.ResultSchema, review.ResponseSchema()):
			reviewCalls++
			require.Equal(t, firstPath, r.Repo)
			if reviewCalls == 1 {
				reviewSource = f.git(r.Repo, "rev-parse", "HEAD")
				require.NoError(t, os.WriteFile(filepath.Join(r.Repo, "review.txt"), []byte("reviewer change"), 0600))
				return `{"code":"changes_requested","summary":"fixed review finding","feedback":"finish follow-up","commit_title":"fix: review"}`, nil
			}
			return `{"code":"approved","summary":"approved","feedback":"","commit_title":"review: approved"}`, nil
		default:
			return "", errors.New("unexpected agent mode")
		}
	})
	invocation := &agentinvocation.Briquettes{Executor: &agent.Executor{Harness: briquettes}}
	coder := &implement.Activities{
		Agent:      invocation,
		Workspaces: f.activities.Workspaces,
		Receipts:   f.activities.Receipts,
		Checkouts:  f.activities.Client,
	}
	reviewer := &review.Activities{
		Agent:      invocation,
		Workspaces: f.activities.Workspaces,
		Receipts:   f.activities.Receipts,
		Checkouts:  f.activities.Client,
	}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerLocalWorkspaceLifecycle(env)
	env.RegisterActivityWithOptions(f.activities.Checkout, activity.RegisterOptions{Name: codevisit.CheckoutActivity})
	env.RegisterActivityWithOptions(coder.Implement, activity.RegisterOptions{Name: implement.ActivityName})
	env.RegisterActivityWithOptions(reviewer.Review, activity.RegisterOptions{Name: review.ActivityName})
	lostCommit, lostPush := false, false
	env.RegisterActivityWithOptions(func(ctx context.Context, i codevisit.CommitInput) (codevisit.CommitResult, error) {
		result, err := f.activities.Commit(ctx, i)
		if err == nil && !lostCommit {
			lostCommit = true
			return result, errors.New("lost commit reply")
		}
		return result, err
	}, activity.RegisterOptions{Name: codevisit.CommitWorkspaceActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context, i codevisit.PushInput) (codevisit.PushResult, error) {
		result, err := f.activities.Push(ctx, i)
		if err == nil && !lostPush {
			lostPush = true
			path := f.path(t, i.Workspace)
			require.NoError(t, os.WriteFile(filepath.Join(path, "retry-only"), []byte("local"), 0600))
			return result, errors.New("lost push reply")
		}
		return result, err
	}, activity.RegisterOptions{Name: codevisit.PushCandidateActivity})
	env.RegisterActivityWithOptions(func(context.Context, githubpr.Input) (githubpr.Result, error) {
		return githubpr.Result{Outcome: "completed", URL: "https://github.com/a/b/pull/1"}, nil
	}, activity.RegisterOptions{Name: githubpr.ActivityName})
	checks := 0
	env.RegisterActivityWithOptions(func(_ context.Context, i githubci.Input) (githubci.Result, error) {
		checks++
		return githubci.Result{Outcome: "passed", Candidate: i.Candidate, Checks: githubci.CheckReport{Status: "passed", CandidateCommit: i.Candidate.Commit}}, nil
	}, activity.RegisterOptions{Name: githubci.ActivityName})
	snapshot := codeVisitExecution(t)
	host, err := newTestOrchestrator()
	require.NoError(t, err)
	env.ExecuteWorkflow(host.Workflow, snapshot)
	require.NoError(t, env.GetWorkflowError())
	var result executionmodel.Result
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, "approved", result.Outcome)
	require.Equal(t, 2, codeCalls)
	require.Equal(t, 2, reviewCalls)
	require.Equal(t, 2, checks, "the configured graph alone controls CI repeats")
	head := f.git(f.remote, "rev-parse", "refs/heads/factory/job")
	require.NotEqual(t, reviewSource, head)
	require.Equal(t, "2", f.git(f.remote, "rev-list", "--count", "main.."+head))
	require.Equal(t, "reviewer change", f.git(f.remote, "show", head+":review.txt"))
	require.Equal(t, "fix: implementation\n\nSummary:\nimplemented", f.git(f.remote, "show", "-s", "--format=%B", head))
}

func codeVisitExecution(t *testing.T) executionmodel.Snapshot {
	t.Helper()
	data, err := os.ReadFile("../fixtures/workflows/software-change/workflow.yaml")
	require.NoError(t, err)
	d, err := definition.Parse(data)
	require.NoError(t, err)
	selected := []definition.Step{}
	d.Workspaces = map[string]definition.Workspace{"working": {Worker: "development"}, "clean": {Worker: "development"}}
	for _, step := range d.Steps {
		if step.ID == "prepare-review" {
			continue
		}
		if step.Workspace != "" {
			step.Workspace = "working"
			step.Worker = "development"
		}
		if step.ID == "checks" {
			step.Routes["passed"] = "review"
		}
		selected = append(selected, step)
	}
	d.Steps = selected
	return executionmodel.Snapshot{
		ExecutionID: "job",
		Request:     executionmodel.RequestContext{Workflow: d.Name},
		Digest:      "digest",
		Definition:  d,
		Inputs: map[string]string{
			"repository":     "https://github.com/a/b.git",
			"base_branch":    "main",
			"working_branch": "factory/job",
			"task_title":     "fix",
		},
		Workers: map[string]definition.WorkerDescriptor{
			"development": {
				ID: "development", Queue: "development",
				Revision: "1", WorkspaceGroup: "development",
			},
			"github": {ID: "github", Queue: "github", Revision: "1"},
		},
	}
}

func TestWorkflowUsesLocalCleanVerificationWithoutPublication(t *testing.T) {
	f := newWorkspaceGitFixture(t)
	var working string
	native := visitHarness(func(_ context.Context, request harness.Request) (string, error) {
		if bytes.Equal(request.ResultSchema, implement.ResponseSchema()) {
			working = request.Repo
			require.NoError(t, os.WriteFile(filepath.Join(working, "code.txt"), []byte("committed source"), 0600))
			return `{"code":"completed","summary":"implemented","commit_title":"fix: task"}`, nil
		}
		require.NotEqual(t, working, request.Repo)
		data, err := os.ReadFile(filepath.Join(request.Repo, "code.txt"))
		require.NoError(t, err)
		require.Equal(t, "committed source", string(data))
		_, err = os.Stat(filepath.Join(request.Repo, "untracked"))
		require.True(t, os.IsNotExist(err))
		return `{"code":"approved","summary":"verified clean source","feedback":"","commit_title":"review: verified"}`, nil
	})
	briquettes := &agentinvocation.Briquettes{Executor: &agent.Executor{Harness: native}}
	implementation := &implement.Activities{Agent: briquettes, Workspaces: f.activities.Workspaces, Receipts: f.activities.Receipts, Checkouts: f.activities.Client}
	reviewer := &review.Activities{Agent: briquettes, Workspaces: f.activities.Workspaces, Receipts: f.activities.Receipts, Checkouts: f.activities.Client}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerLocalWorkspaceLifecycle(env)
	env.RegisterActivityWithOptions(func(ctx context.Context, input codevisit.CheckoutInput) (codevisit.CheckoutResult, error) {
		if input.Source != nil {
			require.NoError(t, os.WriteFile(filepath.Join(working, "code.txt"), []byte("unfinished source edits"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(working, "untracked"), []byte("private"), 0600))
		}
		return f.activities.Checkout(ctx, input)
	}, activity.RegisterOptions{Name: codevisit.CheckoutActivity})
	env.RegisterActivityWithOptions(f.activities.Commit, activity.RegisterOptions{Name: codevisit.CommitWorkspaceActivity})
	env.RegisterActivityWithOptions(implementation.Implement, activity.RegisterOptions{Name: implement.ActivityName})
	env.RegisterActivityWithOptions(reviewer.Review, activity.RegisterOptions{Name: review.ActivityName})
	data, err := os.ReadFile("../fixtures/workflows/local-verification/workflow.yaml")
	require.NoError(t, err)
	definition, err := definition.Parse(data)
	require.NoError(t, err)
	snapshot := codeVisitExecution(t)
	snapshot.Definition = definition
	snapshot.Request.Workflow = definition.Name
	host, err := newTestOrchestrator()
	require.NoError(t, err)
	env.ExecuteWorkflow(host.Workflow, snapshot)
	require.NoError(t, env.GetWorkflowError())
	var result executionmodel.Result
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, "approved", result.Outcome)
	require.Len(t, result.Visits, 5)
	require.Empty(t, f.git(f.remote, "for-each-ref", "--format=%(refname)", "refs/heads/factory/job"))
	data, err = os.ReadFile(filepath.Join(working, "code.txt"))
	require.NoError(t, err)
	require.Equal(t, "unfinished source edits", string(data))
}
