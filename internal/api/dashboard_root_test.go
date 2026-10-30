package api

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRootDashboardAndSeparateServiceInfo(t *testing.T) {
	handler := NewHandler(&restExecutions{}, Config{})
	for _, method := range []string{"GET", "HEAD"} {
		for _, tc := range []struct{ path, media string }{{"/", "text/html"}, {"/api/service-info", "application/json"}, {"/dashboard", "text/html"}} {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(method, tc.path, nil))
			require.Equal(t, 200, response.Code, tc.path)
			require.Contains(t, response.Header().Get("Content-Type"), tc.media, tc.path)
			require.Empty(t, response.Header().Get("Location"), "dashboard stays at the root URL")
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/", nil))
	require.Contains(t, response.Body.String(), "/dashboard/app.mjs")
}
