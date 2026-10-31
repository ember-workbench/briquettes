package harness

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRuntimeSelectsNativeHarnessPerActivity(t *testing.T) {
	t.Setenv("RUNTIME_MODEL_KEY", "model-key")
	directory := t.TempDir()
	binaries := t.TempDir()
	codex := `#!/bin/sh
set -eu
test "$RUNTIME_MODEL_KEY" = model-key
grep -q 'model = "coding-model"' "$CODEX_HOME/config.toml"
printf 'implemented' > shared-file
answer=''
while [ "$#" -gt 0 ]; do
 if [ "$1" = '--output-last-message' ]; then shift; answer=$1; fi
 shift
done
printf 'codex-completed' > "$answer"
`
	claude := `#!/bin/sh
set -eu
test "$(cat shared-file)" = implemented
test "$ANTHROPIC_AUTH_TOKEN" = model-key
test "${RUNTIME_MODEL_KEY-unset}" = unset
printf '%s\n' "$@" > claude-arguments
printf '%s\n' '{"type":"result","is_error":false,"structured_output":{"review":"approved"}}'
`
	require.NoError(t, os.WriteFile(filepath.Join(binaries, "codex"), []byte(codex), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(binaries, "claude"), []byte(claude), 0700))
	t.Setenv("PATH", binaries+string(os.PathListSeparator)+os.Getenv("PATH"))
	briquettes, err := New(Config{})
	require.NoError(t, err)
	for _, tc := range []struct{ harness, model, want string }{
		{"codex", "coding-model", "codex-completed"},
		{"claude", "review-model", `{"review":"approved"}`},
	} {
		runtime := runtimeFixture()
		runtime.Harness, runtime.Model = tc.harness, tc.model
		runtime.MCPServers = nil
		answer, err := briquettes.Run(context.Background(), Request{
			Runtime: runtime, Repo: directory, Prompt: "Complete this task.",
			ResultSchema: []byte(`{"type":"object"}`),
		})
		require.NoError(t, err)
		require.Equal(t, tc.want, answer)
	}
	args, err := os.ReadFile(filepath.Join(directory, "claude-arguments"))
	require.NoError(t, err)
	require.Contains(t, string(args), "--model\nreview-model\n")
	require.Contains(t, string(args), "--json-schema\n{\"type\":\"object\"}\n")
	require.Empty(t, briquettes.config.Backend, "activity selection cannot mutate the shared briquettes")
}
