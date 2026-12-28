package webui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceShellIncludesEscapedUserLogin(t *testing.T) {
	files := fstest.MapFS{"index.html": {Data: []byte("<html><head></head></html>")}}
	ctx := WithSession(context.Background(), 42, `user"&<`, time.UnixMilli(123456789))
	w := httptest.NewRecorder()
	New(files).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/work-items", nil).WithContext(ctx))

	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `<meta name="briquettes-user-id" content="42">`)
	require.Contains(t, w.Body.String(), `<meta name="briquettes-user-login" content="user&#34;&amp;&lt;">`)
	require.Contains(t, w.Body.String(), `<meta name="briquettes-session-expiry" content="123456789">`)
}

func TestWebRevalidatedAssets(t *testing.T) {
	handler := New(os.DirFS("../../web/public"))
	for _, asset := range []struct {
		path        string
		contentType string
	}{
		{path: "/appearance.js", contentType: "javascript"},
		{path: "/palette.css", contentType: "text/css"},
		{path: "/favicon.svg", contentType: "image/svg+xml"},
		{path: "/manifest.json", contentType: "application/json"},
		{path: "/icons/app-192.png", contentType: "image/png"},
		{path: "/icons/app-512.png", contentType: "image/png"},
		{path: "/icons/apple-167.png", contentType: "image/png"},
		{path: "/icons/apple-180.png", contentType: "image/png"},
		{path: "/icons/maskable-512.png", contentType: "image/png"},
	} {
		t.Run(asset.path, func(t *testing.T) {
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, httptest.NewRequest(method, asset.path, nil))
				require.Equal(t, http.StatusOK, w.Code)
				require.Contains(t, w.Header().Get("Content-Type"), asset.contentType)
				require.Equal(t, "no-cache", w.Header().Get("Cache-Control"))
				if method == http.MethodHead {
					require.Empty(t, w.Body.Bytes())
					continue
				}
				body, err := os.ReadFile("../../web/public" + asset.path)
				require.NoError(t, err)
				require.Equal(t, body, w.Body.Bytes())
			}
		})
	}
	for _, path := range []string{"/icons/", "/icons/missing.png", "/icons/../private.txt"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, w.Code, path)
	}
}

func TestSPAFallbackDoesNotMaskMissingAssetsOrAPI(t *testing.T) {
	files := fstest.MapFS{"index.html": {Data: []byte("<html>Briquettes</html>")}, "assets/app-abc.js": {Data: []byte("console.log('briquettes')")}}
	handler := New(files)
	for _, test := range []struct {
		path   string
		status int
		cache  string
	}{{"/conversations/owner", 404, ""}, {"/work-items/work-1/conversations/owner", 200, "no-cache"}, {"/work-items", 200, "no-cache"}, {"/work-items/", 200, "no-cache"}, {"/work-items/work-1", 200, "no-cache"}, {"/work", 404, ""}, {"/assets/app-abc.js", 200, "public, max-age=31536000, immutable"}, {"/assets/missing.js", 404, ""}, {"/api/unknown", 404, ""}, {"/mcp", 404, ""}, {"/healthz", 404, ""}, {"/secrets.txt", 404, ""}, {"/random-route", 404, ""}} {
		t.Run(test.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, test.path, nil))
			require.Equal(t, test.status, w.Code, w.Body.String())
			require.Equal(t, test.cache, w.Header().Get("Cache-Control"))
		})
	}
}
