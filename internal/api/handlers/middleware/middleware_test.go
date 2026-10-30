package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuthorizationRejectsNoncanonicalPublicPaths(t *testing.T) {
	handler := Authorize("secret")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, path := range []string{"/api/executions/good%2Fbad/events", "/api/executions/%2e%2e/events", "/api/executions//events", "/api/executions/job/events/other"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 401, w.Code, path)
	}
}
func TestLoggingPreservesResponseController(t *testing.T) {
	recorder := httptest.NewRecorder()
	LogRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, http.NewResponseController(w).Flush())
		require.Implements(t, (*http.Flusher)(nil), w)
	})).ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))
	require.True(t, recorder.Flushed)
}
