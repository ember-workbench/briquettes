package conversations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

// Provider supplies bounded native session and agent operations. Observe owns
// observation only and must stop when its context or yield function fails.
type Provider interface {
	List(context.Context, string) (Collection, error)
	Create(context.Context, string, string) (Conversation, error)
	Session(context.Context, string) (Conversation, bool, error)
	History(context.Context, string, string) (History, error)
	Send(context.Context, string, SendRequest) (Message, error)
	Message(context.Context, string, string) (Message, error)
	Pending(context.Context, string) ([]Message, error)
	Observe(context.Context, string, string, func(Event) error) error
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

// Send submits once to a foreman, preserving the message identity for continuations.
// An error may represent uncertain acceptance and must not be blindly retried.
func (s *Service) Send(ctx context.Context, id string, r SendRequest, hints ...string) (Message, error) {
	if !workitems.ValidID(r.RequestID) || strings.TrimSpace(r.Text) == "" || len(r.Text) > TextLimit || (r.ReplyTo != "" && !workitems.ValidID(r.ReplyTo)) {
		return Message{}, workitems.ErrInvalid
	}
	if r.Answer != nil && (r.Answer.QuestionID == "" || len(r.Answer.QuestionID) > QuestionIDLimit || len(r.Answer.Answers) == 0 || len(r.Answer.Answers) > QuestionLimit) {
		return Message{}, workitems.ErrInvalid
	}
	c, err := s.resolve(ctx, id, hints...)
	if err != nil {
		return Message{}, err
	}
	if c.Role != RoleForeman {
		return Message{}, workitems.ErrInvalid
	}
	if r.ReplyTo == "" {
		pending, err := s.Provider.Pending(ctx, id)
		if err != nil {
			return Message{}, err
		}
		selected := ""
		for _, message := range pending {
			if r.Answer != nil {
				if message.Question == nil || message.Question.ID != r.Answer.QuestionID {
					continue
				}
			} else {
				if message.Status == StatusWorking || message.Status == StatusSubmitted {
					return Message{}, workitems.ErrInvalid
				}
				if message.Status != StatusInputRequired && message.Status != StatusAuthRequired {
					continue
				}
			}
			if selected != "" {
				return Message{}, workitems.ErrInvalid
			}
			selected = message.ID
		}
		if r.Answer != nil && selected == "" {
			return Message{}, workitems.ErrInvalid
		}
		r.ReplyTo = selected
	}
	if r.ReplyTo != "" {
		message, err := s.Provider.Message(ctx, id, r.ReplyTo)
		if err != nil {
			return Message{}, err
		}
		if message.ConversationID != id || message.ID != r.ReplyTo {
			return Message{}, workitems.ErrInvalid
		}
		if r.Answer != nil && (message.Status != StatusInputRequired || message.Question == nil || message.Question.ID != r.Answer.QuestionID) {
			return Message{}, workitems.ErrInvalid
		}
		if message.Question != nil && r.Answer == nil {
			return Message{}, workitems.ErrInvalid
		}
		switch message.Status {
		case StatusSubmitted, StatusWorking, StatusInputRequired, StatusAuthRequired:
		default:
			return Message{}, workitems.ErrInvalid
		}
	}
	return s.Provider.Send(ctx, id, r)
}

// Observe subscribes only to a message in an allowed conversation, until canceled.
func (s *Service) Observe(ctx context.Context, id, messageID string, yield func(Event) error, hints ...string) error {
	if err := s.CheckMessage(ctx, id, messageID, hints...); err != nil {
		return err
	}
	return s.Provider.Observe(ctx, id, messageID, yield)
}

// CheckMessage verifies that a message belongs to an allowed conversation.
func (s *Service) CheckMessage(ctx context.Context, id, messageID string, hints ...string) error {
	if !workitems.ValidID(messageID) {
		return workitems.ErrInvalid
	}
	if _, err := s.resolve(ctx, id, hints...); err != nil {
		return err
	}
	message, err := s.Provider.Message(ctx, id, messageID)
	if err != nil {
		return err
	}
	if message.ID != messageID || message.ConversationID != id {
		return workitems.ErrInvalid
	}
	return nil
}

// GetMessage returns canonical state for one message after checking conversation scope.
// It allows clients to open retained message references beyond loaded history pages.
func (s *Service) GetMessage(ctx context.Context, id, messageID string, hints ...string) (Message, error) {
	if !workitems.ValidID(messageID) {
		return Message{}, workitems.ErrInvalid
	}
	if _, err := s.resolve(ctx, id, hints...); err != nil {
		return Message{}, err
	}
	message, err := s.Provider.Message(ctx, id, messageID)
	if err != nil {
		return message, err
	}
	if message.ID != messageID || message.ConversationID != id {
		return Message{}, workitems.ErrInvalid
	}
	return message, nil
}
