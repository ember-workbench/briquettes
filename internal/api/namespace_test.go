package api

import (
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

func TestAPIPathsDoNotOccupyWebPagePaths(t *testing.T) {
	handler := authenticatedTestHandler(&restRuns{}, Config{})
	for _, path := range []string{"/runs", "/runs/run-1", "/repositories", "/service-info", "/a2a", "/events"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 404, w.Code, path)
	}
}

func TestObsoleteHealthAliasIsAbsent(t *testing.T) {
	for _, method := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		authenticatedTestHandler(&restRuns{}, Config{}).ServeHTTP(w, httptest.NewRequest(method, "/health", nil))
		require.Equal(t, 404, w.Code)
	}
}
