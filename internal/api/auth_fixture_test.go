package api

import (
	"net/http"

	"github.com/ember-workbench/briquettes/internal/api/handlers/rest"
)

const testAPIToken = "test-api-token"

// Transport/business tests enter through the real credential boundary with a
// known credential. Authentication tests call NewHandler directly instead.
func authenticatedTestHandler(executions rest.Executions, config Config) http.Handler {
	config.Token = testAPIToken
	handler := NewHandler(executions, config)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := r.Clone(r.Context())
		request.Header = r.Header.Clone()
		request.Header.Set("Authorization", "Bearer "+testAPIToken)
		handler.ServeHTTP(w, request)
	})
}
