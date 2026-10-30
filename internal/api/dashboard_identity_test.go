package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestDashboardAppIdentity(t *testing.T) {
	handler := NewHandler(&restExecutions{}, Config{Token: "configured-token"})
	for _, path := range []string{"/", "/dashboard", "/repositories/homelab", "/repositories/homelab/executions/change-1"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 200, response.Code)
		doc, err := html.Parse(strings.NewReader(response.Body.String()))
		require.NoError(t, err)
		var tags []map[string]string
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.ElementNode && (n.Data == "meta" || n.Data == "link") {
				attrs := map[string]string{"tag": n.Data}
				for _, a := range n.Attr {
					attrs[a.Key] = a.Val
				}
				tags = append(tags, attrs)
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(doc)
		for _, expected := range []map[string]string{
			{"tag": "meta", "name": "apple-mobile-web-app-capable", "content": "yes"},
			{"tag": "meta", "name": "apple-mobile-web-app-title", "content": "Briquettes"},
			{"tag": "meta", "name": "theme-color", "content": "#0d1016"},
			{"tag": "link", "rel": "icon", "type": "image/svg+xml", "href": "/dashboard/favicon.svg"},
			{"tag": "link", "rel": "apple-touch-icon", "sizes": "180x180", "href": "/dashboard/icons/apple-180.png"},
			{"tag": "link", "rel": "apple-touch-icon", "sizes": "167x167", "href": "/dashboard/icons/apple-167.png"},
			{"tag": "link", "rel": "manifest", "href": "/dashboard/manifest.json"},
		} {
			require.Contains(t, tags, expected, path)
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/dashboard/manifest.json", nil))
	var manifest struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		ShortName  string `json:"short_name"`
		StartURL   string `json:"start_url"`
		Scope      string `json:"scope"`
		Display    string `json:"display"`
		Theme      string `json:"theme_color"`
		Background string `json:"background_color"`
		Icons      []struct{ Src, Sizes, Type, Purpose string }
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &manifest))
	require.Equal(t, "/", manifest.ID)
	require.Equal(t, "/", manifest.StartURL)
	require.Equal(t, "/", manifest.Scope)
	require.Equal(t, "Briquettes", manifest.Name)
	require.Equal(t, "Briquettes", manifest.ShortName)
	require.Equal(t, "standalone", manifest.Display)
	require.Equal(t, "#0d1016", manifest.Theme)
	require.Equal(t, "#0d1016", manifest.Background)
	require.Len(t, manifest.Icons, 3)
	for i, expected := range []struct{ src, sizes, purpose string }{
		{"/dashboard/icons/app-192.png", "192x192", "any"},
		{"/dashboard/icons/app-512.png", "512x512", "any"},
		{"/dashboard/icons/maskable-512.png", "512x512", "maskable"},
	} {
		icon := manifest.Icons[i]
		require.Equal(t, expected.src, icon.Src)
		require.Equal(t, expected.sizes, icon.Sizes)
		require.Equal(t, expected.purpose, icon.Purpose)
		require.Equal(t, "image/png", icon.Type)
	}
}

func TestPublicDashboardAppAssets(t *testing.T) {
	for _, token := range []string{"", "configured-token"} {
		handler := NewHandler(&restExecutions{}, Config{Token: token})
		for _, asset := range []struct {
			name, media string
			size        int
		}{
			{"favicon.svg", "image/svg+xml", 0}, {"manifest.json", "application/manifest+json", 0},
			{"icons/apple-180.png", "image/png", 180}, {"icons/apple-167.png", "image/png", 167},
			{"icons/app-192.png", "image/png", 192}, {"icons/app-512.png", "image/png", 512},
			{"icons/maskable-512.png", "image/png", 512},
		} {
			t.Run(token+"/"+asset.name, func(t *testing.T) {
				expected, err := os.ReadFile("dashboard/static/" + asset.name)
				require.NoError(t, err)
				for _, method := range []string{"GET", "HEAD"} {
					response := httptest.NewRecorder()
					handler.ServeHTTP(response, httptest.NewRequest(method, "/dashboard/"+asset.name, nil))
					require.Equal(t, 200, response.Code)
					require.Equal(t, asset.media, response.Header().Get("Content-Type"))
					require.Equal(t, fmt.Sprint(len(expected)), response.Header().Get("Content-Length"))
					require.Equal(t, "no-cache", response.Header().Get("Cache-Control"))
					require.Equal(t, "nosniff", response.Header().Get("X-Content-Type-Options"))
					require.Contains(t, response.Header().Get("Content-Security-Policy"), "default-src 'self'")
					if method == "HEAD" {
						require.Empty(t, response.Body.Bytes())
					} else {
						require.Equal(t, expected, response.Body.Bytes())
					}
				}
				if asset.size == 0 {
					return
				}
				img, err := png.Decode(bytes.NewReader(expected))
				require.NoError(t, err)
				require.Equal(t, asset.size, img.Bounds().Dx())
				require.Equal(t, asset.size, img.Bounds().Dy())
				for y := 0; y < asset.size; y++ {
					for x := 0; x < asset.size; x++ {
						r, g, b, a := img.At(x, y).RGBA()
						require.Equal(t, uint32(65535), a, "opaque pixel at %d,%d", x, y)
						if asset.name == "icons/maskable-512.png" && (r != 0x0d0d || g != 0x1010 || b != 0x1616) {
							dx, dy := float64(x)+0.5-256, float64(y)+0.5-256
							require.LessOrEqual(t, dx*dx+dy*dy, 204.8*204.8, "moon must fit the centered 80%% safe circle")
						}
					}
				}
			})
		}
	}
}

func TestDashboardAssetRegistrationDoesNotBroadenPublicAccess(t *testing.T) {
	handler := NewHandler(&restExecutions{}, Config{Token: "configured-token"})
	for _, path := range []string{"/dashboard/icons/missing.png", "/dashboard/manifest.json/extra", "/dashboard/static/favicon.svg"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 401, response.Code, path)
		request := httptest.NewRequest("GET", path, nil)
		request.Header.Set("Authorization", "Bearer configured-token")
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		require.Equal(t, 404, response.Code, path)
	}
	for _, request := range []*http.Request{httptest.NewRequest("POST", "/dashboard/manifest.json", nil), httptest.NewRequest("GET", "/dashboard%2ficons/app-192.png", nil)} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		require.Equal(t, 401, response.Code)
	}
}
