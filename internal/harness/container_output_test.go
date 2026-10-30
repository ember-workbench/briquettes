package harness

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestContainerOutputWithoutHistory(t *testing.T) {
	for _, backend := range []string{"codex", "claude", "mock"} {
		t.Run(backend, func(t *testing.T) {
			binary := script(t, `answer=''
while [ "$#" -gt 0 ]; do
 if [ "$1" = '--output-last-message' ]; then shift; answer=$1; fi
 shift
done
printf '%s' '{"type":"result","is_error":false,"structured_output":{"summary":"report","report":"details"}}'
printf 'diagnostic\n' >&2
if [ -n "$answer" ]; then printf '%s' '{"summary":"report","report":"details"}' > "$answer"; fi
`)
			briquettes, err := New(Config{Backend: backend, APIKey: "test", Command: binary, MockResponse: func(Request) (string, error) { return `{"answer":"fixture"}`, nil }})
			require.NoError(t, err)
			var stdout, stderr bytes.Buffer
			_, err = briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Prompt: "task", ResultSchema: []byte(`{}`), Stdout: &stdout, Stderr: &stderr})
			require.NoError(t, err)
			require.NotEmpty(t, stdout.Bytes())
			if backend != "mock" {
				require.Equal(t, "diagnostic\n", stderr.String())
			}
		})
	}
}
