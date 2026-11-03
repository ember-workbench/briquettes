package briquettescli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHumanOutputIsDefaultAndJSONIsExplicit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"execution_id":"e1","plan_id":"p1","state":"running","repository":"project","workflow":"report"}],"next_cursor":"17"}`))
	}))
	defer server.Close()
	for _, asJSON := range []bool{false, true} {
		var out bytes.Buffer
		args := []string{"execution", "list", "--url", server.URL}
		if asJSON {
			args = append(args, "--json")
		}
		_, err := runCLI(context.Background(), args, &out, &bytes.Buffer{})
		require.NoError(t, err)
		if asJSON {
			require.True(t, json.Valid(out.Bytes()))
		} else {
			require.False(t, json.Valid(out.Bytes()))
			require.Contains(t, out.String(), "EXECUTION")
			require.Contains(t, out.String(), "e1")
			require.Contains(t, out.String(), "running")
			require.Contains(t, out.String(), "--cursor 17")
		}
	}
}

func TestHumanAndJSONStreaming(t *testing.T) {
	frames := "event: execution-state\ndata: {\"execution\":{\"execution_id\":\"e1\",\"state\":\"running\"}}\n\nid: 18\nevent: agent-output\ndata: {\"cursor\":\"18\",\"source\":\"claude\",\"type\":\"message.completed\",\"session_id\":\"s1\",\"payload\":{\"item\":{\"text\":\"Investigating the check\"}}}\n\n"
	for _, asJSON := range []bool{false, true} {
		var out bytes.Buffer
		cursor, err := consumeSSE(strings.NewReader(frames), &out, asJSON)
		require.NoError(t, err)
		require.Equal(t, "18", cursor)
		if asJSON {
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			require.Len(t, lines, 2)
			for _, line := range lines {
				require.True(t, json.Valid([]byte(line)))
			}
		} else {
			require.Contains(t, out.String(), "Execution e1: running")
			require.Contains(t, out.String(), "Investigating the check")
			require.NotContains(t, out.String(), `"payload"`)
		}
	}
}

func TestStreamRejectsControlCharactersInOutputCursor(t *testing.T) {
	var out bytes.Buffer
	_, err := consumeSSE(strings.NewReader("id: \x1b]52;c;unsafe\nevent: agent-output\ndata: {}\n\n"), &out, false)
	require.ErrorContains(t, err, "invalid output cursor")
	require.NotContains(t, out.String(), "\x1b")
}
