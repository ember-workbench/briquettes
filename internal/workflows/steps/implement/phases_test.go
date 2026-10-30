package implement

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
)

func TestPublicationCompletionRequiresExactCandidate(t *testing.T) {
	var phase steps.Phase
	for _, candidate := range Descriptor().Phases {
		if candidate.Name == "push" {
			phase = candidate
		}
	}
	require.NotNil(t, phase.Completion)
	candidate := codevisit.CandidateRef{Repository: "https://github.com/a/b.git", BaseCommit: "000000000000000000000000000000000000000a", Commit: "000000000000000000000000000000000000000b", WorkingBranch: "feature"}
	input, err := json.Marshal(codevisit.PushInput{Candidate: candidate})
	require.NoError(t, err)
	valid := codevisit.PushResult{Outcome: "completed", Repository: candidate.Repository, Commit: candidate.Commit, WorkingBranch: candidate.WorkingBranch}
	raw, err := json.Marshal(valid)
	require.NoError(t, err)
	completion, err := phase.Completion(input, raw)
	require.NoError(t, err)
	require.Equal(t, steps.CompletionCompleted, completion.State)
	require.False(t, completion.FinalFor("approved"), "a push alone cannot identify the agent outcome required to decide polling")
	for _, field := range []string{"repository", "commit", "working_branch", "outcome"} {
		t.Run(field, func(t *testing.T) {
			var result map[string]any
			require.NoError(t, json.Unmarshal(raw, &result))
			result[field] = "wrong"
			changed, err := json.Marshal(result)
			require.NoError(t, err)
			_, err = phase.Completion(input, changed)
			require.Error(t, err)
		})
	}
	for _, bad := range []string{`null`, `{}`, `{"outcome":"completed"}`} {
		_, err = phase.Completion(input, json.RawMessage(bad))
		require.Error(t, err)
	}
}
