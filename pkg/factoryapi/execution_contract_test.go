package factoryapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExecutionContract(t *testing.T) {
	spec, err := GetSpec()
	require.NoError(t, err)
	require.NotNil(t, spec.Paths.Value("/api/executions"))
	require.Nil(t, spec.Paths.Value("/api/runs"))
	require.Nil(t, spec.Components.Schemas["Run"])
	require.Contains(t, spec.Components.Schemas["SourceRecord"].Value.Properties, "execution_id")
	require.Contains(t, spec.Components.Schemas["SourceRecord"].Value.Properties, "temporal_execution_id")
	require.NotContains(t, spec.Components.Schemas["SourceRecord"].Value.Properties, "run_id")
	require.Contains(t, spec.Components.Schemas["TemporalExecution"].Value.Required, "temporal_execution_id")
	require.Equal(t, "SubmitExecution", spec.Paths.Value("/api/executions").Post.OperationID)
	require.NotContains(t, spec.Components.Schemas["ServiceInfo"].Value.Properties, "temporal_ui")
	require.NotNil(t, spec.Paths.Value("/api/executions/{id}/artifacts"))
	require.Nil(t, spec.Paths.Value("/api/internal/runs/{id}/artifacts"))
	require.NotNil(t, spec.Paths.Value("/api/events"))
	require.Nil(t, spec.Paths.Value("/api/internal/history/records"))
}
