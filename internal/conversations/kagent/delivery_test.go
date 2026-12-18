package kagent

import (
	"context"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/conversations"
	provider "github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/tests/fixtures/kagenttest"
)

func TestNoticeContinuesExistingConversation(t *testing.T) {
	calls := 0
	s := &kagenttest.Agent{SessionAgent: &apiv1.ResourceReference{Namespace: "team", Name: "foreman"}, Send: func(_ context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		calls++
		require.Equal(t, "team/foreman", r.Tenant)
		require.Equal(t, "owner", r.Message.ContextID)
		require.Equal(t, "system", r.Message.Metadata["briquettes/speaker"])
		require.True(t, r.Config.ReturnImmediately)
		require.Nil(t, r.Config.PushConfig)
		return &a2a.Task{ID: "notice", ContextID: r.Message.ContextID}, nil
	}}
	c := deliveryClient(t, s)
	err := c.SendForemanNotification(t.Context(), conversations.ForemanNotification{SessionID: "owner", MessageID: "event", Message: "Sandbox ready."})
	require.NoError(t, err)

	require.Equal(t, 1, calls)
	s.Send = func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		return &a2a.Task{ID: "notice", ContextID: "wrong"}, nil
	}
	err = c.SendForemanNotification(t.Context(), conversations.ForemanNotification{SessionID: "owner", Message: "Ready"})
	require.Error(t, err)
}

func TestActiveConversationRejectionIsRetryableForResponseNotices(t *testing.T) {
	controller := &kagenttest.Agent{SessionAgent: &apiv1.ResourceReference{Namespace: "team", Name: "foreman"}, Send: func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		return nil, a2a.NewError(a2a.ErrUnsupportedOperation, "resource conflict")
	}}
	client := deliveryClient(t, controller)
	err := client.SendForemanNotification(t.Context(), conversations.ForemanNotification{SessionID: "owner", MessageID: "notice-1", Message: "Response ready"})
	require.Error(t, err)
	require.True(t, client.NotificationRetryable(err))
	require.False(t, provider.NotAccepted(err))
	require.False(t, client.NotificationRetryable(a2a.NewError(a2a.ErrUnsupportedOperation, "not supported")))

	controller.Send = func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		return nil, status.Error(codes.Unavailable, "lost send response")
	}
	err = client.SendForemanNotification(t.Context(), conversations.ForemanNotification{SessionID: "owner", MessageID: "notice-1", Message: "Response ready"})
	require.Error(t, err)
	require.True(t, client.NotificationRetryable(err), "transport failures are replayable for the same opening message")
}

func deliveryClient(t *testing.T, agent *kagenttest.Agent) *Delivery {
	t.Helper()
	connections, err := provider.NewConnections(kagenttest.Serve(t, agent))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, connections.Close()) })
	return NewDelivery(connections.A2A())
}
