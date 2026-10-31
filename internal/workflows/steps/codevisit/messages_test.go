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
		Workspace:     workspace.ID{ExecutionID: "job", Group: "coder", Name: "implement"},
		CommitMessage: "fix: task",
	}
	data, err := json.Marshal(input)
	require.NoError(t, err)
	require.Equal(t, `{"execution_id":"job","step_id":"commit","visit":2,"worker_id":"coder","worker_revision":"1","workflow_digest":"digest","workspace":{"execution_id":"job","group":"coder","name":"implement"},"commit_message":"fix: task"}`, string(data))
}
