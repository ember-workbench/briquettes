package agent

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImplementationResultWireContract(t *testing.T) {
	data, err := json.Marshal(ImplementationResult{Outcome: "completed", Summary: "done", CommitMessage: "fix: task"})
	require.NoError(t, err)
	require.Equal(t, `{"outcome":"completed","summary":"done","commit_message":"fix: task"}`, string(data))
}
