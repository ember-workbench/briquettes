// Package coordination owns durable work-item state and expert conversation references.
package coordination

import (
	"context"
	"log/slog"

	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
)

// Remote supplies agent I/O without silently repeating uncertain sends.
// The composition root owns the implementation's connection lifetime.
type Remote interface {
	CreateExpertSession(context.Context, config.AgentRef, string) (string, error)
	NotifyConversation(context.Context, kagent.ConversationNotice) (kagent.TaskRef, error)
	Send(context.Context, kagent.SendRequest) (kagent.TaskRef, error)
	Task(context.Context, kagent.TaskRequest) (kagent.TaskSnapshot, error)
	CancelRequests(context.Context, string, string) error
}

// Activities performs dispatch I/O outside deterministic workflow execution.
type Activities struct {
	Remote   Remote
	Webhooks *kagent.ResponseWebhooks
}

// Send dispatches once. Temporal records accepted task/session references so
// workflow replay does not resend a successfully recorded activity.
func (a *Activities) Send(ctx context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, r.WorkItemID), slog.String("message_id", r.MessageID))
	if a.Webhooks != nil {
		requestID := r.RequestID
		if requestID == "" {
			requestID = r.MessageID
		}
		r.ResponseWebhookURL = a.Webhooks.URL(r.WorkItemID, requestID)
	}
	ref, err := a.Remote.Send(ctx, r)
	switch {
	case kagent.DispatchBusy(err):
		return ref, temporal.NewNonRetryableApplicationError("expert conversation could not accept the request", conversationNotAccepted, err)
	case kagent.DispatchRejected(err):
		return ref, temporal.NewNonRetryableApplicationError("expert request rejected", expertDispatchRejected, err)
	default:
		return ref, err
	}
}

// CreateExpertSession establishes an expert conversation before it can call scoped tools.
func (a *Activities) CreateExpertSession(ctx context.Context, target config.AgentRef, requestID string) (string, error) {
	return a.Remote.CreateExpertSession(ctx, target, requestID)
}

// DeliverResponseNotice opens a foreman turn with a stable message ID.
// Retryable dispatch failures leave delivery pending in Temporal.
func (a *Activities) DeliverResponseNotice(ctx context.Context, r kagent.ConversationNotice) (kagent.TaskRef, error) {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, r.WorkItemID), slog.String("session_id", r.SessionID))
	ref, err := a.Remote.NotifyConversation(ctx, r)
	if err != nil && !kagent.NoticeRetryable(err) {
		return ref, temporal.NewNonRetryableApplicationError("response notice could not be sent", responseNoticeRejected, err)
	}
	return ref, err
}

// CancelRequests requests cancellation of active requests in a retained
// work-item conversation. The provider adapter checks execution state so
// completed requests and activity retries are safe.
func (a *Activities) CancelRequests(ctx context.Context, workItemID, conversationID string) error {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, workItemID), slog.String("conversation_id", conversationID))
	return a.Remote.CancelRequests(ctx, workItemID, conversationID)
}
