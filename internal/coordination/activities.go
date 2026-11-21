// Package coordination owns durable work-item state and expert conversation references.
package coordination

import (
	"context"
	"log/slog"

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
}

// Activities performs dispatch I/O outside deterministic workflow execution.
type Activities struct{ Remote Remote }

// Send dispatches once. Temporal records accepted task/session references so
// workflow replay does not resend a successfully recorded activity.
func (a *Activities) Send(ctx context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, r.WorkItemID), slog.String("message_id", r.MessageID))
	return a.Remote.Send(ctx, r)
}

// CreateExpertSession establishes an expert conversation before it can call scoped tools.
func (a *Activities) CreateExpertSession(ctx context.Context, target config.AgentRef, requestID string) (string, error) {
	return a.Remote.CreateExpertSession(ctx, target, requestID)
}
