// Package kagent adapts conversation history, notifications and native A2A operations.
package kagent

import (
	"context"
	"errors"
	"fmt"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/kagent-dev/kagent/go/api/client"

	"github.com/ember-workbench/briquettes/internal/conversations"
	provider "github.com/ember-workbench/briquettes/internal/kagent"
)

// conversationSpeakerKey records authorship independently of the A2A input role.
const conversationSpeakerKey = "briquettes/speaker"

// Delivery sends notices and cancels active requests in retained conversations.
type Delivery struct{ agents *client.A2AClient }

// NewDelivery borrows the caller's gateway client.
func NewDelivery(agents *client.A2AClient) *Delivery { return &Delivery{agents: agents} }

// NotificationRetryable reports whether an opening-message notice can be retried
// with the same ID and content. The SDK can map a lost send response to
// ErrInternalError. Kagent deduplicates opening messages by ID in the session.
func (c *Delivery) NotificationRetryable(err error) bool {
	return provider.DispatchBusy(err) || provider.Transient(err) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, a2a.ErrInternalError)
}

// SendForemanNotification submits a message into the supplied existing session, once.
// It returns after task acceptance, not after the foreman finishes its next turn.
// Authorship metadata identifies the input as a system notice in transcript reads.
func (c *Delivery) SendForemanNotification(ctx context.Context, r conversations.ForemanNotification) error {
	a, err := c.agents.ForSession(ctx, r.SessionID)
	if err != nil {
		return err
	}
	defer a.Destroy()
	m := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(r.Message))
	m.Metadata = map[string]any{conversationSpeakerKey: conversations.SpeakerSystem}
	m.ID = r.MessageID
	m.ContextID = r.SessionID
	v, err := a.SendMessage(ctx, &a2a.SendMessageRequest{Message: m, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	if err != nil {
		return err
	}
	task, ok := v.(*a2a.Task)
	if !ok || task.ID == "" || task.ContextID != r.SessionID {
		return fmt.Errorf("notification returned invalid conversation reference")
	}
	return nil
}
