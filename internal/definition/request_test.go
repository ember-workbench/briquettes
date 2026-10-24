package definition

import (
	"testing"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/stretchr/testify/require"
)

func TestInputBindingsAndFrozenSource(t *testing.T) {
	c := testCatalog(t)
	id, workflow, inputs := "job", "software-change", jobInputs()
	inputs["base_branch"] = "feature/base"
	source := WorkflowSource{Repository: inputs["repository"], BaseBranch: "feature/base", Commit: "abc123", Path: ".midnight/workflows/software-change/workflow.yaml"}
	e, err := Resolve(id, workflow, inputs, c.workflows[workflow], source, c.workers)
	require.NoError(t, err)
	for key, want := range inputs {
		raw, ok, err := operations.ResolveBinding(operations.Binding{From: "inputs." + key}, operations.BindingState{Inputs: e.Inputs})
		require.NoError(t, err)
		require.True(t, ok)
		require.JSONEq(t, `"`+want+`"`, string(raw))
	}
	_, _, err = operations.ResolveBinding(operations.Binding{From: "request.repository"}, operations.BindingState{Workflow: e.Request.Workflow})
	require.Error(t, err)
	source.Commit = "changed"
	require.Equal(t, "abc123", e.Source.Commit)
	e.Source.Commit = "different"
	frozen, err := Freeze(e)
	require.NoError(t, err)
	require.NotEqual(t, e.Digest, frozen.Digest)
}
func TestLocatorAndNameValidation(t *testing.T) {
	for _, values := range [][3]string{{}, {"test", "https://evil.example/a/b", "main"}, {"test", "https://github.com/a/b.git", "--all"}, {"../escape", "https://github.com/a/b.git", "main"}} {
		require.Error(t, ValidateLocator(values[0], values[1], values[2]))
	}
}

func TestInputNamesAreWorkflowDefined(t *testing.T) {
	c := testCatalog(t)
	d := c.workflows["report-fixture"]
	d.Inputs = map[string]InputDeclaration{"request": {Type: "string", Required: true}}
	delete(d.Steps[0].With, "issue_url")
	d.Steps[0].With["task_title"] = operations.Binding{From: "inputs.request"}
	id, workflow, inputs := "job", d.Name, map[string]string{"request": "investigate"}
	e, err := Resolve(id, workflow, inputs, d, WorkflowSource{}, c.workers)
	require.NoError(t, err)
	_, input, err := operations.BuildInput(e.Definition.Steps[0].Operation, e.Definition.Steps[0].With, execution.Invocation{}, operations.BindingState{Inputs: e.Inputs})
	require.NoError(t, err)
	require.Equal(t, "investigate", input.(agent.ReportInput).TaskTitle)
	inputs = map[string]string{"task_title": "undeclared"}
	_, err = Resolve(id, workflow, inputs, d, WorkflowSource{}, c.workers)
	require.Error(t, err)
	d.Steps[0].With["task_title"] = operations.Binding{From: "request.unknown"}
	inputs = map[string]string{"request": "investigate"}
	_, err = Resolve(id, workflow, inputs, d, WorkflowSource{}, c.workers)
	require.Error(t, err)
}
