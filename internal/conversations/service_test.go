package conversations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

type providerStub struct {
	question  *QuestionRequest
	foreman   bool
	sessionID string
}

func (p *providerStub) List(context.Context, string) (Collection, error) {
	return Collection{Items: []Conversation{{ID: "owner", Name: "Planning"}}}, nil
}
func (p *providerStub) Create(context.Context, string, string) (Conversation, error) {
	return Conversation{ID: "owner"}, nil
}
func (p *providerStub) Session(_ context.Context, id string) (Conversation, bool, error) {
	if p.sessionID != "" {
		id = p.sessionID
	}
	return Conversation{ID: id}, p.foreman, nil
}
func (p *providerStub) History(context.Context, string, string) (History, error) {
	return History{Tasks: []TaskView{}}, nil
}
func (p *providerStub) TaskView(_ context.Context, id, task string) (TaskView, error) {
	return TaskView{ID: task, ContextID: id, Status: "input_required", Question: p.question}, nil
}

type itemStub struct{ items []workitems.WorkItem }

func (s itemStub) FindWorkItems(context.Context) ([]workitems.WorkItem, error) { return s.items, nil }

func TestExpertReadRequiresRetainedRelationship(t *testing.T) {
	p := &providerStub{}
	s := Service{Provider: p, Items: itemStub{}}
	_, err := s.Get(context.Background(), "expert-1", "")
	require.ErrorIs(t, err, workitems.ErrNotFound)
	s.Items = itemStub{items: []workitems.WorkItem{{ID: "item-1", Foreman: workitems.Foreman{SessionID: "owner"}, Experts: map[string]workitems.ExpertSession{"spec": {SessionID: "expert-1"}}}}}
	got, err := s.Get(context.Background(), "expert-1", "")
	require.NoError(t, err)
	require.Equal(t, "spec", got.Role)
	require.Equal(t, "item-1", got.WorkItemID)
	err = s.AuthorizeContext(t.Context(), "expert-1", true)
	require.ErrorIs(t, err, workitems.ErrInvalid)
}
func TestForemanWithoutWorkItemAndScopedContinuation(t *testing.T) {
	p := &providerStub{foreman: true}
	s := Service{Provider: p, Items: itemStub{}}
	got, err := s.Get(context.Background(), "owner", "")
	require.NoError(t, err)
	require.Equal(t, "foreman", got.Role)
	require.Empty(t, got.WorkItemID)
	require.NoError(t, s.AuthorizeContext(t.Context(), "owner", true))
	p.sessionID = "other"
	_, err = s.Get(context.Background(), "owner", "")
	require.Error(t, err)
}
func TestRecordedExpertCannotBecomeWritableWhenForemanBindingOverlaps(t *testing.T) {
	p := &providerStub{foreman: true}
	s := Service{Provider: p, Items: itemStub{items: []workitems.WorkItem{{ID: "item-1", Foreman: workitems.Foreman{SessionID: "owner"}, Experts: map[string]workitems.ExpertSession{"spec": {SessionID: "expert-1"}}}}}}
	err := s.AuthorizeContext(t.Context(), "expert-1", true)
	require.ErrorIs(t, err, workitems.ErrInvalid)
}

func (s itemStub) FindConversationWorkItem(_ context.Context, id string) (workitems.WorkItem, error) {
	for _, item := range s.items {
		if item.Foreman.SessionID == id {
			return item, nil
		}
		for _, expert := range item.Experts {
			if expert.SessionID == id {
				return item, nil
			}
		}
	}
	return workitems.WorkItem{}, workitems.ErrNotFound
}

func (s itemStub) GetWorkItem(_ context.Context, id string) (workitems.WorkItem, error) {
	for _, item := range s.items {
		if item.ID == id {
			return item, nil
		}
	}
	return workitems.WorkItem{}, workitems.ErrNotFound
}
