package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestWorkItemCollectionAndDetail(t *testing.T) {
	s := &fakeService{items: []workitems.Detail{{ID: "work-1", Title: "Task", SandboxTemplate: workitems.SandboxTemplateView{ID: "12345678-1234-4234-8234-123456789abc", Name: "development"}, Description: "Details", Status: "open", Repository: workitems.RepositoryView{Name: "demo", URL: "https://github.com/example/demo.git", BaseBranch: "main"}, Foreman: workitems.ForemanView{ExpertID: "lead", SessionID: "foreman-session"}, Experts: map[string]workitems.ExpertSession{"spec": {SessionID: "session-1", Delegations: []workitems.DelegationRef{{DelegationID: "response-1"}}}}}}}
	h, err := newFixture(s, http.NotFoundHandler())
	require.NoError(t, err)
	for _, path := range []string{"/api/work-items", "/api/work-items/work-1"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), `"foreman":{"expert_id":"lead","session_id":"foreman-session"}`)
		require.Contains(t, w.Body.String(), `"sandbox_template":{"id":"12345678-1234-4234-8234-123456789abc","name":"development"}`)
		require.Contains(t, w.Body.String(), `"session_id":"session-1"`)
		require.NotContains(t, w.Body.String(), `"caller":`)
		require.Contains(t, w.Body.String(), `"delegation_id":"response-1"`)
		require.NotContains(t, w.Body.String(), "workflow_id")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items", strings.NewReader(`{}`)))
	require.Equal(t, http.StatusBadRequest, w.Code)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/work-items/missing", nil))
	require.Equal(t, http.StatusNotFound, w.Code)
}

func TestCreateWorkItemReturnsReadableLocationWithoutForemanContext(t *testing.T) {
	h, err := newFixture(&fakeService{create: func(ctx context.Context, r workitems.CreateRequest) (workitems.Detail, error) {
		require.Equal(t, workitems.RequestID("request-1"), r.RequestID)
		require.Equal(t, workitems.Creation{Repository: "demo", Title: "Investigate", Description: "Collect evidence"}, r.Creation)
		caller, ok := actors.FromContext(ctx)
		require.True(t, ok)
		require.Equal(t, "1", caller.ID)
		require.Equal(t, "fixture", caller.Name)
		reason := workitems.ReasonForemanStartupPending
		return workitems.Detail{ID: "work-1", Status: "pending", StatusReason: &reason, Foreman: workitems.ForemanView{ExpertID: "lead"}}, nil
	}}, http.NotFoundHandler())
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items", strings.NewReader(
		`{"request_id":"request-1","repository":"demo","title":"Investigate","description":"Collect evidence"}`)))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.Equal(t, "/api/work-items/work-1", w.Header().Get("Location"))
	require.NotContains(t, w.Body.String(), `"session_id"`)
	require.Contains(t, w.Body.String(), `"status":"pending"`)
	require.Contains(t, w.Body.String(), `"status_reason":"foreman_startup_pending"`)

	detail := httptest.NewRecorder()
	h.ServeHTTP(detail, httptest.NewRequest(http.MethodGet, w.Header().Get("Location"), nil))
	require.Equal(t, http.StatusOK, detail.Code, detail.Body.String())
	require.JSONEq(t, w.Body.String(), detail.Body.String())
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

func TestWorkItemSandboxSummary(t *testing.T) {
	for _, state := range []string{"preparing", "prepared", "deleting", "deleted", "error"} {
		t.Run(state, func(t *testing.T) {
			expires := time.Date(2026, 11, 21, 16, 0, 0, 0, time.UTC)
			wire := workItemResponse(workitems.Detail{Sandbox: &workitems.SandboxView{Status: state, ExpiresAt: &expires, Error: "clone failed"}})
			body, err := json.Marshal(wire)
			require.NoError(t, err)
			require.Contains(t, string(body), `"status":"`+state+`"`)
			require.Contains(t, string(body), `"expires_at":"2026-11-21T16:00:00Z"`)
			require.Contains(t, string(body), `"error":"clone failed"`)
		})
	}
	wire := workItemResponse(workitems.Detail{})
	require.Nil(t, wire.Sandbox)
}

