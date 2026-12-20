package conversations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type clientStub struct {
	question  *QuestionRequest
	sessionID string
}

func (p *clientStub) Session(_ context.Context, id string) (Conversation, error) {
	if p.sessionID != "" {
		id = p.sessionID
	}
	return Conversation{ID: id}, nil
}
func (p *clientStub) History(context.Context, string, string) (History, error) {
	return History{Tasks: []TaskView{}}, nil
}
func (p *clientStub) TaskView(_ context.Context, id, task string) (TaskView, error) {
	return TaskView{ID: task, ContextID: id, Status: "input_required", Question: p.question}, nil
}

type itemStub struct{ items []workitems.Detail }

func (s itemStub) FindWorkItems(context.Context) ([]workitems.Detail, error) { return s.items, nil }

func TestExpertReadRequiresRetainedRelationship(t *testing.T) {
	p := &clientStub{}
	s := NewService(p, itemStub{})
	_, err := s.Get(context.Background(), "expert-1", "", "item-1")
	require.ErrorIs(t, err, apperr.ErrNotFound)
	s = NewService(p, itemStub{items: []workitems.Detail{{ID: "item-1", Foreman: workitems.ForemanView{SessionID: "owner"}, Experts: map[string]workitems.ExpertSession{"spec": {SessionID: "expert-1"}}}}})
	got, err := s.Get(context.Background(), "expert-1", "", "item-1")
	require.NoError(t, err)
	require.Equal(t, "spec", got.ExpertID)
	require.Equal(t, "item-1", got.WorkItemID)
	err = s.AuthorizeContext(t.Context(), "expert-1", true)
	require.ErrorIs(t, err, apperr.ErrInvalid)
}
func TestUnlinkedConversationCannotBeWritten(t *testing.T) {
	p := &clientStub{}
	s := NewService(p, itemStub{})
	_, err := s.Get(context.Background(), "owner", "", "")
	require.ErrorIs(t, err, apperr.ErrInvalid)
	require.ErrorIs(t, s.AuthorizeContext(t.Context(), "owner", true), apperr.ErrNotFound)
	p.sessionID = "other"
	_, err = s.Get(context.Background(), "owner", "", "")
	require.Error(t, err)
}
func TestRecordedExpertCannotBecomeWritableWhenForemanBindingOverlaps(t *testing.T) {
	p := &clientStub{}
	s := NewService(p, itemStub{items: []workitems.Detail{{ID: "item-1", Foreman: workitems.ForemanView{SessionID: "owner"}, Experts: map[string]workitems.ExpertSession{"spec": {SessionID: "expert-1"}}}}})
	err := s.AuthorizeContext(t.Context(), "expert-1", true)
	require.ErrorIs(t, err, apperr.ErrInvalid)
}

func (s itemStub) ListByWorkItem(_ context.Context, id workitems.ID) ([]workitems.ConversationBinding, error) {
	for _, item := range s.items {
		if item.ID != string(id) {
			continue
		}
		bindings := []workitems.ConversationBinding{{WorkItemID: id, Session: workitems.Session{ExpertID: item.Foreman.ExpertID, SessionID: item.Foreman.SessionID}, IsForeman: true}}
		for name, expert := range item.Experts {
			bindings = append(bindings, workitems.ConversationBinding{WorkItemID: id, Session: workitems.Session{ExpertID: name, SessionID: expert.SessionID}})
		}
		return bindings, nil
	}
	return nil, apperr.ErrNotFound
}
func (s itemStub) FindByContext(ctx context.Context, session string) (workitems.ConversationBinding, error) {
	for _, item := range s.items {
		bs, err := s.ListByWorkItem(ctx, workitems.ID(item.ID))
		if err != nil {
			return workitems.ConversationBinding{}, err
		}
		for _, b := range bs {
			if b.SessionID == session {
				return b, nil
			}
		}
	}
	return workitems.ConversationBinding{}, apperr.ErrNotFound
}

func TestConversationWritesFollowTheAssignedForeman(t *testing.T) {
	item := workitems.Detail{
		ID:      "work",
		Foreman: workitems.ForemanView{ExpertID: "lead", SessionID: "owner"},
		Experts: map[string]workitems.ExpertSession{"foreman": {SessionID: "delegate"}},
	}
	s := NewService(&clientStub{}, itemStub{items: []workitems.Detail{item}})
	require.NoError(t, s.AuthorizeContext(t.Context(), "owner", true))
	require.ErrorIs(t, s.AuthorizeContext(t.Context(), "delegate", true), apperr.ErrInvalid)
	detail, err := s.Get(t.Context(), "delegate", "", "work")
	require.NoError(t, err)
	require.False(t, detail.IsForeman)
	require.Equal(t, "foreman", detail.ExpertID)
}
