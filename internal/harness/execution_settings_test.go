package harness

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClaudeExecutionSettingsReachCLIForEveryRole(t *testing.T) {
	for _, readonly := range []bool{false, true} {
		for _, tc := range []struct{ name, policy, tools, mode string }{
			{"defaults", `{}`, "default", "bypassPermissions"},
			{"selected", `{"claude":{"tools":["Read","Agent"],"permission_mode":"dontAsk"}}`, "Read,Agent", "dontAsk"},
			{"disabled", `{"claude":{"tools":[],"permission_mode":"dontAsk"}}`, "", "dontAsk"},
		} {
			t.Run(tc.name+map[bool]string{false: "/implement", true: "/review"}[readonly], func(t *testing.T) {
				t.Setenv("RUNTIME_MODEL_KEY", "key")
				t.Setenv("RUNTIME_MCP_KEY", "token")
				trace := filepath.Join(t.TempDir(), "args")
				t.Setenv("ARG_TRACE", trace)
				binary := script(t, `printf '%s\n' "$@" > "$ARG_TRACE"
printf '%s\n' '{"type":"result","is_error":false,"result":"done"}'
`)
				runtime := runtimeFixture()
				runtime.Harness = "claude"
				require.NoError(t, json.Unmarshal([]byte(tc.policy), runtime))
				briquettes, err := New(Config{Backend: "claude", Command: binary, PassEnv: []string{"ARG_TRACE"}})
				require.NoError(t, err)
				_, err = briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Runtime: runtime, ReadOnly: readonly})
				require.NoError(t, err)
				data, err := os.ReadFile(trace)
				require.NoError(t, err)
				args := strings.Split(string(data), "\n")
				value := func(flag string) string {
					t.Helper()
					for i, arg := range args {
						if arg == flag {
							return args[i+1]
						}
					}
					t.Fatalf("missing flag %s: %v", flag, args)
					return ""
				}
				require.Equal(t, tc.tools, value("--tools"))
				require.Equal(t, tc.mode, value("--permission-mode"))
				require.NotContains(t, args, "--allowedTools")
				require.NotContains(t, args, "--disallowedTools")
			})
		}
	}
}

func TestCodexExecutionSettingsOverrideLegacySandboxForEveryRole(t *testing.T) {
	t.Setenv("RUNTIME_MODEL_KEY", "key")
	t.Setenv("RUNTIME_MCP_KEY", "token")
	binary := script(t, `answer=''
for arg in "$@"; do printf '%s\n' "$arg"; done > "$HOME/args"
while [ "$#" -gt 0 ]; do
 if [ "$1" = '--output-last-message' ]; then shift; answer=$1; fi
 shift
done
cat "$HOME/args" "$CODEX_HOME/config.toml" > "$answer"
`)
	for _, readonly := range []bool{false, true} {
		for _, tc := range []struct{ name, policy, approval, sandbox, multi string }{
			{"defaults", `{}`, "never", "danger-full-access", "true"},
			{"custom", `{"codex":{"approval_policy":"on-request","sandbox_mode":"read-only","multi_agent":false}}`, "on-request", "read-only", "false"},
		} {
			t.Run(tc.name+map[bool]string{false: "/implement", true: "/review"}[readonly], func(t *testing.T) {
				runtime := runtimeFixture()
				require.NoError(t, json.Unmarshal([]byte(tc.policy), runtime))
				briquettes, err := New(Config{Backend: "codex", Command: binary, ExternalSandbox: true})
				require.NoError(t, err)
				answer, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Runtime: runtime, ReadOnly: readonly})
				require.NoError(t, err)
				require.Contains(t, answer, "-a\n"+tc.approval+"\n")
				require.Contains(t, answer, "--sandbox\n"+tc.sandbox+"\n")
				require.Contains(t, answer, "[features]\nmulti_agent = "+tc.multi+"\n")
				featureFlag := "--enable"
				if tc.multi == "false" {
					featureFlag = "--disable"
				}
				require.Contains(t, answer, featureFlag+"\nmulti_agent\n")
			})
		}
	}
}

func TestInvalidExecutionPolicyNeverLaunchesCLI(t *testing.T) {
	t.Setenv("RUNTIME_MODEL_KEY", "key")
	t.Setenv("RUNTIME_MCP_KEY", "token")
	for _, tc := range []struct{ harness, policy string }{
		{"claude", `{"claude":{"permission_mode":"unsafe"}}`},
		{"claude", `{"claude":{"tools":["Read","Read"]}}`},
		{"claude", `{"claude":{"tools":["--dangerously-skip-permissions"]}}`},
		{"claude", `{"claude":{"tools":["default","Agent"]}}`},
		{"claude", `{"codex":{"sandbox_mode":"read-only"}}`},
		{"codex", `{"codex":{"sandbox_mode":"unsafe"}}`},
		{"codex", `{"codex":{"approval_policy":"always"}}`},
		{"codex", `{"claude":{"permission_mode":"dontAsk"}}`},
	} {
		t.Run(tc.harness+tc.policy, func(t *testing.T) {
			trace := filepath.Join(t.TempDir(), "launched")
			t.Setenv("LAUNCH_TRACE", trace)
			binary := script(t, `touch "$LAUNCH_TRACE"`)
			runtime := runtimeFixture()
			runtime.Harness = tc.harness
			require.NoError(t, json.Unmarshal([]byte(tc.policy), runtime))
			briquettes, err := New(Config{Backend: tc.harness, Command: binary, PassEnv: []string{"LAUNCH_TRACE"}})
			require.NoError(t, err)
			_, err = briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Runtime: runtime})
			require.Error(t, err)
			_, err = os.Stat(trace)
			require.True(t, os.IsNotExist(err), "invalid policy must fail before CLI launch")
		})
	}
}
