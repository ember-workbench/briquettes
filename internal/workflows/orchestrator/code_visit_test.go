package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/implement"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

func TestCodeVisitPhaseRetries(t *testing.T) {
	for _, mode := range []string{"retry", "exhausted", "cancelled"} {
		for _, failed := range []string{"checkout", "agent", "commit", "push"} {
			t.Run(mode+"/"+failed, func(t *testing.T) {
				var suite testsuite.WorkflowTestSuite
				env := suite.NewTestWorkflowEnvironment()
				calls := []string{}
				counts := map[string]int{}
				inv := stepcontract.Invocation{ExecutionID: "job", StepID: "any-step", Visit: 1, WorkerID: "worker"}
				id := workspace.For(inv, "files")
				source := codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000b", WorkingBranch: "feature"}
				published := source
				published.Commit = "000000000000000000000000000000000000000c"
				record := func(phase string, i stepcontract.Invocation, w workspace.ID) error {
					calls = append(calls, phase)
					counts[phase]++
					require.Equal(t, id, w)
					require.NoError(t, w.ValidateFor(i, "files", phase))
					if phase == failed && (counts[phase] == 1 || mode == "exhausted") {
						return errors.New("interrupted")
					}
					return nil
				}
				env.RegisterActivityWithOptions(func(_ context.Context, i codevisit.CheckoutInput) (codevisit.CheckoutResult, error) {
					err := record("checkout", i.Invocation, i.Workspace)
					return codevisit.CheckoutResult{Outcome: "completed", Workspace: i.Workspace, Candidate: source}, err
				}, activity.RegisterOptions{Name: codevisit.CheckoutActivity})
				env.RegisterActivityWithOptions(func(_ context.Context, i implement.Input) (implement.Result, error) {
					require.Equal(t, source, *i.Candidate)
					err := record("agent", i.Invocation, i.Workspace)
					return implement.Result{Outcome: "completed", Summary: "done", CommitTitle: "fix: task"}, err
				}, activity.RegisterOptions{Name: implement.ActivityName})
				env.RegisterActivityWithOptions(func(_ context.Context, i codevisit.CommitInput) (codevisit.CommitResult, error) {
					require.Equal(t, "fix: task\n\nSummary:\ndone", i.CommitMessage)
					err := record("commit", i.Invocation, i.Workspace)
					return codevisit.CommitResult{Outcome: "completed", Candidate: published}, err
				}, activity.RegisterOptions{Name: codevisit.CommitWorkspaceActivity})
				env.RegisterActivityWithOptions(func(_ context.Context, i codevisit.PushInput) (codevisit.PushResult, error) {
					require.Equal(t, published, i.Candidate)
					err := record("push", i.Invocation, i.Workspace)
					return codevisit.PushResult{Outcome: "completed", Repository: published.Repository, Commit: published.Commit, WorkingBranch: published.WorkingBranch}, err
				}, activity.RegisterOptions{Name: codevisit.PushCandidateActivity})
				if mode == "cancelled" {
					env.RegisterDelayedCallback(func() { env.CancelWorkflow() }, 500*time.Millisecond)
				}
				env.ExecuteWorkflow(func(ctx workflow.Context) (stepcontract.Result, error) {
					return (implement.Executor{}).Execute(ctx, stepcontract.ExecutionRequest{Invocation: inv, Input: implement.Input{Invocation: inv, AgentContext: implement.AgentContext{Repository: source.Repository, BaseBranch: "main", WorkingBranch: source.WorkingBranch}}, Queue: "worker", WorkspaceOwner: "files", Timeout: time.Minute, ScheduleTimeout: time.Hour, Attempts: 2, ActivityID: "code"})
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
				var out stepcontract.Result
				require.NoError(t, env.GetWorkflowResult(&out))
				var got codevisit.CandidateRef
				require.NoError(t, json.Unmarshal(out.Exports["candidate"], &got))
				require.Equal(t, published, got)
			})
		}
	}
}
