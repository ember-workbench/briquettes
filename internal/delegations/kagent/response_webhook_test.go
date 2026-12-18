package kagent

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/delegations"
)

func TestResponseWebhookUsesConfiguredOrigin(t *testing.T) {
	webhooks, err := NewResponseWebhooks("https://briquettes.example")
	require.NoError(t, err)
	require.Equal(t, "https://briquettes.example/api/work-items/item-1/delegations/request-1/responses", webhooks.URL("item-1", "request-1"))
}

func TestWebhookTaskSnapshotIsNativePayload(t *testing.T) {
	ref, ready, err := DecodeResponseWebhook([]byte(`{"task":{"id":"task-1","contextId":"session-1","status":{"state":"TASK_STATE_INPUT_REQUIRED","message":{"messageId":"question-1","role":"ROLE_AGENT","parts":[{"text":"Which branch?"}]}}}}`))
	require.NoError(t, err)
	require.True(t, ready)
	require.Equal(t, delegations.TaskRef{TaskID: "task-1", SessionID: "session-1"}, ref)
}
