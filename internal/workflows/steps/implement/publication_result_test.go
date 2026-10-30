package implement

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
)

func TestCompleteCodeResult(t *testing.T) {
	answer, err := answerDescriptor().DecodeResult(json.RawMessage(`{"outcome":"completed","summary":"done","commit_title":"fix: task"}`))
	require.NoError(t, err)
	candidate := codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000c", WorkingBranch: "feature"}
	out, err := codevisit.Complete(Descriptor(), answer, candidate)
	require.NoError(t, err)
	require.Equal(t, "completed", out.Outcome)
	require.Equal(t, `"feature"`, string(out.Exports["working_branch"]))
	require.Equal(t, `"done"`, string(out.Exports["summary"]))
	var published codevisit.CandidateRef
	require.NoError(t, json.Unmarshal(out.Exports["candidate"], &published))
	require.Equal(t, candidate, published)
	require.NotContains(t, answer.Exports, "candidate")
	for _, bad := range []stepcontract.Result{
		{Outcome: "completed", Exports: map[string]json.RawMessage{}},
		{Outcome: "completed", Exports: map[string]json.RawMessage{"summary": json.RawMessage(`"x"`), "commit_title": json.RawMessage(`"fix"`), "extra": json.RawMessage(`"x"`)}},
	} {
		_, err := codevisit.Complete(Descriptor(), bad, candidate)
		require.Error(t, err)
	}
	answer.Exports["summary"], err = json.Marshal(strings.Repeat("x", 65536))
	require.NoError(t, err)
	_, err = codevisit.Complete(Descriptor(), answer, candidate)
	require.Error(t, err)
}
