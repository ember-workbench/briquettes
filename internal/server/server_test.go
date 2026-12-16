package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type fakeService struct {
	items    []workitems.WorkItem
	recorded func(context.Context, string, coordination.ResponseReady) error
}

func (s *fakeService) RecordResponseReady(ctx context.Context, id string, event coordination.ResponseReady) error {
	return s.recorded(ctx, id, event)
}

func (s *fakeService) FindWorkItems(context.Context) ([]workitems.WorkItem, error) {
	return s.items, nil
}
func (s *fakeService) GetWorkItem(_ context.Context, id string) (workitems.WorkItem, error) {
	if !workitems.ValidID(id) {
		return workitems.WorkItem{}, workitems.ErrInvalid
	}
	for _, item := range s.items {
		if item.ID == id {
			return item, nil
		}
	}
	return workitems.WorkItem{}, workitems.ErrNotFound
}
func TestWorkItemCollectionAndDetail(t *testing.T) {
	s := &fakeService{items: []workitems.WorkItem{{ID: "work-1", Title: "Task", Description: "Details", Status: "open", Repository: workitems.Repository{Name: "demo", URL: "https://github.com/example/demo.git", BaseBranch: "main"}, Foreman: workitems.Foreman{ActorID: "owner", SessionID: "foreman-session"}, Experts: map[string]workitems.ExpertSession{"spec": {SessionID: "session-1", Tasks: []workitems.ExpertTask{{TaskID: "response-1"}}}}}}}
	h, err := newFixture(s, http.NotFoundHandler())
	require.NoError(t, err)
	for _, path := range []string{"/api/work-items", "/api/work-items/work-1"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), `"foreman":{"actor_id":"owner","session_id":"foreman-session"}`)
		require.Contains(t, w.Body.String(), `"session_id":"session-1"`)
		require.Contains(t, w.Body.String(), `"tasks":[{"caller":`)
		require.Contains(t, w.Body.String(), `"task_id":"response-1"`)
		require.NotContains(t, w.Body.String(), "workflow_id")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items", strings.NewReader(`{}`)))
	require.Equal(t, http.StatusMethodNotAllowed, w.Code)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/work-items/missing", nil))
	require.Equal(t, http.StatusNotFound, w.Code)
}

func TestWorkItemEmptyCollectionAndMCPMount(t *testing.T) {
	h, err := newFixture(&fakeService{}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }))
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/work-items", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.JSONEq(t, `{"items":[]}`, w.Body.String())
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/mcp", nil))
	require.Equal(t, http.StatusAccepted, w.Code)
}

func TestRemovedCallbackRoute(t *testing.T) {
	h, err := newFixture(&fakeService{}, http.NotFoundHandler())
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/intakes/request-1/callback", strings.NewReader(`{}`)))
	require.Equal(t, http.StatusNotFound, w.Code)
}

func TestWorkItemSandboxSummary(t *testing.T) {
	for _, state := range []string{"preparing", "prepared", "deleting", "deleted", "error"} {
		t.Run(state, func(t *testing.T) {
			expires := time.Date(2026, 11, 21, 16, 0, 0, 0, time.UTC)
			wire, err := toWire(workitems.WorkItem{Sandbox: &workitems.Sandbox{Status: state, ExpiresAt: &expires, Error: "clone failed"}})
			require.NoError(t, err)
			body, err := json.Marshal(wire)
			require.NoError(t, err)
			require.Contains(t, string(body), `"status":"`+state+`"`)
			require.Contains(t, string(body), `"expires_at":"2026-11-21T16:00:00Z"`)
			require.Contains(t, string(body), `"error":"clone failed"`)
		})
	}
	wire, err := toWire(workitems.WorkItem{})
	require.NoError(t, err)
	require.Nil(t, wire.Sandbox)
}

