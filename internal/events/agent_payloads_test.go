package events

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCodexCanonicalPayloads(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"message", `{"type":"item.completed","item":{"id":"m","type":"agent_message","text":"hello","provider_extra":true}}`, `{"item":{"id":"m","text":"hello"}}`},
		{"command", `{"type":"item.completed","item":{"id":"c","type":"command_execution","command":"go test","aggregated_output":"ok","exit_code":0,"status":"completed"}}`, `{"item":{"id":"c","command":"go test","output":"ok","exit_code":0,"status":"completed"}}`},
		{"tool", `{"type":"item.completed","item":{"id":"t","type":"mcp_tool_call","server":"trollee","tool":"ListIssues","arguments":{"revision":9007199254740993},"result":{"content":[{"type":"text","text":"done"}]},"status":"completed"}}`, `{"item":{"id":"t","name":"trollee/ListIssues","input":{"revision":9007199254740993},"output":{"content":[{"type":"text","text":"done"}]},"is_error":false,"status":"completed"}}`},
		{"files", `{"type":"item.completed","item":{"id":"f","type":"file_change","changes":[{"path":"main.go","kind":"update"}],"status":"completed"}}`, `{"item":{"id":"f","changes":[{"path":"main.go","kind":"update"}],"status":"completed"}}`},
		{"reasoning", `{"type":"item.completed","item":{"id":"r","type":"reasoning","text":"checking"}}`, `{"item":{"id":"r","text":"checking"}}`},
		{"search", `{"type":"item.completed","item":{"id":"s","type":"web_search","query":"docs"}}`, `{"item":{"id":"s","query":"docs"}}`},
		{"plan", `{"type":"item.completed","item":{"id":"p","type":"todo_list","items":[{"text":"test","completed":true}]}}`, `{"item":{"id":"p","items":[{"text":"test","completed":true}]}}`},
		{"error", `{"type":"error","message":"closed"}`, `{"message":"closed"}`},
		{"failed turn", `{"type":"turn.failed","error":{"message":"unavailable"}}`, `{"message":"unavailable"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := (CodexTransformer{}).Transform(context.Background(), Record{Format: "codex.exec.jsonl", FormatVersion: "0.162.1"}, []byte(tc.raw))
			require.NoError(t, err)
			require.Len(t, result.Events, 1)
			require.JSONEq(t, tc.want, string(result.Events[0].Payload))
		})
	}
}
