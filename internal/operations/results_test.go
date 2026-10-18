package operations_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/stretchr/testify/require"
)

func TestCompleteCodeResult(t *testing.T) {
	step := definition.Step{Operation: "agent.run", With: map[string]operations.Binding{"result_contract": literal("implementation")}}
	answer, err := operations.DecodeActivityResult(describe(t, step), json.RawMessage(`{"outcome":"completed","summary":"done","commit_message":"fix: task"}`))
	require.NoError(t, err)
	candidate := gitops.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "base", Commit: "published", WorkingBranch: "feature"}
	out, err := operations.CompleteCodeResult(describe(t, step), answer, candidate)
	require.NoError(t, err)
	require.Equal(t, "completed", out.Outcome)
	require.Equal(t, `"feature"`, string(out.Exports["working_branch"]))
	require.Equal(t, `"done"`, string(out.Exports["summary"]))
	var published gitops.CandidateRef
	require.NoError(t, json.Unmarshal(out.Exports["candidate"], &published))
	require.Equal(t, candidate, published)
	require.NotContains(t, answer.Exports, "candidate")
	for _, bad := range []execution.StepResult{
		{Outcome: "completed", Exports: map[string]json.RawMessage{}},
		{Outcome: "completed", Exports: map[string]json.RawMessage{"summary": json.RawMessage(`"x"`), "commit_message": json.RawMessage(`"fix"`), "extra": json.RawMessage(`"x"`)}},
	} {
		_, err := operations.CompleteCodeResult(describe(t, step), bad, candidate)
		require.Error(t, err)
	}
	answer.Exports["summary"], err = json.Marshal(strings.Repeat("x", 65536))
	require.NoError(t, err)
	_, err = operations.CompleteCodeResult(describe(t, step), answer, candidate)
	require.Error(t, err)
}
