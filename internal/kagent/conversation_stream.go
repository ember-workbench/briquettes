package kagent

import (
	"context"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// Observe relays native task-change notifications. The caller reconciles content
// through canonical history reads; disconnecting only releases this subscription.
func (p *ConversationProvider) Observe(ctx context.Context, id, taskID string, yield func(conversations.Event) error) error {
	c, err := p.Client.gateway.A2A.ForSession(ctx, id)
	if err != nil {
		return conversationError(err)
	}
	defer c.Destroy()
	for event, err := range c.SubscribeToTask(ctx, &a2a.SubscribeToTaskRequest{ID: a2a.TaskID(taskID)}) {
		if err != nil {
			return conversationError(err)
		}
		var task, conversation, kind string
		switch e := event.(type) {
		case *a2a.Task:
			task = string(e.ID)
			conversation = e.ContextID
			kind = conversations.EventMessage
		case *a2a.TaskStatusUpdateEvent:
			task = string(e.TaskID)
			conversation = e.ContextID
			kind = conversations.EventStatus
		case *a2a.TaskArtifactUpdateEvent:
			task = string(e.TaskID)
			conversation = e.ContextID
			kind = conversations.EventArtifact
		default:
			continue
		}
		if task != taskID || conversation != id {
			return workitems.ErrUnavailable
		}
		if err := yield(conversations.Event{MessageID: task, Kind: kind}); err != nil {
			return err
		}
	}
	return nil
}
