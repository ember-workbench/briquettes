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

	"github.com/ember-workbench/briquettes/internal/workitems"
)

type fakeService struct{ items []workitems.WorkItem }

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
	s := &fakeService{items: []workitems.WorkItem{{ID: "work-1", Title: "Task", Description: "Details", Status: "open", Repository: workitems.Repository{Name: "demo", URL: "https://github.com/example/demo.git", BaseBranch: "main"}, Foreman: workitems.Foreman{ActorID: "owner", SessionID: "foreman-session"}, Experts: map[string]workitems.ExpertSession{"triage": {SessionID: "session-1", Tasks: []workitems.ExpertTask{{TaskID: "task-1"}}}}}}}
	h, err := New(s, http.NotFoundHandler())
	require.NoError(t, err)
	for _, path := range []string{"/api/work-items", "/api/work-items/work-1"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), `"foreman":{"actor_id":"owner","session_id":"foreman-session"}`)
		require.Contains(t, w.Body.String(), `"session_id":"session-1"`)
		require.Contains(t, w.Body.String(), `"task_id":"task-1"`)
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
	h, err := New(&fakeService{}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }))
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
	h, err := New(&fakeService{}, http.NotFoundHandler())
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/intakes/request-1/callback", strings.NewReader(`{}`)))
	require.Equal(t, http.StatusNotFound, w.Code)
}

func TestWorkItemSandboxSummary(t *testing.T) {
	for _, state := range []string{"preparing", "ready", "failed"} {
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
