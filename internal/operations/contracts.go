// Package operations owns supported operation declarations and binding/result interfaces.
package operations

import (
	"encoding/json"
	"fmt"
	"maps"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/harness"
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
func Describe(operation string, bindings map[string]Binding) (Contract, error) {
	c := Contract{}
	switch operation {
	case githubpr.Operation:
		c.Outcomes = []string{githubpr.OutcomeCompleted}
		c.Activity = githubpr.ActivityName
		c.Inputs = fields(FieldCandidate, ValueKindCandidate, FieldBaseBranch, ValueKindString, FieldTitle, ValueKindString, FieldBody, ValueKindString)
		c.Outputs = outputs(FieldURL, ValueKindString)
	case githubci.Operation:
		c.Activity = githubci.ActivityName
		c.Inputs = fields(FieldCandidate, ValueKindCandidate)
		c.Outputs = outputs(FieldCandidate, ValueKindCandidate, FieldChecks, ValueKindChecks, FieldFeedback, ValueKindString)
		c.Outcomes = []string{githubci.OutcomePending, githubci.OutcomePassed, githubci.OutcomeFailed}
	case agent.Operation:
		c.Outcomes = []string{agent.OutcomeCompleted}
		var kind string
		if err := json.Unmarshal(bindings[FieldResultContract].Value, &kind); err != nil {
			return c, fmt.Errorf("agent result_contract must be a literal")
		}
		c.Inputs = fields(FieldResultContract, ValueKindString, FieldTaskTitle, ValueKindString)
		c.Inputs[FieldTaskDescription] = Field{ValueKindString, true}
		c.Inputs[FieldInstructions] = Field{ValueKindString, true}
		c.Inputs[FieldIssueURL] = Field{ValueKindString, true}
		c.Inputs[FieldInstructionFiles] = Field{ValueKindInstructionFiles, true}
		switch kind {
		case harness.ResultImplementation:
			c.Inputs[FieldRepository] = Field{ValueKindString, false}
			c.Inputs[FieldBaseBranch] = Field{ValueKindString, false}
			c.Inputs[FieldWorkingBranch] = Field{ValueKindString, false}
			c.Inputs[FieldCandidate] = Field{ValueKindCandidate, true}
			c.Execution = ExecutionCodeVisit
			c.Activity = agent.ImplementActivity
			c.Inputs[FieldFeedback] = Field{ValueKindString, true}
			c.ActivityOutputs = outputs(FieldSummary, ValueKindString, FieldCommitTitle, ValueKindString)
			c.Outputs = publishedOutputs(c.ActivityOutputs)
		case harness.ResultReview:
			c.Execution = ExecutionCodeVisit
			c.Activity = agent.AgentReviewActivity
			c.Inputs[FieldCandidate] = Field{ValueKindCandidate, false}
			c.Inputs[FieldChecks] = Field{ValueKindChecks, true}
			c.ActivityOutputs = outputs(FieldSummary, ValueKindString, FieldFeedback, ValueKindString, FieldCommitTitle, ValueKindString)
			c.Outputs = publishedOutputs(c.ActivityOutputs)
			c.Outcomes = []string{agent.OutcomeApproved, agent.OutcomeChangesRequested}
		case harness.ResultReport:
			c.Activity = agent.ReportActivity
			c.Inputs[FieldFeedback] = Field{ValueKindString, true}
			c.Outputs = outputs(FieldSummary, ValueKindString, FieldReport, ValueKindArtifact)
		default:
			return c, fmt.Errorf("unknown agent result_contract %q", kind)
		}
	default:
		return c, fmt.Errorf("unknown operation %q", operation)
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
	out[FieldCandidate] = ValueKindCandidate
	out[FieldWorkingBranch] = ValueKindString
	return out
}
