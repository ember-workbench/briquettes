package implement

import (
	"encoding/json"
	"maps"
	"reflect"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestImplementationRejectsInvalidLiteralConfiguration(t *testing.T) {
	base := map[string]json.RawMessage{"result_contract": json.RawMessage(`"implementation"`), "task_title": json.RawMessage(`"Do the task"`), "repository": json.RawMessage(`"https://github.com/example/project.git"`), "base_branch": json.RawMessage(`"main"`), "working_branch": json.RawMessage(`"feat/topic"`)}
	for _, tc := range []struct{ field, value string }{{"repository", `"https://example.com/project"`}, {"base_branch", `"--all"`}, {"working_branch", `"main"`}, {"candidate", `{"repository":"https://github.com/example/project.git","base_commit":"invalid","commit":"invalid","working_branch":"feat/topic"}`}, {"task_title", `" "`}} {
		t.Run(tc.field+tc.value, func(t *testing.T) {
			values := maps.Clone(base)
			values[tc.field] = json.RawMessage(tc.value)
			if _, err := Descriptor().DecodeInput(steps.Invocation{}, values); err == nil {
				t.Fatalf("invalid %s accepted", tc.field)
			}
		})
	}
}

func TestImplementationOperationContract(t *testing.T) {
	contract := Descriptor()
	if contract.Operation != "agent.run" {
		t.Fatal(contract.Operation)
	}
	required := map[string]string{}
	optional := map[string]string{}
	for name, field := range contract.Contract.Inputs {
		if field.Optional {
			optional[name] = field.Type.Name()
		} else {
			required[name] = field.Type.Name()
		}
	}
	if want := map[string]string{"result_contract": "string", "task_title": "string", "repository": "string", "base_branch": "string", "working_branch": "string"}; !reflect.DeepEqual(want, required) {
		t.Fatalf("required fields: %v", required)
	}
	if want := map[string]string{"task_description": "string", "instructions": "string", "issue_url": "string", "candidate": "candidate", "feedback": "string"}; !reflect.DeepEqual(want, optional) {
		t.Fatalf("optional fields: %v", optional)
	}
	if want := map[string]string{"summary": "string", "commit_title": "string", "candidate": "candidate", "working_branch": "string"}; !reflect.DeepEqual(want, outputNames(contract.Contract.Outputs)) {
		t.Fatalf("outputs: %v", contract.Contract.Outputs)
	}
	if !reflect.DeepEqual([]string{"completed"}, contract.Contract.Outcomes) {
		t.Fatal(contract.Contract.Outcomes)
	}
}

func outputNames(fields map[string]steps.ValueType) map[string]string {
	out := map[string]string{}
	for name, value := range fields {
		out[name] = value.Name()
	}
	return out
}
