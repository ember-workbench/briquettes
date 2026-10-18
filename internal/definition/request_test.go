package definition

import (
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestInputBindingsAndFrozenSource(t *testing.T) {
	c := testCatalog(t)
	job := contracts.Job{ID: "job", Workflow: "software-change", Inputs: jobInputs()}
	job.Inputs["base_branch"] = "feature/base"
	source := contracts.WorkflowSource{Repository: job.Inputs["repository"], BaseBranch: "feature/base", Commit: "abc123", Path: ".midnight/workflows/software-change.yaml"}
	e, err := Resolve(job, c.workflows[job.Workflow], source, c.workers)
	require.NoError(t, err)
	for key, want := range job.Inputs {
		raw, ok, err := operations.ResolveBinding(contracts.Binding{From: "inputs." + key}, contracts.BindingState{Inputs: e.Inputs})
		require.NoError(t, err)
		require.True(t, ok)
		require.JSONEq(t, `"`+want+`"`, string(raw))
	}
	_, _, err = operations.ResolveBinding(contracts.Binding{From: "request.repository"}, contracts.BindingState{Request: e.Request})
	require.Error(t, err)
	source.Commit = "changed"
	require.Equal(t, "abc123", e.Source.Commit)
	e.Source.Commit = "different"
	frozen, err := Freeze(e)
	require.NoError(t, err)
	require.NotEqual(t, e.Digest, frozen.Digest)
}
func TestLocatorAndNameValidation(t *testing.T) {
	for _, job := range []contracts.Job{{}, {Workflow: "test", Inputs: map[string]string{"repository": "https://evil.example/a/b", "base_branch": "main"}}, {Workflow: "test", Inputs: map[string]string{"repository": "https://github.com/a/b.git", "base_branch": "--all"}}, {Workflow: "../escape", Inputs: jobInputs()}} {
		require.Error(t, ValidateLocator(job))
	}
}

func TestInputNamesAreWorkflowDefined(t *testing.T) {
	c := testCatalog(t)
	d := c.workflows["report-fixture"]
	d.Inputs = map[string]contracts.InputDeclaration{"request": {Type: "string", Required: true}}
	delete(d.Steps[0].With, "issue_url")
	d.Steps[0].With["task"] = contracts.Binding{From: "inputs.request"}
	job := contracts.Job{ID: "job", Workflow: d.Name, Inputs: map[string]string{"request": "investigate"}}
	e, err := Resolve(job, d, contracts.WorkflowSource{}, c.workers)
	require.NoError(t, err)
	_, input, err := operations.BuildInput(e.Definition.Steps[0], contracts.Invocation{}, contracts.BindingState{Inputs: e.Inputs, Workers: e.Workers})
	require.NoError(t, err)
	require.Equal(t, "investigate", input.(contracts.ReportInput).Task)
	job.Inputs = map[string]string{"task": "undeclared"}
	_, err = Resolve(job, d, contracts.WorkflowSource{}, c.workers)
	require.Error(t, err)
	d.Steps[0].With["task"] = contracts.Binding{From: "request.unknown"}
	job.Inputs = map[string]string{"request": "investigate"}
	_, err = Resolve(job, d, contracts.WorkflowSource{}, c.workers)
	require.Error(t, err)
}
