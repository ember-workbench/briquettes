package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCatalogAvailableWithoutExecutionHistory(t *testing.T) {
	jobs, _ := configuredJobs(t)
	handler := NewHandler(jobs, Config{Catalog: jobs.Catalog})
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
	require.NotContains(t, w.Body.String(), `"base_branch"`)
	require.NotContains(t, w.Body.String(), `"instructions"`)
}

func TestConfiguredSubmissionNeedsNoCredential(t *testing.T) {
	for _, token := range []string{"", "secret"} {
		jobs, capture := configuredJobs(t)
		w := httptest.NewRecorder()
		NewHandler(jobs, Config{Token: token, Catalog: jobs.Catalog}).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(`{"repository":"project","workflow":"software-change","inputs":{"task_title":"fix","working_branch":"fix/task"}}`)))
		require.Equal(t, 202, w.Code, w.Body.String())
		require.Len(t, capture.executions, 1)
	}
}
