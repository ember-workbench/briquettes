package catalog

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/implement"
)

type fixtureCatalog struct {
	registry  *stepcontract.Registry
	workflows map[string]definition.Definition
	workers   map[string]definition.WorkerDescriptor
}

func testCatalog(t *testing.T) *fixtureCatalog {
	t.Helper()
	workers, err := LoadFactoryWorkers("../../../config/factory.yaml", testRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	c := &fixtureCatalog{registry: testRegistry(t), workers: workers, workflows: map[string]definition.Definition{}}
	for _, name := range []string{"software-change", "report-fixture"} {
		path := "../../../tests/fixtures/workflows/" + name + "/workflow.yaml"
		if name == "report-fixture" {
			path = "../../../tests/fixtures/workflows/report-fixture/workflow.yaml"
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		d, err := definition.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		c.workflows[name] = d
	}
	return c
}
func (c *fixtureCatalog) Resolve(id, name string, inputs map[string]string) (executionmodel.Snapshot, error) {
	if name == "report-fixture" {
		clean := map[string]string{}
		for key, value := range inputs {
			if _, ok := c.workflows[name].Inputs[key]; ok {
				clean[key] = value
			}
		}
		inputs = clean
	}
	return Resolve(id, name, inputs, c.workflows[name], executionmodel.WorkflowSource{}, c.workers, c.registry)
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
	d.Steps[0].With["task_title"] = stepcontract.Binding{Value: json.RawMessage(`"changed"`)}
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
	state := stepcontract.BindingState{Workflow: e.Request.Workflow, Inputs: e.Inputs, Outputs: map[string]stepcontract.Result{"checkout-coder": {Exports: map[string]json.RawMessage{"workspace": json.RawMessage(`{"execution_id":"job","owner_id":"coder"}`)}}}}
	_, input, err := definition.BuildInput(e.Definition.Steps[0].Operation, e.Definition.Steps[0].With, stepcontract.Invocation{ExecutionID: "job"}, state, testRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	first := input.(implement.Input)
	if first.Feedback != "" || first.IssueURL != "" {
		t.Fatal(first)
	}
	state.Incoming = stepcontract.Result{Outcome: "failed", Exports: map[string]json.RawMessage{"feedback": json.RawMessage(`"test failed: see CI run"`)}}
	_, input, err = definition.BuildInput(e.Definition.Steps[0].Operation, e.Definition.Steps[0].With, stepcontract.Invocation{ExecutionID: "job"}, state, testRegistry(t))
	if err != nil {
		t.Fatal(err)
	}
	if input.(implement.Input).Feedback != "test failed: see CI run" {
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
				d.Steps[0].With["task_title"] = stepcontract.Binding{From: "steps.review.feedback"}
			case "route":
				for n := range d.Steps {
					if d.Steps[n].ID == "checks" {
						delete(d.Steps[n].Routes, "passed")
					}
				}
			case "bounds":
				d.Steps[0].MaxVisits = 101
			case "message_type":
				d.Steps[2].With["candidate"] = stepcontract.Binding{Value: json.RawMessage(`42`)}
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
