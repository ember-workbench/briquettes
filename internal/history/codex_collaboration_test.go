package history

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCodexCollaborationWaitAppearsAsToolActivity(t *testing.T) {
	for _, tc := range []struct {
		name, raw, eventType, payload string
	}{
		{
			name:      "started",
			raw:       `{"type":"item.started","item":{"id":"wait-1","type":"collab_tool_call","tool":"wait","prompt":null,"status":"in_progress","agents_states":{},"sender_thread_id":"parent","receiver_thread_ids":["child"]}}`,
			eventType: "tool.started",
			payload:   `{"item":{"id":"wait-1","name":"wait","input":{"prompt":null,"sender_thread_id":"parent","receiver_thread_ids":["child"]},"output":{},"is_error":false,"status":"in_progress"}}`,
		},
		{
			name:      "completed",
			raw:       `{"type":"item.completed","item":{"id":"wait-1","type":"collab_tool_call","tool":"wait","prompt":null,"status":"completed","agents_states":{},"sender_thread_id":"parent","receiver_thread_ids":["child"]}}`,
			eventType: "tool.completed",
			payload:   `{"item":{"id":"wait-1","name":"wait","input":{"prompt":null,"sender_thread_id":"parent","receiver_thread_ids":["child"]},"output":{},"is_error":false,"status":"completed"}}`,
		},
		{
			name:      "failed",
			raw:       `{"type":"item.completed","item":{"id":"wait-1","type":"collab_tool_call","tool":"wait","prompt":null,"status":"failed","agents_states":{},"sender_thread_id":"parent","receiver_thread_ids":["child"]}}`,
			eventType: "tool.completed",
			payload:   `{"item":{"id":"wait-1","name":"wait","input":{"prompt":null,"sender_thread_id":"parent","receiver_thread_ids":["child"]},"output":{},"is_error":true,"status":"failed"}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := (CodexTransformer{}).Transform(context.Background(), Record{Format: "codex.exec.jsonl", FormatVersion: "0.162.1"}, []byte(tc.raw))
			require.NoError(t, err)
			require.Len(t, result.Events, 1)
			require.Equal(t, tc.eventType, result.Events[0].Type)
			require.JSONEq(t, tc.payload, string(result.Events[0].Payload))
		})
	}
}
