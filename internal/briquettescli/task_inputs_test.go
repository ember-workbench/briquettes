package briquettescli

import (
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestWorkflowInputsUseDefaultsAndAllowNoInputs(t *testing.T) {
	inputs, err := workflowInputs(wire.ConfiguredWorkflow{Inputs: map[string]wire.WorkflowInput{}}, map[string]string{})
	require.NoError(t, err)
	require.NotNil(t, inputs)
	require.Empty(t, inputs)
}
