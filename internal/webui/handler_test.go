package webui

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

func TestSPAFallbackDoesNotMaskMissingAssetsOrAPI(t *testing.T) {
	files := fstest.MapFS{"index.html": {Data: []byte("<html>Briquettes</html>")}, "assets/app-abc.js": {Data: []byte("console.log('briquettes')")}}
	handler := New(files)
	for _, test := range []struct {
		path   string
		status int
		cache  string
	}{{"/conversations/owner", 200, "no-cache"}, {"/work/work-1", 200, "no-cache"}, {"/assets/app-abc.js", 200, "public, max-age=31536000, immutable"}, {"/assets/missing.js", 404, ""}, {"/api/unknown", 404, ""}, {"/mcp", 404, ""}, {"/healthz", 404, ""}, {"/secrets.txt", 404, ""}, {"/random-route", 404, ""}} {
		t.Run(test.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, test.path, nil))
			require.Equal(t, test.status, w.Code, w.Body.String())
			require.Equal(t, test.cache, w.Header().Get("Cache-Control"))
		})
	}
}
