package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/stretchr/testify/require"
)

func TestProtectedRoutesRequireServiceCredential(t *testing.T) {
	for _, route := range []struct{ method, path string }{{"POST", "/api/runs/job/cancel"}, {"POST", "/api/events"}, {"POST", "/api/a2a"}, {"POST", "/api/runs/job/artifacts"}} {
		request := httptest.NewRequest(route.method, route.path, strings.NewReader("{}"))
		w := httptest.NewRecorder()
		NewHandler(&restRuns{}, Config{Token: "secret"}).ServeHTTP(w, request)
		require.Equal(t, http.StatusUnauthorized, w.Code, route.path)
		require.Equal(t, "Bearer", w.Header().Get("WWW-Authenticate"))
	}
}
func TestProtectedRoutesFailClosedWithoutServiceToken(t *testing.T) {
	for _, path := range []string{"/api/runs/job/cancel", "/api/events", "/api/a2a"} {
		w := httptest.NewRecorder()
		NewHandler(&restRuns{}, Config{}).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 503, w.Code, path)
	}
}

func TestPublicViewingRoutes(t *testing.T) {
	for _, token := range []string{"", "secret"} {
		for _, method := range []string{"GET", "HEAD"} {
			for _, tc := range []struct {
				path   string
				status int
			}{{"/api/repositories", 503}, {"/api/runs", 503}, {"/api/runs/job", 200}, {"/api/runs/job/history", 503}, {"/api/runs/job/events", 503}, {"/api/runs/job/events/stream", 503}, {"/api/runs/job/source-records/record", 503}, {"/api/runs/job/artifacts/object", 404}, {"/dashboard", 200}, {"/dashboard/", 200}, {"/dashboard/style.css", 200}} {
				r := httptest.NewRequest(method, tc.path, nil)
				w := httptest.NewRecorder()
				NewHandler(&restRuns{}, Config{Token: token}).ServeHTTP(w, r)
				require.Equal(t, tc.status, w.Code, method+" "+tc.path+" "+w.Body.String())
				require.Empty(t, w.Header().Get("WWW-Authenticate"))
				if method == "GET" && (strings.HasPrefix(tc.path, "/api/runs") || tc.path == "/api/repositories") {
					assertRESTResponse(t, r, w)
				}
			}
		}
	}
	for _, path := range []string{"/runs-like/job", "/api/runs/job/events/other", "/api/runs/job/cancel", "/api/events", "/api/runs/job%2Fevents", "/api/runs//job", "/dashboard/unknown"} {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		NewHandler(&restRuns{}, Config{Token: "secret"}).ServeHTTP(w, r)
		require.Equal(t, 401, w.Code, path)
	}
}

func TestServiceTokenAuthorizesStatelessJobsAndA2A(t *testing.T) {
	handler := NewHandler(&restRuns{}, Config{Token: "secret"})
	for _, route := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/api/runs/job", "", 200}, {"POST", "/api/runs", `{"repository":"project","workflow":"triage","inputs":{}}`, 202},
		{"POST", "/api/a2a", `{"jsonrpc":"2.0","id":1,"method":"tasks/get","params":{"id":"job"}}`, 200},
		{"GET", "/api/runs/job/history", "", 503}, {"GET", "/api/runs/job/artifacts/object", "", 404},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
		r.Header.Set("Authorization", "Bearer secret")
		r.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(w, r)
		require.Equal(t, route.status, w.Code, w.Body.String())
	}
}
func TestPublicDiscoveryAndHealthNeedNoCredential(t *testing.T) {
	for _, token := range []string{"", "secret"} {
		for _, method := range []string{"GET", "HEAD"} {
			for _, path := range []string{"/", "/api/service-info", "/api/health", "/.well-known/agent-card.json"} {
				w := httptest.NewRecorder()
				NewHandler(&restRuns{}, Config{Token: token}).ServeHTTP(w, httptest.NewRequest(method, path, nil))
				require.Equal(t, 200, w.Code, path)
			}
		}
	}
	for _, path := range []string{"/", "/api/health", "/.well-known/agent-card.json", "/api/health/other", "/api/runs/job"} {
		w := httptest.NewRecorder()
		NewHandler(&restRuns{}, Config{Token: "secret"}).ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		require.Equal(t, 401, w.Code, path)
	}
	card := agentCard("http://api")
	require.Contains(t, card.SecuritySchemes, a2a.SecuritySchemeName("APIBearer"))
	require.NotEmpty(t, card.Security)
}
func TestInvalidServiceCredentialsRejectBeforeBodyRead(t *testing.T) {
	for _, credential := range []string{"", "Bearer wrong", "Basic secret", "Bearer secret extra"} {
		body := &authReadProbe{}
		r := httptest.NewRequest("POST", "/api/runs/job/artifacts", body)
		r.Header.Set("Authorization", credential)
		w := httptest.NewRecorder()
		NewHandler(&restRuns{}, Config{Token: "secret"}).ServeHTTP(w, r)
		require.Equal(t, 401, w.Code)
		require.False(t, body.read)
		require.Equal(t, "Bearer", w.Header().Get("WWW-Authenticate"))
	}
}

type authReadProbe struct{ read bool }

func (p *authReadProbe) Read(data []byte) (int, error) { p.read = true; return 0, io.EOF }

func TestAuthenticatedBodylessRoutesDoNotReadRequestBodies(t *testing.T) {
	handler := NewHandler(&restRuns{}, Config{Token: "secret"})
	for _, route := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/runs/job", 200},
		{"HEAD", "/api/runs/job", 200},
		{"POST", "/api/runs/job/cancel", 202},
	} {
		t.Run(route.method+route.path, func(t *testing.T) {
			body := &authReadProbe{}
			request := httptest.NewRequest(route.method, route.path, body)
			request.Header.Set("Authorization", "Bearer secret")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			require.Equal(t, route.status, response.Code, response.Body.String())
			require.False(t, body.read, "authentication must not buffer an unused request body")
		})
	}
}
