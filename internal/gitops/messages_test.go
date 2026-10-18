package gitops

import (
	"encoding/json"
	"testing"

	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/stretchr/testify/require"
)

func TestCommitInputWireContract(t *testing.T) {
	input := CommitInput{
		Invocation:    execution.Invocation{JobID: "job", StepID: "commit", Visit: 2, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "digest"},
		Workspace:     workspace.ID{JobID: "job", OwnerID: "coder", StepID: "implement", Visit: 2},
		CommitMessage: "fix: task",
	}
	data, err := json.Marshal(input)
	require.NoError(t, err)
	require.Equal(t, `{"job_id":"job","step_id":"commit","visit":2,"worker_id":"coder","worker_revision":"1","workflow_digest":"digest","workspace":{"job_id":"job","owner_id":"coder","step_id":"implement","visit":2},"commit_message":"fix: task"}`, string(data))
}
