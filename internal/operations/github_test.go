package operations_test

import (
	"encoding/json"
	"testing"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/stretchr/testify/require"
)

func literal(v any) operations.Binding { b, _ := json.Marshal(v); return operations.Binding{Value: b} }
func TestGitHubOperationContracts(t *testing.T) {
	candidate := gitops.CandidateRef{Repository: "https://github.com/a/b.git", Commit: "abc", WorkingBranch: "factory/job"}
	state := operations.BindingState{}
	pr := definition.Step{ID: "pr", Worker: "github", Operation: "github.pr.create", With: map[string]operations.Binding{"candidate": literal(candidate), "base_branch": literal("main"), "title": literal("task"), "body": literal("summary")}, Routes: map[string]string{"completed": "end:done"}}
	name, in, err := operations.BuildInput(pr.Operation, pr.With, execution.Invocation{}, state)
	require.NoError(t, err)
	require.Equal(t, "CreateGitHubPRV1", name.Activity)
	require.IsType(t, githubpr.Input{}, in)
	result, err := operations.DecodeResult(describe(t, pr), json.RawMessage(`{"outcome":"completed","url":"https://github.com/a/b/pull/1"}`))
	require.NoError(t, err)
	require.Equal(t, `"https://github.com/a/b/pull/1"`, string(result.Exports["url"]))
	_, err = operations.DecodeResult(describe(t, pr), json.RawMessage(`{"outcome":"completed"}`))
	require.Error(t, err)
	_, err = operations.DecodeResult(describe(t, pr), json.RawMessage(`{"outcome":"completed","url":"x","extra":"x"}`))
	require.Error(t, err)
	ci := definition.Step{Worker: "github", Operation: "github.ci.inspect", With: map[string]operations.Binding{"candidate": literal(candidate)}, Routes: map[string]string{"passed": "end:done", "failed": "end:done", "pending": "end:done"}}
	name, in, err = operations.BuildInput(ci.Operation, ci.With, execution.Invocation{}, state)
	require.NoError(t, err)
	require.Equal(t, "InspectGitHubCIV1", name.Activity)
	require.IsType(t, githubci.Input{}, in)
	for key, value := range map[string]any{"workflow": "ci.yml", "event": "push", "required_jobs": []string{"test"}} {
		ci.With[key] = literal(value)
		_, _, err = operations.BuildInput(ci.Operation, ci.With, execution.Invocation{}, state)
		require.Error(t, err)
		delete(ci.With, key)
	}
	ci.With["workflow"], ci.With["event"], ci.With["required_jobs"] = literal("ci.yml"), literal("push"), literal([]string{"test"})
	_, _, err = operations.BuildInput(ci.Operation, ci.With, execution.Invocation{}, state)
	require.Error(t, err)
}
