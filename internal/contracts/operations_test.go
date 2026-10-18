package contracts

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestImplementationOperationContract(t *testing.T) {
	step := Step{Operation: "agent.run", With: map[string]Binding{"result_contract": {Value: json.RawMessage(`"implementation"`)}}}
	contract, err := DescribeOperation(step)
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
	if want := map[string]string{"result_contract": "string", "task": "string", "repository": "string", "base_branch": "string", "working_branch": "string"}; !reflect.DeepEqual(want, required) {
		t.Fatalf("required fields: %v", required)
	}
	if want := map[string]string{"instructions": "string", "instruction_files": "instruction_files", "issue_url": "string", "candidate": "candidate", "feedback": "string"}; !reflect.DeepEqual(want, optional) {
		t.Fatalf("optional fields: %v", optional)
	}
	if want := map[string]string{"summary": "string", "commit_message": "string", "candidate": "candidate", "working_branch": "string"}; !reflect.DeepEqual(want, contract.Outputs) {
		t.Fatalf("outputs: %v", contract.Outputs)
	}
	if !reflect.DeepEqual([]string{"completed"}, contract.Outcomes) {
		t.Fatal(contract.Outcomes)
	}
}

func TestOperationContractDescriptionsAreIndependent(t *testing.T) {
	step := Step{Operation: "agent.run", With: map[string]Binding{"result_contract": {Value: json.RawMessage(`"review"`)}}}
	first, err := DescribeOperation(step)
	if err != nil {
		t.Fatal(err)
	}
	delete(first.Outputs, "candidate")
	second, err := DescribeOperation(step)
	if err != nil {
		t.Fatal(err)
	}
	if second.Outputs["candidate"] != "candidate" {
		t.Fatal("operation contract shares mutable exports")
	}
}
