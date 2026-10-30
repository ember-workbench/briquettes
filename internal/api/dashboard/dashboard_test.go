package dashboard

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDashboardServesOnlyKnownAssets(t *testing.T) {
	for _, tc := range []struct{ path, media string }{{"/", "text/html"}, {"/dashboard", "text/html"}, {"/dashboard/", "text/html"}, {"/dashboard/style.css", "text/css"}, {"/dashboard/app.mjs", "javascript"}, {"/dashboard/output.mjs", "javascript"}, {"/dashboard/agent-tabs.mjs", "javascript"}, {"/dashboard/follow.mjs", "javascript"}, {"/dashboard/viewport.mjs", "javascript"}, {"/dashboard/refresh.mjs", "javascript"}} {
		w := httptest.NewRecorder()
		NewHandler().ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		require.Equal(t, 200, w.Code)
		require.Contains(t, w.Header().Get("Content-Type"), tc.media)
		require.NotEmpty(t, w.Body.String())
	}
	for _, path := range []string{"/dashboard/private", "/dashboard/../go.mod", "/dashboard/static/index.html"} {
		w := httptest.NewRecorder()
		NewHandler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 404, w.Code)
	}
	w := httptest.NewRecorder()
	NewHandler().ServeHTTP(w, httptest.NewRequest("POST", "/dashboard", nil))
	require.Equal(t, 405, w.Code)
}

func TestRepositoryDeepLinksServeDashboard(t *testing.T) {
	for _, path := range []string{"/repositories/homelab", "/repositories/homelab/executions", "/repositories/homelab/executions/change-1"} {
		for _, method := range []string{"GET", "HEAD"} {
			w := httptest.NewRecorder()
			NewHandler().ServeHTTP(w, httptest.NewRequest(method, path, nil))
			require.Equal(t, 200, w.Code, path)
		}
	}
	for _, path := range []string{"/repositories/a/other", "/repositories/a/executions/job/extra", "/api/unknown"} {
		w := httptest.NewRecorder()
		NewHandler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 404, w.Code, path)
	}
}
