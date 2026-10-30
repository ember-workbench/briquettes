package harness

import (
	"context"
	"strings"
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
	briquettes, err := New(Config{Backend: "claude", Command: binary, APIKey: "test", KeyVariable: "ANTHROPIC_API_KEY"})
	require.NoError(t, err)
	result, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), ResultSchema: []byte(`{"type":"object"}`)})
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
			briquettes, _ := New(Config{Backend: "claude", Command: binary, APIKey: "test", KeyVariable: "ANTHROPIC_API_KEY"})
			_, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir()})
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
