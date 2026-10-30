package api

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPIPathsDoNotOccupyWebPagePaths(t *testing.T) {
	handler := authenticatedTestHandler(&restExecutions{}, Config{})
	for _, path := range []string{"/runs", "/runs/run-1", "/repositories", "/service-info", "/a2a", "/events"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 404, w.Code, path)
	}
}

func TestObsoleteHealthAliasIsAbsent(t *testing.T) {
	for _, method := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		authenticatedTestHandler(&restExecutions{}, Config{}).ServeHTTP(w, httptest.NewRequest(method, "/health", nil))
		require.Equal(t, 404, w.Code)
	}
}
