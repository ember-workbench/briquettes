package a2a

import (
	"context"
	"iter"

	"github.com/a2aproject/a2a-go/a2a"
)

// unsupportedA2AMethods supplies explicit errors for protocol features beyond
// the service's submit/get/cancel operations. Explicit errors keep the advertised capability
// boundary honest; implementing the interface does not imply streaming or push.
type unsupportedA2AMethods struct{}

// OnListTasks reports that task listing is unsupported.
func (unsupportedA2AMethods) OnListTasks(context.Context, *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
	return nil, a2a.ErrUnsupportedOperation
}

// OnSendMessageStream reports that streaming message submission is unsupported.
func (unsupportedA2AMethods) OnSendMessageStream(context.Context, *a2a.MessageSendParams) iter.Seq2[a2a.Event, error] {
	return unsupportedStream
}

// OnResubscribeToTask reports that task stream resubscription is unsupported.
func (unsupportedA2AMethods) OnResubscribeToTask(context.Context, *a2a.TaskIDParams) iter.Seq2[a2a.Event, error] {
	return unsupportedStream
}

func unsupportedStream(yield func(a2a.Event, error) bool) {
	yield(nil, a2a.ErrUnsupportedOperation)
}

// OnGetTaskPushConfig reports that push-configuration lookup is unsupported.
func (unsupportedA2AMethods) OnGetTaskPushConfig(context.Context, *a2a.GetTaskPushConfigParams) (*a2a.TaskPushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

// OnListTaskPushConfig reports that push-configuration listing is unsupported.
func (unsupportedA2AMethods) OnListTaskPushConfig(context.Context, *a2a.ListTaskPushConfigParams) ([]*a2a.TaskPushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

// OnSetTaskPushConfig reports that push-configuration updates is unsupported.
func (unsupportedA2AMethods) OnSetTaskPushConfig(context.Context, *a2a.TaskPushConfig) (*a2a.TaskPushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

// OnDeleteTaskPushConfig reports that push-configuration deletion is unsupported.
func (unsupportedA2AMethods) OnDeleteTaskPushConfig(context.Context, *a2a.DeleteTaskPushConfigParams) error {
	return a2a.ErrPushNotificationNotSupported
}

// OnGetExtendedAgentCard reports that extended agent-card retrieval is unsupported.
func (unsupportedA2AMethods) OnGetExtendedAgentCard(context.Context) (*a2a.AgentCard, error) {
	return nil, a2a.ErrAuthenticatedExtendedCardNotConfigured
}
