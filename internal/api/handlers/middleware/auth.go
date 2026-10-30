package middleware

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/a2aproject/a2a-go/a2asrv"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
	"github.com/ember-workbench/briquettes/internal/api/dashboard"
	"github.com/ember-workbench/briquettes/internal/api/handlers/internal/respond"
	"github.com/ember-workbench/briquettes/internal/api/handlers/rest"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	authorizationPartCount = 2
)

// Authorize protects writes while preserving public read and submission routes.
func Authorize(token string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if publicRequest(r) {
				next.ServeHTTP(w, r)
				return
			}
			if token == "" {
				respond.Error(r.Context(), w, http.StatusServiceUnavailable, errors.New("API authentication is not configured"))
				return
			}
			credentials := strings.Fields(r.Header.Get(apiauth.AuthorizationHeader))
			if len(credentials) != authorizationPartCount || !strings.EqualFold(credentials[0], apiauth.Scheme) || subtle.ConstantTimeCompare([]byte(credentials[1]), []byte(token)) != 1 {
				w.Header().Set(apiauth.ChallengeHeader, apiauth.Scheme)
				respond.Error(r.Context(), w, http.StatusUnauthorized, errors.New("invalid API credential"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func publicRequest(r *http.Request) bool {
	if r.Method == http.MethodPost && r.URL.Path == wire.ExecutionsPath && (r.URL.RawPath == "" || r.URL.RawPath == r.URL.Path) {
		return true
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	// Reject encoded separators and noncanonical paths before ServeMux redirects.
	if r.URL.RawPath != "" && r.URL.RawPath != r.URL.Path {
		return false
	}
	if r.URL.Path == rest.OpenAPIPath || r.URL.Path == wire.ServiceInfoPath || r.URL.Path == wire.HealthPath || r.URL.Path == a2asrv.WellKnownAgentCardPath || dashboard.PublicPath(r.URL.Path) {
		return true
	}
	if !strings.HasPrefix(r.URL.Path, wire.BasePath+"/") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, wire.BasePath), "/")
	if r.URL.Path == wire.RepositoriesPath || r.URL.Path == wire.ExecutionsPath {
		return true
	}
	if len(parts) == 4 && parts[1] == "repositories" && stepcontract.ValidID(parts[2]) && parts[3] == "workflows" {
		return true
	}
	if len(parts) < 3 || parts[1] != "executions" || !stepcontract.ValidID(parts[2]) {
		return false
	}
	if len(parts) == 3 {
		return true
	}
	if len(parts) == 4 {
		return parts[3] == "detail" || parts[3] == "events"
	}
	if len(parts) == 5 {
		if parts[3] == "events" {
			return parts[4] == "stream"
		}
		return (parts[3] == "source-records" || parts[3] == "artifacts") && stepcontract.ValidID(parts[4])
	}
	return false
}
