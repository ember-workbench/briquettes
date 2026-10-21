package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3filter"
)

type historyAuthorizedKey struct{}

const (
	authorizationPartCount        = 2
	authenticationChallengeHeader = "WWW-Authenticate"
)

func historyAuthorization(config Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != historyIngestPath {
				next.ServeHTTP(w, r)
				return
			}
			if config.History == nil || config.History.Ingestor == nil || config.History.IngestToken == "" {
				writeError(r.Context(), w, http.StatusServiceUnavailable, errors.New(historyUnavailableMessage))
				return
			}
			credentials := strings.Fields(r.Header.Get(historyAuthorizationHeader))
			if len(credentials) != authorizationPartCount || !strings.EqualFold(credentials[0], historyAuthorizationScheme) || subtle.ConstantTimeCompare([]byte(credentials[1]), []byte(config.History.IngestToken)) != 1 {
				w.Header().Set(authenticationChallengeHeader, historyAuthorizationScheme)
				writeError(r.Context(), w, http.StatusUnauthorized, errors.New("invalid history ingestion credential"))
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), historyAuthorizedKey{}, true)))
		})
	}
}

// Schema validation runs after the credential boundary and verifies its result.
func historyAuthentication(ctx context.Context, _ *openapi3filter.AuthenticationInput) error {
	if authorized, _ := ctx.Value(historyAuthorizedKey{}).(bool); !authorized {
		return errors.New("history ingestion is unauthorized")
	}
	return nil
}
