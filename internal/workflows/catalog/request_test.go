package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
)

func TestInputBindingsAndFrozenSource(t *testing.T) {
	c := testCatalog(t)
	id, workflow, inputs := "job", "software-change", jobInputs()
	inputs["base_branch"] = "feature/base"
	source := executionmodel.WorkflowSource{Kind: "configuration", ConfigDigest: "original-config", Path: "software-change.yaml"}
	e, err := Resolve(id, workflow, inputs, c.workflows[workflow], source, c.workers, testRegistry(t))
	require.NoError(t, err)
	for key, want := range inputs {
		raw, ok, err := definition.ResolveBinding(stepcontract.Binding{From: "inputs." + key}, stepcontract.BindingState{Inputs: e.Inputs})
		require.NoError(t, err)
		require.True(t, ok)
		require.JSONEq(t, `"`+want+`"`, string(raw))
	}
	_, _, err = definition.ResolveBinding(stepcontract.Binding{From: "request.repository"}, stepcontract.BindingState{Workflow: e.Request.Workflow})
	require.Error(t, err)
	source.ConfigDigest = "changed"
	require.Equal(t, "original-config", e.Source.ConfigDigest)
	e.Source.ConfigDigest = "different"
	frozen, err := executionmodel.Freeze(e)
	require.NoError(t, err)
	require.NotEqual(t, e.Digest, frozen.Digest)
}
func TestLocatorAndNameValidation(t *testing.T) {
	for _, values := range [][3]string{{}, {"test", "https://evil.example/a/b", "main"}, {"test", "https://github.com/a/b.git", "--all"}, {"../escape", "https://github.com/a/b.git", "main"}} {
		require.Error(t, definition.ValidateLocator(values[0], values[1], values[2]))
	}
}

func TestInputNamesAreWorkflowDefined(t *testing.T) {
	c := testCatalog(t)
	d := c.workflows["report-fixture"]
	d.Inputs = map[string]definition.InputDeclaration{"request": {Type: "string", Required: true}}
	delete(d.Steps[0].With, "issue_url")
	d.Steps[0].With["task_title"] = stepcontract.Binding{From: "inputs.request"}
	id, workflow, inputs := "job", d.Name, map[string]string{"request": "investigate"}
	e, err := Resolve(id, workflow, inputs, d, executionmodel.WorkflowSource{}, c.workers, testRegistry(t))
	require.NoError(t, err)
	_, input, err := definition.BuildInput(e.Definition.Steps[0].Type, e.Definition.Steps[0].With, stepcontract.Invocation{}, stepcontract.BindingState{Inputs: e.Inputs}, testRegistry(t))
	require.NoError(t, err)
	require.Equal(t, "investigate", input.(report.Input).TaskTitle)
	inputs = map[string]string{"task_title": "undeclared"}
	_, err = Resolve(id, workflow, inputs, d, executionmodel.WorkflowSource{}, c.workers, testRegistry(t))
	require.Error(t, err)
	d.Steps[0].With["task_title"] = stepcontract.Binding{From: "request.unknown"}
	inputs = map[string]string{"request": "investigate"}
	_, err = Resolve(id, workflow, inputs, d, executionmodel.WorkflowSource{}, c.workers, testRegistry(t))
	require.Error(t, err)
}
