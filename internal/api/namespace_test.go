package api

import (
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

func TestAPIPathsDoNotOccupyWebPagePaths(t *testing.T) {
	handler := authenticatedTestHandler(&restJobs{}, Config{})
	for _, path := range []string{"/jobs", "/jobs/job", "/repositories", "/service-info", "/a2a", "/internal/history/records"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 404, w.Code, path)
	}
}

func TestExistingHealthProbeRemainsAvailable(t *testing.T) {
	for _, method := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		NewHandler(&restJobs{}, Config{}).ServeHTTP(w, httptest.NewRequest(method, "/health", nil))
		require.Equal(t, 200, w.Code)
		require.Contains(t, w.Header().Get("Content-Type"), "application/json")
	}
}
