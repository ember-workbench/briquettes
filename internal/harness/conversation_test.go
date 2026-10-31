package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResumeKeepsSchemaAndPolicy(t *testing.T) {
	for _, backend := range []string{"codex", "claude"} {
		t.Run(backend, func(t *testing.T) {
			const nativeID = "01900000-0000-7000-8000-000000000001"
			home := t.TempDir()
			history := filepath.Join(home, ".codex", "sessions", "rollout-"+nativeID+".jsonl")
			if backend == "claude" {
				history = filepath.Join(home, ".claude", "projects", "repo", nativeID+".jsonl")
			}
			require.NoError(t, os.MkdirAll(filepath.Dir(history), 0700))
			require.NoError(t, os.WriteFile(history, []byte("native history\n"), 0600))
			trace := filepath.Join(t.TempDir(), "args")
			t.Setenv("ARG_TRACE", trace)
			t.Setenv("RUNTIME_MODEL_KEY", "model-key")
			t.Setenv("RUNTIME_MCP_KEY", "tool-key")
			program := `printf '%s\n' "$@" > "$ARG_TRACE"
answer=''
while [ "$#" -gt 0 ]; do
 if [ "$1" = '--output-last-message' ]; then shift; answer=$1; fi
 shift
done
printf '%s\n' '{"type":"thread.started","thread_id":"01900000-0000-7000-8000-000000000001"}'
printf '%s' '{"answer":"done"}' > "$answer"
`
			if backend == "claude" {
				program = `printf '%s\n' "$@" > "$ARG_TRACE"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"01900000-0000-7000-8000-000000000001"}'
printf '%s\n' '{"type":"result","is_error":false,"structured_output":{"answer":"done"}}'
`
			}
			runtime := runtimeFixture()
			policy := `{"codex":{"approval_policy":"never","sandbox_mode":"read-only","multi_agent":false}}`
			if backend == "claude" {
				runtime.Harness = "claude"
				policy = `{"claude":{"permission_mode":"dontAsk","tools":[]}}`
			}
			require.NoError(t, json.Unmarshal([]byte(policy), runtime))
			briquettes, err := New(Config{
				Command: script(t, program),
				PassEnv: []string{"ARG_TRACE"},
			})
			require.NoError(t, err)
			observed := ""
			answer, err := briquettes.Run(context.Background(), Request{
				Runtime: runtime, Repo: t.TempDir(), SessionDir: home,
				ResumeID: nativeID, ResultSchema: []byte(`{"type":"object"}`),
				NativeSession: func(id string) error { observed = id; return nil },
			})
			require.NoError(t, err)
			require.JSONEq(t, `{"answer":"done"}`, answer)
			require.Equal(t, nativeID, observed)
			data, err := os.ReadFile(trace)
			require.NoError(t, err)
			args := string(data)
			require.NotContains(t, args, "--last")
			require.Contains(t, args, nativeID)
			if backend == "codex" {
				require.Contains(t, args, "exec\nresume\n")
				require.Contains(t, args, "sandbox_mode=\"read-only\"")
				require.Contains(t, args, "--output-schema\n")
			} else {
				require.Contains(t, args, "--resume\n"+nativeID)
				require.Contains(t, args, "--json-schema\n")
				require.Contains(t, args, "--permission-mode\ndontAsk\n")
				require.Contains(t, args, "--tools\n\n")
			}
		})
	}
}

func TestMissingNativeHistoryCannotStartFresh(t *testing.T) {
	for _, backend := range []string{"codex", "claude"} {
		t.Run(backend, func(t *testing.T) {
			trace := filepath.Join(t.TempDir(), "launched")
			t.Setenv("LAUNCH_TRACE", trace)
			briquettes, err := New(Config{
				Command: script(t, `touch "$LAUNCH_TRACE"`),
				PassEnv: []string{"LAUNCH_TRACE"},
			})
			require.NoError(t, err)
			_, err = briquettes.Run(context.Background(), Request{
				Repo: t.TempDir(), SessionDir: t.TempDir(),
				ResumeID: "01900000-0000-7000-8000-000000000001",
				Runtime:  testRuntime(t, backend),
			})
			require.ErrorContains(t, err, "native history")
			_, err = os.Stat(trace)
			require.True(t, os.IsNotExist(err))
		})
	}
}

func TestNativeIdentityIsRecordedAcrossOutputChunks(t *testing.T) {
	observed := ""
	output := &nativeIdentityOutput{
		backend: BackendCodex,
		record:  func(id string) error { observed = id; return nil },
	}
	for _, chunk := range []string{
		`{"type":"thread.started","thread_id":"01900000-0000-`,
		"7000-8000-000000000001\"}\n",
	} {
		_, err := output.Write([]byte(chunk))
		require.NoError(t, err)
	}
	require.NoError(t, output.err)
	require.Equal(t, "01900000-0000-7000-8000-000000000001", observed)
}

func TestNativeIdentityPersistenceFailureCancelsExecution(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	failure := errors.New("identity storage unavailable")
	output := &nativeIdentityOutput{
		backend: BackendCodex,
		record:  func(string) error { return failure },
		cancel:  cancel,
	}
	_, err := output.Write([]byte("{\"type\":\"thread.started\",\"thread_id\":\"01900000-0000-7000-8000-000000000001\"}\n"))
	require.NoError(t, err)
	require.ErrorIs(t, output.err, failure)
	require.ErrorIs(t, context.Cause(ctx), failure)
}
