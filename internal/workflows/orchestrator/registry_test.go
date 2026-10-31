package orchestrator

import (
	"context"
	"encoding/json"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"go.temporal.io/sdk/worker"
	"testing"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

type echoExecutor struct{}

func (echoExecutor) Execute(ctx workflow.Context, r steps.ExecutionRequest) (steps.Result, error) {
	call := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{TaskQueue: r.Queue, StartToCloseTimeout: r.Timeout})
	var message string
	if err := workflow.ExecuteActivity(call, "EchoTest", r.Input).Get(ctx, &message); err != nil {
		return steps.Result{}, err
	}
	return steps.Result{Outcome: "ready", Exports: map[string]json.RawMessage{"message": json.RawMessage(`"` + message + `"`)}}, nil
}
func TestAdditionalStepNeedsOnlyRegistration(t *testing.T) {
	d := steps.Descriptor{Type: "fixture.echo", Contract: steps.Contract{Inputs: map[string]steps.Field{"message": {Type: steps.String}}, Outputs: map[string]steps.ValueType{"message": steps.String}, Outcomes: []string{"ready"}}, Input: func(_ steps.Invocation, fields map[string]json.RawMessage) (any, error) {
		var v string
		err := json.Unmarshal(fields["message"], &v)
		return v, err
	}}
	host, err := New(workspaceflow.ManagerQueue, StepRegistration{Descriptor: d, Executor: echoExecutor{}})
	if err != nil {
		t.Fatal(err)
	}
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	registerWorkspaceManagement(env)
	env.RegisterActivityWithOptions(func(_ context.Context, message string) (string, error) { return "echo:" + message, nil }, activity.RegisterOptions{Name: "EchoTest"})
	snapshot := executions.Snapshot{ExecutionID: "test", Digest: "digest", Definition: definition.Definition{Name: "echo", Start: "echo", Defaults: definition.StepPolicy{Timeout: "1m", ScheduleTimeout: "1m", Attempts: 1, MaxVisits: 1, OnLimit: "end:done"}, Steps: []definition.Step{{ID: "echo", Type: "fixture.echo", Worker: "fixture", With: map[string]steps.Binding{"message": {Value: json.RawMessage(`"hello"`)}}, Routes: map[string]string{"ready": "end:done"}}}}, Workers: map[string]definition.WorkerDescriptor{"fixture": {ID: "fixture", Queue: "fixture", Revision: "1"}}}
	env.ExecuteWorkflow(host.Workflow, snapshot)
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	var result executions.Result
	if err := env.GetWorkflowResult(&result); err != nil {
		t.Fatal(err)
	}
	if result.Outcome != "done" || len(result.Visits) != 1 || string(result.Visits[0].Result.Exports["message"]) != `"echo:hello"` {
		t.Fatalf("result = %+v", result)
	}
}
