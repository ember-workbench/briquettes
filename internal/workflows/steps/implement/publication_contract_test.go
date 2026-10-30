package implement

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestActivityAndStepResultsAreDistinct(t *testing.T) {
	d := Descriptor()
	require.Equal(t, "candidate", d.Contract.Outputs["candidate"].Name())
	answer := answerDescriptor()
	require.NotContains(t, answer.Contract.Outputs, "candidate")
	require.NotContains(t, answer.Contract.Outputs, "working_branch")
	raw := json.RawMessage(`{"outcome":"completed","summary":"done","commit_title":"fix: task"}`)
	_, err := answer.DecodeResult(raw)
	require.NoError(t, err)
	_, err = d.DecodeResult(raw)
	require.Error(t, err)
}
