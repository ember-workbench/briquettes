// Package a2a adapts the A2A protocol to application execution operations.
package a2a

import (
	"context"
	"net/http"

	"github.com/a2aproject/a2a-go/a2asrv"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// Executions supplies the application operations used by A2A.
type Executions interface {
	Submit(context.Context, executionapp.Request) (executionapp.Submission, error)
	Status(context.Context, string) (executionmodel.Execution, error)
	Cancel(context.Context, string) error
}

// NewHandler constructs SDK JSON-RPC routing over application operations.
func NewHandler(executions Executions) http.Handler {
	return a2asrv.NewJSONRPCHandler(&a2aHandler{executions: executions})
}

// NewAgentCardHandler serves discovery metadata and supports HEAD requests.
func NewAgentCardHandler(publicURL string) http.Handler {
	card := a2asrv.NewStaticAgentCardHandler(agentCard(publicURL))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			request := r.Clone(r.Context())
			request.Method = http.MethodGet
			card.ServeHTTP(w, request)
			return
		}
		card.ServeHTTP(w, r)
	})
}
func statusURL(id string) string { return wire.ExecutionsPath + "/" + id }
