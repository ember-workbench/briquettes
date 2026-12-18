// Package auth authenticates requests and scopes caller identity.
package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/ember-workbench/briquettes/internal/actors"
)

// ErrForbidden indicates that the verified caller has no matching agent binding.
var ErrForbidden = errors.New("agent binding denied")

// ErrUnavailable indicates that the identity provider could not complete the lookup.
var ErrUnavailable = errors.New("agent identity unavailable")

// AuthenticateAgent verifies an incoming request and resolves its agent identity.
type AuthenticateAgent func(context.Context, http.Header) (actors.Actor, error)

// ProtectAgent admits authenticated agents and makes their identity available to next.
func ProtectAgent(next http.Handler, authenticate AuthenticateAgent) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authenticate == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		caller, err := authenticate(r.Context(), r.Header)
		switch {
		case errors.Is(err, ErrUnavailable):
			w.WriteHeader(http.StatusServiceUnavailable)
		case errors.Is(err, ErrForbidden):
			w.WriteHeader(http.StatusForbidden)
		case err != nil || caller.Agent == nil || caller.Agent.SessionID == "":
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
		default:
			next.ServeHTTP(w, r.WithContext(actors.WithActor(r.Context(), caller)))
		}
	})
}
