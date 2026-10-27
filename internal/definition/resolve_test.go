package definition

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/operations"
)

type fixtureCatalog struct {
	workflows map[string]Definition
	workers   map[string]WorkerDescriptor
}

func testCatalog(t *testing.T) *fixtureCatalog {
	t.Helper()
	workers, err := LoadFactoryWorkers("../../config/factory.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c := &fixtureCatalog{workers: workers, workflows: map[string]Definition{}}
	for _, name := range []string{"software-change", "report-fixture"} {
		path := "../../tests/fixtures/slug-project/.midnight/workflows/" + name + "/workflow.yaml"
		if name == "report-fixture" {
			path = "../../tests/fixtures/workflows/report-fixture/workflow.yaml"
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		c.workflows[name] = d
	}
	return c
}
func (c *fixtureCatalog) Resolve(id, name string, inputs map[string]string) (Execution, error) {
	if name == "report-fixture" {
		clean := map[string]string{}
		for key, value := range inputs {
			if _, ok := c.workflows[name].Inputs[key]; ok {
				clean[key] = value
			}
		}
		inputs = clean
	}
	return Resolve(id, name, inputs, c.workflows[name], WorkflowSource{}, c.workers)
}

func jobInputs() map[string]string {
	return map[string]string{"task_title": "fix", "repository": "https://github.com/example/project.git", "base_branch": "main", "working_branch": "feature/task"}
}

func TestResolveExplicitBranch(t *testing.T) {
	c := testCatalog(t)
	e, err := c.Resolve("fix-slugify", "software-change", jobInputs())
	if err != nil {
		t.Fatal(err)
	}
	if e.Inputs["working_branch"] != "feature/task" {
		t.Fatal(e.Inputs)
	}
	oldDigest := e.Digest
	d := c.workflows["software-change"]
	d.Steps[0].With["task_title"] = operations.Binding{Value: json.RawMessage(`"changed"`)}
	c.workflows[d.Name] = d
	if string(e.Definition.Steps[0].With["task_title"].Value) != "" || e.Digest != oldDigest {
		t.Fatal("snapshot mutated")
	}
}

func TestIncomingFeedback(t *testing.T) {
	c := testCatalog(t)
	e, err := c.Resolve("job", "software-change", jobInputs())
	if err != nil {
		t.Fatal(err)
	}
	state := operations.BindingState{Workflow: e.Request.Workflow, Inputs: e.Inputs, Outputs: map[string]execution.StepResult{"checkout-coder": {Exports: map[string]json.RawMessage{"workspace": json.RawMessage(`{"run_id":"job","owner_id":"coder"}`)}}}}
	_, input, err := operations.BuildInput(e.Definition.Steps[0].Operation, e.Definition.Steps[0].With, execution.Invocation{RunID: "job"}, state)
	if err != nil {
		t.Fatal(err)
	}
	first := input.(agent.ImplementationInput)
	if first.Feedback != "" || first.IssueURL != "" {
		t.Fatal(first)
	}
	state.Incoming = execution.StepResult{Outcome: "failed", Exports: map[string]json.RawMessage{"feedback": json.RawMessage(`"test failed: see CI run"`)}}
	_, input, err = operations.BuildInput(e.Definition.Steps[0].Operation, e.Definition.Steps[0].With, execution.Invocation{RunID: "job"}, state)
	if err != nil {
		t.Fatal(err)
	}
	if input.(agent.ImplementationInput).Feedback != "test failed: see CI run" {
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
				delete(in, "task_title")
			case "capability":
				delete(c.workers, "github")
			case "binding":
				d.Steps[0].With["task_title"] = operations.Binding{From: "steps.review.feedback"}
			case "route":
				for n := range d.Steps {
					if d.Steps[n].ID == "checks" {
						delete(d.Steps[n].Routes, "passed")
					}
				}
			case "bounds":
				d.Steps[0].MaxVisits = 101
			case "message_type":
				d.Steps[2].With["candidate"] = operations.Binding{Value: json.RawMessage(`42`)}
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
	in["task_title"] = strings.Repeat("x", 16*1024+1)
	if _, err := testCatalog(t).Resolve("job", "software-change", in); err == nil {
		t.Fatal("accepted oversized input")
	}
}

func TestWorkflowOwnsBranchRequirements(t *testing.T) {
	c := testCatalog(t)
	for _, key := range []string{"repository", "base_branch", "working_branch"} {
		in := jobInputs()
		delete(in, key)
		if _, err := c.Resolve("job", "software-change", in); err == nil {
			t.Fatal("missing input accepted", key)
		}
	}
	_, err := c.Resolve("job", "report-fixture", map[string]string{"task_title": "investigate"})
	if err != nil {
		t.Fatal(err)
	}
}
