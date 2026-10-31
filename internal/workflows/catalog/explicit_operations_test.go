package catalog

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestAgentOperationsHaveExplicitContracts(t *testing.T) {
	registry := testRegistry(t)
	for _, operation := range []string{"agent.implement", "agent.review", "agent.report"} {
		t.Run(operation, func(t *testing.T) {
			descriptor, err := registry.Resolve(operation)
			require.NoError(t, err)
			require.Equal(t, operation, descriptor.Type)
			require.True(t, descriptor.Contract.AcceptsAgentSettings)
			require.True(t, descriptor.Contract.RequiresWorkspace)
			require.Contains(t, descriptor.Contract.Inputs, "task_title")
			require.NotContains(t, descriptor.Contract.Inputs, "result_contract")
			require.NotContains(t, descriptor.Contract.Inputs, "contract")
			values := map[string]json.RawMessage{"task_title": json.RawMessage(`"Task"`)}
			if operation == "agent.implement" {
				values["repository"] = json.RawMessage(`"https://github.com/example/repo.git"`)
				values["base_branch"] = json.RawMessage(`"main"`)
				values["working_branch"] = json.RawMessage(`"feat/task"`)
			}
			if operation == "agent.review" {
				values["candidate"] = json.RawMessage(`{"repository":"https://github.com/example/repo.git","base_commit":"000000000000000000000000000000000000000a","commit":"000000000000000000000000000000000000000b","working_branch":"feat/task"}`)
			}
			_, err = descriptor.DecodeInput(steps.Invocation{}, values)
			require.NoError(t, err)
			values["result_contract"] = json.RawMessage(`"review"`)
			_, err = descriptor.DecodeInput(steps.Invocation{}, values)
			require.ErrorContains(t, err, "unknown input result_contract")
		})
	}
	_, err := registry.Resolve("agent.run")
	require.Error(t, err)
}
