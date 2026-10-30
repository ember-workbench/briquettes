package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
)

func runtimeFixture() *agentconfig.Runtime {
	return &agentconfig.Runtime{Harness: "codex", Model: "execution-model", ReasoningEffort: "high",
		Provider:   agentconfig.Provider{URL: "https://frozen.example/v1", APIKeyEnv: "RUNTIME_MODEL_KEY"},
		MCPServers: map[string]agentconfig.MCPServer{"trollee": {URL: "https://frozen.example/mcp", BearerTokenEnv: "RUNTIME_MCP_KEY", Tools: []string{"ListIssues"}}}}
}

func TestRuntimeGeneratesIsolatedConfigWithoutLegacyOverrides(t *testing.T) {
	t.Setenv("RUNTIME_MODEL_KEY", "model-secret")
	t.Setenv("RUNTIME_MCP_KEY", "mcp-secret")
	native := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(native, ".codex"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(native, ".codex/config.toml"), []byte("model = \"legacy-native-model\"\n"), 0600))
	binary := script(t, `test "$RUNTIME_MODEL_KEY" = model-secret
 test "$RUNTIME_MCP_KEY" = mcp-secret
 test "${CODEX_API_KEY-unset}" = unset
 cat "$CODEX_HOME/config.toml" > "$HOME/config-captured"
 answer=''
 while [ "$#" -gt 0 ]; do
   case "$1" in
    --model|-c) exit 42;;
    --output-last-message) shift; answer=$1;;
   esac
   shift
 done
 cat "$HOME/config-captured" > "$answer"
 `)
	briquettes, err := New(Config{Backend: "codex", Model: "legacy-env-model", APIKey: "legacy-key", KeyVariable: "CODEX_API_KEY", BaseURL: "https://legacy.example/v1", NativeConfigDir: native, Command: binary})
	require.NoError(t, err)
	var sessions []string
	for _, model := range []string{"first-model", "second-model"} {
		runtime := runtimeFixture()
		runtime.Model = model
		session := filepath.Join(t.TempDir(), "session")
		sessions = append(sessions, session)
		// Explicit session lifecycle is owned by the activity; tests inspect its output.
		answer, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), SessionDir: session, Runtime: runtime})
		require.NoError(t, err)
		require.Contains(t, answer, `model = "`+model+`"`)
		require.Contains(t, answer, `model_reasoning_effort = "high"`)
		require.Contains(t, answer, `base_url = "https://frozen.example/v1"`)
		require.Contains(t, answer, `env_key = "RUNTIME_MODEL_KEY"`)
		require.Contains(t, answer, `[mcp_servers."trollee"]`)
		require.Contains(t, answer, `enabled_tools = ["ListIssues"]`)
		require.Contains(t, answer, `bearer_token_env_var = "RUNTIME_MCP_KEY"`)
		require.NotContains(t, answer, "secret")
		require.NotContains(t, answer, "legacy")
		stat, err := os.Stat(filepath.Join(session, ".codex/config.toml"))
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0600), stat.Mode().Perm())
	}
	require.Equal(t, "legacy-env-model", briquettes.config.Model)
	require.Equal(t, native, briquettes.config.NativeConfigDir)
}

func TestRuntimeRejectsUnsupportedHarnessAndMissingCredentials(t *testing.T) {
	for _, tc := range []struct {
		name, backend string
		mutate        func(*agentconfig.Runtime)
	}{
		{"harness mismatch", "claude", func(r *agentconfig.Runtime) {}},
		{"missing credential", "codex", func(r *agentconfig.Runtime) {}},
		{"reserved credential", "codex", func(r *agentconfig.Runtime) { r.Provider.APIKeyEnv = "API_SERVICE_TOKEN" }},
		{"invalid URL", "codex", func(r *agentconfig.Runtime) { r.Provider.URL = "https://user:secret@example.com" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runtimeFixture()
			tc.mutate(r)
			briquettes, err := New(Config{Backend: tc.backend})
			require.NoError(t, err)
			_, err = briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Runtime: r})
			require.Error(t, err)
		})
	}
}

func TestRuntimeParallelInvocationsAndAutomaticCleanup(t *testing.T) {
	t.Setenv("RUNTIME_MODEL_KEY", "key")
	t.Setenv("RUNTIME_MCP_KEY", "token")
	binary := script(t, `answer=''
 while [ "$#" -gt 0 ]; do
  if [ "$1" = '--output-last-message' ]; then shift; answer=$1; fi
  shift
 done
 printf '%s\n' "$HOME" > "$answer"
 cat "$CODEX_HOME/config.toml" >> "$answer"
 `)
	briquettes, err := New(Config{Backend: "codex", Command: binary})
	require.NoError(t, err)
	var wg sync.WaitGroup
	for _, model := range []string{"alpha", "beta"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := runtimeFixture()
			r.Model = model
			r.MCPServers = map[string]agentconfig.MCPServer{}
			answer, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Runtime: r})
			if !assertRun(t, err) {
				return
			}
			require.Contains(t, answer, `model = "`+model+`"`)
			require.NotContains(t, answer, "mcp_servers")
			home := strings.SplitN(answer, "\n", 2)[0]
			_, err = os.Stat(home)
			require.True(t, os.IsNotExist(err))
		}()
	}
	wg.Wait()
}

func assertRun(t *testing.T, err error) bool {
	t.Helper()
	if err != nil {
		t.Error(err)
		return false
	}
	return true
}
