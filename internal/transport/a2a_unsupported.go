package transport

import (
	"context"
	"iter"

	"github.com/a2aproject/a2a-go/a2a"
)

// The SDK's RequestHandler covers the full protocol. This example deliberately
// supports submit/get/cancel only. Explicit errors keep the advertised capability
// boundary honest; implementing the interface does not imply streaming or push.
type unsupportedA2AMethods struct{}

func (unsupportedA2AMethods) OnListTasks(context.Context, *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
	return nil, a2a.ErrUnsupportedOperation
}

func (unsupportedA2AMethods) OnSendMessageStream(context.Context, *a2a.MessageSendParams) iter.Seq2[a2a.Event, error] {
	return unsupportedStream
}

func (unsupportedA2AMethods) OnResubscribeToTask(context.Context, *a2a.TaskIDParams) iter.Seq2[a2a.Event, error] {
	return unsupportedStream
}

func unsupportedStream(yield func(a2a.Event, error) bool) {
	yield(nil, a2a.ErrUnsupportedOperation)
}

func (unsupportedA2AMethods) OnGetTaskPushConfig(context.Context, *a2a.GetTaskPushConfigParams) (*a2a.TaskPushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

func (unsupportedA2AMethods) OnListTaskPushConfig(context.Context, *a2a.ListTaskPushConfigParams) ([]*a2a.TaskPushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

func (unsupportedA2AMethods) OnSetTaskPushConfig(context.Context, *a2a.TaskPushConfig) (*a2a.TaskPushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

func (unsupportedA2AMethods) OnDeleteTaskPushConfig(context.Context, *a2a.DeleteTaskPushConfigParams) error {
	return a2a.ErrPushNotificationNotSupported
}

func (unsupportedA2AMethods) OnGetExtendedAgentCard(context.Context) (*a2a.AgentCard, error) {
	return nil, a2a.ErrAuthenticatedExtendedCardNotConfigured
}
