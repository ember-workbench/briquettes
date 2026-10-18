package operations

import (
	"encoding/json"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
)

func literal(v any) contracts.Binding { b, _ := json.Marshal(v); return contracts.Binding{Value: b} }
func TestGitHubOperationContracts(t *testing.T) {
	candidate := contracts.CandidateRef{Repository: "https://github.com/a/b.git", Commit: "abc", WorkingBranch: "factory/job"}
	state := contracts.BindingState{Workers: map[string]contracts.WorkerDescriptor{"github": {Revision: "1"}}}
	pr := contracts.Step{ID: "pr", Worker: "github", Operation: "github.pr.create", With: map[string]contracts.Binding{"candidate": literal(candidate), "base_branch": literal("main"), "title": literal("task"), "body": literal("summary")}, Routes: map[string]string{"completed": "end:done"}}
	name, in, err := BuildInput(pr, contracts.Invocation{}, state)
	require.NoError(t, err)
	require.Equal(t, "CreateGitHubPRV1", name.Activity)
	require.IsType(t, contracts.PRInput{}, in)
	result, err := DecodeResult(pr, json.RawMessage(`{"outcome":"completed","url":"https://github.com/a/b/pull/1"}`))
	require.NoError(t, err)
	require.Equal(t, `"https://github.com/a/b/pull/1"`, string(result.Exports["url"]))
	_, err = DecodeResult(pr, json.RawMessage(`{"outcome":"completed"}`))
	require.Error(t, err)
	_, err = DecodeResult(pr, json.RawMessage(`{"outcome":"completed","url":"x","extra":"x"}`))
	require.Error(t, err)
	ci := contracts.Step{Worker: "github", Operation: "github.ci.inspect", With: map[string]contracts.Binding{"candidate": literal(candidate)}, Routes: map[string]string{"passed": "end:done", "failed": "end:done", "pending": "end:done"}}
	name, in, err = BuildInput(ci, contracts.Invocation{}, state)
	require.NoError(t, err)
	require.Equal(t, "InspectGitHubCIV1", name.Activity)
	require.IsType(t, contracts.CIInput{}, in)
	for key, value := range map[string]any{"workflow": "ci.yml", "event": "push", "required_jobs": []string{"test"}} {
		ci.With[key] = literal(value)
		_, _, err = BuildInput(ci, contracts.Invocation{}, state)
		require.Error(t, err)
		delete(ci.With, key)
	}
	ci.With["workflow"], ci.With["event"], ci.With["required_jobs"] = literal("ci.yml"), literal("push"), literal([]string{"test"})
	_, _, err = BuildInput(ci, contracts.Invocation{}, state)
	require.Error(t, err)
}
