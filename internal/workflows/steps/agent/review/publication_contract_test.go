package review

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestStepResultIdentifiesWorkspaceWithoutPublication(t *testing.T) {
	d := Descriptor()
	require.Equal(t, "workspace", d.Contract.Outputs["workspace"].Name())
	require.NotContains(t, d.Contract.Outputs, "candidate")
	result, err := d.DecodeResult(json.RawMessage(`{"outcome":"approved","summary":"done","commit_title":"fix: task","feedback":"","workspace":{"execution_id":"flow","group":"development","name":"working"}}`))
	require.NoError(t, err)
	require.Equal(t, "approved", result.Outcome)
}

func TestContractDescriptionsAreIndependent(t *testing.T) {
	first := Descriptor()
	delete(first.Contract.Outputs, "workspace")
	require.Contains(t, Descriptor().Contract.Outputs, "workspace")
}
