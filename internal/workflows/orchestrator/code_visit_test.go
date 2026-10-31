package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go.temporal.io/sdk/worker"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

func TestExplicitStepRetries(t *testing.T) {
	for _, mode := range []string{"retry", "exhausted", "cancelled"} {
		for _, failed := range []string{"checkout", "agent", "commit", "push"} {
			t.Run(mode+"/"+failed, func(t *testing.T) {
				var suite testsuite.WorkflowTestSuite
				env := suite.NewTestWorkflowEnvironment()
				env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
				registerWorkspaceManagement(env)
				calls := []string{}
				counts := map[string]int{}
				inv := stepcontract.Invocation{ExecutionID: "job", StepID: "any-step", Visit: 1, WorkerID: "coder"}
				id := workspace.For(inv, "coder", "coder-files")
				source := codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000b", WorkingBranch: "factory/job"}
				published := source
				published.Commit = "000000000000000000000000000000000000000c"
				record := func(phase string, i stepcontract.Invocation, w workspace.ID) error {
					calls = append(calls, phase)
					counts[phase]++
					require.Equal(t, id, w)
					require.NoError(t, w.ValidateFor(i, "coder"))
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
					require.Nil(t, i.Candidate)
					err := record("agent", i.Invocation, i.Workspace)
					return implement.Result{Workspace: i.Workspace, Outcome: "completed", Summary: "done", CommitTitle: "fix: task"}, err
				}, activity.RegisterOptions{Name: implement.ActivityName})
				env.RegisterActivityWithOptions(func(_ context.Context, i codevisit.CommitInput) (codevisit.CommitResult, error) {
					require.Equal(t, "fix: task\n\nSummary:\ndone", i.CommitMessage)
					err := record("commit", i.Invocation, i.Workspace)
					return codevisit.CommitResult{Workspace: i.Workspace, Outcome: "committed", Candidate: published}, err
				}, activity.RegisterOptions{Name: codevisit.CommitWorkspaceActivity})
				env.RegisterActivityWithOptions(func(_ context.Context, i codevisit.PushInput) (codevisit.PushResult, error) {
					require.Equal(t, published, i.Candidate)
					err := record("push", i.Invocation, i.Workspace)
					return codevisit.PushResult{Outcome: "completed", Candidate: published, Workspace: i.Workspace}, err
				}, activity.RegisterOptions{Name: codevisit.PushCandidateActivity})
				if mode == "cancelled" {
					env.RegisterDelayedCallback(func() { env.CancelWorkflow() }, 500*time.Millisecond)
				}
				snapshot := configuredExecution(t)
				selected := []definition.Step{}
				for _, step := range snapshot.Definition.Steps {
					if step.ID == "prepare" || step.ID == "implement" || step.ID == "commit" || step.ID == "push" {
						selected = append(selected, step)
					}
				}
				selected[len(selected)-1].Routes["completed"] = "end:approved"
				snapshot.Definition.Steps = selected
				env.ExecuteWorkflow(Workflow, snapshot)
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
				var out executionmodel.Result
				require.NoError(t, env.GetWorkflowResult(&out))
				var got codevisit.CandidateRef
				require.NoError(t, json.Unmarshal(out.Visits[len(out.Visits)-1].Result.Exports["candidate"], &got))
				require.Equal(t, published, got)
			})
		}
	}
}
