package implement

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAgentCompletionIsItsOwnActivity(t *testing.T) {
	d := Descriptor()
	require.Len(t, d.Phases, 1)
	require.Equal(t, ActivityName, d.Phases[0].Activity)
	completion, err := d.Phases[0].Completion(nil, json.RawMessage(`{"outcome":"completed","summary":"done","commit_title":"fix: task","workspace":{"execution_id":"flow","group":"development","name":"working"}}`))
	require.NoError(t, err)
	require.Equal(t, "completed", completion.Outcome)
}
