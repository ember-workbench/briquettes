package harness

import (
	"testing"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
)

func testRuntime(t *testing.T, backend string) *agentconfig.Runtime {
	t.Helper()
	if backend == "mock" {
		return nil
	}
	t.Setenv("HARNESS_MODEL_KEY", "test")
	return &agentconfig.Runtime{
		Harness: backend, Model: "test-model",
		Provider: agentconfig.Provider{URL: "https://model.example/v1", APIKeyEnv: "HARNESS_MODEL_KEY"},
	}
}
