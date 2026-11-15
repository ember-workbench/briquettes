// Package coordination owns durable work-item state and expert conversation references.
package coordination

import (
	"context"
	"log/slog"

	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
)

// Remote supplies agent I/O without silently repeating uncertain sends.
// The composition root owns the implementation's connection lifetime.
type Remote interface {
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
