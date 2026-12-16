package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/conversations"
)

type conversationProvider struct{}

func (conversationProvider) List(context.Context, string) (conversations.Collection, error) {
	return conversations.Collection{Items: []conversations.Conversation{{ID: "foreman-1", Name: "Ship a fix", Role: "foreman"}}}, nil
}
func (conversationProvider) Create(context.Context, string, string) (conversations.Conversation, error) {
	return conversations.Conversation{ID: "foreman-1", Name: "Ship a fix", Role: "foreman"}, nil
}
func (conversationProvider) Session(_ context.Context, id string) (conversations.Conversation, bool, error) {
	return conversations.Conversation{ID: id, Name: "Ship a fix"}, true, nil
}
func (conversationProvider) History(context.Context, string, string) (conversations.History, error) {
	return conversations.History{Tasks: []conversations.TaskView{}}, nil
}
func (conversationProvider) TaskView(_ context.Context, id, task string) (conversations.TaskView, error) {
	return conversations.TaskView{ID: task, ContextID: id, Status: "working", Entries: []conversations.Entry{}}, nil
}

func TestConversationHTTPContract(t *testing.T) {
	items := &fakeService{}
	h, err := newFixture(items, http.NotFoundHandler(), Options{Conversations: &conversations.Service{Provider: conversationProvider{}, Items: items}})
	require.NoError(t, err)
	for _, tc := range []struct {
		method, path, body string
		status             int
		contains           string
	}{
		{"GET", "/api/conversations", "", 200, `"foreman-1"`},
		{"POST", "/api/conversations", `{"request_id":"request-1","name":"Ship a fix"}`, 201, `"foreman-1"`},
		{"GET", "/api/conversations/foreman-1", "", 200, `"tasks":[]`},
		{"GET", "/api/conversations/foreman-1/tasks/task-1/view", "", 200, `"context_id":"foreman-1"`},
		{"GET", "/api/conversations/foreman-1/messages/task-1", "", 404, `"not_found"`},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.status != 404 {
				require.Contains(t, w.Body.String(), tc.contains)
			}
		})
	}
}

type cancelStub struct{ id string }

func (c *cancelStub) CancelWorkItem(_ context.Context, id string) error { c.id = id; return nil }
func TestCancellationHTTPReportsRequestedNotStopped(t *testing.T) {
	cancel := &cancelStub{}
	h, err := newFixture(&fakeService{}, http.NotFoundHandler(), Options{Canceler: cancel})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items/item-1/cancel", nil))
	require.Equal(t, 202, w.Code)
	require.JSONEq(t, `{"status":"cancellation_requested"}`, w.Body.String())
	require.Equal(t, "item-1", cancel.id)
}

type toolConversationProvider struct{ conversationProvider }

func (toolConversationProvider) TaskView(_ context.Context, id, task string) (conversations.TaskView, error) {
	return conversations.TaskView{ID: task, ContextID: id, Status: conversations.StatusWorking, Entries: []conversations.Entry{
		{ID: "call", Role: "agent", Kind: "tool", ToolName: "read_skill", Text: "raw call"},
		{ID: "result", Role: "agent", Kind: "tool", ToolName: "read_skill", Text: "raw result"},
		{ID: "unknown", Role: "agent", Kind: "tool", Text: "raw unknown"},
	}}, nil
}
func TestConversationHTTPPreservesNormalizedToolNames(t *testing.T) {
	items := &fakeService{}
	h, err := newFixture(items, http.NotFoundHandler(), Options{Conversations: &conversations.Service{Provider: toolConversationProvider{}, Items: items}})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/conversations/foreman-1/tasks/task-1/view", nil))
	require.Equal(t, 200, w.Code)
	require.JSONEq(t, `{"id":"task-1","context_id":"foreman-1","status":"working","entries":[{"id":"call","role":"agent","kind":"tool","tool_name":"read_skill","text":"raw call"},{"id":"result","role":"agent","kind":"tool","tool_name":"read_skill","text":"raw result"},{"id":"unknown","role":"agent","kind":"tool","text":"raw unknown"}]}`, w.Body.String())
}
