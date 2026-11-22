package kagent

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResponseWebhookUsesConfiguredOrigin(t *testing.T) {
	webhooks, err := NewResponseWebhooks("https://briquettes.example")
	require.NoError(t, err)
	require.Equal(t, "https://briquettes.example/api/work-items/item-1/requests/request-1/responses", webhooks.URL("item-1", "request-1"))
}
