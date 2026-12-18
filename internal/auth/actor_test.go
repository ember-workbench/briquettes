package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
)

func TestProtectAgentScopesIdentityToAuthenticatedRequest(t *testing.T) {
	actor := actors.Actor{ID: "account", Name: "coordinator", Agent: &actors.AgentSession{SessionID: "conversation", Name: "foreman"}}
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{"authenticated", nil, http.StatusNoContent},
		{"invalid", errors.New("invalid credential"), http.StatusUnauthorized},
		{"unknown agent", ErrForbidden, http.StatusForbidden},
		{"unavailable", ErrUnavailable, http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				got, ok := actors.FromContext(r.Context())
				require.True(t, ok)
				require.Equal(t, actor, got)
				w.WriteHeader(http.StatusNoContent)
			})
			handler := ProtectAgent(next, func(context.Context, http.Header) (actors.Actor, error) { return actor, test.err })
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			require.Equal(t, test.status, response.Code)
			require.Equal(t, test.err == nil, called)
			_, ok := actors.FromContext(req.Context())
			require.False(t, ok)
		})
	}
}

func TestProtectAgentRejectsActorWithoutAgentSession(t *testing.T) {
	handler := ProtectAgent(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("non-agent reached the protected handler")
	}), func(context.Context, http.Header) (actors.Actor, error) {
		return actors.Actor{ID: "user", Name: "user"}, nil
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/", nil))
	require.Equal(t, http.StatusUnauthorized, response.Code)
}
