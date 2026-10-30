package executions

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestPendingOperationsExposeWorkflowIdentity(t *testing.T) {
	raw, _ := json.Marshal(executionmodel.Snapshot{Definition: definition.Definition{Steps: []definition.Step{{ID: "implement", Operation: "agent.run"}}}})
	items := []events.ActivitySnapshot{{ActivityID: "implement/2/agent", ActivityType: "ImplementV1", State: "Started", Attempt: 2, ObservedAt: time.Now().UTC()}}
	result := pendingOperations(raw, &items, testRegistry(t))
	require.NotNil(t, result)
	require.Len(t, *result, 1)
	require.Equal(t, "implement", (*result)[0].StepID)
	require.Equal(t, int64(2), (*result)[0].Visit)
	require.Equal(t, "agent.run", (*result)[0].Operation)
	require.Equal(t, "running", string((*result)[0].State))
	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "activity")
	require.NotContains(t, string(encoded), "ImplementV1")
}
