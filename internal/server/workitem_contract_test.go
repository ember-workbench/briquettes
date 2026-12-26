package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

func TestWorkItemStatusContract(t *testing.T) {
	spec, err := briquettesapi.GetSwagger()
	require.NoError(t, err)

	for _, tc := range []struct {
		schema string
		states []any
	}{
		{
			schema: "WorkItem",
			states: []any{"pending", "open", "failed", "completed", "canceled"},
		},
		{
			schema: "Sandbox",
			states: []any{
				string(sandboxes.StatusPreparing), string(sandboxes.StatusPrepared),
				string(sandboxes.StatusDeleting), string(sandboxes.StatusDeleted), string(sandboxes.StatusError),
			},
		},
	} {
		t.Run(tc.schema, func(t *testing.T) {
			status := spec.Components.Schemas[tc.schema].Value.Properties["status"].Value
			require.ElementsMatch(t, tc.states, status.Enum)
		})
	}
	foreman := spec.Components.Schemas["Foreman"].Value
	require.ElementsMatch(t, []string{"expert_id"}, foreman.Required)
	require.Contains(t, foreman.Properties, "session_id")
	item := spec.Components.Schemas["WorkItem"].Value
	require.NotContains(t, item.Required, "status_reason")
	require.ElementsMatch(t, []any{"foreman_startup_pending", "foreman_startup_failed"},
		item.Properties["status_reason"].Value.Enum)
}
