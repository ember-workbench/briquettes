package codevisit

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workspace"
)

func TestCommitInputWireContract(t *testing.T) {
	input := CommitInput{
		ExecutionID: "job", StepID: "commit", Visit: 2, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "digest",
		Workspace:     workspace.ID{ExecutionID: "job", OwnerID: "coder", StepID: "implement", Visit: 2},
		CommitMessage: "fix: task",
	}
	data, err := json.Marshal(input)
	require.NoError(t, err)
	require.Equal(t, `{"execution_id":"job","step_id":"commit","visit":2,"worker_id":"coder","worker_revision":"1","workflow_digest":"digest","workspace":{"execution_id":"job","owner_id":"coder","step_id":"implement","visit":2},"commit_message":"fix: task"}`, string(data))
}
