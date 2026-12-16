package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/operatorauth"
	"github.com/ember-workbench/briquettes/internal/signedtoken"
)

const operatorOrigin = "https://briquettes.example"

type browserFixture struct{ expires time.Time }

func (b browserFixture) Origin() string { return operatorOrigin }
func (b browserFixture) Begin(string) (string, *http.Cookie, error) {
	return "https://github.com/login/oauth/authorize", &http.Cookie{Name: "challenge", Value: "fixture"}, nil
}
func (b browserFixture) Finish(context.Context, *http.Request, string, string) (string, *http.Cookie, error) {
	return "/work-items", &http.Cookie{Name: operatorauth.SessionCookie, Value: "fixture"}, nil
}
func (b browserFixture) Read(r *http.Request) (operatorauth.Session, error) {
	c, err := r.Cookie(operatorauth.SessionCookie)
	if err != nil || c.Value != "fixture" {
		return operatorauth.Session{}, operatorauth.ErrUnauthorized
	}
	return operatorauth.Session{UserID: 42, Login: "operator", ExpiresAt: b.expires}, nil
}

type callbackFixture struct{}

func (callbackFixture) AuthenticateCallback(_ context.Context, headers http.Header, id, task string) (string, error) {
	if headers.Get("Authorization") != "Bearer fixture" || id != "work-1" || task != "request-1" {
		return "", signedtoken.ErrInvalid
	}
	return "provider-1", nil
}

func TestAuthenticationSeparatesOperatorAndMachineListeners(t *testing.T) {
	service := &fakeService{}
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	operator, err := New(service, nil, Options{Surface: OperatorSurface, Browser: browserFixture{expires: time.Now().Add(time.Hour)}, UI: ui})
	require.NoError(t, err)
	machine, err := New(service, http.NotFoundHandler(), Options{Surface: MachineSurface, Callback: callbackFixture{}})
	require.NoError(t, err)
	const callback = "/api/work-items/work-1/tasks/request-1/responses"
	for _, c := range []struct {
		name, method, path, origin, body string
		handler                          http.Handler
		cookie, actor                    bool
		status                           int
	}{
		{name: "redirect workspace", method: http.MethodGet, path: "/work-items", handler: operator, status: http.StatusSeeOther},
		{name: "public sign in", method: http.MethodGet, path: "/sign-in", handler: operator, status: http.StatusOK},
		{name: "begin login", method: http.MethodGet, path: "/api/auth/github/login", handler: operator, status: http.StatusSeeOther},
		{name: "finish login", method: http.MethodGet, path: "/api/auth/github/callback?code=one&state=two", handler: operator, status: http.StatusSeeOther},
		{name: "reject anonymous workspace", method: http.MethodGet, path: "/api/work-items", handler: operator, status: http.StatusUnauthorized},
		{name: "session details", method: http.MethodGet, path: "/api/auth/session", handler: operator, cookie: true, status: http.StatusOK},
		{name: "reject cross-origin logout", method: http.MethodDelete, path: "/api/auth/session", handler: operator, cookie: true, origin: "https://elsewhere.example", status: http.StatusForbidden},
		{name: "reject a stale operator tab", method: http.MethodDelete, path: "/api/auth/session", handler: operator, cookie: true, origin: operatorOrigin, status: http.StatusConflict},
		{name: "same-origin logout", method: http.MethodDelete, path: "/api/auth/session", handler: operator, cookie: true, origin: operatorOrigin, status: http.StatusNoContent},
		{name: "machine rejects browser API", method: http.MethodGet, path: "/api/work-items", handler: machine, cookie: true, status: http.StatusNotFound},
		{name: "operator rejects machine callback", method: http.MethodPost, path: callback, handler: operator, actor: true, status: http.StatusNotFound},
		{name: "operator rejects MCP", method: http.MethodPost, path: "/mcp", handler: operator, actor: true, status: http.StatusNotFound},
		{name: "machine rejects browser credentials", method: http.MethodPost, path: callback, handler: machine, cookie: true, status: http.StatusUnauthorized},
		{name: "machine rejects task mismatch", method: http.MethodPost, path: callback, handler: machine, actor: true, status: http.StatusForbidden,
			body: `{"statusUpdate":{"taskId":"other","contextId":"context-1","status":{"state":"TASK_STATE_WORKING"}}}`},
		{name: "machine admits matching callback", method: http.MethodPost, path: callback, handler: machine, actor: true, status: http.StatusNoContent,
			body: `{"statusUpdate":{"taskId":"provider-1","contextId":"context-1","status":{"state":"TASK_STATE_WORKING"}}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(c.method, operatorOrigin+c.path, strings.NewReader(c.body))
			if c.cookie {
				r.AddCookie(&http.Cookie{Name: operatorauth.SessionCookie, Value: "fixture"})
				r.Header.Set("X-Briquettes-Operator", "42")
				if c.status == http.StatusConflict {
					r.Header.Set("X-Briquettes-Operator", "43")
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
		})
	}
}

func TestSignInRendersGitHubLinkAndAccessFeedback(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sign-in?return_to=%2Fwork-items%2Fwork-1&error=denied", nil)
	serveSignIn(w, r)

	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Header().Get("Content-Type"), "text/html")
	require.Contains(t, w.Body.String(), `href="/api/auth/github/login?return_to=%2Fwork-items%2Fwork-1"`)
	require.Contains(t, w.Body.String(), `role="alert">Ask a Briquettes operator administrator to add you to the access team.`)
}

func TestOperatorDeadlineReleasesTaskObservation(t *testing.T) {
	expires := time.Now().Add(50 * time.Millisecond)
	released := make(chan error, 1)
	agent := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		released <- r.Context().Err()
	})
	h, err := New(&fakeService{}, nil, Options{Surface: OperatorSurface, Browser: browserFixture{expires: expires}, Agent: agent})
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodPost, operatorOrigin+"/api/a2a", strings.NewReader(`{"jsonrpc":"2.0","method":"SubscribeToTask","id":"1","params":{"id":"task-1"}}`))
	r.Header.Set("Origin", operatorOrigin)
	r.Header.Set("X-Briquettes-Operator", "42")
	r.AddCookie(&http.Cookie{Name: operatorauth.SessionCookie, Value: "fixture"})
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
