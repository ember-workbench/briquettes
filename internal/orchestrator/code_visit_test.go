package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

func TestCodeVisitPhaseRetries(t *testing.T) {
	for _, mode := range []string{"retry", "exhausted", "cancelled"} {
		for _, failed := range []string{"checkout", "agent", "commit", "push"} {
			t.Run(mode+"/"+failed, func(t *testing.T) {
				var suite testsuite.WorkflowTestSuite
				env := suite.NewTestWorkflowEnvironment()
				calls := []string{}
				counts := map[string]int{}
				inv := execution.Invocation{RunID: "job", StepID: "any-step", Visit: 1, WorkerID: "worker"}
				id := workspace.For(inv, "files")
				source := gitops.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "base", Commit: "source", WorkingBranch: "feature"}
				published := source
				published.Commit = "published"
				record := func(phase string, i execution.Invocation, w workspace.ID) error {
					calls = append(calls, phase)
					counts[phase]++
					require.Equal(t, id, w)
					require.NoError(t, w.ValidateFor(i, "files", phase))
					if phase == failed && (counts[phase] == 1 || mode == "exhausted") {
						return errors.New("interrupted")
					}
					return nil
				}
				env.RegisterActivityWithOptions(func(_ context.Context, i gitops.CheckoutInput) (gitops.CheckoutResult, error) {
					err := record("checkout", i.Invocation, i.Workspace)
					return gitops.CheckoutResult{Outcome: "completed", Workspace: i.Workspace, Candidate: source}, err
				}, activity.RegisterOptions{Name: gitops.CheckoutActivity})
				env.RegisterActivityWithOptions(func(_ context.Context, i agent.ImplementationInput) (agent.ImplementationResult, error) {
					require.Equal(t, source, *i.Candidate)
					err := record("agent", i.Invocation, i.Workspace)
					return agent.ImplementationResult{Outcome: "completed", Summary: "done", CommitTitle: "fix: task"}, err
				}, activity.RegisterOptions{Name: agent.ImplementActivity})
				env.RegisterActivityWithOptions(func(_ context.Context, i gitops.CommitInput) (gitops.CommitResult, error) {
					require.Equal(t, "fix: task\n\nSummary:\ndone", i.CommitMessage)
					err := record("commit", i.Invocation, i.Workspace)
					return gitops.CommitResult{Outcome: "completed", Candidate: published}, err
				}, activity.RegisterOptions{Name: gitops.CommitWorkspaceActivity})
				env.RegisterActivityWithOptions(func(_ context.Context, i gitops.PushInput) (gitops.PushResult, error) {
					require.Equal(t, published, i.Candidate)
					err := record("push", i.Invocation, i.Workspace)
					return gitops.PushResult{Outcome: "completed", Repository: published.Repository, Commit: published.Commit, WorkingBranch: published.WorkingBranch}, err
				}, activity.RegisterOptions{Name: gitops.PushCandidateActivity})
				if mode == "cancelled" {
					env.RegisterDelayedCallback(func() { env.CancelWorkflow() }, 500*time.Millisecond)
				}
				env.ExecuteWorkflow(func(ctx workflow.Context) (execution.StepResult, error) {
					step := definition.Step{ID: inv.StepID, Operation: agent.Operation, With: map[string]operations.Binding{"result_contract": {Value: json.RawMessage(`"implementation"`)}}}
					options := workflow.ActivityOptions{TaskQueue: "worker", StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Hour, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 2}}
					descriptor, err := operations.Describe(step.Operation, step.With)
					require.NoError(t, err)
					return executeCodeVisit(ctx, step, descriptor, options, inv, agent.ImplementationInput{Invocation: inv, AgentContext: agent.AgentContext{Repository: source.Repository, BaseBranch: "main", WorkingBranch: source.WorkingBranch}}, "files")
				})
				if mode != "retry" {
					require.Error(t, env.GetWorkflowError())
					want := []string{}
					for _, phase := range []string{"checkout", "agent", "commit", "push"} {
						want = append(want, phase)
						if phase == failed {
							if mode == "exhausted" {
								want = append(want, phase)
							}
							break
						}
					}
					require.Equal(t, want, calls)
					return
				}
				require.NoError(t, env.GetWorkflowError())
				want := []string{}
				for _, phase := range []string{"checkout", "agent", "commit", "push"} {
					want = append(want, phase)
					if phase == failed {
						want = append(want, phase)
					}
				}
				require.Equal(t, want, calls, fmt.Sprint(counts))
				var out execution.StepResult
				require.NoError(t, env.GetWorkflowResult(&out))
				var got gitops.CandidateRef
				require.NoError(t, json.Unmarshal(out.Exports["candidate"], &got))
				require.Equal(t, published, got)
			})
		}
	}
}
