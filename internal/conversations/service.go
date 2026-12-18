package conversations

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// Client reads optional bounded workspace views and session provenance.
type Client interface {
	Session(context.Context, string) (Conversation, error)
	History(context.Context, string, string) (History, error)
	TaskView(context.Context, string, string) (TaskView, error)
}

// Bindings resolves retained assignments independently of delivery history.
type Bindings interface {
	ListByWorkItem(context.Context, workitems.ID) ([]workitems.ConversationBinding, error)
	FindByContext(context.Context, string) (workitems.ConversationBinding, error)
}

// ContextID identifies a provider conversation.
type ContextID string

// ParseContextID validates the conversation reference at the provider boundary.
func ParseContextID(raw string) (ContextID, error) {
	if !workitems.ValidSessionID(raw) {
		return "", apperr.ErrInvalid
	}
	return ContextID(raw), nil
}

var taskIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// ValidTaskID checks native task references used in conversation paths.
func ValidTaskID(value string) bool { return taskIDPattern.MatchString(value) }

// Service validates user operations before invoking its caller-owned dependencies.
type Service struct {
	client   Client
	bindings Bindings
}

// NewService uses the supplied provider and retained work item bindings.
func NewService(client Client, bindings Bindings) *Service {
	return &Service{client: client, bindings: bindings}
}

// List returns the available conversations recorded on a work item.
func (s *Service) List(ctx context.Context, itemID workitems.ID) (Collection, error) {
	if !itemID.Valid() {
		return Collection{}, apperr.ErrInvalid
	}
	bindings, err := s.bindings.ListByWorkItem(ctx, itemID)
	if err != nil {
		return Collection{}, err
	}
	result := Collection{Items: []Conversation{}}
	for _, binding := range bindings {
		id := binding.SessionID
		conversation, err := s.client.Session(ctx, id)
		if errors.Is(err, apperr.ErrNotFound) {
			continue
		}
		if err != nil {
			return Collection{}, err
		}
		if conversation.ID != id {
			return Collection{}, apperr.ErrUnavailable
		}
		result.Items = append(result.Items, participant(conversation, binding))
	}
	return result, nil
}

func participant(c Conversation, b workitems.ConversationBinding) Conversation {
	c.WorkItemID, c.ExpertID, c.IsForeman = string(b.WorkItemID), b.ExpertID, b.IsForeman
	return c
}

func (s *Service) resolve(ctx context.Context, id ContextID, itemID workitems.ID) (Conversation, error) {
	raw := string(id)
	if !workitems.ValidSessionID(raw) {
		return Conversation{}, apperr.ErrInvalid
	}
	b, err := s.bindings.FindByContext(ctx, string(id))
	if err != nil {
		return Conversation{}, err
	}
	if b.SessionID != raw || itemID != "" && b.WorkItemID != itemID {
		return Conversation{}, apperr.ErrNotFound
	}
	c, err := s.client.Session(ctx, raw)
	if err != nil {
		return Conversation{}, err
	}
	if c.ID != raw {
		return Conversation{}, fmt.Errorf("conversation identity mismatch: %w", apperr.ErrUnavailable)
	}
	return participant(c, b), nil
}

// Get returns scoped conversation history; unrelated expert sessions are hidden.
func (s *Service) Get(ctx context.Context, id ContextID, token string, itemID workitems.ID) (Detail, error) {
	if len(token) > PageTokenLimit || !itemID.Valid() {
		return Detail{}, apperr.ErrInvalid
	}
	c, err := s.resolve(ctx, id, itemID)
	if err != nil {
		return Detail{}, err
	}
	h, err := s.client.History(ctx, string(id), token)
	return Detail{Conversation: c, History: h}, err
}

// GetTaskView returns a bounded presentation after checking context scope.
// It allows clients to open retained task references beyond loaded history pages.
func (s *Service) GetTaskView(ctx context.Context, id ContextID, taskID string, itemID workitems.ID) (TaskView, error) {
	if !ValidTaskID(taskID) || !itemID.Valid() {
		return TaskView{}, apperr.ErrInvalid
	}
	if _, err := s.resolve(ctx, id, itemID); err != nil {
		return TaskView{}, err
	}
	task, err := s.client.TaskView(ctx, string(id), taskID)
	if err != nil {
		return task, err
	}
	if task.ID != taskID || task.ContextID != string(id) {
		return TaskView{}, apperr.ErrInvalid
	}
	return task, nil
}

// AuthorizeContext validates context provenance and retained work-item membership.
// A write is permitted only for the work item’s Foreman.
func (s *Service) AuthorizeContext(ctx context.Context, id string, write bool) error {
	contextID, err := ParseContextID(id)
	if err != nil {
		return err
	}
	c, err := s.resolve(ctx, contextID, "")
	if err != nil {
		return err
	}
	if write && !c.IsForeman {
		return apperr.ErrInvalid
	}
	return nil
}
