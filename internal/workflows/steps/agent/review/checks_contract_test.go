package review

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
)

func TestReviewContractAllowsMatchingNonpassingChecks(t *testing.T) {
	candidate := codevisit.CandidateRef{
		Repository: "https://github.com/a/b.git", WorkingBranch: "feat/task",
		BaseCommit: "0000000000000000000000000000000000000001",
		Commit:     "0000000000000000000000000000000000000002",
	}
	encodedCandidate, err := json.Marshal(candidate)
	require.NoError(t, err)
	for _, status := range []string{"failed", "pending"} {
		t.Run(status, func(t *testing.T) {
			checks, err := json.Marshal(githubci.CheckReport{Status: status, CandidateCommit: candidate.Commit})
			require.NoError(t, err)
			_, err = Descriptor().DecodeInput(steps.Invocation{}, map[string]json.RawMessage{
				"task_title": json.RawMessage(`"Inspect reported checks"`),
				"candidate":  encodedCandidate, "checks": checks,
			})
			require.NoError(t, err)
		})
	}
}
