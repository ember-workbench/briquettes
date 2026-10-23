package dashboard

import (
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

func TestDashboardServesOnlyKnownAssets(t *testing.T) {
	for _, tc := range []struct{ path, media string }{{"/", "text/html"}, {"/dashboard", "text/html"}, {"/dashboard/", "text/html"}, {"/dashboard/style.css", "text/css"}, {"/dashboard/app.mjs", "javascript"}, {"/dashboard/output.mjs", "javascript"}} {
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
