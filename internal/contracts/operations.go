package contracts

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// OperationField describes the JSON value kind and optionality of an operation input.
type OperationField struct {
	Kind     string
	Optional bool
}

// OperationContract is the fixed vocabulary shared by validation and dispatch. A workflow
// selects and connects these interfaces; it cannot invent new activity payloads.
type OperationContract struct {
	Activity string
	Inputs   map[string]OperationField
	Outputs  map[string]string
	Outcomes []string
}

// DescribeOperation maps a configured operation to its typed activity, fields, and outcomes.
// Legacy CI fields select the historical activity only for frozen executions;
// ValidateOperationStep rejects them in newly loaded configuration.
func DescribeOperation(step Step) (OperationContract, error) {
	c := OperationContract{Outcomes: []string{OutcomeCompleted}}
	switch step.Operation {
	case OperationCreatePR:
		c.Activity = CreateGitHubPRActivity
		c.Inputs = fields(FieldCandidate, ValueKindCandidate, FieldBaseBranch, ValueKindString, FieldTitle, ValueKindString, FieldBody, ValueKindString)
		c.Outputs = outputs(FieldURL, ValueKindString)
	case OperationInspectCI:
		c.Activity = InspectGitHubCommitCIActivity
		c.Inputs = fields(FieldCandidate, ValueKindCandidate)
		// Frozen V1 definitions must retain their recorded scheduling decisions.
		// New catalogs reject these fields at ValidateOperationStep below.
		if legacyCI(step) {
			c.Activity = InspectGitHubCIActivity
			c.Inputs = fields(FieldCandidate, ValueKindCandidate, FieldWorkflow, ValueKindString, FieldEvent, ValueKindString, FieldRequiredJobs, ValueKindStrings)
		}
		c.Outputs = outputs(FieldCandidate, ValueKindCandidate, FieldChecks, ValueKindChecks, FieldFeedback, ValueKindString)
		c.Outcomes = []string{CIOutcomePending, CIOutcomePassed, CIOutcomeFailed}
	case OperationAgent:
		var kind string
		if err := json.Unmarshal(step.With[FieldResultContract].Value, &kind); err != nil {
			return c, fmt.Errorf("agent result_contract must be a literal")
		}
		c.Inputs = fields(FieldResultContract, ValueKindString, FieldTask, ValueKindString)
		c.Inputs[FieldInstructions] = OperationField{ValueKindString, true}
		c.Inputs[FieldIssueURL] = OperationField{ValueKindString, true}
		c.Inputs[FieldInstructionFiles] = OperationField{ValueKindInstructionFiles, true}
		switch kind {
		case ResultImplementation:
			c.Inputs[FieldRepository] = OperationField{ValueKindString, false}
			c.Inputs[FieldBaseBranch] = OperationField{ValueKindString, false}
			c.Inputs[FieldWorkingBranch] = OperationField{ValueKindString, false}
			c.Inputs[FieldCandidate] = OperationField{ValueKindCandidate, true}
			c.Activity = ImplementActivity
			c.Inputs[FieldFeedback] = OperationField{ValueKindString, true}
			c.Outputs = outputs(FieldSummary, ValueKindString, FieldCommitMessage, ValueKindString, FieldCandidate, ValueKindCandidate, FieldWorkingBranch, ValueKindString)
		case ResultReview:
			c.Activity = AgentReviewActivity
			c.Inputs[FieldCandidate] = OperationField{ValueKindCandidate, false}
			c.Inputs[FieldChecks] = OperationField{ValueKindChecks, true}
			c.Outputs = outputs(FieldSummary, ValueKindString, FieldFeedback, ValueKindString, FieldCommitMessage, ValueKindString, FieldCandidate, ValueKindCandidate, FieldWorkingBranch, ValueKindString)
			c.Outcomes = []string{ReviewOutcomeApproved, ReviewOutcomeChangesRequested}
		case ResultReport:
			c.Activity = ReportActivity
			c.Inputs[FieldFeedback] = OperationField{ValueKindString, true}
			c.Outputs = outputs(FieldSummary, ValueKindString, FieldReport, ValueKindArtifact)
		default:
			return c, fmt.Errorf("unknown agent result_contract %q", kind)
		}
	default:
		return c, fmt.Errorf("unknown operation %q", step.Operation)
	}
	return c, nil
}

