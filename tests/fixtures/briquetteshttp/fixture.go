// Package briquetteshttp provides test-only user and callback credentials for HTTP fixtures.
package briquetteshttp

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/auth/github"
	delegateadapter "github.com/ember-workbench/briquettes/internal/delegations/kagent"
)

const fixtureTaskHeader = "X-Test-Provider-Task"

// Browser substitutes a verified user for endpoints unrelated to login.
type Browser struct{}

// Begin simulates a login redirect; tests of the login flow use github.
func (Browser) Begin(context.Context, string) (string, *http.Cookie, error) {
	return "/", &http.Cookie{Name: github.ChallengeCookie, Value: "fixture"}, nil
}

// Finish simulates a successful login.
func (Browser) Finish(context.Context, *http.Request, string, string) (string, *http.Cookie, error) {
	return "/", nil, nil
}

// ReadCredential returns the fixture user without accessing GitHub.
func (Browser) ReadCredential(r *http.Request) (context.Context, github.Credential, error) {
	return r.Context(), github.Credential{UserID: 1, Login: "fixture"}, nil
}

// Authorize admits the fixture user.
func (Browser) Authorize(context.Context, github.Credential, bool) (github.Session, error) {
	return github.Session{UserID: 1, Login: "fixture", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

// End accepts fixture sign-out.
func (Browser) End(context.Context) error { return nil }

// Origin provides the canonical fixture browser origin.
func (Browser) Origin() string { return "https://briquettes.example" }

// Callback substitutes a verified provider task for callback shape and lifecycle tests.
type Callback struct{}

// AuthenticateCallback reads the expected task from the test-only request adapter.
func (Callback) AuthenticateCallback(_ context.Context, headers http.Header, _, _ string) (string, error) {
	return headers.Get(fixtureTaskHeader), nil
}

// Combine routes fixture traffic to the appropriate listener and applies simulated credentials.
func Combine(browserHandler, machine http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Origin", Browser{}.Origin())
		r.Header.Set("X-Briquettes-User-ID", "1")
		browserHandler.ServeHTTP(w, r)
	}))
	mux.Handle("/mcp", machine)
	mux.Handle("POST /api/work-items/{id}/delegations/{delegationId}/responses", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		ref, _, _ := delegateadapter.DecodeResponseWebhook(body)
		r.Header.Set(fixtureTaskHeader, ref.TaskID)
		machine.ServeHTTP(w, r)
	}))
	return mux
}
