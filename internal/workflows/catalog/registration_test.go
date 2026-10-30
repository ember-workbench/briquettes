package catalog

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestAdditionalStepNeedsOnlyRegistration(t *testing.T) {
	registry, err := steps.NewRegistry(steps.Descriptor{Operation: "fixture.echo", Contract: steps.Contract{Inputs: map[string]steps.Field{"message": {Type: steps.String}}, Outcomes: []string{"ready"}}, Input: func(_ steps.Invocation, fields map[string]json.RawMessage) (any, error) {
		var message string
		err := json.Unmarshal(fields["message"], &message)
		return message, err
	}})
	require.NoError(t, err)
	d := definition.Definition{SchemaVersion: 1, Outcomes: []string{"done"}, Name: "echo", Start: "echo", Defaults: definition.StepPolicy{Timeout: "1m", ScheduleTimeout: "1m", Attempts: 1, MaxVisits: 1, OnLimit: "end:done"}, Steps: []definition.Step{{ID: "echo", Worker: "fixture", Operation: "fixture.echo", With: map[string]steps.Binding{"message": {Value: json.RawMessage(`"hello"`)}}, Routes: map[string]string{"ready": "end:done"}}}}
	snapshot, err := Resolve("example", "echo", nil, d, executions.WorkflowSource{}, map[string]definition.WorkerDescriptor{"fixture": {ID: "fixture", Queue: "fixture", Revision: "1", Operations: []string{"fixture.echo"}}}, registry)
	require.NoError(t, err)
	require.NotEmpty(t, snapshot.Digest)
	require.Equal(t, "fixture.echo", snapshot.Definition.Steps[0].Operation)
}
