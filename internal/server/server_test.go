package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/stretchr/testify/require"
)

type fakeService struct {
	item         workitems.WorkItem
	notification coordination.Notification
	notifiedID   string
}

func (s *fakeService) Submit(_ context.Context, r workitems.Submission) (string, error) {
	if r.Repository != "demo" {
		return "", workitems.ErrInvalid
	}
	return "work-1", nil
}
func (s *fakeService) Get(_ context.Context, id string) (workitems.WorkItem, error) {
	if id != "work-1" {
		return workitems.WorkItem{}, workitems.ErrNotFound
	}
	return s.item, nil
}
func (s *fakeService) Notify(_ context.Context, id string, n coordination.Notification) error {
	s.notification = n
	s.notifiedID = id
	return nil
}

func TestSubmitAndReadApplicationWorkItem(t *testing.T) {
	service := &fakeService{item: workitems.WorkItem{ID: "work-1", Title: "Task", Description: "Description", Status: "open", Repository: workitems.Repository{Name: "demo", URL: "https://github.com/example/demo.git", BaseBranch: "main"}, Delegations: []workitems.Delegation{}}}
	h, err := New(service)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items", strings.NewReader(`{"title":"Task","description":"Description","repository":"demo"}`)))
	require.Equal(t, http.StatusAccepted, w.Code)
	require.JSONEq(t, `{"work_item_id":"work-1"}`, w.Body.String())
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/work-items/work-1", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var item map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &item))
	require.Equal(t, "work-1", item["id"])
	require.NotContains(t, item, "session_id")
	require.NotContains(t, item, "workflow_id")
}

func TestMalformedOrOversizedBodyIsRejected(t *testing.T) {
	h, err := New(&fakeService{})
	require.NoError(t, err)
	for _, body := range []string{`{"title":"Task","repository":"demo"}`, `{"title":"Task","description":"Desc","repository":"demo","workflow":"legacy"}`, `{"title":"Task","description":"` + strings.Repeat("x", 1024*1024) + `","repository":"demo"}`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items", strings.NewReader(body)))
		require.GreaterOrEqual(t, w.Code, 400)
		require.Less(t, w.Code, 500)
	}
}

func TestWebhookRoutesByApplicationInvocationIdentity(t *testing.T) {
	s := &fakeService{}
	h, err := New(s)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items/work-1/callbacks/invocation-1", bytes.NewBufferString(`{"statusUpdate":{"taskId":"private-task","contextId":"private-session","status":{"state":"TASK_STATE_COMPLETED"}}}`)))
	require.Equal(t, http.StatusNoContent, w.Code)
	require.Equal(t, "work-1", s.notifiedID)
	require.Equal(t, "invocation-1", s.notification.InvocationID)
	require.Equal(t, "private-task", s.notification.TaskID)
}

func TestBriquettesDoesNotExposeMCP(t *testing.T) {
	h, err := New(&fakeService{})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/mcp", nil))
	require.Equal(t, http.StatusNotFound, w.Code)
}
