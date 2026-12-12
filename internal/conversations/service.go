package conversations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

// Provider supplies optional bounded workspace views and session provenance.
type Provider interface {
	List(context.Context, string) (Collection, error)
	Create(context.Context, string, string) (Conversation, error)
	Session(context.Context, string) (Conversation, bool, error)
	History(context.Context, string, string) (History, error)
	TaskView(context.Context, string, string) (TaskView, error)
}

// ItemReader resolves authoritative foreman/expert relationships.
type ItemReader interface {
	FindConversationWorkItem(context.Context, string) (workitems.WorkItem, error)
	GetWorkItem(context.Context, string) (workitems.WorkItem, error)
}

// Service validates operator operations before invoking its caller-owned dependencies.
type Service struct {
	Provider Provider
	Items    ItemReader
}

// List returns a bounded page of configured foreman conversations.
func (s *Service) List(ctx context.Context, token string) (Collection, error) {
	if len(token) > PageTokenLimit {
		return Collection{}, workitems.ErrInvalid
	}
	return s.Provider.List(ctx, token)
}

// Create creates a named foreman conversation using a stable request identifier.
func (s *Service) Create(ctx context.Context, id, name string) (Conversation, error) {
	if !workitems.ValidID(id) || len(name) > NameLimit {
		return Conversation{}, workitems.ErrInvalid
	}
	return s.Provider.Create(ctx, id, strings.TrimSpace(name))
}
func (s *Service) resolve(ctx context.Context, id string, hints ...string) (Conversation, error) {
	if !workitems.ValidID(id) {
		return Conversation{}, workitems.ErrInvalid
	}
	conversation, foreman, err := s.Provider.Session(ctx, id)
	if err != nil {
		return conversation, err
	}
	if conversation.ID != id {
		return conversation, fmt.Errorf("conversation identity mismatch: %w", workitems.ErrUnavailable)
	}
	if len(hints) > 1 {
		return conversation, workitems.ErrInvalid
	}
	hint := ""
	if len(hints) == 1 {
		hint = hints[0]
	}
	var item workitems.WorkItem
	if hint != "" {
		if !workitems.ValidID(hint) {
			return conversation, workitems.ErrInvalid
		}
		item, err = s.Items.GetWorkItem(ctx, hint)
	} else {
		item, err = s.Items.FindConversationWorkItem(ctx, id)
	}
	if err != nil && !errors.Is(err, workitems.ErrNotFound) {
		return conversation, err
	}
	if err == nil {
		// Retained expert membership wins over a changed/shared provider binding.
		for role, expert := range item.Experts {
			if expert.SessionID == id {
				conversation.Role = role
				conversation.WorkItemID = item.ID
				return conversation, nil
			}
		}
		if foreman && item.Foreman.SessionID == id {
			conversation.Role = RoleForeman
			conversation.WorkItemID = item.ID
			return conversation, nil
		}
	}

	if hint != "" {
		if err != nil {
			return conversation, err
		}
		return conversation, workitems.ErrNotFound
	}
	if foreman {
		conversation.Role = RoleForeman
		return conversation, nil
	}
	return conversation, workitems.ErrNotFound
}

// Get returns scoped conversation history; unrelated expert sessions are hidden.
func (s *Service) Get(ctx context.Context, id, token string, hints ...string) (Detail, error) {
	if len(token) > PageTokenLimit {
		return Detail{}, workitems.ErrInvalid
	}
	c, err := s.resolve(ctx, id, hints...)
	if err != nil {
		return Detail{}, err
	}
	h, err := s.Provider.History(ctx, id, token)
	return Detail{Conversation: c, History: h}, err
}

// GetTaskView returns a bounded presentation after checking context scope.
// It allows clients to open retained task references beyond loaded history pages.
func (s *Service) GetTaskView(ctx context.Context, id, taskID string, hints ...string) (TaskView, error) {
	if !workitems.ValidID(taskID) {
		return TaskView{}, workitems.ErrInvalid
	}
	if _, err := s.resolve(ctx, id, hints...); err != nil {
		return TaskView{}, err
	}
	task, err := s.Provider.TaskView(ctx, id, taskID)
	if err != nil {
		return task, err
	}
	if task.ID != taskID || task.ContextID != id {
		return TaskView{}, workitems.ErrInvalid
	}
	return task, nil
}

// AuthorizeContext validates context provenance and retained work-item membership.
// A write is permitted only for a configured foreman, never a retained expert.
func (s *Service) AuthorizeContext(ctx context.Context, id string, write bool) error {
	c, err := s.resolve(ctx, id)
	if err != nil {
		return err
	}
	if write && c.Role != RoleForeman {
		return workitems.ErrInvalid
	}
	return nil
}