func fields(pairs ...string) map[string]OperationField {
	out := map[string]OperationField{}
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]] = OperationField{Kind: pairs[i+1]}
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

// ValidateOperationStep checks advertised capability, workspace ownership, input shapes, and
// complete outcome routing. Graph-wide reference availability is checked separately.
func ValidateOperationStep(step Step, workers map[string]WorkerDescriptor) error {
	if step.Operation == OperationInspectCI {
		for _, key := range []string{FieldWorkflow, FieldEvent, FieldRequiredJobs} {
			if _, ok := step.With[key]; ok {
				return fmt.Errorf("CI input %s is no longer supported; bind candidate only", key)
			}
		}
	}
	c, err := DescribeOperation(step)
	if err != nil {
		return err
	}
	w, ok := workers[step.Worker]
	if !ok || !slices.Contains(w.Operations, step.Operation) {
		return fmt.Errorf("worker %s cannot run %s", step.Worker, step.Operation)
	}
	if step.Operation == OperationAgent && !ValidJobID(w.WorkspaceOwner) {
		return fmt.Errorf("worker %s requires a workspace owner for agent.run", step.Worker)
	}

	for key, f := range c.Inputs {
		if _, ok := step.With[key]; !ok && !f.Optional {
			return fmt.Errorf("step %s: missing input %s", step.ID, key)
		}
	}
	for key, b := range step.With {
		f, ok := c.Inputs[key]
		if !ok {
			return fmt.Errorf("step %s: unknown input %s", step.ID, key)
		}
		if (b.From != "") == (len(b.Value) > 0) {
			return fmt.Errorf("step %s: binding %s needs exactly one of from/value", step.ID, key)
		}
		if b.From == "" && len(b.Default) > 0 {
			return fmt.Errorf("literal cannot declare fallback")
		}
		for _, raw := range []json.RawMessage{b.Value, b.Default} {
			if len(raw) > 0 {
				if err := ValidateOperationValue(f.Kind, raw); err != nil {
					return fmt.Errorf("step %s input %s: %w", step.ID, key, err)
				}
			}
		}
	}
	for _, o := range c.Outcomes {
		_, routed := step.Routes[o]
		poll := step.Poll != nil && step.Poll.Outcome == o
		if !routed && !poll {
			return fmt.Errorf("step %s: missing route for %s", step.ID, o)
		}
	}
	for outcome := range step.Routes {
		if !slices.Contains(c.Outcomes, outcome) {
			return fmt.Errorf("step %s: unknown outcome %s", step.ID, outcome)
		}
	}
	if step.Poll != nil && !slices.Contains(c.Outcomes, step.Poll.Outcome) {
		return fmt.Errorf("step %s: operation cannot poll", step.ID)
	}
	return nil
}

// ValidateOperationValue checks a contract field’s JSON shape and rejects unknown fields.
// Semantic checks such as remote candidate identity belong to the owning activity.
func ValidateOperationValue(kind string, raw json.RawMessage) error {
	if string(raw) == "null" {
		return fmt.Errorf("null is not a %s", kind)
	}
	var out any
	switch kind {
	case ValueKindString:
		out = new(string)
	case ValueKindStrings, ValueKindInstructionFiles:
		out = new([]string)
	case ValueKindArtifact:
		out = new(ArtifactRef)
	case ValueKindCandidate:
		out = new(CandidateRef)
	case ValueKindChecks:
		out = new(CICheckReport)
	default:
		return fmt.Errorf("unknown field kind %s", kind)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("expected %s: %w", kind, err)
	}
	if kind == ValueKindInstructionFiles {
		return ValidateInstructionFiles(*out.(*[]string))
	}
	return nil
}

func legacyCI(step Step) bool {
	for _, key := range []string{FieldWorkflow, FieldEvent, FieldRequiredJobs} {
		if _, ok := step.With[key]; !ok {
			return false
		}
	}
	return true
}