func TestResponseWebhookRecordsOnlyReadyStatus(t *testing.T) {
	var seen []coordination.ResponseReady
	service := &fakeService{recorded: func(_ context.Context, id string, event coordination.ResponseReady) error {
		require.Equal(t, "item-1", id)
		seen = append(seen, event)
		return nil
	}}
	handler, err := newFixture(service, http.NotFoundHandler())
	require.NoError(t, err)
	const path = "/api/work-items/item-1/tasks/request-1/responses"
	for _, state := range []string{"TASK_STATE_WORKING", "TASK_STATE_COMPLETED", "TASK_STATE_INPUT_REQUIRED"} {
		w := httptest.NewRecorder()
		body := `{"statusUpdate":{"taskId":"task-1","contextId":"session-1","status":{"state":"` + state + `"}}}`
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	}
	event := coordination.ResponseReady{TaskID: "request-1", ProviderTaskID: "task-1", SessionID: "session-1"}
	require.Len(t, seen, 2)
	require.NotEmpty(t, seen[0].EventID)
	require.NotEqual(t, seen[0].EventID, seen[1].EventID)
	for _, got := range seen {
		got.EventID = ""
		require.Equal(t, event, got)
	}
}

func TestNativeQuestionsAndCompletionKeepDistinctEventIdentities(t *testing.T) {
	var seen []coordination.ResponseReady
	service := &fakeService{recorded: func(_ context.Context, _ string, event coordination.ResponseReady) error {
		seen = append(seen, event)
		return nil
	}}
	handler, err := newFixture(service, http.NotFoundHandler())
	require.NoError(t, err)
	for _, status := range []string{
		`{"state":"TASK_STATE_INPUT_REQUIRED","timestamp":"2026-11-22T01:00:00Z","message":{"messageId":"question-1","role":"ROLE_AGENT","parts":[{"text":"Which branch?"}]}}`,
		`{"state":"TASK_STATE_INPUT_REQUIRED","timestamp":"2026-11-22T01:00:00Z","message":{"messageId":"question-1","role":"ROLE_AGENT","parts":[{"text":"Which branch?"}]}}`,
		`{"state":"TASK_STATE_INPUT_REQUIRED","timestamp":"2026-11-22T01:01:00Z","message":{"messageId":"question-2","role":"ROLE_AGENT","parts":[{"text":"Which test?"}]}}`,
		`{"state":"TASK_STATE_COMPLETED","timestamp":"2026-11-22T01:02:00Z"}`,
	} {
		body := `{"statusUpdate":{"taskId":"task-1","contextId":"session-1","status":` + status + `}}`
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items/item-1/tasks/request-1/responses", strings.NewReader(body)))
		require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	}
	require.Len(t, seen, 4)
	require.Equal(t, seen[0].EventID, seen[1].EventID)
	require.NotEqual(t, seen[1].EventID, seen[2].EventID)
	require.NotEqual(t, seen[2].EventID, seen[3].EventID)
}

func (s *fakeService) FindConversationWorkItem(_ context.Context, id string) (workitems.WorkItem, error) {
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

func TestRetainedSandboxLifecycle(t *testing.T) {
	for _, state := range []string{"preparing", "prepared", "deleting", "deleted", "error", ""} {
		t.Run(state, func(t *testing.T) {
			item := workitems.WorkItem{ID: "closed", Status: "completed", Summary: "Delivered"}
			if state != "" {
				item.Sandbox = &workitems.Sandbox{Status: state}
				if state == "error" {
					item.Sandbox.Error = "Deletion was not confirmed; expiry still applies."
				}
			}
			h, err := newFixture(&fakeService{items: []workitems.WorkItem{item}}, http.NotFoundHandler())
			require.NoError(t, err)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/work-items/closed", nil))
			require.Equal(t, 200, w.Code)
			var body map[string]any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			if state == "" {
				require.NotContains(t, body, "sandbox")
			} else {
				cleanup := body["sandbox"].(map[string]any)
				require.Equal(t, state, cleanup["status"])
				if state == "error" {
					require.Equal(t, item.Sandbox.Error, cleanup["error"])
				}
			}
			require.NotContains(t, body, "sandbox_cleanup")
			require.NotContains(t, w.Body.String(), "sandbox_id")
			require.NotContains(t, w.Body.String(), "provider")
		})
	}
}
