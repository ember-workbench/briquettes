package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/auth/github"
	"github.com/ember-workbench/briquettes/internal/auth/signedtoken"
)

const browserOrigin = "https://briquettes.example"

type browserFixture struct {
	expires  time.Time
	renewals *int
	ends     *int
	failure  error
}

func (b browserFixture) Origin() string { return browserOrigin }
func (b browserFixture) Begin(context.Context, string) (string, *http.Cookie, error) {
	if b.failure != nil {
		return "", nil, b.failure
	}
	return "https://github.com/login/oauth/authorize", &http.Cookie{Name: "challenge", Value: "fixture"}, nil
}
func (b browserFixture) Finish(context.Context, *http.Request, string, string) (string, *http.Cookie, error) {
	return "/work-items", &http.Cookie{Name: github.SessionCookie, Value: "fixture"}, nil
}
func (b browserFixture) ReadCredential(r *http.Request) (context.Context, github.Credential, error) {
	if b.failure != nil {
		return r.Context(), github.Credential{}, b.failure
	}
	c, err := r.Cookie(github.SessionCookie)
	if err != nil || c.Value != "fixture" {
		return r.Context(), github.Credential{}, github.ErrUnauthorized
	}
	return r.Context(), github.Credential{UserID: 42, Login: "user"}, nil
}

