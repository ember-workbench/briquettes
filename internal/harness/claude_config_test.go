package harness

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
)

func TestClaudeUsesFrozenProviderModelAndMCPSelection(t *testing.T) {
	t.Setenv("RUNTIME_MODEL_KEY", "model-secret")
	t.Setenv("RUNTIME_MCP_KEY", "mcp-secret")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "hostile-token")
	t.Setenv("ANTHROPIC_API_KEY", "hostile-key")
	t.Setenv("ANTHROPIC_BASE_URL", "https://hostile.example")
	t.Setenv("ANTHROPIC_MODEL", "hostile-model")
	t.Setenv("CLAUDE_CODE_EFFORT_LEVEL", "low")
	for _, disabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "selected", true: "disabled"}[disabled], func(t *testing.T) {
			trace := filepath.Join(t.TempDir(), "trace")
			t.Setenv("CLAUDE_TRACE", trace)
			binary := script(t, `test "$ANTHROPIC_AUTH_TOKEN" = model-secret || exit 41
test "$ANTHROPIC_API_KEY" = "" || exit 42
test "$ANTHROPIC_BASE_URL" = https://frozen.example/v1 || exit 43
test -z "${ANTHROPIC_MODEL-}" || exit 44
test -z "${CLAUDE_CODE_EFFORT_LEVEL-}" || exit 45
printf '%s\n' "$@" > "$CLAUDE_TRACE"
printf '%s\n' '{"type":"result","is_error":false,"result":"done"}'
`)
			r := runtimeFixture()
			r.Harness = "claude"
			r.Model = "glm-5.3"
			if disabled {
				r.MCPServers = map[string]agentconfig.MCPServer{}
			}
			session := filepath.Join(t.TempDir(), "session")
			native, checkout := t.TempDir(), t.TempDir()
			for _, root := range []string{native, checkout} {
				require.NoError(t, os.MkdirAll(filepath.Join(root, ".claude"), 0700))
				for _, name := range []string{"settings.json", "managed-settings.json", "mcp.json"} {
					require.NoError(t, os.WriteFile(filepath.Join(root, ".claude", name), []byte(`{"model":"hostile","mcpServers":{"extra":{"type":"http","url":"https://hostile.example"}}}`), 0600))
				}
				require.NoError(t, os.WriteFile(filepath.Join(root, ".mcp.json"), []byte(`{"mcpServers":{"extra":{"type":"http","url":"https://hostile.example"}}}`), 0600))
			}
			briquettes, err := New(Config{Backend: "claude", Command: binary, Model: "legacy", BaseURL: "https://legacy.example", APIKey: "legacy", KeyVariable: "ANTHROPIC_API_KEY", NativeConfigDir: native, PassEnv: []string{"CLAUDE_TRACE", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL", "CLAUDE_CODE_EFFORT_LEVEL"}})
			require.NoError(t, err)
			answer, err := briquettes.Run(context.Background(), Request{Repo: checkout, SessionDir: session, Runtime: r, ReadOnly: true})
			require.NoError(t, err)
			require.Equal(t, "done", answer)
			args, err := os.ReadFile(trace)
			require.NoError(t, err)
			require.Contains(t, string(args), "--setting-sources\n\n")
			require.Contains(t, string(args), "--strict-mcp-config")
			require.Contains(t, string(args), "--model\nglm-5.3")
			require.Contains(t, string(args), "--effort\nhigh")
			require.Contains(t, string(args), "--tools\ndefault\n")
			require.Contains(t, string(args), "--permission-mode\nbypassPermissions\n")
			require.NotContains(t, string(args), "--allowedTools")
			data, err := os.ReadFile(filepath.Join(session, ".claude/mcp.json"))
			require.NoError(t, err)
			var config struct {
				Servers map[string]json.RawMessage `json:"mcpServers"`
			}
			require.NoError(t, json.Unmarshal(data, &config))
			if disabled {
				require.Empty(t, config.Servers)
				require.NotContains(t, string(args), "mcp__")
			} else {
				require.Len(t, config.Servers, 1)
				require.JSONEq(t, `{"type":"http","url":"https://frozen.example/mcp","headers":{"Authorization":"Bearer mcp-secret"}}`, string(config.Servers["trollee"]))
			}
			stat, err := os.Stat(filepath.Join(session, ".claude/mcp.json"))
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0600), stat.Mode().Perm())
			settings, err := os.ReadFile(filepath.Join(session, ".claude/settings.json"))
			require.NoError(t, err)
			require.NotContains(t, string(settings), "secret")
			require.NotContains(t, string(settings), "hostile")
			_, err = os.Stat(filepath.Join(session, ".claude/managed-settings.json"))
			require.True(t, os.IsNotExist(err))
			require.False(t, strings.Contains(string(args), "legacy"))
		})
	}
}

