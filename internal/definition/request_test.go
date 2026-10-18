package definition

import (
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestRequestBindingsAndFrozenSource(t *testing.T) {
	c := testCatalog(t)
	job := contracts.Job{ID: "job", Repository: "https://github.com/example/project.git", BaseBranch: "feature/base", Workflow: "software-change", Inputs: jobInputs()}
	source := contracts.WorkflowSource{Repository: job.Repository, BaseBranch: job.BaseBranch, Commit: "abc123", Path: ".midnight/workflows/software-change.yaml"}
	e, err := Resolve(job, c.workflows[job.Workflow], source, c.workers)
	require.NoError(t, err)
	require.NotContains(t, e.Inputs, "repository")
	require.Equal(t, "abc123", e.Source.Commit)
	for key, want := range map[string]string{"repository": job.Repository, "base_branch": "feature/base", "workflow": "software-change"} {
		raw, ok, err := operations.ResolveBinding(contracts.Binding{From: "request." + key}, contracts.BindingState{Request: e.Request})
		require.NoError(t, err)
		require.True(t, ok)
		require.JSONEq(t, `"`+want+`"`, string(raw))
	}
	_, _, err = operations.ResolveBinding(contracts.Binding{From: "request.typo"}, contracts.BindingState{Request: e.Request})
	require.Error(t, err)
	source.Commit = "changed"
	require.Equal(t, "abc123", e.Source.Commit)
	e.Source.Commit = "different"
	frozen, err := Freeze(e)
	require.NoError(t, err)
	require.NotEqual(t, e.Digest, frozen.Digest)
}

func TestLocatorAndNameValidation(t *testing.T) {
	for _, job := range []contracts.Job{{}, {Repository: "https://github.com/a/b.git", BaseBranch: "main"}, {Repository: "https://evil.example/a/b", BaseBranch: "main", Workflow: "test"}, {Repository: "https://github.com/a/b.git", BaseBranch: "--all", Workflow: "test"}, {Repository: "https://github.com/a/b.git", BaseBranch: "main", Workflow: "../escape"}} {
		require.Error(t, ValidateLocator(job))
	}
	c := testCatalog(t)
	job := contracts.Job{ID: "job", Repository: "https://github.com/a/b.git", BaseBranch: "main", Workflow: "other", Inputs: jobInputs()}
	_, err := Resolve(job, c.workflows["software-change"], contracts.WorkflowSource{}, c.workers)
	require.Error(t, err)
}

func TestInputNamesAreWorkflowDefined(t *testing.T) {
	c := testCatalog(t)
	d := c.workflows["platform-triage"]
	d.Inputs = map[string]contracts.InputDeclaration{"request": {Type: "string", Required: true}}
	delete(d.Steps[0].With, "issue_url")
	d.Steps[0].With["task"] = contracts.Binding{From: "inputs.request"}
	job := contracts.Job{ID: "job", Repository: "https://github.com/example/project.git", BaseBranch: "main", Workflow: d.Name, Inputs: map[string]string{"request": "investigate"}}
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
