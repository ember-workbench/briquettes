package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type conversationClient struct{}

func (conversationClient) Session(_ context.Context, id string) (conversations.Conversation, error) {
	return conversations.Conversation{ID: id, Name: "Ship a fix"}, nil
}
func (conversationClient) History(context.Context, string, string) (conversations.History, error) {
	return conversations.History{Tasks: []conversations.TaskView{}}, nil
}
func (conversationClient) TaskView(_ context.Context, id, task string) (conversations.TaskView, error) {
	return conversations.TaskView{ID: task, ContextID: id, Status: "working", Entries: []conversations.Entry{}}, nil
}

func TestConversationHTTPContract(t *testing.T) {
	items := &fakeService{items: []workitems.Detail{{ID: "item-1", Foreman: workitems.ForemanView{SessionID: "foreman-1"}}}}
	h, err := newFixture(items, http.NotFoundHandler(), Options{Conversations: conversations.NewService(conversationClient{}, items)})
	require.NoError(t, err)
	for _, tc := range []struct {
		method, path, body string
		status             int
		contains           string
	}{
		{"GET", "/api/conversations", "", 404, ""},
		{"GET", "/api/work-items/item-1/conversations", "", 200, `"foreman-1"`},
		{"GET", "/api/work-items/missing/conversations", "", 404, ""},
		{"POST", "/api/conversations", `{}`, http.StatusNotFound, ""},
		{"GET", "/api/conversations/standalone", "", 404, ""},
		{"GET", "/api/conversations/standalone/tasks/task-1/view", "", 404, ""},
		{"GET", "/api/conversations/foreman-1", "", 404, ""},
		{"GET", "/api/conversations/foreman-1/tasks/task-1/view", "", 404, ""},
		{"GET", "/api/work-items/item-1/conversations/foreman-1", "", 200, `"work_item_id":"item-1"`},
		{"GET", "/api/work-items/item-1/conversations/foreman-1/tasks/task-1/view", "", 200, `"context_id":"foreman-1"`},
		{"GET", "/api/work-items/wrong/conversations/foreman-1", "", 404, ""},
		{"GET", "/api/work-items/item-1/conversations/other", "", 404, ""},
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

type cancelStub struct {
	fakeService
	id      string
	summary string
}

func (c *cancelStub) CancelWorkItem(_ context.Context, id workitems.ID, summary string) error {
	c.id = string(id)
	c.summary = summary
	return nil
}
func TestCancellationHTTPReportsRequestedNotStopped(t *testing.T) {
	cancel := &cancelStub{}
	h, err := newFixture(cancel, http.NotFoundHandler())
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items/item-1/cancel", nil))
	require.Equal(t, 202, w.Code)
	require.JSONEq(t, `{"status":"cancellation_requested"}`, w.Body.String())
	require.Equal(t, "item-1", cancel.id)
}

func TestCancellationHTTPPassesSummaryToCommand(t *testing.T) {
	cancel := &cancelStub{}
	h, err := newFixture(cancel, http.NotFoundHandler())
	require.NoError(t, err)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/work-items/item-1/cancel", strings.NewReader(`{"summary":"Plans changed"}`))
	h.ServeHTTP(w, r)

	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	require.Equal(t, "item-1", cancel.id)
	require.Equal(t, "Plans changed", cancel.summary)
}

type toolConversations struct{ Conversations }

func (toolConversations) GetTaskView(_ context.Context, id conversations.ContextID, task string, _ workitems.ID) (conversations.TaskView, error) {
	return conversations.TaskView{ID: task, ContextID: string(id), Status: conversations.StatusWorking, Entries: []conversations.Entry{
		{ID: "call", Role: "agent", Kind: "tool", ToolName: "read_skill", Text: "raw call"},
		{ID: "result", Role: "agent", Kind: "tool", ToolName: "read_skill", Text: "raw result"},
		{ID: "unknown", Role: "agent", Kind: "tool", Text: "raw unknown"},
	}}, nil
}
func TestConversationHTTPPreservesNormalizedToolNames(t *testing.T) {
	items := &fakeService{items: []workitems.Detail{{ID: "item-1", Foreman: workitems.ForemanView{SessionID: "foreman-1"}}}}
	h, err := newFixture(items, http.NotFoundHandler(), Options{Conversations: toolConversations{}})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/work-items/item-1/conversations/foreman-1/tasks/task-1/view", nil))
	require.Equal(t, 200, w.Code)
	require.JSONEq(t, `{"id":"task-1","context_id":"foreman-1","status":"working","entries":[{"id":"call","role":"agent","kind":"tool","tool_name":"read_skill","text":"raw call"},{"id":"result","role":"agent","kind":"tool","tool_name":"read_skill","text":"raw result"},{"id":"unknown","role":"agent","kind":"tool","text":"raw unknown"}]}`, w.Body.String())
}

func TestConversationResponsePreservesTranscriptAndPagination(t *testing.T) {
	detail := conversations.Detail{
		ID: "session", Name: "Review", ExpertID: "review", WorkItemID: "item",
		NextPageToken: "older", RefreshPageToken: "newer", ActiveIncomplete: true,
		ActiveTasks: []conversations.TaskView{{
			ID: "task", ContextID: "session", Status: "input_required",
			Question: &conversations.QuestionRequest{ID: "q", Questions: []conversations.Question{{Text: "Which?", Choices: []string{"a", "b"}, Multiple: true}}},
			Entries:  []conversations.Entry{{ID: "e", Kind: "tool", Role: "agent", Text: "output", ToolName: "read"}},
		}},
		Tasks: []conversations.TaskView{{ID: "previous", ContextID: "session", Status: "failed", ContentError: "missing", ContentTruncated: true, InputUnsupported: true}},
	}
	body, err := json.Marshal(conversationResponse(detail))
	require.NoError(t, err)
	require.JSONEq(t, `{
 "id":"session","name":"Review","expert_id":"review","is_foreman":false,"work_item_id":"item",
 "next_page_token":"older","refresh_page_token":"newer","active_incomplete":true,
 "active_tasks":[{"id":"task","context_id":"session","status":"input_required",
 "question":{"id":"q","questions":[{"text":"Which?","choices":["a","b"],"multiple":true}]},
 "entries":[{"id":"e","kind":"tool","role":"agent","text":"output","tool_name":"read"}]}],
 "tasks":[{"id":"previous","context_id":"session","status":"failed","content_error":"missing","content_truncated":true,"input_unsupported":true,"entries":[]}]
 }`, string(body))
}
