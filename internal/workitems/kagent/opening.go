package kagent

import (
	"context"
	"errors"
	"fmt"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/kagent-dev/kagent/go/api/client"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// Opening sends the first user message to an assigned Foreman session.
type Opening struct{ agents *client.A2AClient }

// NewOpening borrows the caller's A2A client.
func NewOpening(agents *client.A2AClient) *Opening { return &Opening{agents: agents} }

// SendOpening waits for task acceptance and verifies the returned session.
func (o *Opening) SendOpening(ctx context.Context, opening workitems.OpeningMessage) error {
	agent, err := o.agents.ForSession(ctx, opening.SessionID)
	if err != nil {
		return err
	}
	defer agent.Destroy()
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(opening.Text))
	message.ID = opening.MessageID
	message.ContextID = opening.SessionID
	result, err := agent.SendMessage(ctx, &a2a.SendMessageRequest{
		Message: message,
		Config:  &a2a.SendMessageConfig{ReturnImmediately: true},
	})
	if err != nil {
		if errors.Is(err, a2a.ErrInvalidRequest) || errors.Is(err, a2a.ErrInvalidParams) ||
			errors.Is(err, a2a.ErrUnauthorized) || errors.Is(err, a2a.ErrUnauthenticated) {
			return apperr.ErrInvalid
		}
		return err
	}
	task, ok := result.(*a2a.Task)
	if !ok || task == nil || task.ID == "" || task.ContextID != opening.SessionID {
		return fmt.Errorf("invalid opening task reference: %w", apperr.ErrInvalid)
	}
	if task.Status.State == a2a.TaskStateRejected {
		return fmt.Errorf("opening task rejected: %w", apperr.ErrInvalid)
	}
	return nil
}
