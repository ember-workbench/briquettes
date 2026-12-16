// Package briquetteshttp provides test-only operator and callback credentials for HTTP fixtures.
package briquetteshttp

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/operatorauth"
)

const fixtureTaskHeader = "X-Test-Provider-Task"

// Browser substitutes a verified operator for endpoints unrelated to login.
type Browser struct{}

// Begin simulates a login redirect; tests of the login flow use operatorauth.
func (Browser) Begin(string) (string, *http.Cookie, error) {
	return "/", &http.Cookie{Name: operatorauth.ChallengeCookie, Value: "fixture"}, nil
}

// Finish simulates a successful login.
func (Browser) Finish(context.Context, *http.Request, string, string) (string, *http.Cookie, error) {
	return "/", nil, nil
}

// Read returns the fixture operator without accessing GitHub.
func (Browser) Read(*http.Request) (operatorauth.Session, error) {
	return operatorauth.Session{UserID: 1, Login: "fixture", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

// Origin provides the canonical fixture operator origin.
func (Browser) Origin() string { return "https://briquettes.example" }

// Callback substitutes a verified provider task for callback shape and lifecycle tests.
type Callback struct{}

// AuthenticateCallback reads the expected task from the test-only request adapter.
func (Callback) AuthenticateCallback(_ context.Context, headers http.Header, _, _ string) (string, error) {
	return headers.Get(fixtureTaskHeader), nil
}

// Combine routes fixture traffic to the appropriate listener and applies simulated credentials.
func Combine(operator, machine http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Origin", Browser{}.Origin())
		r.Header.Set("X-Briquettes-Operator", "1")
		operator.ServeHTTP(w, r)
	}))
	mux.Handle("/mcp", machine)
	mux.Handle("POST /api/work-items/{id}/tasks/{taskId}/responses", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		ref, _, _ := kagent.DecodeResponseWebhook(body)
		r.Header.Set(fixtureTaskHeader, ref.TaskID)
		machine.ServeHTTP(w, r)
	}))
	return mux
}
