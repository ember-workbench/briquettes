package api

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/a2aproject/a2a-go/a2asrv"
	"github.com/ember-workbench/briquettes/internal/apiauth"
)

const (
	authorizationPartCount = 2
)

func authorization(config Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if publicRequest(r) {
				next.ServeHTTP(w, r)
				return
			}
			if config.Token == "" {
				writeError(r.Context(), w, http.StatusServiceUnavailable, errors.New("API authentication is not configured"))
				return
			}
			credentials := strings.Fields(r.Header.Get(apiauth.AuthorizationHeader))
			if len(credentials) != authorizationPartCount || !strings.EqualFold(credentials[0], apiauth.Scheme) || subtle.ConstantTimeCompare([]byte(credentials[1]), []byte(config.Token)) != 1 {
				w.Header().Set(apiauth.ChallengeHeader, apiauth.Scheme)
				writeError(r.Context(), w, http.StatusUnauthorized, errors.New("invalid API credential"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func publicRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	return r.URL.Path == "/" || r.URL.Path == "/health" || r.URL.Path == a2asrv.WellKnownAgentCardPath
}
