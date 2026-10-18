// Package operations owns supported operation declarations and binding/result interfaces.
package operations

import (
	"encoding/json"
	"fmt"
	"maps"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// ExecutionKind describes how one configured operation completes.
type ExecutionKind uint8

const (
	ExecutionActivity ExecutionKind = iota
	ExecutionCodeVisit
)

// Field describes the JSON value kind and optionality of an operation input.
type Field struct {
	Kind     string
	Optional bool
}

// Contract is the fixed vocabulary shared by validation and dispatch. A workflow
// selects and connects these interfaces; it cannot invent new activity payloads.
type Contract struct {
	Activity        string
	Execution       ExecutionKind
	ActivityOutputs map[string]string
	Inputs          map[string]Field
	Outputs         map[string]string
	Outcomes        []string
}

// Describe maps a configured operation to its typed activity, fields, and outcomes.
func Describe(step contracts.Step) (Contract, error) {
	c := Contract{Outcomes: []string{contracts.OutcomeCompleted}}
	switch step.Operation {
	case contracts.OperationCreatePR:
		c.Activity = contracts.CreateGitHubPRActivity
		c.Inputs = fields(contracts.FieldCandidate, contracts.ValueKindCandidate, contracts.FieldBaseBranch, contracts.ValueKindString, contracts.FieldTitle, contracts.ValueKindString, contracts.FieldBody, contracts.ValueKindString)
		c.Outputs = outputs(contracts.FieldURL, contracts.ValueKindString)
	case contracts.OperationInspectCI:
		c.Activity = contracts.InspectGitHubCIActivity
		c.Inputs = fields(contracts.FieldCandidate, contracts.ValueKindCandidate)
		c.Outputs = outputs(contracts.FieldCandidate, contracts.ValueKindCandidate, contracts.FieldChecks, contracts.ValueKindChecks, contracts.FieldFeedback, contracts.ValueKindString)
		c.Outcomes = []string{contracts.CIOutcomePending, contracts.CIOutcomePassed, contracts.CIOutcomeFailed}
	case contracts.OperationAgent:
		var kind string
		if err := json.Unmarshal(step.With[contracts.FieldResultContract].Value, &kind); err != nil {
			return c, fmt.Errorf("agent result_contract must be a literal")
		}
		c.Inputs = fields(contracts.FieldResultContract, contracts.ValueKindString, contracts.FieldTask, contracts.ValueKindString)
		c.Inputs[contracts.FieldInstructions] = Field{contracts.ValueKindString, true}
		c.Inputs[contracts.FieldIssueURL] = Field{contracts.ValueKindString, true}
		c.Inputs[contracts.FieldInstructionFiles] = Field{contracts.ValueKindInstructionFiles, true}
		switch kind {
		case contracts.ResultImplementation:
			c.Inputs[contracts.FieldRepository] = Field{contracts.ValueKindString, false}
			c.Inputs[contracts.FieldBaseBranch] = Field{contracts.ValueKindString, false}
			c.Inputs[contracts.FieldWorkingBranch] = Field{contracts.ValueKindString, false}
			c.Inputs[contracts.FieldCandidate] = Field{contracts.ValueKindCandidate, true}
			c.Execution = ExecutionCodeVisit
			c.Activity = contracts.ImplementActivity
			c.Inputs[contracts.FieldFeedback] = Field{contracts.ValueKindString, true}
			c.ActivityOutputs = outputs(contracts.FieldSummary, contracts.ValueKindString, contracts.FieldCommitMessage, contracts.ValueKindString)
			c.Outputs = publishedOutputs(c.ActivityOutputs)
		case contracts.ResultReview:
			c.Execution = ExecutionCodeVisit
			c.Activity = contracts.AgentReviewActivity
			c.Inputs[contracts.FieldCandidate] = Field{contracts.ValueKindCandidate, false}
			c.Inputs[contracts.FieldChecks] = Field{contracts.ValueKindChecks, true}
			c.ActivityOutputs = outputs(contracts.FieldSummary, contracts.ValueKindString, contracts.FieldFeedback, contracts.ValueKindString, contracts.FieldCommitMessage, contracts.ValueKindString)
			c.Outputs = publishedOutputs(c.ActivityOutputs)
			c.Outcomes = []string{contracts.ReviewOutcomeApproved, contracts.ReviewOutcomeChangesRequested}
		case contracts.ResultReport:
			c.Activity = contracts.ReportActivity
			c.Inputs[contracts.FieldFeedback] = Field{contracts.ValueKindString, true}
			c.Outputs = outputs(contracts.FieldSummary, contracts.ValueKindString, contracts.FieldReport, contracts.ValueKindArtifact)
		default:
			return c, fmt.Errorf("unknown agent result_contract %q", kind)
		}
	default:
		return c, fmt.Errorf("unknown operation %q", step.Operation)
	}
	if c.ActivityOutputs == nil {
		c.ActivityOutputs = maps.Clone(c.Outputs)
	}
	return c, nil
}

func fields(pairs ...string) map[string]Field {
	out := map[string]Field{}
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]] = Field{Kind: pairs[i+1]}
	}
	return out
}
func outputs(pairs ...string) map[string]string {
	out := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]] = pairs[i+1]
	}
	return out
}

func publishedOutputs(answer map[string]string) map[string]string {
	out := maps.Clone(answer)
	out[contracts.FieldCandidate] = contracts.ValueKindCandidate
	out[contracts.FieldWorkingBranch] = contracts.ValueKindString
	return out
}