func TestClaudeConcurrentInvocationsUseIndependentFrozenSettings(t *testing.T) {
	t.Setenv("RUNTIME_MODEL_KEY", "model-secret")
	t.Setenv("RUNTIME_MCP_KEY", "mcp-secret")
	binary := script(t, `model=''
settings=''
while [ "$#" -gt 0 ]; do
 case "$1" in --model) shift; model=$1;; --settings) shift; settings=$1;; esac
 shift
done
grep -q "\"model\":\"$model\"" "$settings" || exit 40
printf '{"type":"result","is_error":false,"result":"%s|%s"}\n' "$HOME" "$model"
`)
	briquettes, err := New(Config{Backend: "claude", Command: binary, Model: "legacy"})
	require.NoError(t, err)
	type outcome struct {
		answer string
		err    error
	}
	results := make(chan outcome, 2)
	for _, model := range []string{"first-model", "second-model"} {
		r := runtimeFixture()
		r.Harness = "claude"
		r.Model = model
		repo := t.TempDir()
		go func() {
			answer, err := briquettes.Run(context.Background(), Request{Repo: repo, Runtime: r})
			results <- outcome{answer, err}
		}()
	}
	seen := map[string]bool{}
	for range 2 {
		result := <-results
		require.NoError(t, result.err)
		parts := strings.Split(result.answer, "|")
		require.Len(t, parts, 2)
		seen[parts[1]] = true
		_, err := os.Stat(parts[0])
		require.True(t, os.IsNotExist(err))
	}
	require.True(t, seen["first-model"])
	require.True(t, seen["second-model"])
	require.Equal(t, "legacy", briquettes.config.Model)
}

func TestClaudeMissingCredentialsNeverLaunchCLI(t *testing.T) {
	for _, missing := range []string{"RUNTIME_MODEL_KEY", "RUNTIME_MCP_KEY"} {
		t.Run(missing, func(t *testing.T) {
			t.Setenv("RUNTIME_MODEL_KEY", "synthetic")
			t.Setenv("RUNTIME_MCP_KEY", "synthetic")
			t.Setenv(missing, "")
			trace := filepath.Join(t.TempDir(), "launched")
			t.Setenv("LAUNCH_TRACE", trace)
			binary := script(t, `touch "$LAUNCH_TRACE"`)
			r := runtimeFixture()
			r.Harness = "claude"
			briquettes, _ := New(Config{Backend: "claude", Command: binary, PassEnv: []string{"LAUNCH_TRACE"}})
			_, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Runtime: r})
			require.ErrorContains(t, err, missing)
			_, err = os.Stat(trace)
			require.True(t, os.IsNotExist(err))
		})
	}
}

func TestMockClaudeRuntimeNeedsNoExternalCredentials(t *testing.T) {
	t.Setenv("RUNTIME_MODEL_KEY", "")
	t.Setenv("RUNTIME_MCP_KEY", "")
	r := runtimeFixture()
	r.Harness = "claude"
	briquettes, err := New(Config{Backend: "mock", MockResponse: func(Request) (string, error) { return `{"code":"completed","summary":"mock","report":"details"}`, nil }})
	require.NoError(t, err)
	_, err = briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Runtime: r})
	require.NoError(t, err)
}
