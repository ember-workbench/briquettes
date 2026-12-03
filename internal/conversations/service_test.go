package conversations

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

type providerStub struct {
	question  *QuestionRequest
	foreman   bool
	sent      int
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
	return History{Messages: []Message{}}, nil
}
func (p *providerStub) Send(_ context.Context, id string, r SendRequest) (Message, error) {
	p.sent++
	return Message{ID: "task-1", ConversationID: id, Status: "working"}, nil
}
func (p *providerStub) Message(_ context.Context, id, task string) (Message, error) {
	return Message{ID: task, ConversationID: id, Status: "input_required", Question: p.question}, nil
}
func (p *providerStub) Observe(context.Context, string, string, func(Event) error) error { return nil }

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
	_, err = s.Send(context.Background(), "expert-1", SendRequest{RequestID: "message-1", Text: "bypass foreman"})
	require.ErrorIs(t, err, workitems.ErrInvalid)
	require.Zero(t, p.sent)
}
func TestForemanWithoutWorkItemAndScopedContinuation(t *testing.T) {
	p := &providerStub{foreman: true}
	s := Service{Provider: p, Items: itemStub{}}
	got, err := s.Get(context.Background(), "owner", "")
	require.NoError(t, err)
	require.Equal(t, "foreman", got.Role)
	require.Empty(t, got.WorkItemID)
	task, err := s.Send(context.Background(), "owner", SendRequest{RequestID: "message-1", Text: "continue", ReplyTo: "task-1"})
	require.NoError(t, err)
	require.Equal(t, "task-1", task.ID)
	p.sessionID = "other"
	_, err = s.Get(context.Background(), "owner", "")
	require.Error(t, err)
}
func TestRejectInvalidInputBeforeProviderSend(t *testing.T) {
	p := &providerStub{foreman: true}
	s := Service{Provider: p, Items: itemStub{}}
	for _, r := range []SendRequest{{Text: "hello"}, {RequestID: "message-1", Text: " "}, {RequestID: "../bad", Text: "hello"}} {
		_, err := s.Send(context.Background(), "owner", r)
		require.True(t, errors.Is(err, workitems.ErrInvalid))
	}
	require.Zero(t, p.sent)
}

func TestRecordedExpertCannotBecomeWritableWhenForemanBindingOverlaps(t *testing.T) {
	p := &providerStub{foreman: true}
	s := Service{Provider: p, Items: itemStub{items: []workitems.WorkItem{{ID: "item-1", Foreman: workitems.Foreman{SessionID: "owner"}, Experts: map[string]workitems.ExpertSession{"spec": {SessionID: "expert-1"}}}}}}
	_, err := s.Send(t.Context(), "expert-1", SendRequest{RequestID: "message-1", Text: "Bypass"})
	require.ErrorIs(t, err, workitems.ErrInvalid)
	require.Zero(t, p.sent)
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

func (p *providerStub) Pending(_ context.Context, id string) ([]Message, error) {
	if p.question != nil {
		return []Message{{ID: "task-1", ConversationID: id, Status: StatusInputRequired, Question: p.question}}, nil
	}
	return nil, nil
}

func TestQuestionAnswerDoesNotRequireClientToSelectProviderTask(t *testing.T) {
	p := &providerStub{foreman: true, question: &QuestionRequest{ID: "question-1", Questions: []Question{{Text: "Ship it?"}}}}
	s := Service{Provider: p, Items: itemStub{}}
	result, err := s.Send(t.Context(), "owner", SendRequest{RequestID: "message-1", Text: "Yes", Answer: &QuestionAnswer{QuestionID: "question-1", Answers: [][]string{{"Yes"}}}})
	require.NoError(t, err)
	require.Equal(t, "task-1", result.ID)
	require.Equal(t, 1, p.sent)
}
