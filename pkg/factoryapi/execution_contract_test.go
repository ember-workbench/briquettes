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
	for _, name := range []string{"Event", "OutputSourceRecord", "StepVisit", "ActivityAttempt", "AgentSession", "ExecutionDetail", "Execution"} {
		t.Run(name, func(t *testing.T) {
			schema := spec.Components.Schemas[name].Value
			require.NotNil(t, schema)
			for _, field := range []string{"temporal_execution_id", "temporal", "temporal_executions", "activity_id", "activity_type", "accepted_snapshot"} {
				require.NotContains(t, schema.Properties, field)
			}
		})
	}
	require.Contains(t, spec.Components.Schemas["SourceRecord"].Value.Properties, "temporal")
	require.Contains(t, spec.Components.Schemas["SourceRecord"].Value.Properties["source"].Value.Enum, "temporal")
	require.NotContains(t, spec.Components.Schemas["OutputSourceRecord"].Value.Properties["source"].Value.Enum, "temporal")
	require.Equal(t, "#/components/schemas/OutputSourceRecord", spec.Components.Schemas["SourceRecordDetail"].Value.Properties["record"].Ref)
	require.Contains(t, spec.Components.Schemas["StepVisit"].Value.Required, "id")
	for _, name := range []string{"Event", "OutputSourceRecord", "ActivityAttempt", "AgentSession"} {
		require.Contains(t, spec.Components.Schemas[name].Value.Properties, "visit_id")
	}
	require.Contains(t, spec.Components.Schemas["ExecutionDetail"].Value.Required, "observation_status")
	require.Contains(t, spec.Components.Schemas["ExecutionDetail"].Value.Required, "pending_operations")
	require.Equal(t, "SubmitExecution", spec.Paths.Value("/api/executions").Post.OperationID)
	require.NotContains(t, spec.Components.Schemas["ServiceInfo"].Value.Properties, "temporal_ui")
	require.NotNil(t, spec.Paths.Value("/api/executions/{id}/artifacts"))
	require.Nil(t, spec.Paths.Value("/api/internal/runs/{id}/artifacts"))
	require.NotNil(t, spec.Paths.Value("/api/events"))
	require.Nil(t, spec.Paths.Value("/api/internal/history/records"))
}
