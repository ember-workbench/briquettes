package implement

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workspace"
)

func TestImplementationResultWireContract(t *testing.T) {
	data, err := json.Marshal(Result{Workspace: workspace.ID{ExecutionID: "job", Group: "development", Name: "working"}, Outcome: "completed", Summary: "done", CommitTitle: "fix: task"})
	require.NoError(t, err)
	require.Equal(t, `{"workspace":{"execution_id":"job","group":"development","name":"working"},"outcome":"completed","summary":"done","commit_title":"fix: task"}`, string(data))
}
