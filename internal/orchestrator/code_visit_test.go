package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/operations"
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
				inv := contracts.Invocation{JobID: "job", StepID: "any-step", Visit: 1, WorkerID: "worker"}
				id := contracts.WorkspaceFor(inv, "files")
				source := contracts.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "base", Commit: "source", WorkingBranch: "feature"}
				published := source
				published.Commit = "published"
				record := func(phase string, i contracts.Invocation, w contracts.WorkspaceID) error {
					calls = append(calls, phase)
					counts[phase]++
					require.Equal(t, id, w)
					require.NoError(t, w.ValidateFor(i, "files", phase))
					if phase == failed && (counts[phase] == 1 || mode == "exhausted") {
						return errors.New("interrupted")
					}
					return nil
				}
				env.RegisterActivityWithOptions(func(_ context.Context, i contracts.CheckoutInput) (contracts.CheckoutResult, error) {
					err := record("checkout", i.Invocation, i.Workspace)
					return contracts.CheckoutResult{Outcome: "completed", Workspace: i.Workspace, Candidate: source}, err
				}, activity.RegisterOptions{Name: contracts.CheckoutActivity})
				env.RegisterActivityWithOptions(func(_ context.Context, i contracts.ImplementationInput) (contracts.ImplementationResult, error) {
					require.Equal(t, source, *i.Candidate)
					err := record("agent", i.Invocation, i.Workspace)
					return contracts.ImplementationResult{Outcome: "completed", Summary: "done", CommitMessage: "fix: task"}, err
				}, activity.RegisterOptions{Name: contracts.ImplementActivity})
				env.RegisterActivityWithOptions(func(_ context.Context, i contracts.CommitInput) (contracts.CommitResult, error) {
					require.Equal(t, "fix: task", i.CommitMessage)
					err := record("commit", i.Invocation, i.Workspace)
					return contracts.CommitResult{Outcome: "completed", Candidate: published}, err
				}, activity.RegisterOptions{Name: contracts.CommitWorkspaceActivity})
				env.RegisterActivityWithOptions(func(_ context.Context, i contracts.PushInput) (contracts.PushResult, error) {
					require.Equal(t, published, i.Candidate)
					err := record("push", i.Invocation, i.Workspace)
					return contracts.PushResult{Outcome: "completed", Repository: published.Repository, Commit: published.Commit, WorkingBranch: published.WorkingBranch}, err
				}, activity.RegisterOptions{Name: contracts.PushCandidateActivity})
				if mode == "cancelled" {
					env.RegisterDelayedCallback(func() { env.CancelWorkflow() }, 500*time.Millisecond)
				}
				env.ExecuteWorkflow(func(ctx workflow.Context) (contracts.StepResult, error) {
					step := contracts.Step{ID: inv.StepID, Operation: contracts.OperationAgent, With: map[string]contracts.Binding{"result_contract": {Value: json.RawMessage(`"implementation"`)}}}
					options := workflow.ActivityOptions{TaskQueue: "worker", StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Hour, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 2}}
					descriptor, err := operations.Describe(step)
					require.NoError(t, err)
					return executeCodeVisit(ctx, step, descriptor, options, inv, contracts.ImplementationInput{Invocation: inv, AgentContext: contracts.AgentContext{Repository: source.Repository, BaseBranch: "main", WorkingBranch: source.WorkingBranch}}, "files")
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
				var out contracts.StepResult
				require.NoError(t, env.GetWorkflowResult(&out))
				var got contracts.CandidateRef
				require.NoError(t, json.Unmarshal(out.Exports["candidate"], &got))
				require.Equal(t, published, got)
			})
		}
	}
}