func TestRetainedSandboxLifecycle(t *testing.T) {
	for _, state := range []string{"preparing", "prepared", "deleting", "deleted", "error", ""} {
		t.Run(state, func(t *testing.T) {
			item := workitems.Detail{ID: "closed", Status: "completed", Summary: "Delivered", Foreman: workitems.ForemanView{SessionID: "foreman-1"}}
			if state != "" {
				item.Sandbox = &workitems.SandboxView{Status: state}
				if state == "error" {
					item.Sandbox.Error = "Deletion was not confirmed; expiry still applies."
				}
			}
			h, err := newFixture(&fakeService{items: []workitems.Detail{item}}, http.NotFoundHandler())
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

func TestWorkItemResponsePreservesOptionalFields(t *testing.T) {
	item := workitems.Detail{Team: "delivery", Summary: "done", CancellationRequested: true, Experts: map[string]workitems.ExpertSession{"review": {SessionID: "session"}}}
	result := workItemResponse(item)
	require.Equal(t, "delivery", *result.Team)
	require.Equal(t, "done", *result.Summary)
	require.True(t, *result.CancellationRequested)
	require.NotNil(t, result.Experts["review"].Delegations)
	empty := workItemResponse(workitems.Detail{})
	require.NotNil(t, empty.Experts)
	require.Nil(t, empty.Team)
	require.Nil(t, empty.Summary)
	require.Nil(t, empty.CancellationRequested)
}

func TestCreationReportsSelectionError(t *testing.T) {
	h, err := newFixture(&fakeService{create: func(context.Context, workitems.CreateRequest) (workitems.Detail, error) {
		return workitems.Detail{}, fmt.Errorf("private diagnostic: %w", &workitems.SelectionError{Message: "Assign an Agent team to the repository."})
	}}, http.NotFoundHandler())
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items", strings.NewReader(
		`{"request_id":"request-1","repository":"demo","title":"Investigate","description":"Collect evidence"}`)))
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.JSONEq(t, `{"code":"invalid_request","message":"Assign an Agent team to the repository."}`, w.Body.String())
}

type workItemClosureCommands struct {
	fakeService
	complete func(context.Context, workitems.ID, string) error
	cancel   func(context.Context, workitems.ID, string) error
}

func (commands *workItemClosureCommands) CompleteFromWorkspace(ctx context.Context, id workitems.ID, summary string) error {
	return commands.complete(ctx, id, summary)
}

func (commands *workItemClosureCommands) CancelWorkItem(ctx context.Context, id workitems.ID, summary string) error {
	return commands.cancel(ctx, id, summary)
}

func TestWorkspaceClosureHTTP(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name, action, body, summary, result string
		status                              int
		err                                 error
	}{
		{"complete", "complete", `{"summary":" Verified. "}`, " Verified. ", `{"status":"completed"}`, http.StatusOK, nil},
		{"complete without body", "complete", "", "", `{"status":"completed"}`, http.StatusOK, nil},
		{"cancel with message", "cancel", `{"summary":"Stop here."}`, "Stop here.", `{"status":"cancellation_requested"}`, http.StatusAccepted, nil},
		{"conflict", "complete", "", "", "resource_conflict", http.StatusConflict, apperr.ErrConflict},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			calls := 0
			command := func(ctx context.Context, id workitems.ID, summary string) error {
				calls++
				actor, ok := actors.FromContext(ctx)
				require.True(t, ok)
				require.Equal(t, "1", actor.ID)
				require.Equal(t, workitems.ID("item-1"), id)
				require.Equal(t, scenario.summary, summary)
				return scenario.err
			}
			service := &workItemClosureCommands{}
			if scenario.action == "complete" {
				service.complete = command
			} else {
				service.cancel = command
			}
			handler, err := newFixture(service, http.NotFoundHandler())
			require.NoError(t, err)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/work-items/item-1/"+scenario.action, strings.NewReader(scenario.body)))
			require.Equal(t, scenario.status, response.Code, response.Body.String())
			require.Equal(t, 1, calls)
			if scenario.err != nil {
				require.Contains(t, response.Body.String(), `"code":"`+scenario.result+`"`)
			} else {
				require.JSONEq(t, scenario.result, response.Body.String())
			}
		})
	}
}
