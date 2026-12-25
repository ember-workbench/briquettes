package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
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
			states: []any{
				string(workitems.StatusOpen), string(workitems.StatusCompleted), string(workitems.StatusCanceled),
			},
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
}