func TestBrowserAuthenticationUnavailable(t *testing.T) {
	service := &fakeService{}
	h, err := New(nil, Options{Commands: service, Queries: service, Surface: BrowserSurface,
		Browser: browserFixture{failure: errors.New("session storage unavailable")}})
	require.NoError(t, err)
	for _, path := range []string{"/api/auth/github/login", "/api/auth/session", "/api/work-items"} {
		r := httptest.NewRequest(http.MethodGet, browserOrigin+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		require.Equal(t, http.StatusServiceUnavailable, w.Code, path)
		require.Contains(t, w.Body.String(), `"code":"unavailable"`)
	}
}
func (b browserFixture) Authorize(_ context.Context, _ github.Credential, renew bool) (github.Session, error) {
	if renew && b.renewals != nil {
		*b.renewals++
	}
	return github.Session{UserID: 42, Login: "user", ExpiresAt: b.expires}, nil
}
func (b browserFixture) End(context.Context) error {
	if b.ends != nil {
		*b.ends++
	}
	return nil
}

type callbackFixture struct{}

func (callbackFixture) AuthenticateCallback(_ context.Context, headers http.Header, id, task string) (string, error) {
	if headers.Get("Authorization") != "Bearer fixture" || id != "work-1" || task != "request-1" {
		return "", signedtoken.ErrInvalid
	}
	return "provider-1", nil
}

func TestAuthenticationSeparatesBrowserAndMachineListeners(t *testing.T) {
	service := &fakeService{}
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	var renewals, ends int
	browserHandler, err := New(nil, Options{Commands: service, Queries: service, Surface: BrowserSurface, Browser: browserFixture{expires: time.Now().Add(time.Hour), renewals: &renewals, ends: &ends}, UI: ui})
	require.NoError(t, err)
	machine, err := New(http.NotFoundHandler(), Options{Surface: MachineSurface, Responses: service, Callback: callbackFixture{}})
	require.NoError(t, err)
	const callback = "/api/work-items/work-1/delegations/request-1/responses"
	for _, c := range []struct {
		name, method, path, origin, body string
		location, setCookie              string
		handler                          http.Handler
		cookie, actor                    bool
		renewals, ends                   int
		status                           int
	}{
		{name: "redirect workspace", method: http.MethodGet, path: "/work-items", handler: browserHandler, status: http.StatusSeeOther, location: "/sign-in?returnTo=%2Fwork-items"},
		{name: "public sign in", method: http.MethodGet, path: "/sign-in", handler: browserHandler, status: http.StatusOK},
		{name: "begin login", method: http.MethodGet, path: "/api/auth/github/login", handler: browserHandler, status: http.StatusSeeOther,
			location: "https://github.com/login/oauth/authorize", setCookie: "challenge=fixture"},
		{name: "finish login", method: http.MethodGet, path: "/api/auth/github/callback?code=one&state=two", handler: browserHandler, status: http.StatusSeeOther,
			location: "/work-items", setCookie: github.SessionCookie + "=fixture"},
		{name: "reject anonymous workspace", method: http.MethodGet, path: "/api/work-items", handler: browserHandler, status: http.StatusUnauthorized},
		{name: "workspace renews session", method: http.MethodGet, path: "/api/work-items", handler: browserHandler, cookie: true, status: http.StatusOK, renewals: 1},
		{name: "session details", method: http.MethodGet, path: "/api/auth/session", handler: browserHandler, cookie: true, status: http.StatusOK},
		{name: "reject anonymous completion", method: http.MethodPost, path: "/api/work-items/work-1/complete", handler: browserHandler, origin: browserOrigin, status: http.StatusUnauthorized},
		{name: "reject cross-origin completion", method: http.MethodPost, path: "/api/work-items/work-1/complete", handler: browserHandler, cookie: true, origin: "https://elsewhere.example", status: http.StatusForbidden},
		{name: "reject completion from a stale tab", method: http.MethodPost, path: "/api/work-items/work-1/complete", handler: browserHandler, cookie: true, origin: browserOrigin, status: http.StatusConflict},
		{name: "retry completion without body while storage is unavailable", method: http.MethodPost, path: "/api/work-items/work-1/complete", handler: browserHandler, cookie: true, origin: browserOrigin, status: http.StatusServiceUnavailable, renewals: 1},
		{name: "retry completion with body while storage is unavailable", method: http.MethodPost, path: "/api/work-items/work-1/complete", handler: browserHandler, cookie: true, origin: browserOrigin, body: `{"summary":"Saved release checks"}`, status: http.StatusServiceUnavailable, renewals: 1},
		{name: "reject non-text summary", method: http.MethodPost, path: "/api/work-items/work-1/complete", handler: browserHandler, cookie: true, origin: browserOrigin, body: `{"summary":3}`, status: http.StatusBadRequest, renewals: 1},
		{name: "reject cross-origin logout", method: http.MethodPost, path: "/api/auth/session", handler: browserHandler, cookie: true, origin: "https://elsewhere.example", status: http.StatusForbidden},
		{name: "reject a stale browser tab", method: http.MethodPost, path: "/api/auth/session", handler: browserHandler, cookie: true, origin: browserOrigin, status: http.StatusConflict},
		{name: "same-origin logout", method: http.MethodPost, path: "/api/auth/session", handler: browserHandler, cookie: true, origin: browserOrigin, status: http.StatusNoContent, ends: 1},
		{name: "already signed out", method: http.MethodPost, path: "/api/auth/session", handler: browserHandler, origin: browserOrigin, status: http.StatusNoContent},
		{name: "machine rejects browser API", method: http.MethodGet, path: "/api/work-items", handler: machine, cookie: true, status: http.StatusNotFound},
		{name: "browser listener rejects machine callback", method: http.MethodPost, path: callback, handler: browserHandler, actor: true, status: http.StatusNotFound},
		{name: "browser listener rejects MCP", method: http.MethodPost, path: "/mcp", handler: browserHandler, actor: true, status: http.StatusNotFound},
		{name: "machine rejects browser credentials", method: http.MethodPost, path: callback, handler: machine, cookie: true, status: http.StatusUnauthorized},
		{name: "machine rejects task mismatch", method: http.MethodPost, path: callback, handler: machine, actor: true, status: http.StatusForbidden,
			body: `{"statusUpdate":{"taskId":"other","contextId":"context-1","status":{"state":"TASK_STATE_WORKING"}}}`},
		{name: "machine admits matching callback", method: http.MethodPost, path: callback, handler: machine, actor: true, status: http.StatusNoContent,
			body: `{"statusUpdate":{"taskId":"provider-1","contextId":"context-1","status":{"state":"TASK_STATE_WORKING"}}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			renewals, ends = 0, 0
			r := httptest.NewRequest(c.method, browserOrigin+c.path, strings.NewReader(c.body))
			if c.cookie {
				r.AddCookie(&http.Cookie{Name: github.SessionCookie, Value: "fixture"})
				r.Header.Set("X-Briquettes-User-ID", "42")
				if c.status == http.StatusConflict {
					r.Header.Set("X-Briquettes-User-ID", "43")
				}
			}
			if c.actor {
				r.Header.Set("Authorization", "Bearer fixture")
			}
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}
			w := httptest.NewRecorder()
			c.handler.ServeHTTP(w, r)
			require.Equal(t, c.status, w.Code, w.Body.String())
			require.Equal(t, c.renewals, renewals)
			require.Equal(t, c.ends, ends)
			if c.location != "" {
				require.Equal(t, c.location, w.Header().Get("Location"))
			}
			if c.setCookie != "" {
				require.Contains(t, w.Header().Values("Set-Cookie"), c.setCookie)
			}
			if c.name == "session details" {
				require.Contains(t, w.Body.String(), `"id":"42"`)
				require.Contains(t, w.Body.String(), `"name":"user"`)
			}
		})
	}
}

func TestSignInRendersGitHubLinkAndAccessFeedback(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sign-in?returnTo=%2Fwork-items%2Fwork-1&error=denied", nil)
	serveSignIn(w, r)

	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Header().Get("Content-Type"), "text/html")
	require.Contains(t, w.Body.String(), `href="/api/auth/github/login?returnTo=%2Fwork-items%2Fwork-1"`)
	require.Contains(t, w.Body.String(), `role="alert">Ask a Briquettes administrator to add you to the access team.`)
}

func TestSessionDeadlineReleasesTaskObservation(t *testing.T) {
	expires := time.Now().Add(50 * time.Millisecond)
	released := make(chan error, 1)
	agent := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		released <- r.Context().Err()
	})
	h, err := New(nil, Options{Commands: &fakeService{}, Queries: &fakeService{}, Surface: BrowserSurface, Browser: browserFixture{expires: expires}, Agent: agent})
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodPost, browserOrigin+"/api/a2a", strings.NewReader(`{"jsonrpc":"2.0","method":"SubscribeToTask","id":"1","params":{"id":"task-1"}}`))
	r.Header.Set("Origin", browserOrigin)
	r.Header.Set("X-Briquettes-User-ID", "42")
	r.AddCookie(&http.Cookie{Name: github.SessionCookie, Value: "fixture"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	select {
	case err := <-released:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	default:
		t.Fatal("stream context was not released")
	}
}
