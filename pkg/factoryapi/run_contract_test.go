package factoryapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunContract(t *testing.T) {
	spec, err := GetSpec()
	require.NoError(t, err)
	require.NotNil(t, spec.Paths.Value("/api/runs"))
	require.Nil(t, spec.Paths.Value("/api/jobs"))
	require.Equal(t, "SubmitRun", spec.Paths.Value("/api/runs").Post.OperationID)
	require.NotContains(t, spec.Components.Schemas["ServiceInfo"].Value.Properties, "temporal_ui")
	require.NotNil(t, spec.Paths.Value("/api/runs/{id}/artifacts"))
	require.Nil(t, spec.Paths.Value("/api/internal/runs/{id}/artifacts"))
	require.NotNil(t, spec.Paths.Value("/api/events"))
	require.Nil(t, spec.Paths.Value("/api/internal/history/records"))
}
