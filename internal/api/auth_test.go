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
	for _, route := range []struct{ method, path string }{{"POST", "/jobs/job/cancel"}, {"POST", "/internal/history/records"}, {"POST", "/a2a"}, {"POST", "/jobs"}, {"POST", "/internal/jobs/job/artifacts"}} {
		request := httptest.NewRequest(route.method, route.path, strings.NewReader("{}"))
		w := httptest.NewRecorder()
		NewHandler(&restJobs{}, Config{Token: "secret"}).ServeHTTP(w, request)
		require.Equal(t, http.StatusUnauthorized, w.Code, route.path)
		require.Equal(t, "Bearer", w.Header().Get("WWW-Authenticate"))
	}
}
func TestProtectedRoutesFailClosedWithoutServiceToken(t *testing.T) {
	for _, path := range []string{"/jobs/job/cancel", "/internal/history/records", "/a2a"} {
		w := httptest.NewRecorder()
		NewHandler(&restJobs{}, Config{}).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		require.Equal(t, 503, w.Code, path)
	}
}

func TestPublicViewingRoutes(t *testing.T) {
	for _, token := range []string{"", "secret"} {
		for _, method := range []string{"GET", "HEAD"} {
			for _, tc := range []struct {
				path   string
				status int
			}{{"/repositories", 503}, {"/jobs", 503}, {"/jobs/job", 200}, {"/jobs/job/history", 503}, {"/jobs/job/events", 503}, {"/jobs/job/events/stream", 503}, {"/jobs/job/source-records/record", 503}, {"/jobs/job/artifacts/object", 404}, {"/dashboard", 200}, {"/dashboard/", 200}, {"/dashboard/style.css", 200}} {
				r := httptest.NewRequest(method, tc.path, nil)
				w := httptest.NewRecorder()
				NewHandler(&restJobs{}, Config{Token: token}).ServeHTTP(w, r)
				require.Equal(t, tc.status, w.Code, method+" "+tc.path+" "+w.Body.String())
				require.Empty(t, w.Header().Get("WWW-Authenticate"))
				if method == "GET" && (strings.HasPrefix(tc.path, "/jobs") || tc.path == "/repositories") {
					assertRESTResponse(t, r, w)
				}
			}
		}
	}
	for _, path := range []string{"/jobs-like/job", "/jobs/job/events/other", "/jobs/job/cancel", "/internal/history/records", "/jobs/job%2Fevents", "/jobs//job", "/dashboard/unknown"} {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		NewHandler(&restJobs{}, Config{Token: "secret"}).ServeHTTP(w, r)
		require.Equal(t, 401, w.Code, path)
	}
}

func TestServiceTokenAuthorizesStatelessJobsAndA2A(t *testing.T) {
	handler := NewHandler(&restJobs{}, Config{Token: "secret"})
	for _, route := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/jobs/job", "", 200}, {"POST", "/jobs", `{"workflow":"triage","inputs":{}}`, 202},
		{"POST", "/a2a", `{"jsonrpc":"2.0","id":1,"method":"tasks/get","params":{"id":"job"}}`, 200},
		{"GET", "/jobs/job/history", "", 503}, {"GET", "/jobs/job/artifacts/object", "", 404},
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
			for _, path := range []string{"/", "/service-info", "/health", "/.well-known/agent-card.json"} {
				w := httptest.NewRecorder()
				NewHandler(&restJobs{}, Config{Token: token}).ServeHTTP(w, httptest.NewRequest(method, path, nil))
				require.Equal(t, 200, w.Code, path)
			}
		}
	}
	for _, path := range []string{"/", "/health", "/.well-known/agent-card.json", "/health/other", "/jobs/job"} {
		w := httptest.NewRecorder()
		NewHandler(&restJobs{}, Config{Token: "secret"}).ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		require.Equal(t, 401, w.Code, path)
	}
	card := agentCard("http://api")
	require.Contains(t, card.SecuritySchemes, a2a.SecuritySchemeName("APIBearer"))
	require.NotEmpty(t, card.Security)
}
func TestInvalidServiceCredentialsRejectBeforeBodyRead(t *testing.T) {
	for _, credential := range []string{"", "Bearer wrong", "Basic secret", "Bearer secret extra"} {
		body := &authReadProbe{}
		r := httptest.NewRequest("POST", "/internal/jobs/job/artifacts", body)
		r.Header.Set("Authorization", credential)
		w := httptest.NewRecorder()
		NewHandler(&restJobs{}, Config{Token: "secret"}).ServeHTTP(w, r)
		require.Equal(t, 401, w.Code)
		require.False(t, body.read)
		require.Equal(t, "Bearer", w.Header().Get("WWW-Authenticate"))
	}
}

type authReadProbe struct{ read bool }

func (p *authReadProbe) Read(data []byte) (int, error) { p.read = true; return 0, io.EOF }

func TestAuthenticatedBodylessRoutesDoNotReadRequestBodies(t *testing.T) {
	handler := NewHandler(&restJobs{}, Config{Token: "secret"})
	for _, route := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/jobs/job", 200},
		{"HEAD", "/jobs/job", 200},
		{"POST", "/jobs/job/cancel", 202},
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
