package harness

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadConfigLeavesNativeSelectionToAgent(t *testing.T) {
	t.Setenv("AGENT_BACKEND", "")
	t.Setenv("AGENT_MODEL", "unused-model")
	t.Setenv("CODEX_API_KEY", "unused-key")
	t.Setenv("OPENAI_BASE_URL", "https://unused.example/v1")
	config, err := LoadConfig()
	require.NoError(t, err)
	require.Equal(t, Config{}, config)
}

func TestLoadConfigAllowsOnlyExplicitMockSubstitution(t *testing.T) {
	t.Setenv("AGENT_BACKEND", "mock")
	config, err := LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "mock", config.Backend)
	for _, backend := range []string{"codex", "claude", "unsupported"} {
		t.Setenv("AGENT_BACKEND", backend)
		_, err := LoadConfig()
		require.Error(t, err)
	}
}

func TestNativeHarnessRejectsFixedDeploymentBackend(t *testing.T) {
	for _, backend := range []string{"codex", "claude"} {
		_, err := New(Config{Backend: backend})
		require.Error(t, err, "native harness selection belongs to the resolved activity runtime")
	}
}
