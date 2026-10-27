// Package api exposes the same job service over HTTP and A2A.
// It owns request/response translation, not workflow execution or persistence.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/a2aproject/a2a-go/a2asrv"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/dashboard"
	"github.com/ember-workbench/briquettes/internal/definition"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// Runs is the application boundary used by both transports. The implementation
// is backed by Temporal; the handlers don't need a Temporal client or SDK types.
type Runs interface {
	Submit(context.Context, Request) (Submission, error)
	Status(context.Context, string) (Status, error)
	Cancel(context.Context, string) error
	Health(context.Context) error
}

type Config struct {
	Catalog   *definition.Catalog
	Token     string
	PublicURL string
	Artifacts *artifact.Store
	History   *HistoryConfig
}

// NewHandler composes generated REST routing and the SDK-owned A2A protocol.
func NewHandler(runs Runs, config Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(http.MethodGet+" "+openAPIPath, serveOpenAPI)
	ui := dashboard.NewHandler()
	mux.Handle(dashboard.RootPattern, ui)
	mux.Handle(dashboard.Path, ui)
	mux.Handle(dashboard.Path+"/", ui)
	mux.Handle(http.MethodGet+" "+dashboard.RepositoriesPath, ui)
	mux.Handle(http.MethodGet+" "+dashboard.RepositoriesRootPath, ui)
	probeREST := newRESTHandler(runs, config)
	card := a2asrv.NewStaticAgentCardHandler(agentCard(config.PublicURL))
	mux.Handle(a2asrv.WellKnownAgentCardPath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			request := r.Clone(r.Context())
			request.Method = http.MethodGet
			card.ServeHTTP(w, request)
			return
		}
		card.ServeHTTP(w, r)
	}))
	mux.Handle(http.MethodPost+" "+wire.A2APath, a2asrv.NewJSONRPCHandler(&a2aHandler{runs: runs}))
	mux.Handle("/", probeREST)
	return requestLogging(authorization(config)(mux))
}

func writeJSON(ctx context.Context, w http.ResponseWriter, status int, value any) {
	w.Header().Set(contentTypeHeader, jsonMediaType)
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.ErrorContext(ctx, "write HTTP response", "error", err)
	}
}

func writeError(ctx context.Context, w http.ResponseWriter, status int, err error) {
	writeJSON(ctx, w, status, wire.Error{Error: err.Error()})
}
