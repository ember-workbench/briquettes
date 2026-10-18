package operations

import (
	"encoding/json"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
	"testing"
)

func literal(v any) contracts.Binding { b, _ := json.Marshal(v); return contracts.Binding{Value: b} }
func TestGitHubOperationContracts(t *testing.T) {
	candidate := contracts.CandidateRef{Repository: "https://github.com/a/b.git", Commit: "abc", WorkingBranch: "factory/job"}
	state := contracts.BindingState{Workers: map[string]contracts.WorkerDescriptor{"github": {Revision: "1"}}}
	pr := contracts.Step{ID: "pr", Worker: "github", Operation: "github.pr.create", With: map[string]contracts.Binding{"candidate": literal(candidate), "base_branch": literal("main"), "title": literal("task"), "body": literal("summary")}, Routes: map[string]string{"completed": "end:done"}}
	name, in, err := BuildInput(pr, contracts.Invocation{}, state)
	require.NoError(t, err)
	require.Equal(t, "CreateGitHubPRV1", name)
	require.IsType(t, contracts.PRInput{}, in)
	result, err := DecodeResult(pr, json.RawMessage(`{"outcome":"completed","url":"https://github.com/a/b/pull/1"}`))
	require.NoError(t, err)
	require.Equal(t, `"https://github.com/a/b/pull/1"`, string(result.Exports["url"]))
	_, err = DecodeResult(pr, json.RawMessage(`{"outcome":"completed"}`))
	require.Error(t, err)
	_, err = DecodeResult(pr, json.RawMessage(`{"outcome":"completed","url":"x","extra":"x"}`))
	require.Error(t, err)
	workers := map[string]contracts.WorkerDescriptor{"github": {Operations: []string{"github.pr.create", "github.ci.inspect"}}}
	delete(pr.With, "title")
	require.Error(t, contracts.ValidateOperationStep(pr, workers))
	ci := contracts.Step{Worker: "github", Operation: "github.ci.inspect", With: map[string]contracts.Binding{"candidate": literal(candidate)}, Routes: map[string]string{"passed": "end:done", "failed": "end:done", "pending": "end:done"}}
	name, in, err = BuildInput(ci, contracts.Invocation{}, state)
	require.NoError(t, err)
	require.Equal(t, "InspectGitHubCIV2", name)
	require.IsType(t, contracts.CommitCIInput{}, in)
	ci.With["workflow"] = literal("ci.yml")
	ci.With["event"] = literal("push")
	ci.With["required_jobs"] = literal([]string{"test"})
	require.Error(t, contracts.ValidateOperationStep(ci, workers))
	name, in, err = BuildInput(ci, contracts.Invocation{}, state)
	require.NoError(t, err)
	require.Equal(t, "InspectGitHubCIV1", name)
	require.IsType(t, contracts.CIInput{}, in)
}
