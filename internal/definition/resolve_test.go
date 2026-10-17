package definition

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/operations"
)

func testCatalog(t *testing.T) *Catalog {
	t.Helper()
	data, err := os.ReadFile("../../config/workflows/software-change.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return &Catalog{workflows: map[string]contracts.Definition{d.Name: d}, workers: map[string]contracts.WorkerDescriptor{
		"coder":    {ID: "coder", Queue: "coder", Revision: "1", WorkspaceOwner: "coder", Personas: []string{"coder"}, Operations: []string{"workspace.prepare", "agent.run", "git.commit", "git.push"}},
		"reviewer": {ID: "reviewer", Queue: "reviewer", Revision: "1", WorkspaceOwner: "reviewer", Personas: []string{"reviewer"}, Operations: []string{"agent.run"}},
		"github":   {ID: "github", Queue: "github", Revision: "1", Operations: []string{"github.ci.inspect", "github.pr.create"}},
	}, personas: map[string]contracts.PersonaDescriptor{
		"coder":    {ID: "coder", Revision: "1", Instructions: "Implement", ResultContracts: []string{"implementation", "report"}},
		"reviewer": {ID: "reviewer", Revision: "1", Instructions: "Review", ResultContracts: []string{"review"}},
	}}
}

func jobInputs() map[string]string {
	return map[string]string{"task": "fix", "repository": "https://github.com/example/project.git", "base_branch": "main"}
}

func TestResolveJobDefaults(t *testing.T) {
	c := testCatalog(t)
	e, err := c.Resolve("fix-slugify", "software-change", jobInputs())
	if err != nil {
		t.Fatal(err)
	}
	if e.Inputs["working_branch"] != "factory/fix-slugify" {
		t.Fatal(e.Inputs)
	}
	oldDigest := e.Digest
	d := c.workflows["software-change"]
	d.Steps[1].With["task"] = contracts.Binding{Value: json.RawMessage(`"changed"`)}
	c.workflows[d.Name] = d
	if string(e.Definition.Steps[1].With["task"].Value) != "" || e.Digest != oldDigest {
		t.Fatal("snapshot mutated")
	}
}

func TestIncomingFeedback(t *testing.T) {
	c := testCatalog(t)
	e, err := c.Resolve("job", "software-change", jobInputs())
	if err != nil {
		t.Fatal(err)
	}
	state := contracts.BindingState{Inputs: e.Inputs, Workers: e.Workers, Personas: e.Personas}
	_, input, err := operations.BuildInput(e.Definition.Steps[1], contracts.Invocation{JobID: "job"}, state)
	if err != nil {
		t.Fatal(err)
	}
	first := input.(contracts.ImplementationInput)
	if first.Feedback != "" || first.IssueURL != "" {
		t.Fatal(first)
	}
	state.Incoming = contracts.StepResult{Outcome: "failed", Exports: map[string]json.RawMessage{"feedback": json.RawMessage(`"test failed: see CI run"`)}}
	_, input, err = operations.BuildInput(e.Definition.Steps[1], contracts.Invocation{JobID: "job"}, state)
	if err != nil {
		t.Fatal(err)
	}
	if input.(contracts.ImplementationInput).Feedback != "test failed: see CI run" {
		t.Fatal(input)
	}
}

func TestResolveRejectsInvalidContract(t *testing.T) {
	for _, name := range []string{"url", "branch", "unknown", "missing", "capability", "binding", "route", "bounds", "message_type"} {
		t.Run(name, func(t *testing.T) {
			c := testCatalog(t)
			in := jobInputs()
			d := c.workflows["software-change"]
			switch name {
			case "url":
				in["issue_url"] = "not-a-url"
			case "branch":
				in["working_branch"] = "--all"
			case "unknown":
				in["typo"] = "value"
			case "missing":
				delete(in, "repository")
			case "capability":
				delete(c.workers, "github")
			case "binding":
				d.Steps[1].With["task"] = contracts.Binding{From: "steps.review.feedback"}
			case "route":
				for n := range d.Steps {
					if d.Steps[n].ID == "checks" {
						delete(d.Steps[n].Routes, "passed")
					}
				}
			case "bounds":
				d.Steps[1].MaxVisits = 101
			case "message_type":
				d.Steps[2].With["candidate"] = contracts.Binding{Value: json.RawMessage(`42`)}
			}
			c.workflows[d.Name] = d
			if _, err := c.Resolve("job", d.Name, in); err == nil {
				t.Fatal("accepted invalid contract")
			}
		})
	}
}

func TestResolveRejectsOversizeInput(t *testing.T) {
	in := jobInputs()
	in["task"] = strings.Repeat("x", 16*1024+1)
	if _, err := testCatalog(t).Resolve("job", "software-change", in); err == nil {
		t.Fatal("accepted oversized input")
	}
}
