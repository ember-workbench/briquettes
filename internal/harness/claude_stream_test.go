package harness

import (
	"context"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClaudeStreamsLongTranscriptAndKeepsOnlyTerminalResult(t *testing.T) {
	// A transcript can exceed the response bound even though every record is small.
	binary := script(t, `case " $* " in *" --output-format stream-json "*) ;; *) exit 40;; esac
case " $* " in *" --verbose "*) ;; *) exit 41;; esac
i=0
while [ "$i" -lt 18000 ]; do
 printf '{"type":"assistant","message":{"content":[{"type":"text","text":"%01024d"}]}}\n' 0
 i=$((i+1))
done
printf '%s' '{"type":"result","is_error":false,"structured_output":{"summary":"done"}}'
`)
	briquettes, err := New(Config{Command: binary})
	require.NoError(t, err)
	result, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), ResultSchema: []byte(`{"type":"object"}`), Runtime: testRuntime(t, "claude")})
	require.NoError(t, err)
	require.JSONEq(t, `{"summary":"done"}`, result)
}

func TestClaudeRequiresValidTerminalResult(t *testing.T) {
	for _, tc := range []struct{ name, output string }{
		{"assistant is not result", `{"type":"assistant","result":"not terminal"}`},
		{"missing", `{"type":"system","subtype":"init"}`},
		{"error", `{"type":"result","is_error":true,"result":"failed"}`},
		{"malformed", `{"type":"result","is_error":false,"result":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary := script(t, "cat <<'OUTPUT'\n"+tc.output+"\nOUTPUT\n")
			briquettes, _ := New(Config{Command: binary})
			_, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Runtime: testRuntime(t, "claude")})
			require.Error(t, err)
		})
	}
}

func TestClaudeResponseAcceptsFragmentedTerminalAndDrainsOversizedRecords(t *testing.T) {
	// Exercise the writer independently of pipe chunk sizes.
	response := &claudeResponse{}
	for _, part := range []string{"diagnostic\n{\"type\":\"res", "ult\",\"is_error\":false,\"result\":\"ok\"}\n"} {
		n, err := response.Write([]byte(part))
		require.NoError(t, err)
		require.Equal(t, len(part), n)
	}
	result, err := decodeClaudeResult(response.Bytes(), false)
	require.NoError(t, err)
	require.Equal(t, "ok", result)
	large := strings.Repeat("x", (16<<20)+1)
	response = &claudeResponse{}
	n, err := response.Write([]byte(large + "\n"))
	require.NoError(t, err)
	require.Equal(t, len(large)+1, n)
	_, err = decodeClaudeResult(response.Bytes(), false)
	require.Error(t, err)
}

func TestClaudeFinalResultSurvivesNonblockingOutputBurst(t *testing.T) {
	// CLI runtimes can exit successfully with pending nonblocking pipe writes.
	// A regular output file accepts the burst even when capture drains slowly.
	if os.Getenv("CLAUDE_BURST_PRODUCER") == "1" {
		_ = syscall.SetNonblock(syscall.Stdout, true)
		data := strings.Repeat("{\"type\":\"system\",\"subtype\":\"thinking_tokens\"}\n", 30000) + "{\"type\":\"result\",\"is_error\":false,\"structured_output\":{\"summary\":\"approved\"}}\n"
		_, _ = syscall.Write(syscall.Stdout, []byte(data))
		os.Exit(0)
	}
	t.Setenv("CLAUDE_BURST_PRODUCER", "1")
	binary := script(t, "exec '"+strings.ReplaceAll(os.Args[0], "'", "'\\''")+"' -test.run=^TestClaudeFinalResultSurvivesNonblockingOutputBurst$ -- \"$@\"\n")
	briquettes, err := New(Config{Command: binary, PassEnv: []string{"CLAUDE_BURST_PRODUCER"}})
	require.NoError(t, err)
	result, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), ResultSchema: []byte(`{"type":"object"}`), Runtime: testRuntime(t, "claude")})
	require.NoError(t, err)
	require.JSONEq(t, `{"summary":"approved"}`, result)
}
