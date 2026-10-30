package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	catalogservice "github.com/ember-workbench/briquettes/internal/api/services/catalog"
)

func TestCatalogAvailableWithoutExecutionHistory(t *testing.T) {
	executions, _ := configuredExecutions(t)
	handler := NewHandler(executions, Config{Catalog: catalogservice.New(executions.Catalog)})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/repositories", nil))
	require.Equal(t, 200, w.Code, w.Body.String())
	var page struct {
		Items []struct {
			ID string `json:"id"`
		}
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &page))
	require.Len(t, page.Items, 1)
	require.Equal(t, "project", page.Items[0].ID)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/repositories/project/workflows", nil))
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"working_branch"`)
	assertRESTResponse(t, httptest.NewRequest(http.MethodGet, "/api/repositories/project/workflows", nil), w)
	var workflows struct {
		Items []struct {
			ID          string `json:"id"`
			Description string `json:"description"`
			Inputs      map[string]struct {
				Description string `json:"description"`
				Type        string `json:"type"`
				Required    bool   `json:"required"`
			} `json:"inputs"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &workflows))
	found := false
	for _, workflow := range workflows.Items {
		if workflow.ID == "software-change" {
			found = true
			require.Equal(t, "Implement and review a repository change.", workflow.Description)
			require.Equal(t, "Summarize the desired change.", workflow.Inputs["task_title"].Description)
			require.Equal(t, "string", workflow.Inputs["task_title"].Type)
			require.True(t, workflow.Inputs["task_title"].Required)
		}
	}
	require.True(t, found, "described workflow must be discoverable")
	var rawPage struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &rawPage))
	for _, workflow := range rawPage.Items {
		if string(workflow["id"]) == `"report-fixture"` {
			require.NotContains(t, workflow, "description", "templates without descriptions retain their wire shape")
		}
	}
	require.NotContains(t, w.Body.String(), `"base_branch"`)
	require.NotContains(t, w.Body.String(), `"instructions"`)
}

func TestConfiguredSubmissionNeedsNoCredential(t *testing.T) {
	for _, token := range []string{"", "secret"} {
		executions, capture := configuredExecutions(t)
		w := httptest.NewRecorder()
		NewHandler(executions, Config{Token: token, Catalog: catalogservice.New(executions.Catalog)}).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/executions", strings.NewReader(`{"repository":"project","workflow":"software-change","inputs":{"task_title":"fix","working_branch":"fix/task"}}`)))
		require.Equal(t, 202, w.Code, w.Body.String())
		require.Len(t, capture.executions, 1)
	}
}
