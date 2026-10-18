// Package operations defines the small public activity vocabulary. It knows
// message types, not the implementations or Temporal SDK.
package operations

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// Field describes the JSON value kind and optionality of an operation input.
type Field struct {
	Kind     string
	Optional bool
}

// Contract is the fixed vocabulary shared by validation and dispatch. A workflow
// selects and connects these interfaces; it cannot invent new activity payloads.
type Contract struct {
	Activity string
	Inputs   map[string]Field
	Outputs  map[string]string
	Outcomes []string
}

// Describe maps a configured operation to its typed activity, fields, and outcomes.
// Legacy CI fields select the historical activity only for frozen executions;
// ValidateStep rejects them in newly loaded configuration.
func Describe(step contracts.Step) (Contract, error) {
	c := Contract{Outcomes: []string{"completed"}}
	switch step.Operation {
	case contracts.OperationCheckout:
		c.Activity = contracts.CheckoutActivity
		c.Inputs = fields(contracts.FieldRepository, contracts.InputTypeString, contracts.FieldBaseBranch, contracts.InputTypeString, "working_branch", contracts.InputTypeString)
		if _, ok := step.With["candidate"]; ok {
			c.Inputs = fields("candidate", "candidate")
		}
		c.Outputs = outputs("workspace", "workspace", "base_commit", contracts.InputTypeString)
	case contracts.OperationCommit:
		c.Activity = contracts.CommitWorkspaceActivity
		c.Inputs = fields("commit_message", contracts.InputTypeString)
		c.Outputs = outputs("candidate", "candidate")
	case contracts.OperationPush:
		c.Activity = contracts.PushCandidateActivity
		c.Inputs = fields("candidate", "candidate")
		c.Outputs = outputs(contracts.FieldRepository, contracts.InputTypeString, "working_branch", contracts.InputTypeString, "commit", contracts.InputTypeString)
	case contracts.OperationExportPatch:
		c.Activity = contracts.ExportPatchActivity
		c.Inputs = fields("candidate", "candidate")
		c.Outputs = outputs("patch", "artifact")
	case contracts.OperationCreatePR:
		c.Activity = contracts.CreateGitHubPRActivity
		c.Inputs = fields("candidate", "candidate", contracts.FieldBaseBranch, contracts.InputTypeString, "title", contracts.InputTypeString, "body", contracts.InputTypeString)
		c.Outputs = outputs("url", contracts.InputTypeString)
	case contracts.OperationInspectCI:
		c.Activity = contracts.InspectGitHubCommitCIActivity
		c.Inputs = fields("candidate", "candidate")
		// Frozen V1 definitions must retain their recorded scheduling decisions.
		// New catalogs reject these fields at ValidateStep below.
		if legacyCI(step) {
			c.Activity = contracts.InspectGitHubCIActivity
			c.Inputs = fields("candidate", "candidate", contracts.FieldWorkflow, contracts.InputTypeString, "event", contracts.InputTypeString, "required_jobs", "strings")
		}
		c.Outputs = outputs("checks", "checks", "feedback", contracts.InputTypeString)
		c.Outcomes = []string{"pending", "passed", "failed"}
	case contracts.OperationAgent:
		var kind string
		if err := json.Unmarshal(step.With["result_contract"].Value, &kind); err != nil {
			return c, fmt.Errorf("agent result_contract must be a literal")
		}
		c.Inputs = fields("result_contract", contracts.InputTypeString, contracts.FieldTask, contracts.InputTypeString)
		c.Inputs["instructions"] = Field{contracts.InputTypeString, true}
		c.Inputs["issue_url"] = Field{contracts.InputTypeString, true}
		c.Inputs["instruction_files"] = Field{"instruction_files", true}
		switch kind {
		case contracts.ResultImplementation:
			c.Inputs["checkout"] = Field{"workspace", false}
			c.Activity = contracts.ImplementActivity
			c.Inputs["feedback"] = Field{contracts.InputTypeString, true}
			c.Outputs = outputs("summary", contracts.InputTypeString, "commit_message", contracts.InputTypeString, "candidate", "candidate")
		case contracts.ResultReview:
			c.Inputs["checkout"] = Field{"workspace", false}
			c.Activity = contracts.AgentReviewActivity
			c.Inputs["candidate"] = Field{"candidate", false}
			c.Inputs["checks"] = Field{"checks", true}
			c.Outputs = outputs("summary", contracts.InputTypeString, "feedback", contracts.InputTypeString)
			c.Outcomes = []string{"approved", "changes_requested"}
		case contracts.ResultReport:
			c.Activity = contracts.ReportActivity
			c.Inputs["feedback"] = Field{contracts.InputTypeString, true}
			c.Outputs = outputs("summary", contracts.InputTypeString, contracts.ResultReport, "artifact")
		default:
			return c, fmt.Errorf("unknown agent result_contract %q", kind)
		}
	default:
		return c, fmt.Errorf("unknown operation %q", step.Operation)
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

// ValidateStep checks advertised capability, workspace ownership, input shapes, and
// complete outcome routing. Graph-wide reference availability is checked separately.
func ValidateStep(step contracts.Step, workers map[string]contracts.WorkerDescriptor) error {
	if step.Operation == contracts.OperationInspectCI {
		for _, key := range []string{contracts.FieldWorkflow, "event", "required_jobs"} {
			if _, ok := step.With[key]; ok {
				return fmt.Errorf("CI input %s is no longer supported; bind candidate only", key)
			}
		}
	}
	c, err := Describe(step)
	if err != nil {
		return err
	}
	w, ok := workers[step.Worker]
	if !ok || !slices.Contains(w.Operations, step.Operation) {
		return fmt.Errorf("worker %s cannot run %s", step.Worker, step.Operation)
	}
	if step.Operation == contracts.OperationAgent && !contracts.ValidJobID(w.WorkspaceOwner) {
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
				if err := ValidateValue(f.Kind, raw); err != nil {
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

// ValidateValue checks a contract field’s JSON shape and rejects unknown fields.
// Semantic checks such as remote candidate identity belong to the owning activity.
func ValidateValue(kind string, raw json.RawMessage) error {
	if string(raw) == "null" {
		return fmt.Errorf("null is not a %s", kind)
	}
	var out any
	switch kind {
	case contracts.InputTypeString:
		out = new(string)
	case "strings", "instruction_files":
		out = new([]string)
	case "artifact":
		out = new(contracts.ArtifactRef)
	case "candidate":
		out = new(contracts.CandidateRef)
	case "workspace":
		out = new(contracts.WorkspaceID)
	case "checks":
		out = new(contracts.CICheckReport)
	default:
		return fmt.Errorf("unknown field kind %s", kind)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("expected %s: %w", kind, err)
	}
	if kind == "instruction_files" {
		return contracts.ValidateInstructionFiles(*out.(*[]string))
	}
	return nil
}

func legacyCI(step contracts.Step) bool {
	for _, key := range []string{contracts.FieldWorkflow, "event", "required_jobs"} {
		if _, ok := step.With[key]; !ok {
			return false
		}
	}
	return true
}
