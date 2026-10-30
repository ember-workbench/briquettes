package executions

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestPendingOperationsUseRegisteredPhase(t *testing.T) {
	registry, err := steps.NewRegistry(steps.Descriptor{Operation: "fixture.measure", Contract: steps.Contract{Outcomes: []string{"ready"}}, Phases: []steps.Phase{{Activity: "MeasureSampleV1", Name: "sampling"}}})
	require.NoError(t, err)
	raw, err := json.Marshal(executionmodel.Snapshot{Definition: definition.Definition{Steps: []definition.Step{{ID: "measure", Worker: "worker", Operation: "fixture.measure"}}}})
	require.NoError(t, err)
	snapshots := []events.ActivitySnapshot{{ActivityID: "measure/2/1", ActivityType: "MeasureSampleV1", State: "Started", Attempt: 2, ObservedAt: time.Now().UTC()}}
	pending := pendingOperations(raw, &snapshots, registry)
	require.NotNil(t, pending)
	require.Len(t, *pending, 1)
	require.Equal(t, "sampling", (*pending)[0].Phase)
	require.Equal(t, "fixture.measure", (*pending)[0].Operation)
	require.Equal(t, "running", (*pending)[0].State)
	require.Equal(t, int64(2), (*pending)[0].Visit)
}
