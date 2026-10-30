package a2a

import (
	"testing"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/stretchr/testify/require"
)

func TestA2ARejectsNullWorkflowInput(t *testing.T) {
	message := a2a.NewMessage(a2a.MessageRoleUser)
	message.ID = "null-input"
	_, err := executionFromMessage(&a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"repository": "project", "workflow": "report-fixture", "inputs": map[string]any{"task_title": nil}}}})
	require.ErrorIs(t, err, a2a.ErrInvalidParams)
}
