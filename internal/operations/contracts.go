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
	case "git.checkout":
		c.Activity = contracts.CheckoutActivity
		c.Inputs = fields("repository", "string", "base_branch", "string", "working_branch", "string")
		if _, ok := step.With["candidate"]; ok {
			c.Inputs = fields("candidate", "candidate")
		}
		c.Outputs = outputs("workspace", "workspace", "base_commit", "string")
	case "git.commit":
		c.Activity = contracts.CommitWorkspaceActivity
		c.Inputs = fields("commit_message", "string")
		c.Outputs = outputs("candidate", "candidate")
	case "git.push":
		c.Activity = contracts.PushCandidateActivity
		c.Inputs = fields("candidate", "candidate")
		c.Outputs = outputs("repository", "string", "working_branch", "string", "commit", "string")
	case "patch.export":
		c.Activity = contracts.ExportPatchActivity
		c.Inputs = fields("candidate", "candidate")
		c.Outputs = outputs("patch", "artifact")
	case "github.pr.create":
		c.Activity = contracts.CreateGitHubPRActivity
		c.Inputs = fields("candidate", "candidate", "base_branch", "string", "title", "string", "body", "string")
		c.Outputs = outputs("url", "string")
	case "github.ci.inspect":
		c.Activity = contracts.InspectGitHubCommitCIActivity
		c.Inputs = fields("candidate", "candidate")
		// Frozen V1 definitions must retain their recorded scheduling decisions.
		// New catalogs reject these fields at ValidateStep below.
		if legacyCI(step) {
			c.Activity = contracts.InspectGitHubCIActivity
			c.Inputs = fields("candidate", "candidate", "workflow", "string", "event", "string", "required_jobs", "strings")
		}
		c.Outputs = outputs("checks", "checks", "feedback", "string")
		c.Outcomes = []string{"pending", "passed", "failed"}
	case "agent.run":
		var kind string
		if err := json.Unmarshal(step.With["result_contract"].Value, &kind); err != nil {
			return c, fmt.Errorf("agent result_contract must be a literal")
		}
		c.Inputs = fields("result_contract", "string", "task", "string")
		c.Inputs["instructions"] = Field{"string", true}
		c.Inputs["issue_url"] = Field{"string", true}
		c.Inputs["instruction_files"] = Field{"instruction_files", true}
		switch kind {
		case "implementation":
			c.Inputs["checkout"] = Field{"workspace", false}
			c.Activity = contracts.ImplementActivity
			c.Inputs["feedback"] = Field{"string", true}
			c.Outputs = outputs("summary", "string", "commit_message", "string", "candidate", "candidate")
		case "review":
			c.Inputs["checkout"] = Field{"workspace", false}
			c.Activity = contracts.AgentReviewActivity
			c.Inputs["candidate"] = Field{"candidate", false}
			c.Inputs["checks"] = Field{"checks", true}
			c.Outputs = outputs("summary", "string", "feedback", "string")
			c.Outcomes = []string{"approved", "changes_requested"}
		case "report":
			c.Activity = contracts.ReportActivity
			c.Inputs["feedback"] = Field{"string", true}
			c.Outputs = outputs("summary", "string", "report", "artifact")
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

// ValidateStep checks advertised capability, persona ownership, input shapes, and
// complete outcome routing. Graph-wide reference availability is checked separately.
func ValidateStep(step contracts.Step, workers map[string]contracts.WorkerDescriptor, personas map[string]contracts.PersonaDescriptor) error {
	if step.Operation == "github.ci.inspect" {
		for _, key := range []string{"workflow", "event", "required_jobs"} {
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
	if step.Persona != "" {
		p, ok := personas[step.Persona]
		var kind string
		_ = json.Unmarshal(step.With["result_contract"].Value, &kind)
		if !ok || !slices.Contains(w.Personas, step.Persona) || w.WorkspaceOwner != step.Persona || !slices.Contains(p.ResultContracts, kind) {
			return fmt.Errorf("worker/persona/result contract mismatch at %s", step.ID)
		}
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
	case "string":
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
	for _, key := range []string{"workflow", "event", "required_jobs"} {
		if _, ok := step.With[key]; !ok {
			return false
		}
	}
	return true
}
