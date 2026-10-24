package operations_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/stretchr/testify/require"
)

func TestActivityAndOperationResultsAreDistinct(t *testing.T) {
	for _, mode := range []string{"implementation", "review", "report"} {
		step := definition.Step{Operation: "agent.run", With: map[string]operations.Binding{"result_contract": literal(mode)}}
		descriptor, err := operations.Describe(step.Operation, step.With)
		require.NoError(t, err)
		if mode == "report" {
			require.Equal(t, operations.ExecutionActivity, descriptor.Execution)
			continue
		}
		require.Equal(t, operations.ExecutionCodeVisit, descriptor.Execution)
		require.Equal(t, "candidate", descriptor.Outputs["candidate"])
		require.NotContains(t, descriptor.ActivityOutputs, "candidate")
		require.NotContains(t, descriptor.ActivityOutputs, "working_branch")
		delete(descriptor.ActivityOutputs, "summary")
		require.Equal(t, "string", descriptor.Outputs["summary"])
	}
	step := definition.Step{Operation: "agent.run", With: map[string]operations.Binding{"result_contract": literal("implementation")}}
	raw := json.RawMessage(`{"outcome":"completed","summary":"done","commit_title":"fix: task"}`)
	_, err := operations.DecodeActivityResult(describe(t, step), raw)
	require.NoError(t, err)
	_, err = operations.DecodeResult(describe(t, step), raw)
	require.Error(t, err)
}

func TestCIChecksRejectRemovedReportFields(t *testing.T) {
	for _, field := range []string{"workflow", "run_id", "run_attempt", "run_url", "jobs"} {
		raw, err := json.Marshal(map[string]any{field: nil})
		require.NoError(t, err)
		require.Error(t, operations.ValidateValue("checks", raw))
	}
}

func TestImplementationOperationContract(t *testing.T) {
	step := definition.Step{Operation: "agent.run", With: map[string]operations.Binding{"result_contract": {Value: json.RawMessage(`"implementation"`)}}}
	contract, err := operations.Describe(step.Operation, step.With)
	if err != nil {
		t.Fatal(err)
	}
	if contract.Activity != "ImplementV1" {
		t.Fatal(contract.Activity)
	}
	required := map[string]string{}
	optional := map[string]string{}
	for name, field := range contract.Inputs {
		if field.Optional {
			optional[name] = field.Kind
		} else {
			required[name] = field.Kind
		}
	}
	if want := map[string]string{"result_contract": "string", "task_title": "string", "repository": "string", "base_branch": "string", "working_branch": "string"}; !reflect.DeepEqual(want, required) {
		t.Fatalf("required fields: %v", required)
	}
	if want := map[string]string{"task_description": "string", "instructions": "string", "instruction_files": "instruction_files", "issue_url": "string", "candidate": "candidate", "feedback": "string"}; !reflect.DeepEqual(want, optional) {
		t.Fatalf("optional fields: %v", optional)
	}
	if want := map[string]string{"summary": "string", "commit_title": "string", "candidate": "candidate", "working_branch": "string"}; !reflect.DeepEqual(want, contract.Outputs) {
		t.Fatalf("outputs: %v", contract.Outputs)
	}
	if !reflect.DeepEqual([]string{"completed"}, contract.Outcomes) {
		t.Fatal(contract.Outcomes)
	}
}

func TestOperationContractDescriptionsAreIndependent(t *testing.T) {
	step := definition.Step{Operation: "agent.run", With: map[string]operations.Binding{"result_contract": {Value: json.RawMessage(`"review"`)}}}
	first, err := operations.Describe(step.Operation, step.With)
	if err != nil {
		t.Fatal(err)
	}
	delete(first.Outputs, "candidate")
	second, err := operations.Describe(step.Operation, step.With)
	if err != nil {
		t.Fatal(err)
	}
	if second.Outputs["candidate"] != "candidate" {
		t.Fatal("operation contract shares mutable exports")
	}
}

func describe(t *testing.T, step definition.Step) operations.Contract {
	t.Helper()
	descriptor, err := operations.Describe(step.Operation, step.With)
	require.NoError(t, err)
	return descriptor
}
