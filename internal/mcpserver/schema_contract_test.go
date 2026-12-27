package mcpserver

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
)

func TestSandboxToolDefaultsMatchExecution(t *testing.T) {
	for _, operation := range []string{sandboxexec.Bash, sandboxexec.ReadCommand} {
		t.Run(operation, func(t *testing.T) {
			wait := schemaProperty(t, operation, "wait_seconds")
			require.EqualValues(t, 270, wait["maximum"])
			require.EqualValues(t, sandboxexec.CommandWaitSeconds, wait["maximum"])
			require.Equal(t, wait["maximum"], wait["default"])
			require.EqualValues(t, 0, wait["minimum"])
		})
	}
}

func schemaProperty(t *testing.T, operation, property string) map[string]any {
	t.Helper()
	schema := toolSchema(sandboxexec.ToolPrefix + operation)
	properties, ok := schema["properties"].(map[string]any)
	require.True(t, ok, "properties")
	value, ok := properties[property].(map[string]any)
	require.True(t, ok, property)
	return value
}
